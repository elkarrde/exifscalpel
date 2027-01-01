// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at https://mozilla.org/MPL/2.0/.

// Package exifscalpel is a small library of JPEG metadata write/edit
// primitives: byte-level parsing and surgical, minimal-diff editing of a
// JPEG's segments, its EXIF/TIFF block, its XMP packet, and its IPTC-IIM
// datasets.
//
// It exists to de-duplicate code shared between two sibling CLIs (tidy-exif,
// which empties Adobe software signatures, and lapis, a privacy stripper) and
// to give them a single, well-tested core. The dependency flows one way: both
// CLIs import exifscalpel; exifscalpel imports neither. It ships primitives
// only — no orchestration, flags, printing, or file walking. Policy (the
// Adobe-only gate, paranoia levels, output) stays in the consumers.
//
// # Packages
//
// The library is five independent packages:
//
//   - jpeg — JPEG segment parse/write plus segment identification
//     (IsEXIF/IsXMP). Depends only on the standard library.
//   - exif — TIFF/IFD parse and tag-level edits: rebuild (Build), in-place
//     overwrite (OverwriteValueInPlace), append (AppendSet), or removal of a
//     whole sub-IFD such as GPS without moving anything (DetachIFD).
//   - xmp — XMP field-level surgery, length-preserving, plus read-only
//     extraction of arbitrary XMP properties by namespace (ReadProperties) or
//     of all of them (ReadAll).
//   - iptc — IPTC-IIM dataset removal inside an APP13 (Photoshop 8BIM) segment, and
//     reading the same data without that wrapper (ParseIIM).
//   - tiff — read-only: the structure of a TIFF file or an EXIF block, with every
//     IFD, offset and damage. Values are read only on request.
//
// exif, xmp and iptc take a segment payload ([]byte) and return bytes; they do
// not import jpeg, so each package stays independently usable and testable.
// Segment identification (the "Exif\x00\x00" and Adobe xap namespace
// signatures) lives in jpeg.
//
// # Invariants
//
// These behaviors cost real debugging time in the predecessor tools and are
// baked into the code and tests here:
//
//  1. XMP xmpMM:History stEvt:softwareAgent appears in ATTRIBUTE form
//     (<rdf:li stEvt:softwareAgent="Adobe Photoshop CS6 (Windows)"/>), not
//     only element form. The xmp package handles both on parse and clean;
//     the attribute-form regression fixture is mandatory.
//
//  2. Length-preserving edits avoid rewriting JPEG offsets. XMP pads the
//     cleaned XML with whitespace inside <?xpacket?> so the APP1 segment keeps
//     its byte length. The exif package can instead rebuild the payload
//     (length may change) — correct when removing tags or IFDs — or append a
//     relocated IFD (AppendSet) or detach one (DetachIFD), neither of which
//     moves the bytes that MakerNote offsets point at. All modes are available; none is forced.
//
//  3. EXIF value storage: a TIFF entry value of four bytes or fewer is stored
//     inline; larger values live at an offset relative to the TIFF header
//     (after "Exif\x00\x00"). The exif parser resolves every entry's value to
//     actual bytes.
//
//  4. JPEG parsing stops at SOS (0xFF 0xDA) and returns the compressed tail
//     verbatim. Standalone markers (SOI, EOI, RST) carry no length; legal
//     0xFF padding before a marker is skipped.
package exifscalpel
