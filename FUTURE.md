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
  the second, so `dump` uses the planned `tiff` walker (below). That is separate from the
  code in `exif` that edits, so it is still an independent check on it.
- It must cope with damaged files: check bounds, stop on IFD loops, print what it could
  read and say where it stopped.
- Inline or external is decided by size in bytes (type size × count ≤ 4), not by count.
- Not included: ICC decoding, a full tag dictionary, MakerNote decoding. ExifTool
  (`-v3`, `-htmlDump`) does those, and is the reference to check `dump` against.

**Prompted by** [exif_spy](https://github.com/wp-xyz/exif_spy) (Free Pascal, MIT), a
read-only GUI that shows this structure beside a hex view.

---

## An EXIF inspector, TUI first (owner's idea, 2026-12-29)

A read-only app for looking inside a photo's metadata: it presents what is there and
nothing else. TUI first, a GUI perhaps later.

**Leaning (owner, 2026-12-29): a separate tool, not merged with `../roll`.** They overlap
and can share code and design, but roll knows about rolls, film processing and
iso3200.net, and the inspector doesn't. roll's planned GUI editor stays roll's own.

- **Main view:** readable names and values, grouped by where they come from (EXIF, XMP,
  IPTC). Where the sources disagree (two capture dates, two lens names), it marks that,
  without judging which one is right.
- **Advanced view:** the structure (segments, IFDs, offsets) and the hex dump. This is
  where `dump`'s walker fits.

It would be a separate app that uses this library, not part of it. Tag names, display
formatting (`1/125`), marking disagreements, the hex view and the TUI belong to the app.

### What this library needs first

In order; only the first is essential for a JPEG-only version.

1. **`xmp`: list every property**, including lists and nested structures (keywords, edit
   history). `xmp.ReadProperties` returns only the simple properties it is asked for.
   It should also take a bare packet, without the JPEG signature, as TIFFs and `.xmp`
   sidecars hold it.
2. **A read-only `tiff` package**, for TIFF files and for a JPEG's EXIF block. Starting
   point: roll's reader (`internal/meta/tiff.go`), which reads a value at a time and so
   copes with large scans on a network share; roll could then use this one.
   - Every IFD, IFD1 and Interop included; each entry's offset, type, count and size.
   - Decodes numbers, fractions and text, including type 129 (UTF-8, Exif 3.0), which
     `exif` doesn't know.
   - Reports damage. `exif.Parse` skips a broken sub-IFD and shortens a cut-off value
     without saying so.
3. **`iptc`: read raw IIM**, without the Photoshop wrapper, as TIFF tag 0x83BB holds it.
   roll adds a fake wrapper to get around this.
4. **`jpeg`: segment offsets, and the segments read before an error.** `jpeg.Parse`
   returns neither. For the advanced view; can wait.

**Decided (owner, 2026-12-29): this library may read TIFFs but never writes them.**
Writing metadata into TIFFs would be a different library.
