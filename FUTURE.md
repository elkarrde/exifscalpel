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

It would be a separate app that uses this library, not part of it. What it needs that
doesn't exist here:

- **Tag names and value formatting.** The library deals in tag numbers and raw bytes.
- **Listing every XMP property.** `xmp.ReadProperties` returns only the simple properties
  it is asked for; an inspector must also show the ones nobody expected, and lists.
- **TIFF.** This library is JPEG-only and film masters are TIFFs. roll's reader
  (`internal/meta/tiff.go`) handles both without loading the whole file; it would have to
  move somewhere both apps can import.
