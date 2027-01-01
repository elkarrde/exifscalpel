# Design: a read-only `tiff` package

*2027-01-01. Step 1 is done, in v0.7.0. This works out points 2 and 3 of "What this library
needs first" in `FUTURE.md`.*

## What it is for

Reading the structure of a TIFF file, or of a JPEG's EXIF block, which is the same format:
every IFD and entry, where each one is, and what is damaged. It never writes.

| Who | What for |
|---|---|
| `exifinspector` | TIFF scans; the thumbnail and Interop IFDs; offsets for the advanced view; a base for repairing damaged EXIF |
| `roll` | could replace its own reader, `internal/meta/tiff.go`, which this starts from |
| the `dump` idea in `FUTURE.md` | the walker it needs |

`exif` stays as it is, and doesn't use this package. So `lapis`, `tidy-exif` and `kmdexr` are
not affected, and the two can be checked against each other.

## What real scans look like

Measured on the 72 TIFFs in `../roll-samples` (VueScan, Photoshop CS6, Microsoft ICE; 11 to
916 MB):

- **The metadata is tiny.** Without the lists of image strips, all values together are 3 to
  31 KB. Reading one value at a time takes 18 to 21 reads per file, mostly close together.
- **One value can be nearly the whole file.** Photoshop keeps its layers in tag `0x935C`: 827 of
  the 916 MB in one scan. So nothing may read a value just because it is there.
- **The Exif IFD can be at the very end**, after the image, in files saved by Photoshop. Reading
  only the start of the file isn't enough.
- **IPTC is stored without the Photoshop wrapper** in all 72. In 63 its type is LONG, with up to
  3 zero bytes at the end to fill the last one.
- All are little-endian with a single image. None has GPS, a thumbnail or SubIFDs, so those need
  made-up files and the JPEGs in `../masterdata/testdata`.

## API

```go
package tiff

// Read reads the structure: all IFDs, but no values that are stored outside them.
// Offsets count from the start of r, so for a JPEG give it the EXIF payload from byte 6.
func Read(r io.ReaderAt, size int64) (*File, error)

type File struct {
	Order    binary.ByteOrder
	IFDs     []IFD     // in the order they were found; IFD0 is first
	Problems []Problem // damage; what could be read is there anyway
}

// Value reads an entry's value, but no more than limit bytes of it.
func (f *File) Value(e Entry, limit int) ([]byte, error)

type IFD struct {
	Kind     Kind  // Main, Exif, GPS, Interop or Sub
	Number   int   // Main: 0 is IFD0, 1 is IFD1 … Sub: its place in the SubIFDs list
	Parent   int   // index in File.IFDs of the IFD that points here, -1 for IFD0
	Offset   int64
	Declared int   // how many entries it says it has; damage can leave fewer in Entries
	Entries  []Entry
	Next     int64 // offset of the next IFD, 0 for none
}

type Entry struct {
	Tag, Type uint16
	Count     uint32
	At        int64 // where the 12-byte entry itself is
	Offset    int64 // where its value is, also if that is inside the entry
	Size      int64 // of the whole value, in bytes; 0 if the type is unknown
	// unexported: the 4 bytes that hold a short value
}

func (e Entry) Inline() bool // the value is inside the entry

// Numbers decodes a value of any numeric type. ok is false for text and unknown types.
func Numbers(typ uint16, value []byte, order binary.ByteOrder) (n []Number, ok bool)

// Number is an integer (Den 1), a fraction, or for the two floating-point types a Float.
type Number struct {
	Num, Den int64
	Float    float64
	IsFloat  bool
}

type Problem struct {
	Kind ProblemKind
	IFD  int    // index in File.IFDs, -1 if it concerns the header
	Tag  uint16 // 0 if it concerns the whole IFD
	At   int64
}
```

And in `iptc`, for tag `0x83BB`:

```go
// ParseIIM reads IPTC data that has no Photoshop wrapper around it. Zero bytes after the last
// dataset are padding.
// Damaged data gives an error, and the datasets before the damage.
func ParseIIM(data []byte) ([]Dataset, error)
```

The Photoshop data in tag `0x8649` needs nothing new. None of the 14 files that have it keep
IPTC in there.

## How it behaves

- **Which IFDs:** the main chain, and in every IFD the pointers `0x8769` (Exif), `0x8825` (GPS),
  `0xA005` (Interop) and `0x014A` (SubIFDs, which can be a list). Looking in every IFD, not
  only IFD0, also finds GPS data in unusual places. MakerNotes are not followed, but the caller
  has the offset and can look for itself.
- **Types:** 1 to 12, 13 (IFD) and 129 (UTF-8, from Exif 3.0). An entry of any other type is
  listed, with size 0 and a `Problem`.
- **Text stays bytes.** The encoding of old text is a guess, and guesses belong in the app. For type 129 it is certain to be UTF-8.
- **No display wording.** A `Problem` has a kind, and the app says it in words. The kinds: entries
  beyond the end of the file, a value (partly) outside the file, an unknown type, a pointer that
  can't be followed, an IFD that was already read, stopped early.
- **Damage is not an error.** `Read` fails only if the header isn't TIFF, or if reading itself
  fails. That way a network share that drops out never looks like a damaged photo. `Value`
  returns what is there and `io.ErrUnexpectedEOF` if the file ends inside a value.
- **Crafted files can't keep it busy.** No IFD is read twice, and `Read` stops after 100,000 IFDs,
  entries and listed pointers together, with a `Problem`. Values cost nothing until someone asks for them.
- **BigTIFF** (for files over 4 GB) gets a clear error of its own, `ErrBigTIFF`. Raw formats that
  use another number than 42 in the header, as Panasonic and Olympus do, count as not TIFF. Both
  can be added later without changing the API.

## Tests

In the repository, with files made in the test, as usual:

- both byte orders, all types, every kind of IFD and every kind of `Problem`
- a reader that counts: on a file with a huge value, `Read` must not touch it
- fuzzing: no crash, and work in proportion to the file

Outside it, on real files that are never committed:

- 72 TIFFs: the same tags and values as ExifTool
- 145 JPEGs: for IFD0, Exif and GPS the same values as `exif.Parse`; IFD1 and Interop as
  ExifTool

## Steps

1. `tiff` and `iptc.ParseIIM`, released together as v0.7.0. Done.
2. `exifinspector`: TIFF files in the normal view and the TUI, and JPEG EXIF read with `tiff`.
   That also shows thumbnail and Interop fields, UTF-8 text and damage, all of which are
   missing today. Values of photos already shown must not change.
3. `exifinspector`: the advanced view with offsets, then repair.
   Repair needs care: the inspector's `internal/residue` doesn't import this library, so that it
   doesn't share lapis's blind spots. `tiff` is separate from the `exif` code that lapis uses, so
   using it would be all right, but that rule then has to say so.
4. `roll`, whenever it suits: use `tiff` instead of its own reader.

`--deep`, `--leaks` and `--map` come after step 2 for TIFF: they read the whole file into
memory, which is fine for a JPEG but not for 916 MB.

## Decided

By the owner, 2027-01-01:

1. **No BigTIFF for now.** None of the 72 scans uses it, the largest included.
2. **Text stays bytes**, unlike `FUTURE.md` first said, for the reason above.
