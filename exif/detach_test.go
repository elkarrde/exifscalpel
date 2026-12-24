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

// gpsFixture is makerNoteFixture with a fuller GPS IFD in place of the
// one-entry one, which is the last 18 bytes: LatitudeRef inline, Latitude and
// DateStamp external. Bytes only a MakerNote could know about follow it.
func gpsFixture(bo binary.ByteOrder) (payload []byte, previewAt, thumbAt uint32) {
	payload, previewAt, thumbAt = makerNoteFixture(bo)
	w := &tiffWriter{bo: bo, buf: payload[6 : len(payload)-18]}
	date := []byte("2026:12:24\x00")
	w.u16(3)
	w.entry(0x0001, 2, 2, 0)
	copy(w.buf[w.at()-4:], "N\x00")
	latAt := w.entry(0x0002, 5, 3, 0)
	dateAt := w.entry(0x001D, 2, uint32(len(date)), 0)
	w.u32(0)
	w.patch(latAt, w.at())
	w.raw(rationals(bo, 45, 1, 42, 1, 1499, 100))
	w.patch(dateAt, w.at())
	w.raw(date)
	w.align()
	w.raw([]byte("MAKER-TAIL"))
	return append(append([]byte(nil), exifSig...), w.buf...), previewAt, thumbAt
}

func bothOrders(t *testing.T, f func(t *testing.T, bo binary.ByteOrder)) {
	for _, bo := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		t.Run(bo.String(), func(t *testing.T) { f(t, bo) })
	}
}

func TestDetachIFDGPS(t *testing.T) {
	bothOrders(t, func(t *testing.T, bo binary.ByteOrder) {
		in, previewAt, thumbAt := gpsFixture(bo)
		orig := append([]byte(nil), in...)
		if d, _ := Parse(in); len(d.GPSSub) != 3 {
			t.Fatalf("fixture has %d GPS entries", len(d.GPSSub))
		}

		out, err := DetachIFD(in, GPSIFD)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(in, orig) {
			t.Fatal("input modified")
		}
		if len(out) != len(in) {
			t.Fatalf("length %d → %d", len(in), len(out))
		}

		// The expected output, built from the invariant: the GPS IFD and its
		// values are zero, IFD0 closes up over the pointer (its last entry, so
		// only the next-IFD link moves), and nothing else differs.
		want := append([]byte(nil), in...)
		ptr := pointerPos(t, in, GPSIFD) - 8
		gps := 6 + int(bo.Uint32(in[ptr+8:]))
		clear(want[gps : gps+2+3*12])
		for _, tag := range []uint16{0x0002, 0x001D} {
			s, e, ok, err := ValueRange(in, GPSIFD, tag)
			if !ok || err != nil {
				t.Fatal(ok, err)
			}
			clear(want[s:e])
		}
		copy(want[ptr:], in[ptr+12:ptr+16])
		clear(want[ptr+4 : ptr+16])
		bo.PutUint16(want[6+8:], 2)
		if !bytes.Equal(out, want) {
			t.Errorf("output differs from the invariant:\n got % x\nwant % x", out, want)
		}

		d, err := Parse(out)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := d.Find(IFD0, GPSIFDPointer); ok || d.GPSSub != nil {
			t.Error("GPS still reachable")
		}
		if e, _ := findEntry(d.IFD0, 0x010F); string(e.Value) != "KONICA MINOLTA\x00" {
			t.Errorf("Make = %q", e.Value)
		}
		if e, _ := findEntry(d.ExifSub, 0x9003); string(e.Value) != "2026:11:21 15:34:48\x00" {
			t.Errorf("DateTimeOriginal = %q", e.Value)
		}
		mn, _ := findEntry(d.ExifSub, 0x927C)
		if off := bo.Uint32(mn.Value[2+8:]); off != previewAt || string(out[6+off:6+off+8]) != "PREVIEW!" {
			t.Errorf("MakerNote preview offset %d no longer lands on the preview", off)
		}
		ifd1 := 6 + int(bo.Uint32(out[6+8+2+2*12:])) // the link, one entry earlier
		if off := bo.Uint32(out[ifd1+2+8:]); off != thumbAt || string(out[6+off:6+off+9]) != "THUMBNAIL" {
			t.Errorf("IFD1 thumbnail offset %d broken", off)
		}

		if _, err := DetachIFD(out, GPSIFD); !errors.Is(err, ErrIFDAbsent) {
			t.Errorf("second detach: %v, want ErrIFDAbsent", err)
		}
	})
}

// The Exif pointer is in the middle of IFD0, so a real entry moves up.
func TestDetachIFDExif(t *testing.T) {
	bothOrders(t, func(t *testing.T, bo binary.ByteOrder) {
		in, _, _ := gpsFixture(bo)
		out, err := DetachIFD(in, ExifIFD)
		if err != nil {
			t.Fatal(err)
		}
		d, err := Parse(out)
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != len(in) || d.ExifSub != nil || len(d.IFD0) != 2 || len(d.GPSSub) != 3 {
			t.Errorf("len %d → %d, %d Exif, %d IFD0, %d GPS entries",
				len(in), len(out), len(d.ExifSub), len(d.IFD0), len(d.GPSSub))
		}
		if tags := []uint16{d.IFD0[0].Tag, d.IFD0[1].Tag}; !equalTags(tags, []uint16{0x010F, GPSIFDPointer}) {
			t.Errorf("IFD0 tags %04X", tags)
		}
		if bytes.Contains(out, []byte("2026:11:21")) {
			t.Error("DateTimeOriginal still in the payload")
		}
	})
}

func TestDetachIFDRefuses(t *testing.T) {
	bothOrders(t, func(t *testing.T, bo binary.ByteOrder) {
		base, _, thumbAt := gpsFixture(bo)
		ptr := pointerPos(t, base, GPSIFD)
		gps := 6 + int(bo.Uint32(base[ptr:]))
		lat := gps + 2 + 12 // the GPSLatitude entry
		makeAt, _, _, _ := ValueRange(base, IFD0, 0x010F)
		mnAt, _, _, _ := ValueRange(base, ExifIFD, 0x927C)
		exifAt := bo.Uint32(base[pointerPos(t, base, ExifIFD):])

		for name, edit := range map[string]func(p []byte){
			"unknown type":         func(p []byte) { bo.PutUint16(p[lat+2:], 99) },
			"value out of range":   func(p []byte) { bo.PutUint32(p[lat+8:], uint32(len(p))) },
			"huge count":           func(p []byte) { bo.PutUint32(p[lat+4:], 0xFFFFFFFF) },
			"entries out of range": func(p []byte) { bo.PutUint16(p[gps:], 0xFFFF) },
			"dangling pointer":     func(p []byte) { bo.PutUint32(p[ptr:], uint32(len(p))) },
			"two pointers":         func(p []byte) { bo.PutUint16(p[ptr-8-12:], GPSIFDPointer) },
			"over the header":      func(p []byte) { bo.PutUint32(p[lat+8:], 0) },
			"over IFD0":            func(p []byte) { bo.PutUint32(p[lat+8:], 12) },
			"over an IFD0 value":   func(p []byte) { bo.PutUint32(p[lat+8:], uint32(makeAt-6)) },
			"over the MakerNote":   func(p []byte) { bo.PutUint32(p[lat+8:], uint32(mnAt-6+16)) },
			"over the Exif IFD":    func(p []byte) { bo.PutUint32(p[lat+8:], exifAt) },
			"over the thumbnail":   func(p []byte) { bo.PutUint32(p[lat+8:], thumbAt+15) },
			"is the Exif IFD":      func(p []byte) { bo.PutUint32(p[ptr:], exifAt) },
		} {
			p := append([]byte(nil), base...)
			edit(p)
			before := append([]byte(nil), p...)
			if out, err := DetachIFD(p, GPSIFD); err == nil || out != nil {
				t.Errorf("%s: want error", name)
			}
			if !bytes.Equal(p, before) {
				t.Errorf("%s: input modified", name)
			}
		}

		if _, err := DetachIFD(base, IFD0); err == nil {
			t.Error("IFD0: want error")
		}
		if _, err := DetachIFD(base, IFDID(9)); err == nil {
			t.Error("unknown IFD: want error")
		}
		if _, err := DetachIFD([]byte("not exif"), GPSIFD); err == nil {
			t.Error("bad payload: want error")
		}
		if _, err := DetachIFD(buildSoftwareSeg(bo, "x"), GPSIFD); !errors.Is(err, ErrIFDAbsent) {
			t.Errorf("no GPS: %v, want ErrIFDAbsent", err)
		}
	})
}
