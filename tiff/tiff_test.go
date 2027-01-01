// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

package tiff

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"testing"
)

// order is a byte order that can also append.
type order interface {
	binary.ByteOrder
	binary.AppendByteOrder
}

var orders = map[string]order{"II": binary.LittleEndian, "MM": binary.BigEndian}

// entry is an entry for a fixture: v is the value, or the offset in place of one.
type entry struct {
	tag, typ uint16
	count    uint32
	v        any
}

// build makes a TIFF from parts that are placed at given offsets, in order.
type build struct {
	order
	b []byte
}

func header(name string, ifd0 uint32) *build {
	o := orders[name]
	return &build{o, o.AppendUint32(o.AppendUint16([]byte(name), 42), ifd0)}
}

// at fills up with zeros to an offset. It panics if that was passed already.
func (b *build) at(offset int) *build {
	b.b = append(b.b, make([]byte, offset-len(b.b))...)
	return b
}

func (b *build) bytes(v string) *build { b.b = append(b.b, v...); return b }

func (b *build) ifd(next uint32, entries ...entry) *build {
	b.b = b.AppendUint16(b.b, uint16(len(entries)))
	for _, e := range entries {
		b.b = b.AppendUint32(b.AppendUint16(b.AppendUint16(b.b, e.tag), e.typ), e.count)
		switch v := e.v.(type) {
		case string:
			b.b = append(b.b, (v + "\x00\x00\x00\x00")[:4]...)
		case int:
			b.b = b.AppendUint32(b.b, uint32(v))
		}
	}
	b.b = b.AppendUint32(b.b, next)
	return b
}

func read(t *testing.T, b []byte) *File {
	t.Helper()
	f, err := Read(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// outline writes a file's IFDs and problems as one short line each.
func outline(f *File) string {
	var s []string
	kinds := [...]string{"Main", "Exif", "GPS", "Interop", "Sub"}
	for _, d := range f.IFDs {
		line := fmt.Sprintf("%s%d <%d @%d %d/%d >%d:", kinds[d.Kind], d.Number, d.Parent, d.Offset, len(d.Entries), d.Declared, d.Next)
		for _, e := range d.Entries {
			line += fmt.Sprintf(" %X", e.Tag)
		}
		s = append(s, line)
	}
	problems := [...]string{"", "entries outside", "value outside", "unknown type", "bad pointer", "repeated", "stopped"}
	for _, p := range f.Problems {
		s = append(s, fmt.Sprintf("%s in %d, tag %X @%d", problems[p.Kind], p.IFD, p.Tag, p.At))
	}
	return strings.Join(s, "\n")
}

func TestRead(t *testing.T) {
	for name := range orders {
		// Every kind of IFD, and Exif after the "image", as Photoshop writes it.
		b := header(name, 8).
			ifd(300, entry{0x010F, ASCII, 7, 90}, entry{SubIFDsPointer, Long, 2, 100}, entry{ExifPointer, Long, 1, 400}, entry{GPSPointer, IFDOffset, 1, 250}).
			at(90).bytes("PENTAX\x00").at(100)
		b.b = b.AppendUint32(b.AppendUint32(b.b, 200), 220)
		f := read(t, b.at(200).ifd(0, entry{0x0100, Short, 1, "\x00\x00"}).
			at(220).ifd(999, entry{0x0100, Short, 1, "\x00\x00"}).
			at(250).ifd(0, entry{1, ASCII, 2, "N"}).
			at(300).ifd(0, entry{0x0201, Long, 1, 350}).
			at(400).ifd(0, entry{0x9000, Undefined, 4, "0300"}, entry{InteropPointer, Long, 1, 500}).
			at(500).ifd(0, entry{1, ASCII, 4, "R98"}).b)
		want := `Main0 <-1 @8 4/4 >300: 10F 14A 8769 8825
Sub0 <0 @200 1/1 >0: 100
Sub1 <0 @220 1/1 >999: 100
Exif0 <0 @400 2/2 >0: 9000 A005
Interop0 <3 @500 1/1 >0: 1
GPS0 <0 @250 1/1 >0: 1
Main1 <0 @300 1/1 >0: 201`
		if got := outline(f); got != want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, want)
		}

		brand, version := f.IFDs[0].Entries[0], f.IFDs[3].Entries[0]
		if brand.At != 10 || brand.Offset != 90 || brand.Size != 7 || brand.Inline() {
			t.Errorf("%s: external entry %+v", name, brand)
		}
		if version.At != 402 || version.Offset != 410 || version.Size != 4 || !version.Inline() {
			t.Errorf("%s: inline entry %+v", name, version)
		}
		for _, tt := range []struct {
			e     Entry
			limit int
			want  string
		}{{brand, 100, "PENTAX\x00"}, {brand, 3, "PEN"}, {brand, 0, ""}, {brand, -1, ""}, {version, 100, "0300"}, {version, 2, "03"}} {
			if v, err := f.Value(tt.e, tt.limit); string(v) != tt.want || err != nil {
				t.Errorf("%s: value up to %d: %q, %v, want %q", name, tt.limit, v, err, tt.want)
			}
		}
	}
}

func TestProblems(t *testing.T) {
	one := entry{0x0112, Short, 1, "\x00\x01"}
	const ifd0 = "Main0 <-1 @8 1/1 >0: "
	for _, tt := range []struct {
		name, want string
		b          *build
	}{
		{"IFD0 outside", "bad pointer in -1, tag 0 @4", header("II", 5000)},
		{"IFD0 in the header", "bad pointer in -1, tag 0 @4", header("II", 4).at(20)},
		{"no IFD0", "bad pointer in -1, tag 0 @4", header("II", 0).at(20)},
		{"entries outside", "Main0 <-1 @8 1/3 >0: 112\nentries outside in 0, tag 0 @8",
			&build{orders["II"], append(header("II", 8).b, append([]byte{3, 0}, header("II", 0).ifd(0, one).b[10:26]...)...)}},
		{"no next pointer", ifd0 + "112", &build{orders["II"], header("II", 8).ifd(0, one).b[:22]}},
		{"value outside", ifd0 + "10F\nvalue outside in 0, tag 10F @10", header("II", 8).ifd(0, entry{0x010F, ASCII, 9, 5000})},
		{"value partly outside", ifd0 + "10F\nvalue outside in 0, tag 10F @10", header("II", 8).ifd(0, entry{0x010F, ASCII, 9, 20})},
		{"largest value", ifd0 + "10F\nvalue outside in 0, tag 10F @10", header("II", 8).ifd(0, entry{0x010F, Double, math.MaxUint32, -1})},
		{"unknown type", ifd0 + "10F\nunknown type in 0, tag 10F @10", header("II", 8).ifd(0, entry{0x010F, 99, 9, 5000})},
		{"Exif outside", ifd0 + "8769\nbad pointer in 0, tag 8769 @10", header("II", 8).ifd(0, entry{ExifPointer, Long, 1, 5000})},
		{"a pointer that is text", ifd0 + "8769\nbad pointer in 0, tag 8769 @10", header("II", 8).ifd(0, entry{ExifPointer, ASCII, 4, "abc"})},
		{"a pointer without a value", ifd0 + "8769\nbad pointer in 0, tag 8769 @10", header("II", 8).ifd(0, entry{ExifPointer, Long, 0, 8})},
		{"Exif is IFD0", ifd0 + "8769\nrepeated in 0, tag 8769 @10", header("II", 8).ifd(0, entry{ExifPointer, Long, 1, 8})},
		{"the chain is a loop", "Main0 <-1 @8 1/1 >8: 112\nrepeated in 0, tag 0 @22", header("II", 8).ifd(8, one)},
		{"the chain ends outside", "Main0 <-1 @8 1/1 >9000: 112\nbad pointer in 0, tag 0 @22", header("II", 8).ifd(9000, one)},
		{"the SubIFDs list is cut off", "Main0 <-1 @8 1/1 >0: 14A\nSub0 <0 @40 1/1 >0: 112\nvalue outside in 0, tag 14A @10",
			&build{orders["II"], append(header("II", 8).ifd(0, entry{SubIFDsPointer, Long, 9, 60}).at(40).ifd(0, one).at(60).b, 40, 0, 0, 0, 40)}},
	} {
		if got := outline(read(t, tt.b.b)); got != tt.want {
			t.Errorf("%s:\n got %s\nwant %s", tt.name, got, tt.want)
		}
	}
}

func TestValueOutside(t *testing.T) {
	b := header("MM", 8).ifd(0, entry{0x010F, ASCII, 9, 26}, entry{0x0110, ASCII, 9, 5000}).at(38).bytes("PENT").b
	copy(b[18:], "\x00\x00\x00\x26") // 38
	f := read(t, b)
	e := f.IFDs[0].Entries
	if v, err := f.Value(e[0], 100); string(v) != "PENT" || err != io.ErrUnexpectedEOF {
		t.Errorf("cut-off value: %q, %v", v, err)
	}
	if v, err := f.Value(e[0], 4); string(v) != "PENT" || err != nil {
		t.Errorf("the part of it that is there: %q, %v", v, err)
	}
	if v, err := f.Value(e[1], 100); len(v) != 0 || err != io.ErrUnexpectedEOF {
		t.Errorf("value outside: %q, %v", v, err)
	}
}

func TestNotTIFF(t *testing.T) {
	for data, want := range map[string]error{
		"":                                 ErrNotTIFF,
		"II*\x00":                          ErrNotTIFF,
		"\xFF\xD8\xFF\xE0\x00\x10JFIF\x00": ErrNotTIFF,
		"II\x00*\x00\x00\x00\x08":          ErrNotTIFF, // the other byte order
		"IIU\x00\x08\x00\x00\x00":          ErrNotTIFF, // Panasonic RW2
		"MM\x00+\x00\x08\x00\x00":          ErrBigTIFF,
	} {
		if _, err := Read(strings.NewReader(data), int64(len(data))); err != want {
			t.Errorf("%q: %v, want %v", data, err, want)
		}
	}
}

// counter counts what is read, and can fail after a number of reads.
type counter struct {
	io.ReaderAt
	reads, bytes, failAfter int
}

var errGone = errors.New("the share is gone")

func (c *counter) ReadAt(b []byte, off int64) (int, error) {
	if c.reads++; c.failAfter > 0 && c.reads > c.failAfter {
		return 0, errGone
	}
	c.bytes += len(b)
	return c.ReaderAt.ReadAt(b, off)
}

// A reader that has nothing behind it but the metadata, and says that it is huge.
func TestHugeValueIsNotRead(t *testing.T) {
	b := header("II", 8).ifd(0, entry{0x935C, Undefined, 3 << 30, 1000}).b
	c := &counter{ReaderAt: bytes.NewReader(b)}
	f, err := Read(c, 4<<30)
	if err != nil || len(f.Problems) != 0 || f.IFDs[0].Entries[0].Size != 3<<30 {
		t.Fatalf("%v, %+v", err, f)
	}
	if c.reads != 3 || c.bytes != len(b) {
		t.Errorf("%d reads of %d bytes together, want 3 of %d", c.reads, c.bytes, len(b))
	}
}

// A failure to read must never look like damage.
func TestReadingFails(t *testing.T) {
	b := header("II", 8).ifd(0, entry{0x010F, ASCII, 7, 30}, entry{ExifPointer, Long, 1, 50}).at(50).ifd(0).b
	for after := 1; after <= 4; after++ {
		if f, err := Read(&counter{ReaderAt: bytes.NewReader(b), failAfter: after}, int64(len(b))); !errors.Is(err, errGone) || f != nil {
			t.Errorf("after %d reads: %v, %v", after, f, err)
		}
	}
	c := &counter{ReaderAt: bytes.NewReader(b)}
	f, err := Read(c, int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	c.failAfter = c.reads
	if _, err := f.Value(f.IFDs[0].Entries[0], 10); !errors.Is(err, errGone) {
		t.Errorf("value: %v", err)
	}
	// A file that became shorter in the meantime.
	if _, err := Read(bytes.NewReader(b[:20]), int64(len(b))); err == nil || errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("shorter file: %v", err)
	}
}

func TestStopped(t *testing.T) {
	// 65535 entries, twice.
	full := "\xFF\xFF" + strings.Repeat("\x00\x01\x00\x01\x00\x00\x00\x01\x00\x00\x00\x00", 0xFFFF)
	b := header("MM", 8).bytes(full)
	b.b = b.AppendUint32(b.b, uint32(len(b.b)+4))
	f := read(t, b.bytes(full).bytes("\x00\x00\x00\x08").b)
	if n := len(f.IFDs[0].Entries) + len(f.IFDs[1].Entries) + 2; n != maxItems {
		t.Errorf("%d IFDs and entries, want %d", n, maxItems)
	}
	if len(f.Problems) != 1 || f.Problems[0].Kind != Stopped {
		t.Errorf("problems %+v", f.Problems)
	}

	// A list with more pointers than that, all to the same IFD.
	b = header("MM", 8).ifd(0, entry{SubIFDsPointer, Long, 1 << 20, 50}).at(50)
	f = read(t, b.bytes(strings.Repeat("\x00\x00\x00\x08", 1<<20)).b)
	if len(f.IFDs) != 1 || len(f.Problems) > maxItems+1 || f.Problems[0].Kind != Stopped {
		t.Errorf("%d IFDs, %d problems", len(f.IFDs), len(f.Problems))
	}
}

func TestNumbers(t *testing.T) {
	for name, o := range orders {
		u16 := func(v ...uint16) (b []byte) {
			for _, x := range v {
				b = o.AppendUint16(b, x)
			}
			return b
		}
		u32 := func(v ...uint32) (b []byte) {
			for _, x := range v {
				b = o.AppendUint32(b, x)
			}
			return b
		}
		for _, tt := range []struct {
			typ   uint16
			value []byte
			want  string
		}{
			{Byte, []byte{0, 255}, "0/1 255/1"},
			{SByte, []byte{127, 255}, "127/1 -1/1"},
			{Short, u16(1, 65535), "1/1 65535/1"},
			{SShort, u16(1, 65535), "1/1 -1/1"},
			{Long, u32(1, math.MaxUint32), "1/1 4294967295/1"},
			{IFDOffset, u32(8), "8/1"},
			{SLong, u32(1, math.MaxUint32), "1/1 -1/1"},
			{Rational, u32(1, 125, 0, 0), "1/125 0/0"},
			{SRational, u32(math.MaxUint32, 3), "-1/3"},
			{Float, u32(math.Float32bits(1.5)), "1.5"},
			{Double, o.AppendUint64(nil, math.Float64bits(-0.1)), "-0.1"},
			{Short, append(u16(7), 1), "7/1"},
			{Long, nil, ""},
			{ASCII, []byte("text"), "not numbers"},
			{UTF8, []byte("text"), "not numbers"},
			{Undefined, []byte("0300"), "not numbers"},
			{99, []byte("0300"), "not numbers"},
		} {
			n, ok := Numbers(tt.typ, tt.value, o)
			var got []string
			for _, x := range n {
				if x.IsFloat {
					got = append(got, fmt.Sprint(x.Float))
				} else {
					got = append(got, fmt.Sprintf("%d/%d", x.Num, x.Den))
				}
			}
			if !ok {
				got = []string{"not numbers"}
			}
			if s := strings.Join(got, " "); s != tt.want {
				t.Errorf("%s, type %d: %s, want %s", name, tt.typ, s, tt.want)
			}
		}
	}
}

func FuzzRead(f *testing.F) {
	for name := range orders {
		f.Add(header(name, 8).ifd(60, entry{0x010F, ASCII, 7, 90}, entry{SubIFDsPointer, Long, 2, 100}, entry{ExifPointer, Long, 1, 8}).
			at(60).ifd(8, entry{GPSPointer, Long, 1, 90}).at(120).b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		c := &counter{ReaderAt: bytes.NewReader(b)}
		d, err := Read(c, int64(len(b)))
		if err != nil {
			if err != ErrNotTIFF && err != ErrBigTIFF {
				t.Fatal(err)
			}
			return
		}
		items := len(d.IFDs)
		for i, ifd := range d.IFDs {
			if items += len(ifd.Entries); ifd.Parent >= i || len(ifd.Entries) > ifd.Declared {
				t.Fatalf("IFD %d: %+v", i, ifd)
			}
			for _, e := range ifd.Entries {
				v, err := d.Value(e, 1000)
				if err != nil && err != io.ErrUnexpectedEOF {
					t.Fatal(err)
				}
				if err == nil && int64(len(v)) != min(e.Size, 1000) {
					t.Fatalf("%+v: %d bytes", e, len(v))
				}
				Numbers(e.Type, v, d.Order)
			}
		}
		if items > maxItems {
			t.Fatalf("%d IFDs and entries", items)
		}
		for _, p := range d.Problems {
			if p.Kind == 0 || p.IFD >= len(d.IFDs) || p.At >= int64(len(b)) {
				t.Fatalf("problem %+v", p)
			}
		}
	})
}
