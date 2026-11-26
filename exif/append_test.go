// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package exif

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

// tiffWriter assembles a TIFF block by hand, patching offsets once known.
type tiffWriter struct {
	bo  binary.ByteOrder
	buf []byte
}

func (w *tiffWriter) at() uint32         { return uint32(len(w.buf)) }
func (w *tiffWriter) u16(v uint16)       { w.buf = appendU16(w.buf, w.bo, v) }
func (w *tiffWriter) u32(v uint32)       { w.buf = appendU32(w.buf, w.bo, v) }
func (w *tiffWriter) raw(b []byte)       { w.buf = append(w.buf, b...) }
func (w *tiffWriter) patch(at, v uint32) { w.bo.PutUint32(w.buf[at:], v) }
func (w *tiffWriter) align() {
	if len(w.buf)%2 == 1 {
		w.buf = append(w.buf, 0)
	}
}

// entry writes one IFD entry and returns the position of its value field.
func (w *tiffWriter) entry(tag, typ uint16, count, value uint32) uint32 {
	w.u16(tag)
	w.u16(typ)
	w.u32(count)
	pos := w.at()
	w.u32(value)
	return pos
}

// makerNoteFixture is the shape that breaks under a rebuild: IFD0 → IFD1 (a
// thumbnail by offset), an Exif IFD whose MakerNote is itself an IFD holding a
// TIFF-relative offset to a "preview" elsewhere in the block, and a GPS IFD.
// It returns the APP1 payload and the TIFF offsets of the preview and thumbnail.
func makerNoteFixture(bo binary.ByteOrder) (payload []byte, previewAt, thumbAt uint32) {
	w := &tiffWriter{bo: bo}
	if bo == binary.LittleEndian {
		w.raw([]byte("II"))
	} else {
		w.raw([]byte("MM"))
	}
	w.u16(42)
	w.u32(8)

	mk := []byte("KONICA MINOLTA\x00")
	w.u16(3) // IFD0
	mkAt := w.entry(0x010F, 2, uint32(len(mk)), 0)
	exifPtr := w.entry(ExifIFDPointer, 4, 1, 0)
	gpsPtr := w.entry(GPSIFDPointer, 4, 1, 0)
	ifd1Link := w.at()
	w.u32(0)
	w.patch(mkAt, w.at())
	w.raw(mk)
	w.align()

	thumb := []byte("THUMBNAIL-BYTES!")
	w.patch(ifd1Link, w.at())
	w.u16(2) // IFD1
	thumbOff := w.entry(0x0201, 4, 1, 0)
	w.entry(0x0202, 4, 1, uint32(len(thumb)))
	w.u32(0)
	w.patch(thumbOff, w.at())
	thumbAt = w.at()
	w.raw(thumb)

	preview := []byte("PREVIEW!")
	previewAt = w.at()
	w.raw(preview)

	// The MakerNote: an IFD whose one entry is a TIFF-relative offset (as
	// Minolta's 0x0088 PreviewImageStart is).
	mn := &tiffWriter{bo: bo}
	mn.u16(1)
	mn.entry(0x0088, 4, 1, previewAt)
	mn.u32(0)

	dto := []byte("2026:11:21 15:34:48\x00")
	w.patch(exifPtr, w.at())
	w.u16(3) // Exif IFD, tags ascending
	w.entry(0x8827, 3, 1, 0)
	w.patch(w.at()-4, 0)
	bo.PutUint16(w.buf[w.at()-4:], 400) // ISO 400, inline SHORT
	dtoAt := w.entry(0x9003, 2, uint32(len(dto)), 0)
	mnAt := w.entry(0x927C, 7, uint32(len(mn.buf)), 0)
	w.u32(0)
	w.patch(dtoAt, w.at())
	w.raw(dto)
	w.align()
	w.patch(mnAt, w.at())
	w.raw(mn.buf)
	w.align()

	w.patch(gpsPtr, w.at())
	w.u16(1) // GPS IFD
	w.entry(0x0001, 2, 2, 0)
	copy(w.buf[w.at()-4:], "N\x00")
	w.u32(0)

	return append(append([]byte(nil), exifSig...), w.buf...), previewAt, thumbAt
}

func ascii(s string) Entry {
	v := append([]byte(s), 0)
	return Entry{Tag: 0, Type: 2, Count: uint32(len(v)), Value: v}
}

func withTag(e Entry, tag uint16) Entry { e.Tag = tag; return e }

func rationals(bo binary.ByteOrder, pairs ...uint32) []byte {
	b := make([]byte, 4*len(pairs))
	for i, v := range pairs {
		bo.PutUint32(b[4*i:], v)
	}
	return b
}

// pointerPos returns the payload offset of the 4 bytes that point at IFD id.
func pointerPos(t *testing.T, payload []byte, id IFDID) int {
	t.Helper()
	if id == IFD0 {
		return 6 + 4
	}
	bo, ifd0, _ := tiffIFD0(payload)
	want := ExifIFDPointer
	if id == GPSIFD {
		want = GPSIFDPointer
	}
	for i := 0; i < int(bo.Uint16(payload[ifd0:])); i++ {
		if e := ifd0 + 2 + 12*i; bo.Uint16(payload[e:]) == want {
			return e + 8
		}
	}
	t.Fatalf("no pointer to IFD %d", id)
	return 0
}

// assertOnlyPointerChanged is the AppendSet invariant: the input survives as a
// prefix of the output, byte for byte, except the 4-byte pointer to the IFD.
func assertOnlyPointerChanged(t *testing.T, in, out []byte, ptr int) {
	t.Helper()
	if len(out) <= len(in) {
		t.Fatalf("output %d bytes, input %d: nothing appended", len(out), len(in))
	}
	for i := range in {
		if (i < ptr || i >= ptr+4) && out[i] != in[i] {
			t.Fatalf("byte %d changed (0x%02X → 0x%02X); only %d..%d may", i, in[i], out[i], ptr, ptr+3)
		}
	}
}

func findEntry(entries []Entry, tag uint16) (Entry, bool) {
	for _, e := range entries {
		if e.Tag == tag {
			return e, true
		}
	}
	return Entry{}, false
}

// rawTags lists an IFD's tags in file order and checks entry offsets are even.
func rawTags(t *testing.T, payload []byte, id IFDID) []uint16 {
	t.Helper()
	bo, _, _ := tiffIFD0(payload)
	ifd := 6 + int(bo.Uint32(payload[pointerPos(t, payload, id):]))
	if (ifd-6)%2 != 0 {
		t.Errorf("IFD %d at odd TIFF offset %d", id, ifd-6)
	}
	var tags []uint16
	for i := 0; i < int(bo.Uint16(payload[ifd:])); i++ {
		e := ifd + 2 + 12*i
		tags = append(tags, bo.Uint16(payload[e:]))
		typ, cnt := bo.Uint16(payload[e+2:]), bo.Uint32(payload[e+4:])
		if uint64(cnt)*uint64(typeSize(typ)) > 4 && bo.Uint32(payload[e+8:])%2 != 0 {
			t.Errorf("tag 0x%04X value at odd offset", tags[len(tags)-1])
		}
	}
	return tags
}

func TestAppendSetExifKeepsMakerNoteOffsets(t *testing.T) {
	for _, bo := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		t.Run(bo.String(), func(t *testing.T) {
			in, previewAt, thumbAt := makerNoteFixture(bo)
			orig := append([]byte(nil), in...)
			iso := make([]byte, 2)
			bo.PutUint16(iso, 800)

			out, err := AppendSet(in, ExifIFD, []Entry{
				withTag(ascii("Minolta AF 50mm F1.7"), 0xA434),
				{Tag: 0xA432, Type: 5, Count: 4, Value: rationals(bo, 50, 1, 50, 1, 17, 10, 17, 10)},
				{Tag: 0x8827, Type: 3, Count: 1, Value: iso}, // replace, inline
			})
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(in, orig) {
				t.Fatal("input modified")
			}
			assertOnlyPointerChanged(t, in, out, pointerPos(t, in, ExifIFD))

			d, err := Parse(out)
			if err != nil {
				t.Fatal(err)
			}
			if e, _ := findEntry(d.ExifSub, 0xA434); string(e.Value) != "Minolta AF 50mm F1.7\x00" {
				t.Errorf("LensModel = %q", e.Value)
			}
			if e, _ := findEntry(d.ExifSub, 0xA432); !bytes.Equal(e.Value, rationals(bo, 50, 1, 50, 1, 17, 10, 17, 10)) {
				t.Errorf("LensInfo = %v", e.Value)
			}
			if e, _ := findEntry(d.ExifSub, 0x8827); bo.Uint16(e.Value) != 800 {
				t.Errorf("ISO = %d, want 800", bo.Uint16(e.Value))
			}
			if e, _ := findEntry(d.ExifSub, 0x9003); string(e.Value) != "2026:11:21 15:34:48\x00" {
				t.Errorf("DateTimeOriginal = %q", e.Value)
			}
			if len(d.GPSSub) != 1 {
				t.Errorf("GPS IFD lost: %v", d.GPSSub)
			}

			// The MakerNote is the same bytes, and its TIFF-relative offset still
			// lands on the preview.
			mn, ok := findEntry(d.ExifSub, 0x927C)
			if !ok {
				t.Fatal("MakerNote lost")
			}
			if off := bo.Uint32(mn.Value[2+8:]); off != previewAt || string(out[6+off:6+off+8]) != "PREVIEW!" {
				t.Errorf("MakerNote preview offset %d no longer lands on the preview", off)
			}
			// IFD1 (which Parse drops) still links to the thumbnail.
			ifd1 := 6 + int(bo.Uint32(out[6+8+2+3*12:]))
			if off := bo.Uint32(out[ifd1+2+8:]); off != thumbAt || string(out[6+off:6+off+9]) != "THUMBNAIL" {
				t.Errorf("IFD1 thumbnail offset %d broken", off)
			}

			tags := rawTags(t, out, ExifIFD)
			want := []uint16{0x8827, 0x9003, 0x927C, 0xA432, 0xA434}
			if !equalTags(tags, want) {
				t.Errorf("Exif IFD tags %04X, want %04X (ascending)", tags, want)
			}
		})
	}
}

func equalTags(a, b []uint16) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestAppendSetIFD0AndGPS(t *testing.T) {
	for _, bo := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		in, _, _ := makerNoteFixture(bo)

		out, err := AppendSet(in, IFD0, []Entry{withTag(ascii("kmdexr test"), SoftwareTag)})
		if err != nil {
			t.Fatal(err)
		}
		assertOnlyPointerChanged(t, in, out, pointerPos(t, in, IFD0))
		d, err := Parse(out)
		if err != nil {
			t.Fatal(err)
		}
		if ReadValue(out, SoftwareTag) != "kmdexr test" || len(d.ExifSub) != 3 || len(d.GPSSub) != 1 {
			t.Errorf("%s IFD0: Software %q, %d Exif, %d GPS entries", bo, ReadValue(out, SoftwareTag), len(d.ExifSub), len(d.GPSSub))
		}
		// The relocated IFD0 still links to IFD1.
		_, ifd0, _ := tiffIFD0(out)
		n := int(bo.Uint16(out[ifd0:]))
		if got, orig := bo.Uint32(out[ifd0+2+12*n:]), bo.Uint32(in[6+8+2+3*12:]); got != orig {
			t.Errorf("%s IFD0 next-IFD link %d, want %d", bo, got, orig)
		}

		out, err = AppendSet(in, GPSIFD, []Entry{{Tag: 0x0000, Type: 1, Count: 4, Value: []byte{2, 3, 0, 0}}})
		if err != nil {
			t.Fatal(err)
		}
		assertOnlyPointerChanged(t, in, out, pointerPos(t, in, GPSIFD))
		if d, _ := Parse(out); len(d.GPSSub) != 2 || d.GPSSub[0].Tag != 0x0000 {
			t.Errorf("%s GPS: %v", bo, d.GPSSub)
		}
	}
}

// A second AppendSet over the first's output replaces again; both keep the
// earlier bytes, and the payload grows by one IFD each time.
func TestAppendSetRepeated(t *testing.T) {
	in, _, _ := makerNoteFixture(binary.BigEndian)
	once, err := AppendSet(in, ExifIFD, []Entry{withTag(ascii("first"), 0xA434)})
	if err != nil {
		t.Fatal(err)
	}
	twice, err := AppendSet(once, ExifIFD, []Entry{withTag(ascii("second"), 0xA434)})
	if err != nil {
		t.Fatal(err)
	}
	assertOnlyPointerChanged(t, once, twice, pointerPos(t, once, ExifIFD))
	d, _ := Parse(twice)
	if e, _ := findEntry(d.ExifSub, 0xA434); string(e.Value) != "second\x00" || len(d.ExifSub) != 4 {
		t.Errorf("LensModel %q, %d entries", e.Value, len(d.ExifSub))
	}
}

// A payload of odd TIFF length gets one pad byte so the new IFD is word-aligned.
func TestAppendSetAligns(t *testing.T) {
	in, _, _ := makerNoteFixture(binary.LittleEndian)
	in = append(in, 0xEE) // odd tail
	out, err := AppendSet(in, ExifIFD, []Entry{withTag(ascii("odd"), 0xA434)})
	if err != nil {
		t.Fatal(err)
	}
	assertOnlyPointerChanged(t, in, out, pointerPos(t, in, ExifIFD))
	rawTags(t, out, ExifIFD) // checks the alignment
}

func TestAppendSetRefuses(t *testing.T) {
	in, _, _ := makerNoteFixture(binary.LittleEndian)
	for name, entries := range map[string][]Entry{
		"pointer tag":    {{Tag: InteropIFDPointer, Type: 4, Count: 1, Value: make([]byte, 4)}},
		"duplicate":      {withTag(ascii("a"), 0xA434), withTag(ascii("b"), 0xA434)},
		"short value":    {{Tag: 0xA432, Type: 5, Count: 4, Value: make([]byte, 8)}},
		"unknown type":   {{Tag: 0xA434, Type: 99, Count: 1, Value: make([]byte, 4)}},
		"exif ptr again": {{Tag: ExifIFDPointer, Type: 4, Count: 1, Value: make([]byte, 4)}},
	} {
		if _, err := AppendSet(in, ExifIFD, entries); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
	if _, err := AppendSet(in, IFDID(9), nil); err == nil {
		t.Error("unknown IFD: want error")
	}
	if _, err := AppendSet([]byte("not exif"), ExifIFD, nil); err == nil {
		t.Error("bad payload: want error")
	}
	noExif := buildSoftwareSeg(binary.LittleEndian, "Adobe Photoshop CS6 (Windows)")
	if _, err := AppendSet(noExif, ExifIFD, []Entry{withTag(ascii("x"), 0xA434)}); !errors.Is(err, ErrIFDAbsent) {
		t.Errorf("no Exif IFD: err = %v, want ErrIFDAbsent", err)
	}
	// A pointer past the end is an error, not a panic.
	bad := append([]byte(nil), in...)
	binary.LittleEndian.PutUint32(bad[pointerPos(t, bad, ExifIFD):], uint32(len(bad)))
	if _, err := AppendSet(bad, ExifIFD, nil); err == nil {
		t.Error("dangling Exif pointer: want error")
	}
}

func TestValueRange(t *testing.T) {
	for _, bo := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		in, previewAt, _ := makerNoteFixture(bo)
		// The MakerNote's bytes, external, in the Exif IFD.
		s, e, ok, err := ValueRange(in, ExifIFD, 0x927C)
		if err != nil || !ok {
			t.Fatalf("%s MakerNote: %v %v", bo, ok, err)
		}
		if mn := in[s:e]; len(mn) != 18 || bo.Uint32(mn[2+8:]) != previewAt {
			t.Errorf("%s MakerNote range [%d,%d) = % x", bo, s, e, in[s:e])
		}
		// An inline SHORT.
		if s, e, ok, _ := ValueRange(in, ExifIFD, 0x8827); !ok || e-s != 2 || bo.Uint16(in[s:]) != 400 {
			t.Errorf("%s ISO range [%d,%d)", bo, s, e)
		}
		// GPS, and IFD0 (the old in-place scope).
		if s, e, ok, _ := ValueRange(in, GPSIFD, 0x0001); !ok || string(in[s:e]) != "N\x00" {
			t.Errorf("%s GPSLatitudeRef = %q", bo, in[s:e])
		}
		if _, _, ok, err := ValueRange(in, ExifIFD, 0xA434); ok || err != nil {
			t.Errorf("%s absent tag: ok=%v err=%v", bo, ok, err)
		}
		// After AppendSet the MakerNote range is the same bytes at the same place.
		out, err := AppendSet(in, ExifIFD, []Entry{withTag(ascii("x"), 0xA434)})
		if err != nil {
			t.Fatal(err)
		}
		if s2, e2, ok, _ := ValueRange(out, ExifIFD, 0x927C); !ok || s2 != s || e2 != e {
			t.Errorf("%s MakerNote moved: [%d,%d) → [%d,%d)", bo, s, e, s2, e2)
		}
	}
	noExif := buildSoftwareSeg(binary.LittleEndian, "x")
	if _, _, _, err := ValueRange(noExif, ExifIFD, 0x927C); !errors.Is(err, ErrIFDAbsent) {
		t.Errorf("no Exif IFD: %v", err)
	}
}
