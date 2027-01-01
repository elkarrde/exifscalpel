// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package tiff reads the structure of a TIFF file, or of the EXIF block in a
// JPEG, which has the same format: every IFD and entry, where each one is, and
// what is damaged. It never writes.
//
// Read takes an io.ReaderAt and reads only the IFDs. A value is read when Value
// asks for it, and no further than the caller's limit, because a single one can
// be nearly the whole file: Photoshop keeps its layers in tag 0x935C, hundreds of
// megabytes in a large scan. Otherwise the metadata of a scan is a few KB.
//
// Damage is not an error. What can be read is returned, and File.Problems says
// what was wrong. An error means that the data isn't TIFF, or that reading it
// failed, so a network share that drops out never looks like a damaged photo.
//
// Values stay bytes. Numbers decodes the numeric types; text is left to the
// caller, since the encoding of ASCII values is often a guess. MakerNotes are not
// interpreted, but their Entry says where they are.
//
// The package is separate from exif, which edits, and shares no code with it.
package tiff

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

var (
	// ErrNotTIFF is returned by Read for data without a TIFF header. Raw formats
	// with a number other than 42 in it (Olympus, Panasonic) count as not TIFF.
	ErrNotTIFF = errors.New("tiff: not a TIFF")
	// ErrBigTIFF is returned by Read for the variant with 64-bit offsets.
	ErrBigTIFF = errors.New("tiff: BigTIFF is not supported")
)

// Value types. ASCII, UTF8 and Undefined values are bytes, the others numbers.
const (
	Byte      uint16 = 1
	ASCII     uint16 = 2
	Short     uint16 = 3
	Long      uint16 = 4
	Rational  uint16 = 5
	SByte     uint16 = 6
	Undefined uint16 = 7
	SShort    uint16 = 8
	SLong     uint16 = 9
	SRational uint16 = 10
	Float     uint16 = 11
	Double    uint16 = 12
	IFDOffset uint16 = 13  // a Long that points to an IFD
	UTF8      uint16 = 129 // from Exif 3.0
)

// TypeSize returns the bytes that one value of a type takes, or 0 for an unknown
// type.
func TypeSize(typ uint16) int {
	switch typ {
	case Byte, ASCII, SByte, Undefined, UTF8:
		return 1
	case Short, SShort:
		return 2
	case Long, SLong, Float, IFDOffset:
		return 4
	case Rational, SRational, Double:
		return 8
	}
	return 0
}

// The tags whose values point to further IFDs. Read follows them in every IFD.
const (
	SubIFDsPointer uint16 = 0x014A // can be a list
	ExifPointer    uint16 = 0x8769
	GPSPointer     uint16 = 0x8825
	InteropPointer uint16 = 0xA005
)

// maxItems limits how many IFDs, entries and pointers Read takes from one file, so
// that a crafted one can't keep it busy. Real files have a few hundred at most.
const maxItems = 100_000

// Kind says how an IFD is reached.
type Kind int

const (
	Main    Kind = iota // in the chain that starts at the header
	Exif                // through ExifPointer
	GPS                 // through GPSPointer
	Interop             // through InteropPointer
	Sub                 // through SubIFDsPointer
)

// File is the structure of a TIFF. All offsets count from the start of the data
// given to Read.
type File struct {
	Order binary.ByteOrder
	// IFDs holds IFD0 first, and every IFD before those it points to. It is empty
	// if IFD0 can't be read.
	IFDs     []IFD
	Problems []Problem

	r       io.ReaderAt
	size    int64
	stopped bool
}

// IFD is one table of entries.
type IFD struct {
	Kind Kind
	// Number is 0 for IFD0, 1 for IFD1 and so on in the main chain, and the place
	// in the list for a Sub IFD. It is 0 for the other kinds.
	Number int
	// Parent is the index in File.IFDs of the IFD that points here, which for IFD1
	// is IFD0. It is -1 for IFD0.
	Parent int
	Offset int64
	// Declared is the number of entries the IFD says it has. Entries has fewer if
	// the file ends before that.
	Declared int
	Entries  []Entry
	// Next is the offset after the entries, 0 for none or if the file ends before
	// it. Read follows it only in the main chain: other IFDs should have 0, but some
	// programs leave junk there.
	Next int64
}

// Entry is one entry of an IFD, without its value.
type Entry struct {
	Tag, Type uint16
	Count     uint32
	At        int64 // where the 12-byte entry itself is
	Offset    int64 // where the value is, also if that is inside the entry
	Size      int64 // of the whole value in bytes, 0 if the type is unknown

	inline [4]byte
}

// Inline reports whether the value is inside the entry, as values of up to four
// bytes are.
func (e Entry) Inline() bool { return e.Size <= 4 }

// ProblemKind says what is wrong.
type ProblemKind int

const (
	// EntriesOutside: the file ends inside the IFD. The entries that fit are there.
	EntriesOutside ProblemKind = iota + 1
	// ValueOutside: the value is outside the file, entirely or partly.
	ValueOutside
	// UnknownType: the value can't be located, because its type isn't known.
	UnknownType
	// BadPointer: the entry, the end of the IFD or the header points to an IFD that
	// can't be there.
	BadPointer
	// Repeated: as BadPointer, but to an IFD that was already read.
	Repeated
	// Stopped: there is more in the file than Read is willing to take.
	Stopped
)

// Problem is damage that Read found.
type Problem struct {
	Kind ProblemKind
	IFD  int    // index in File.IFDs of the IFD it is in, -1 for the header
	Tag  uint16 // of the entry it is in, 0 if it isn't in one
	At   int64  // offset of that entry, IFD or pointer
}

// pointer is an IFD still to be read, and where the pointer to it is.
type pointer struct {
	kind           Kind
	number, parent int
	offset         int64
	tag            uint16
	at             int64
}

// Read reads all IFDs of the TIFF in the first size bytes of r. For a JPEG, that is
// the EXIF payload from its seventh byte on, after "Exif\x00\x00". File keeps r for
// Value.
func Read(r io.ReaderAt, size int64) (*File, error) {
	f := &File{r: r, size: size}
	if size < 8 {
		return nil, ErrNotTIFF
	}
	h, err := f.bytes(0, 8)
	if err != nil {
		return nil, err
	}
	switch string(h[:2]) {
	case "II":
		f.Order = binary.LittleEndian
	case "MM":
		f.Order = binary.BigEndian
	default:
		return nil, ErrNotTIFF
	}
	switch f.Order.Uint16(h[2:]) {
	case 42:
	case 43:
		return nil, ErrBigTIFF
	default:
		return nil, ErrNotTIFF
	}

	left := maxItems
	seen := map[int64]bool{}
	todo := []pointer{{kind: Main, parent: -1, offset: int64(f.Order.Uint32(h[4:])), at: 4}}
	for len(todo) > 0 {
		p := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		switch {
		case p.offset < 8 || p.offset+2 > size:
			f.problem(BadPointer, p.parent, p.tag, p.at)
			continue
		case seen[p.offset]:
			f.problem(Repeated, p.parent, p.tag, p.at)
			continue
		case left <= 0:
			f.problem(Stopped, p.parent, p.tag, p.at)
			return f, nil
		}
		seen[p.offset] = true
		found, err := f.readIFD(p, &left)
		if err != nil {
			return nil, err
		}
		// The last one in is read first.
		for i := len(found) - 1; i >= 0; i-- {
			todo = append(todo, found[i])
		}
	}
	return f, nil
}

// readIFD adds the IFD at p to f and returns what it points to, in the order to read
// it: the IFDs its entries point to, then the next in the chain.
func (f *File) readIFD(p pointer, left *int) ([]pointer, error) {
	b, err := f.bytes(p.offset, 2)
	if err != nil {
		return nil, err
	}
	d := IFD{Kind: p.kind, Number: p.number, Parent: p.parent, Offset: p.offset, Declared: int(f.Order.Uint16(b))}
	index, start := len(f.IFDs), p.offset+2

	n := d.Declared
	if fit := (f.size - start) / 12; int64(n) > fit {
		n = int(fit)
		f.problem(EntriesOutside, index, 0, p.offset)
	}
	*left--
	if n > *left {
		n = max(*left, 0)
		f.problem(Stopped, index, 0, p.offset)
	}
	*left -= n

	table := 12 * int64(n)
	hasNext := n == d.Declared && start+table+4 <= f.size
	if hasNext {
		table += 4
	}
	if b, err = f.bytes(start, table); err != nil {
		return nil, err
	}

	var found []pointer
	d.Entries = make([]Entry, n)
	for i := range d.Entries {
		raw := b[12*i:]
		e := &d.Entries[i]
		e.Tag, e.Type, e.Count = f.Order.Uint16(raw), f.Order.Uint16(raw[2:]), f.Order.Uint32(raw[4:])
		e.At = start + 12*int64(i)
		e.Offset = e.At + 8
		e.Size = int64(e.Count) * int64(TypeSize(e.Type))
		copy(e.inline[:], raw[8:12])
		if e.Size > 4 {
			e.Offset = int64(f.Order.Uint32(raw[8:]))
			if e.Offset+e.Size > f.size {
				f.problem(ValueOutside, index, e.Tag, e.At)
			}
		}
		if TypeSize(e.Type) == 0 {
			f.problem(UnknownType, index, e.Tag, e.At)
		}
		more, err := f.pointers(*e, index, left)
		if err != nil {
			return nil, err
		}
		found = append(found, more...)
	}
	if hasNext {
		at := start + table - 4
		d.Next = int64(f.Order.Uint32(b[table-4:]))
		if d.Kind == Main && d.Next != 0 {
			found = append(found, pointer{kind: Main, number: d.Number + 1, parent: index, offset: d.Next, at: at})
		}
	}
	f.IFDs = append(f.IFDs, d)
	return found, nil
}

// pointers returns the IFDs that an entry of the IFD at index points to, if it is one
// that does.
func (f *File) pointers(e Entry, index int, left *int) ([]pointer, error) {
	p := pointer{parent: index, tag: e.Tag, at: e.At}
	count := 1
	switch e.Tag {
	case ExifPointer:
		p.kind = Exif
	case GPSPointer:
		p.kind = GPS
	case InteropPointer:
		p.kind = Interop
	case SubIFDsPointer:
		p.kind = Sub
		count = int(min(e.Count, maxItems))
	default:
		return nil, nil
	}
	if e.Type != Long && e.Type != IFDOffset && e.Type != SLong || e.Count == 0 {
		f.problem(BadPointer, index, e.Tag, e.At)
		return nil, nil
	}
	if count > 1 {
		if int64(e.Count) > int64(*left) {
			count = max(*left, 0)
			f.problem(Stopped, index, e.Tag, e.At)
		}
		*left -= count
	}
	b, err := f.Value(e, 4*count)
	if err != nil && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	var out []pointer
	for ; len(b) >= 4; b = b[4:] {
		p.offset = int64(f.Order.Uint32(b))
		out = append(out, p)
		p.number++
	}
	return out, nil
}

// Value reads the value of an entry of f, but no more than limit bytes of it. If the
// file ends before that, it returns what there is and io.ErrUnexpectedEOF; any other
// error means that reading failed. A value of an unknown type is empty.
func (f *File) Value(e Entry, limit int) ([]byte, error) {
	n := min(e.Size, int64(max(limit, 0)))
	if n == 0 {
		return nil, nil
	}
	if e.Inline() {
		return append([]byte(nil), e.inline[:n]...), nil
	}
	there := min(n, max(f.size-e.Offset, 0))
	b, err := f.bytes(e.Offset, there)
	if err == nil && there < n {
		err = io.ErrUnexpectedEOF
	}
	return b, err
}

func (f *File) problem(kind ProblemKind, ifd int, tag uint16, at int64) {
	if kind == Stopped {
		if f.stopped {
			return // once is enough
		}
		f.stopped = true
	}
	f.Problems = append(f.Problems, Problem{Kind: kind, IFD: ifd, Tag: tag, At: at})
}

// bytes reads n bytes that are inside the file, so coming up short is a failure to
// read, not damage.
func (f *File) bytes(offset, n int64) ([]byte, error) {
	if n <= 0 {
		return nil, nil
	}
	b := make([]byte, n)
	if got, err := f.r.ReadAt(b, offset); got < len(b) {
		return nil, fmt.Errorf("tiff: reading %d bytes at %d: %w", n, offset, err)
	}
	return b, nil
}

// Number is one number: an integer with Den 1, a fraction as it is stored, whose Den
// can be 0, or a Float if IsFloat is set.
type Number struct {
	Num, Den int64
	Float    float64
	IsFloat  bool
}

// Numbers decodes a value of a numeric type. ok is false for types that aren't
// numbers. Bytes at the end that aren't a whole number are left out.
func Numbers(typ uint16, value []byte, order binary.ByteOrder) (n []Number, ok bool) {
	size := TypeSize(typ)
	switch typ {
	case ASCII, UTF8, Undefined:
		return nil, false
	}
	if size == 0 {
		return nil, false
	}
	n = make([]Number, 0, len(value)/size)
	for b := value; len(b) >= size; b = b[size:] {
		x := Number{Den: 1}
		switch typ {
		case Byte:
			x.Num = int64(b[0])
		case SByte:
			x.Num = int64(int8(b[0]))
		case Short:
			x.Num = int64(order.Uint16(b))
		case SShort:
			x.Num = int64(int16(order.Uint16(b)))
		case Long, IFDOffset:
			x.Num = int64(order.Uint32(b))
		case SLong:
			x.Num = int64(int32(order.Uint32(b)))
		case Rational:
			x.Num, x.Den = int64(order.Uint32(b)), int64(order.Uint32(b[4:]))
		case SRational:
			x.Num, x.Den = int64(int32(order.Uint32(b))), int64(int32(order.Uint32(b[4:])))
		case Float:
			x = Number{Float: float64(math.Float32frombits(order.Uint32(b))), IsFloat: true}
		case Double:
			x = Number{Float: math.Float64frombits(order.Uint64(b)), IsFloat: true}
		}
		n = append(n, x)
	}
	return n, true
}
