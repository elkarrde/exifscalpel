# Status

*Last updated: 2027-01-01*

| Field | Value |
|:--|:--|
| Phase | **Phases 0–6 done; read-only XMP extraction added.** `xmp.ReadProperties` (film-scan/AnalogExif fields) lands on top of the 0.2.0 location primitives (`iptc` + `xmp.CleanLocation`) |
| Version | `v0.7.0` (2027-01-01, tagged + pushed to both remotes): `tiff`, `iptc.ParseIIM`. **0.3.0 was skipped** — tagged locally but never pushed; `ReadProperties` ships in 0.3.1 |
| Build | `go build`/`vet`/`gofmt` clean; main module has **no `go.sum`** (zero runtime deps) |
| Tests | `go test ./...` green (`jpeg`, `exif`, `xmp`, `iptc`, `tiff`); `go -C conformance test ./...` green |
| Published | `v0.1.0`, `v0.2.0`, `v0.3.1`, `v0.4.0`, `v0.5.0`, `v0.6.0`, `v0.6.1`, `v0.7.0` pushed to origin (Codeberg) + github. `v0.3.0` deliberately unreleased |
| Website | **Live** since 2026-09-24: <https://iso3200.org/exifscalpel/>, source in `../exifscalpel-web/` (Hugo). Shows the library version, so bump and redeploy it on each release |
| Next | Optional: `xmp.ReadProperties` in tidy-exif (film-scan reporting; roll, contextexif and kmdexr already use it); Phase 7 (lapis XMP-scrub level); conformance extensions (XMP oracle, fuzzing); future: C2PA (direction agreed 2026-12-20, see `USE-CASES.md` §4) |

## ▶ Next session — start here

**v0.7.0 released (2027-01-01): the read-only `tiff` package and `iptc.ParseIIM`**, for the
inspector. Design and next steps: `TIFF-DESIGN.md`. Checked on real
files: 72 TIFF scans (11 to 916 MB; at most 5 reads and 428 bytes for the structure) and 145
JPEGs. All 6,095 entries match ExifTool in tag, type, size, offset and first bytes; the 3,339
that `exif.Parse` also reads are identical; no damage is reported where there is none; the
number of IPTC datasets (2,695) matches too. The website
still shows v0.6.1.

**v0.5.0 released (2026-12-29): `exif.DetachIFD`** — removes the GPS IFD without breaking
MakerNotes or dropping the thumbnail. Checked on the six corpus photos that have a GPS
IFD: ExifTool finds no GPS and every other value unchanged. lapis `no-gps` uses it.

**v0.6.0 released the same day: `xmp.ReadAll`**, for the inspector in
`../exifinspector`, which uses it. Checked on the 17 corpus photos with XMP: all 1446
values match Python's ElementTree, and the property counts match ExifTool. Next, as
separate tasks:

1. **Inspector:** read TIFF files with `tiff` (in its own repo).
2. **Website:** show v0.7.0 and the `tiff` package.
3. **Find every other copy of the location** (owner, 2026-12-24). `DetachIFD` covers only
   the EXIF GPS IFD. Handled already: XMP (`xmp.CleanLocation`), IPTC (`iptc`, datasets
   chosen by the caller). To investigate: MakerNotes that hold their own GPS or place
   names; embedded previews and other images after the main one, with EXIF of their own;
   vendor data after the end of the image; GPS pointers outside IFD0; extended XMP; an
   old GPS IFD left behind by `AppendSet`.
   **v0.6.1** widened `xmp.CleanLocation` (all GPS fields, drones, arrays and language
   alternatives). Known limit: apart from GPS fields it goes by the usual prefixes, so
   `photoshop:City` written under another prefix stays.

### v0.4.0

**v0.4.0 released (2026-11-26): append mode for kmdexr.** `exif.AppendSet`,
`exif.ValueRange`, and the `jpeg.Write` oversize fix — see CHANGELOG `[0.4.0]`.
Consumer: `../kmdexr` (its writer). Checked on real files (Dynax 7D JPEG + MRW, SLT-A55V JPEG):
ExifTool sees the new tags and every MakerNote value; the JPEG trailer pointers that
APP1 growth shifts are kmdexr's to fix, by design.

### Previously

`v0.3.1` was then the current published release (Codeberg +
github, proxy-resolvable); `v0.3.0` was intentionally skipped (local-only tag, never
pushed — see CHANGELOG). All library work through read-only XMP extraction is
committed and green.

Remaining work is all optional and consumer-side:

1. **Consume `xmp.ReadProperties` in tidy-exif** — reporting the AnalogExif
   film/lens/scanner fields that the EXIF `UserComment` blob omits (roll, contextexif
   and kmdexr already use it). The real-photo film scans for spot-checking live outside
   the repo at `../masterdata/testdata` (`Scan-*` files carry AnalogExif + `aux` XMP).
2. **Phase 7** (lapis XMP-scrub level via `xmp.Clean`) and **conformance extensions**
   (XMP differential via an `exiftool` oracle; fuzzing) — see below.

## ▶ Website (live since 2026-09-24)

The product site lives in the sibling repo **`../exifscalpel-web/`** — single-page Hugo,
same setup as `../lapis-web`, live at `https://iso3200.org/exifscalpel/` and listed on
the elkarr.de homepage. Its own `STATUS.md` has the state and next steps. On each
library release, bump `version` in its `hugo.toml` and redeploy with `isonet-deploy`.
Decisions: links → GitHub, site name styled **EXIFscalpel**, a "Used by" section
(Lapis, Tidy-EXIF).

## ▶ Prior milestone — start here (0.1.0)

**Core migration is complete (Phases 0–6).** The library is published at `v0.1.0`
and both sibling CLIs now consume it; their own engine copies are deleted. Remaining
work is all optional:

- **Phase 7 (new capability):** add a lapis level that *scrubs* identifying XMP
  fields via `xmp.Clean` (keeping the XMP block) instead of excising the whole APP1
  segment — the extensibility payoff the shared core unlocks. See handoff §4 Phase 7.
- **Conformance extensions** (`conformance/` README "Next"): XMP differential via an
  `exiftool` oracle; fuzzing the parsers.

**Phase 5 done (2026-06-24):** tidy-exif migrated. Deleted `internal/meta/{jpeg,xmp}.go`
and the EXIF engine in `exif.go` (kept only `isAdobeSoftware`, the Adobe-only gate).
`inspect.go` now drives `jpeg`/`xmp`/`exif`: `xmp.Clean` for the XMP segment,
`exif.ReadValue`/`exif.OverwriteValueInPlace(SoftwareTag)` for EXIF; the
`ParseXMPFromJPEG`/`CleanXMPInJPEG` convenience wrappers were re-homed here over the
library. `FileReport.XMP` is now `*xmp.Fields`; **the CLI needed no changes**
(`report.XMP.{CreatorTool,SoftwareAgents}` + `report.HasAdobeData()` all still
resolve). go.mod bumped 1.16→1.22. Engine-only tests dropped (covered in the lib);
the mandatory attribute-form regression kept at the CleanJPEG integration level.
build/vet/test green; only one new dep (exifscalpel, zero transitive). **Uncommitted
in `../tidy-exif/`**; `MIGRATION.md` there is now executed (delete or keep as record).

**Phase 6 done (2026-06-24):** lapis migrated. `internal/strip/{strip,exif}.go` import
`exifscalpel/{jpeg,exif}`; engine deleted, all policy kept. Green; one new dep,
zero transitive. **Committed in `../lapis/`** by the user.

Decisions are all locked (handoff §7); no open questions blocking Phase 4.

## Notes

Repo initialized 2026-06-19 with scaffolding only (LICENSE, README, STATUS,
CHANGELOG, `.gitignore`). No Go code yet. The full build plan — provenance, package
layout (`jpeg`/`exif`/`xmp`), API sketch, 7-phase migration, tests, prior-art — is
in `exifscalpel-HANDOFF.md`.

2026-06-20: Added `CLAUDE.md` (orients future instances to the handoff). Verified
the handoff's lift list against current tidy-exif: paths are accurate — tidy-exif's
metadata engine now lives in `internal/meta/`. Only the XMP layer lifts from
tidy-exif (`internal/meta/xmp.go`, ~250 of 323 lines + `xmp_test.go`); the `jpeg`
and `exif` engines come from lapis. Fixed three stale top-level paths in handoff §0
provenance table (`jpeg.go`/`xmp.go`/`exif.go` → `internal/meta/…`). Still pre-code.

2026-06-20: Updated Go toolchain to 1.22.12. **Phase 0** — `go mod init
codeberg.org/elkarrde/exifscalpel` (`go 1.22`), `doc.go` (package overview + §1
invariants). **Phase 1** — lifted the segment layer from lapis `internal/strip/
strip.go` into `jpeg/` (`Segment`, `Parse`, `Write`, `IsEXIF`, `IsXMP`; sigs kept
unexported). Tests ported from lapis `strip_test.go` builders, covering round-trip,
SOS-tail handling, FF-padding skip, error paths, and the identification predicates.
`go build`/`vet`/`test` all green; `jpeg/` at 80.9% coverage (uncovered lines are
I/O-error returns).

2026-06-21: **Phase 2** — `exif/` package. Resolved the §7 open decisions (recorded
in handoff §7): **lapis zero-dep engine**, **mutate `*Data`** via
`Find/Set/Remove/RemoveIFD`, **both edit modes exposed**. Rebuild = `(*Data).Build`
(lifts lapis `parseEXIF`/`buildEXIF`; length may change; `Build` now self-reconciles
sub-IFD pointers). In-place length-preserving = `OverwriteValueInPlace`/`ReadValue`
(re-expressed from tidy-exif `cleanExifSoftware`, generalized to any IFD0 tag).
Exported tags: `SoftwareTag`, `ExifIFDPointer`, `GPSIFDPointer`. Tests cover both
byte orders (II/MM), in-place inline vs offset values, rebuild scrub, ported lapis
GPS IFD removal, and parse round-trip. `exif/` 88.6% coverage. Left lapis's
journalist/scout filter maps behind (policy).

2026-06-21: Recorded the **dependency policy** (`CONTRIBUTING.md`, CLAUDE.md, handoff
§10): "no deps" = zero *runtime* baggage; dev/test tooling is unrestricted but heavy
deps go in a side module. Added **`conformance/`** — a separate Go module
(`replace … => ../`) with differential EXIF tests vs. `dsoprea/go-exif/v3`. Two tests
green: a reference reader parses our `Build` output, and confirms GPS removal +
Software scrub. Isolation verified: main module still has no `go.sum`; `./...` does
not descend into `conformance/`.

Consumers to migrate once published (decoupled, either first):
[tidy-exif](../tidy-exif/) (Phase 5) and [lapis](../lapis/) (Phase 6).

2026-06-23: **Phase 3** — `xmp/` package, lifted from tidy-exif
`internal/meta/xmp.go`. Exported `Parse(payload) (*Fields, error)`,
`Clean(payload, replacements) (out, changed, err)`, `Fields`/`Fields.Any()`.
Lifted `cleanFields`/`marshal`/`patchField`/`patchAll`/`adjustPadding`/
`matchAttr`/`nextCharData` + `ns*` consts unexported. **Kept `patchAll`** (the
attribute-form history bug fix). Dropped the JPEG-level orchestration
(`ParseXMPFromJPEG`/`CleanXMPInJPEG`) — that is consumer policy and would import
`jpeg`; `xmp` takes a payload starting with the xap signature (= `jpeg.Segment.Data`
for an XMP segment), like `exif.Parse`. Ported all tests incl. the mandatory
`TestCleanAttributeHistoryEmptiesAgents` regression (length-preserved, no
`Adobe Photoshop` substring, reparses to `Any()==false`). `xmp/` at 86.4%
coverage; `build`/`vet`/`gofmt`/`test ./...` green; main module still no `go.sum`.
All three packages now green → Phase 4 (tag v0.1.0) gate is met.
