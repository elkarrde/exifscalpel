# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.7.0] - 2027-01-01

Reading TIFF files, for the EXIF inspector. Nothing existing changes. Still stdlib-only at
runtime.

### Added

- **Package `tiff`**, read-only: `tiff.Read` lists every IFD of a TIFF file or of a JPEG's EXIF
  block (the thumbnail's, Interop and SubIFDs included), with the offset and size of every
  entry, and reports damage instead of hiding it. It reads from an `io.ReaderAt` and leaves
  values alone until `(*File).Value` asks for one, up to a limit, since Photoshop keeps hundreds
  of MB in a single one. `tiff.Numbers` decodes the numeric types. Type 129 (UTF-8, Exif 3.0) is
  known. BigTIFF is not supported. Separate from `exif`, which stays as it is.
- **`iptc.ParseIIM(data)`**: reads IPTC data without the Photoshop wrapper, as TIFF tag 0x83BB
  holds it, zero padding included.

## [0.6.1] - 2026-12-29

### Fixed

- **`xmp.CleanLocation` left locations behind.** It now also blanks:
  - every `exif:GPS*` field (it knew 4), the destination's position included. Only
    `GPSVersionID` stays;
  - GPS fields and `Latitude`/`Longitude` under any prefix, such as DJI drones'
    `drone-dji:GpsLatitude`, and a drone's `AbsoluteAltitude`;
  - values in arrays and language alternatives (`Iptc4xmpExt:LocationName`,
    `LocationId`), in CDATA, in elements with attributes, and in a packet that is cut off;
  - cell tower IDs, `mediapro:Location` and `xmpDM:shotLocation`.

  It is also faster on XMP with megabytes of embedded data. The API doesn't change.

## [0.6.0] - 2026-12-29

Listing everything in an XMP packet, for the EXIF inspector. Nothing existing changes.
Still stdlib-only at runtime.

### Added

- **`xmp.ReadAll(data)`** — read-only listing of every property in an XMP packet, with
  arrays, structures, languages and qualifiers, in file order. Takes an XMP APP1 payload
  or a bare packet (`.xmp` sidecar, TIFF tag 0x02BC). Unlike `ReadProperties` it reports
  damage: a malformed or cut-off packet gives an error plus whatever could be read.

## [0.5.0] - 2026-12-29

Removing GPS (or the whole Exif IFD) from camera files without breaking their
MakerNotes or losing the thumbnail. Nothing existing changes. Still stdlib-only at
runtime.

### Added

- **`exif.DetachIFD(payload, id)`** — remove the GPS or the Exif sub-IFD without moving
  any other data: its entries and values are zeroed and its pointer is taken out of
  IFD0. The payload keeps its length, so MakerNotes and IFD1 survive. This is the way to
  remove GPS from a camera file: `RemoveIFD` + `Build` drops the thumbnail and corrupts
  MakerNotes that hold TIFF-relative offsets (126 of 174 maker values on a Sony
  SLT-A55V, 26 of 45 on a Dynax 7D). It returns an error, and changes nothing, rather
  than wipe bytes that other EXIF data also uses. Copies of the location outside that
  IFD are not touched.

### Tests

- `DetachIFD` in both byte orders against the exact expected bytes, and its refusals.
  Conformance: dsoprea/go-exif finds no GPS in its output and still reads the rest.

## [0.4.0] - 2026-11-26

Append-mode EXIF editing, for files whose MakerNotes hold offsets (Konica Minolta,
Sony and most others), and a fix that keeps `jpeg.Write` from emitting a corrupt
file. Motivated by kmdexr, which adds EXIF LensModel to Dynax 7D files. Still
stdlib-only at runtime.

### Added

- **`exif.AppendSet(payload, id, entries)`** — add or replace entries in IFD0, the
  Exif or the GPS IFD without moving any existing byte: the IFD's entries are copied
  verbatim, merged with the new ones (sorted by tag), and written with their new
  values, word-aligned, after the end of the payload; only the 4-byte pointer to the
  IFD changes. MakerNote offsets and IFD1 therefore survive, which a rebuild cannot
  promise. Refuses sub-IFD pointer tags, duplicates, unknown types and value lengths
  that don't match Count × type size; returns `ErrIFDAbsent` when the sub-IFD doesn't
  exist. The input slice is not modified.
- **`exif.ValueRange(payload, id, tag)`** — the byte range of any entry's value in any
  of the three IFDs (was IFD0-only and unexported), for reading or patching data the
  package doesn't interpret, such as a MakerNote.
- `exif.ErrIFDAbsent`, `exif.InteropIFDPointer`, `jpeg.MaxSegmentData`.

### Fixed

- **`jpeg.Write` no longer writes a segment longer than 65533 bytes.** It encoded the
  length as `uint16(len+2)`, which wrapped silently and produced a corrupt JPEG; it now
  returns an error before writing anything. Reachable as soon as an edit grows APP1:
  real camera files sit close to the limit (Sony SLT-A55V APP1: 64506 bytes).

### Tests

- `AppendSet` on a hand-built Minolta-shaped payload (IFD1 thumbnail, MakerNote with a
  TIFF-relative offset, GPS), both byte orders: the input survives except the pointer,
  the MakerNote offset and the thumbnail still resolve, tags come out sorted, values
  and IFDs word-aligned; IFD0 and GPS variants; repeated application; refusals.
  Mutation-checked (dropping the pad, the pointer patch or the sort each fails tests).
- Conformance: dsoprea/go-exif reads `AppendSet` output.

## [0.3.1] - 2026-07-08

First published release carrying **`xmp.ReadProperties`** (read-only XMP property
extraction). Supersedes the never-tagged 0.3.0: that version was only ever a local
tag — never pushed, never proxy-resolvable — so 0.3.1 is where this feature actually
lands for consumers. Additive and backward compatible: existing `jpeg`, `exif`,
`iptc`, and `xmp` Parse/Clean behavior is unchanged, so consumers on 0.2.0 are
unaffected. Still stdlib-only at runtime.

### Added

- **`xmp.ReadProperties`** — extract arbitrary simple (scalar) XMP properties from
  an APP1 payload, matched by namespace URI + local name (prefix-independent).
  Recognises both attribute form (`ns:Name="value"`, how AnalogExif/aux write
  scalars on `rdf:Description`) and simple element form (`<ns:Name>value</ns:Name>`).
  Read-only, no vocabulary of its own — the caller names the namespaces/fields it
  wants (e.g. the AnalogExif film schema, `aux:Lens`); policy stays in the consumer.
  New `xmp.Property{Namespace, Name}` type keys the request and the result map.
  Motivated by film-scan metadata (ExifNotes/AnalogExif), which writes a structured,
  cleaner copy of its fields to XMP than to the EXIF `UserComment` text block —
  including the lens and scanner software, which the EXIF block omits entirely.

### Changed

- **`xmp.ReadProperties`** internals simplified — the redundant internal `key`
  type is gone; `Property` is already the exact (namespace, name) lookup key, so
  the match index is now a plain set keyed by `Property`.

### Documented

- `xmp.ReadProperties` now states its best-effort error contract explicitly: the
  error result is non-nil only when the payload lacks the XMP signature; a
  malformed or truncated packet is not reported, and whatever was parsed before
  the fault is returned.

### Tests

- Added coverage for element-form entity decoding and whitespace trimming, empty
  elements (omitted), attribute-over-element and first-element precedence, and the
  best-effort behavior on truncated XML.

## [0.3.0] — unreleased (superseded by 0.3.1)

Tagged locally on 2026-07-07 but never pushed or proxy-resolvable; its sole change,
`xmp.ReadProperties`, ships in 0.3.1 above. Recorded only to explain the version gap.

## [0.2.0] - 2026-07-02

Location-stripping primitives for the `no-gps` use case: a new `iptc` package and
an opt-in `xmp.CleanLocation`. Additive and backward compatible — existing `jpeg`,
`exif`, and `xmp.Clean` behavior is unchanged, so consumers on 0.1.0 are unaffected.
Still stdlib-only at runtime (no `go.sum`).

### Added

- **`iptc`** — surgical edits on the IPTC-IIM metadata in a JPEG APP13 (Photoshop
  Image Resource) segment (`Parse`, `Dataset`, `(*Data).Datasets`, `Remove`,
  `Empty`, `Build`). Walks the `8BIM` resource blocks, decodes the IIM datasets of
  the `0x0404` block, removes datasets by `record:number` (repeatables included),
  and rebuilds — recomputing the block size and even-padding, dropping the `0x0404`
  block when it empties. Every other resource block (thumbnail, ICC, embedded EXIF)
  is preserved verbatim. *Which* datasets count as "location" is policy and stays in
  the consumer. Big-endian throughout; stdlib only.
- **`xmp.CleanLocation`** — opt-in, length-preserving removal of location and GPS
  fields (`exif:GPS*`, `photoshop:City/State/Country`, `Iptc4xmpCore:*`, and the
  structured `Iptc4xmpExt:LocationCreated`/`LocationShown` leaf fields). Blanks each
  field's value at every nesting depth via `patchAll`, so struct-nested location
  data is emptied without container-aware parsing; the empty containers remain and
  the payload keeps its byte length. Kept separate from `Clean` (Adobe-signature
  fields, consumed by tidy-exif) so that default behavior is untouched.

## [0.1.0] - 2026-06-24

First consumable release: three independent, primitives-only packages, stdlib-only
at runtime (no `go.sum`). Differential EXIF conformance suite lives in its own
`conformance/` module.

### Added

- **`jpeg`** — byte-level JPEG segment parse/write (`Segment`, `Parse`, `Write`)
  and segment identification (`IsEXIF`, `IsXMP`). Parsing stops at SOS and returns
  the compressed tail verbatim; skips legal `0xFF` padding before a marker. Stdlib
  only.
- **`exif`** — TIFF/IFD parse and edit over a `*Data` model (`Find`, `Set`,
  `Remove`, `RemoveIFD`). Two edit modes, both exposed: `(*Data).Build` rebuilds the
  payload (length may change; reconciles sub-IFD pointers) and
  `OverwriteValueInPlace`/`ReadValue` edit length-preservingly. Handles both byte
  orders (II/MM) and inline vs. offset value storage. Exports `SoftwareTag`,
  `ExifIFDPointer`, `GPSIFDPointer`.
- **`xmp`** — field-level, length-preserving XMP surgery (`Parse`, `Clean`,
  `Fields`). Pads cleaned XML inside `<?xpacket?>` so the APP1 segment keeps its byte
  length. Handles `xmpMM:History` `stEvt:softwareAgent` in both element and
  attribute form (`patchAll`).
- **`conformance/`** — separate module; differential EXIF tests validating the
  hand-rolled engine against `dsoprea/go-exif/v3` as a read oracle.

[0.6.1]: https://codeberg.org/elkarrde/exifscalpel/releases/tag/v0.6.1
[0.6.0]: https://codeberg.org/elkarrde/exifscalpel/releases/tag/v0.6.0
[0.5.0]: https://codeberg.org/elkarrde/exifscalpel/releases/tag/v0.5.0
[0.4.0]: https://codeberg.org/elkarrde/exifscalpel/releases/tag/v0.4.0
[0.3.1]: https://codeberg.org/elkarrde/exifscalpel/releases/tag/v0.3.1
[0.2.0]: https://codeberg.org/elkarrde/exifscalpel/releases/tag/v0.2.0
[0.1.0]: https://codeberg.org/elkarrde/exifscalpel/releases/tag/v0.1.0
