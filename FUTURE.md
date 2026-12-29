# FUTURE — exifscalpel

Ideas, not a plan: nothing here is scheduled or tied to a release. `STATUS.md` has the
live state; `USE-CASES.md` covers where the library itself fits.

---

## A `dump` command: annotated offset map (idea, 2026-12-29)

A small read-only command that prints where everything in a JPEG's metadata sits:

- each segment: file offset, marker, length, what it is (EXIF, XMP, Photoshop, …)
- each IFD: offset, entry count, next-IFD link
- each entry: tag, type, count, value offset and length, inline or external
- bytes in the EXIF block that nothing refers to (what `AppendSet` leaves behind)

**Why:** debugging `AppendSet` and `DetachIFD`. Their promise is about which bytes
move, and `exif.Parse` can't show that: it resolves values and drops the offsets. The
main use is a before/after diff, so the output should be plain text, one item per line,
in a stable order.

**Shape:**

- A dev tool in its own module (the `conformance/` pattern), not part of the library,
  which stays primitives only.
- IFD1 and Interop must be included. `exif.Parse` drops the first and doesn't follow
  the second, and `jpeg.Parse` doesn't return segment offsets, so the tool needs its own
  walker. Being independent of the engine also makes it a better check on it.
- It must cope with damaged files: check bounds, stop on IFD loops, print what it could
  read and say where it stopped.
- Inline or external is decided by size in bytes (type size × count ≤ 4), not by count.
- Not included: ICC decoding, a full tag dictionary, MakerNote decoding. ExifTool
  (`-v3`, `-htmlDump`) does those, and is the reference to check `dump` against.

**Prompted by** [exif_spy](https://github.com/wp-xyz/exif_spy) (Free Pascal, MIT), a
read-only GUI that shows this structure beside a hex view.

---

## An EXIF viewer app, TUI and GUI (owner's idea, 2026-12-29)

An app for looking inside a photo's metadata. Eventually it might grow into an editor and
merge with `../roll`, the way AnalogExif combines viewing and editing film data.

It would be a separate app that uses this library, not part of it. `dump` is a natural
first step: the walker that prints the map is the one a viewer would display.

To settle when it starts:

- **TIFF.** This library is JPEG-only and film masters are TIFFs. roll already has a
  reader for both (`internal/meta/tiff.go`, reads a value at a time, so large files on a
  network share are fine). It would have to move somewhere both apps can import.
- **What an edit writes to.** In roll, `roll.yaml` is the source and `roll build` writes
  its values into the JPEGs, so film data edited directly in a JPEG could be overwritten
  by the next build. For a photo in a roll, the editor should probably change `roll.yaml`
  and run the build. TIFFs are never modified; their data goes in a sidecar.
- **roll's own GUI editor.** roll's README already plans one that drives `roll` through
  `-json`. Decide early whether that and this viewer are one app.
