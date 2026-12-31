# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Changed
- **Minimum Go version is now 1.26** (required by `golang.org/x/net` v0.62.0+)
- Upgraded `golang.org/x/net` v0.55.0 → v0.65.0, fixing GO-2026-6860 (quadratic
  time when coalescing text nodes in the HTML parser)

- A zero `Options.PageSize` now falls back to A4 (as documented) instead of producing a broken PDF
- Unusable page setups in `Options` (page under 36pt or over 200in per side, negative margins,
  less than 18pt of content area) now return `ErrInvalidPage`; such `@page` rules are ignored
- New default limits: 20 MiB per resource, 10,000 pages, 50 megapixels per image
- Failed image loads are cached per conversion, so a slow or blocked URL is tried once
- Only `http`, `https` and file paths are loaded; other URL schemes are rejected

- SVG width/height attributes without a unit are CSS pixels (1px = 0.75pt), as
  in browsers and as already done for images; previously they were taken as points,
  so SVGs without CSS sizing now render 25% smaller
- HTML presentational attributes (`bgcolor`, `width`, `cellpadding`, ...) now rank
  below all stylesheet rules (CSS 2.1 §6.4.4); previously they overrode the stylesheet
- `!important` follows the CSS cascade: `!important` stylesheet rules beat normal
  inline styles, and `!important` inline styles beat everything
- Font sizes in `em`/`%` are relative to the parent's font size (previously always 12pt),
  and `rem` is relative to the `<html>` font size; styles on `<html>` are now inherited
- `ComputedStyle.FontSize` always holds the computed size in `pt`
- `Template.AddFunc` is documented as replace-only: html/template needs functions at parse time

- Text in the built-in fonts is measured after the same cp1252 translation used for
  drawing; previously non-ASCII characters (é, —, “ ”) were measured as raw UTF-8
  bytes, leaving gaps after them (e.g. "sans-serif) —   default")

### Performance
- Glyph widths are cached per font face; text measurement no longer takes a global
  lock, so conversions on one Converter run in parallel (8 goroutines: 3.0 ms → 0.93 ms per op)
- Words on the same line with the same style are drawn as one text run instead of one
  text operator per word (300-paragraph document: 96 KB → 27 KB PDF, 38 ms → 14 ms)
- An image used several times is decoded and registered once per document
- Linear-time list numbering, table text extraction and text-align line grouping;
  page-break offsets are looked up by binary search

### Security
- `SecureOptions()` preset for untrusted HTML
- New options: `DisableRemoteResources`, `DisableLocalFiles`, `RestrictToBasePath`
  (traversal- and symlink-safe via `os.Root`), `BlockPrivateNetwork` (SSRF protection,
  checked on every connection including redirects), `MaxResourceBytes`, `ResourceTimeout`, `MaxPages`
- `Converter.ConvertContext` for cancellation and an overall deadline
- Non-regular files (FIFOs, devices, directories) are never opened as resources

### Added
- SVG: curves (`C S Q T`) and arcs (`A`), `transform`, `preserveAspectRatio`, rounded
  `rect`, `currentColor`, inherited presentation attributes, `fill-rule`, line caps/joins,
  `text-anchor`, gradients approximated by their first stop; content is clipped to the SVG box
- `NewTemplate` accepts `template.FuncMap`s; new `NewTemplateFromFileWithFuncs`
- `parser.Element.PresentationalStyle` and `StyleAttribute`; `svg.ParseViewBox`
- Errors `ErrResourceBlocked`, `ErrResourceTooLarge`, `ErrTooManyPages`, `ErrInvalidPage`
- `image.NewLoaderWithFetcher`
- `parser.ParseColorOK`: reports whether a CSS color was recognized
- All CSS named colors, `transparent`, `#rgba`, `hsl()`/`hsla()`, and space-separated `rgb()` syntax
- `font.Manager.Resolve`: picks the first available family from a CSS `font-family` list

### Fixed
- `Options.Title`, `Options.Author` and `Options.Subject` are now written to the PDF
  Info dictionary; they were documented but silently ignored
- Malformed SVG colors such as `fill="rgb("` no longer panic
- Cyclic or exploding `@import` chains are bounded (depth 10, 100 loads per document)
- An unregistered `font-family` falls back to the default font instead of failing the
  conversion and leaving text measurement broken for every later conversion
- `font-family` fallback lists (e.g. `Roboto, sans-serif`) are honored
- Text in custom fonts is now measured correctly (previously width 0, so words overlapped)
- Custom fonts registered with an absolute path now load during rendering
- Rendering returns a clear error when a custom font file cannot be loaded
- `background: none`, `background: url(...)`, and `transparent` no longer paint black;
  invalid color values are ignored, as in CSS
- Border shorthands accept colors containing spaces, e.g. `rgb(0, 0, 0)`
- SVG `viewBox` was ignored (the HTML parser keeps it as `viewBox`, the layout looked
  for `viewbox`), and scaling used `width` instead of the viewBox, so icons were mis-sized
- SVG numbers in exponent form (`1e-5`) and compact forms (`1.5.5`, arc flags `1010`)
  are parsed correctly; SVG text is escaped when passed to the SVG renderer
- SVG `<text>` font size was 2.8× too small (mm used as points); non-ASCII text is
  translated for the built-in fonts
- `<polyline>` is no longer closed when stroked

## [0.1.0] - 2024-01-15

### Added

- Initial release
- HTML parsing via `golang.org/x/net/html`
- CSS parsing with selectors, cascade, specificity, and inheritance
- CSS at-rules: `@import`, `@media` (print/all), `@page` (size, margin)
- External stylesheets via `<link rel="stylesheet">` (local and HTTP)
- HTML 4.0 presentational attributes (align, bgcolor, border, cellpadding, width, font, etc.)
- Layout engine: block, inline, inline-block, table, list-item
- Table layout with colspan, rowspan, auto column widths, and explicit CSS widths
- Text alignment: `text-align` (left, center, right) and `vertical-align` (top, middle, bottom)
- Page break support: manual (`page-break-before/after: always`) and auto
- Table pagination: rows and cell backgrounds split correctly across pages
- Image support: base64 data URI, local file path, HTTP URL (PNG, JPEG, GIF)
- Basic inline SVG rendering (rect, circle, ellipse, line, polygon, polyline, path, text, g)
- Custom TTF font registration with full UTF-8/Unicode support
- Unicode text rendering: em dash, en dash, curly quotes via WinAnsi translation
- Go template engine integration (`html/template`)
- Multiple page sizes: A3, A4, A5, B4, B5, Letter, Legal, custom
- Landscape/Portrait orientation
- PDF metadata: Title, Author, Subject
- Multiple conversion methods: string, reader, file, bytes
- List markers: disc, circle, square, decimal, lower-alpha, upper-alpha
- CSS units: px, pt, em, rem, %, cm, mm, in
- Border styles: solid, dashed, dotted
- Box model: margin, padding, border (shorthand and individual)
