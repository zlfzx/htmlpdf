# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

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
