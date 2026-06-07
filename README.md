# go-htmlpdf

A pure Go library for converting HTML+CSS to PDF **without a headless browser**. Works similarly to [dompdf](https://github.com/dompdf/dompdf) in PHP — parses HTML/CSS, computes the style cascade, performs layout, and renders directly to PDF.

## Features

- **Pure Go** — no Chrome, wkhtmltopdf, or external binaries required
- **CSS 2.1 Support** for document generation:
  - Box model (margin, padding, border with dashed/dotted/solid)
  - Typography (font-family, font-size, font-weight, line-height, text-align, text-decoration)
  - Colors (named colors, hex, rgb/rgba)
  - Display (block, inline, inline-block, table, list-item, none)
  - Table layout with auto column width, colspan, rowspan
  - Page break control (manual and auto)
- **CSS Selectors** — tag, class, id, descendant, child combinator, pseudo-class
- **CSS Cascade** — specificity-based cascade + inheritance
- **@import** — import external CSS files (local or HTTP)
- **@media** — supports `@media print` and `@media all`
- **@page** — control page size and margins from CSS
- **External Stylesheets** — `<link rel="stylesheet">` from local files or HTTP
- **HTML Presentational Attributes** — `align`, `valign`, `bgcolor`, `width`, `height`, `border`, `cellpadding`, `cellspacing`, `<font>` tag
- **Inline styles** and `<style>` blocks
- **Custom Fonts** — embed TTF fonts with full UTF-8/Unicode support
- **Image Support** — base64 data URI, file path, and HTTP URL (PNG, JPEG, GIF)
- **SVG Support** — inline SVG rendering (rect, circle, ellipse, line, polygon, path, text)
- **Template Engine** — integrates with Go `html/template`
- **Auto Page Break** — long content automatically flows to the next page
- **Table Pagination** — tables crossing page boundaries render correctly
- **Text Alignment** — `text-align` (left, center, right) and `vertical-align` (top, middle, bottom)
- **Unicode Support** — em dash, en dash, curly quotes, and full Unicode via custom fonts
- **List Markers** — bullet (disc, circle, square) and numbered (decimal, alpha)
- **Multiple Page Sizes** — A3, A4, A5, B4, B5, Letter, Legal, or custom
- **Landscape/Portrait** orientation

## Installation

```bash
go get github.com/zlfzx/htmlpdf
```

## Quick Start

```go
package main

import (
    "os"
    "github.com/zlfzx/htmlpdf"
)

func main() {
    html := `
    <html>
    <head>
        <style>
            body { font-family: Helvetica; font-size: 12pt; }
            h1 { color: #333; border-bottom: 2px solid blue; }
            .highlight { background-color: #ffffcc; padding: 10px; }
        </style>
    </head>
    <body>
        <h1>Hello, PDF!</h1>
        <p class="highlight">This document was generated from HTML without a browser.</p>
    </body>
    </html>`

    converter := htmlpdf.NewDefault()

    f, _ := os.Create("output.pdf")
    defer f.Close()

    converter.ConvertString(html, f)
}
```

## Options

```go
converter := htmlpdf.New(htmlpdf.Options{
    PageSize:    htmlpdf.A4,
    Orientation: htmlpdf.Landscape,
    Margin: htmlpdf.Margin{
        Top:    50,
        Right:  50,
        Bottom: 50,
        Left:   50,
    },
    DefaultFontFamily: "Helvetica",
    DefaultFontSize:   12,
    DPI:               96,
    EnableImages:      true,
    BaseURL:           "https://example.com/assets/", // resolve relative URLs
    BasePath:          "./assets",                    // resolve relative file paths
    Title:             "My Document",                 // PDF metadata
    Author:            "John Doe",
    Subject:           "Generated Report",
})
```

## Custom Fonts (TTF)

Register TTF fonts for full Unicode support (CJK, Cyrillic, Arabic, etc.):

```go
converter := htmlpdf.NewDefault()

// Register individual font styles
converter.RegisterFont("NotoSans", "normal", "/path/to/NotoSans-Regular.ttf")
converter.RegisterFont("NotoSans", "bold", "/path/to/NotoSans-Bold.ttf")
converter.RegisterFont("NotoSans", "italic", "/path/to/NotoSans-Italic.ttf")

// Or register a complete family at once
converter.RegisterFontFamily("Roboto",
    "/path/to/Roboto-Regular.ttf",
    "/path/to/Roboto-Bold.ttf",
    "/path/to/Roboto-Italic.ttf",
    "/path/to/Roboto-BoldItalic.ttf",
)
```

Then use in CSS:

```css
body { font-family: NotoSans; }
h1 { font-family: Roboto; font-weight: bold; }
```

**Unicode support by font type:**

| Characters | Built-in Fonts | Custom TTF |
|-----------|:---:|:---:|
| Basic Latin (A-Z, a-z) | ✅ | ✅ |
| Western European accents (é, ñ, ü, ß) | ✅ | ✅ |
| Em dash (—), en dash (–), curly quotes | ✅ | ✅ |
| Copyright ©, Trademark ™ | ✅ | ✅ |
| Cyrillic (Русский) | ❌ | ✅ |
| CJK (中文, 日本語, 한국어) | ❌ | ✅ |
| Arabic (العربية) | ❌ | ✅ |
| Thai (ภาษาไทย) | ❌ | ✅ |

## External Stylesheets & @import

```html
<!-- Link to external stylesheet -->
<link rel="stylesheet" href="styles.css" />
<link rel="stylesheet" href="https://example.com/theme.css" />
```

```css
/* @import in CSS */
@import "base.css";
@import url("https://example.com/typography.css");

/* @media rules — print/all are applied, screen is ignored */
@media print {
    .no-print { display: none; }
}

/* @page rules — override page size and margins */
@page {
    size: A4 landscape;
    margin: 2cm;
}
```

## Template Engine

Use Go templates for dynamic content:

```go
tmplStr := `<html>
<body>
    <h1>Invoice #{{.Number}}</h1>
    <table>
        {{range .Items}}
        <tr>
            <td>{{.Name}}</td>
            <td>${{printf "%.2f" .Price}}</td>
        </tr>
        {{end}}
    </table>
    <p><strong>Total: ${{printf "%.2f" .Total}}</strong></p>
</body>
</html>`

converter := htmlpdf.NewDefault()
tmpl, _ := htmlpdf.NewTemplate(converter, "invoice", tmplStr)

data := map[string]interface{}{
    "Number": "INV-001",
    "Items":  items,
    "Total":  1500.00,
}

tmpl.RenderToFile(data, "invoice.pdf")
```

## Conversion Methods

```go
converter := htmlpdf.NewDefault()

// Convert HTML file to PDF file
converter.ConvertFile("input.html", "output.pdf")

// Convert string to writer
converter.ConvertString(htmlString, writer)

// Convert string to file
converter.ConvertStringToFile(htmlString, "output.pdf")

// Convert to bytes (useful for HTTP responses)
pdfBytes, err := converter.ConvertToBytes(htmlString)
```

## Images

Three image sources are supported:

```html
<!-- Base64 embedded -->
<img src="data:image/png;base64,iVBORw0KGgo..." />

<!-- File path (relative to BasePath option) -->
<img src="logo.png" />

<!-- HTTP URL -->
<img src="https://example.com/image.jpg" />

<!-- With CSS sizing -->
<img src="photo.jpg" style="width: 200px; height: 150px;" />

<!-- With HTML attributes (legacy) -->
<img src="photo.jpg" width="200" height="150" hspace="10" />
```

## SVG Support

Inline SVG elements are rendered directly to PDF:

```html
<svg width="200" height="100" viewBox="0 0 200 100">
    <rect x="10" y="10" width="80" height="80" fill="#3498db" stroke="#2c3e50" stroke-width="2"/>
    <circle cx="150" cy="50" r="35" fill="#e74c3c"/>
    <line x1="10" y1="95" x2="190" y2="95" stroke="#333" stroke-width="1"/>
    <text x="50" y="60" font-size="12">Hello</text>
</svg>
```

Supported elements: `<rect>`, `<circle>`, `<ellipse>`, `<line>`, `<polygon>`, `<polyline>`, `<path>`, `<text>`, `<g>`.

## HTML Presentational Attributes

Legacy HTML 4.0 attributes are automatically converted to CSS:

| Attribute | CSS Equivalent | Elements |
|-----------|---------------|----------|
| `align` | `text-align` | All elements |
| `valign` | `vertical-align` | `td`, `th` |
| `bgcolor` | `background-color` | All elements |
| `color` | `color` | `<font>` |
| `width` / `height` | `width` / `height` | `table`, `td`, `th`, `img`, `tr` |
| `border` | `border` | `table` (propagates to cells) |
| `cellpadding` | `padding` on cells | `table` |
| `cellspacing` | `border-spacing` | `table` |
| `hspace` / `vspace` | `margin` | `img` |
| `face` / `size` | `font-family` / `font-size` | `<font>` |

## Architecture

```
HTML Input
    │
    ▼
┌─────────────────┐
│   HTML Parser   │  golang.org/x/net/html
└─────────────────┘
    │
    ▼
┌─────────────────┐
│   CSS Parser    │  Selectors, cascade, specificity, @import, @media, @page
└─────────────────┘
    │
    ▼
┌─────────────────┐
│ Style Resolver  │  Cascade + inheritance + computed values + presentational attrs
└─────────────────┘
    │
    ▼
┌─────────────────┐
│  Font Manager   │  Text measurement + TTF registration + Unicode
├─────────────────┤
│  Image Loader   │  Base64 / file / HTTP loading + caching
└─────────────────┘
    │
    ▼
┌─────────────────┐
│ Layout Engine   │  Block, inline, table, list, SVG + word wrap + pagination
└─────────────────┘
    │
    ▼
┌─────────────────┐
│  PDF Renderer   │  gofpdf: text, backgrounds, borders, images, SVG
└─────────────────┘
    │
    ▼
PDF Output
```

## Supported CSS Properties

| Category | Properties |
|----------|-----------|
| Box Model | `margin` (shorthand + individual), `padding` (shorthand + individual), `border` (shorthand + individual), `width`, `height` |
| Typography | `font-family`, `font-size`, `font-weight`, `font-style`, `line-height`, `text-align`, `text-decoration`, `vertical-align`, `white-space` |
| Colors | `color`, `background-color` |
| Display | `display` (block, inline, inline-block, table, table-row, table-cell, list-item, none) |
| Border Styles | `solid`, `dashed`, `dotted`, `none` |
| Position | `position`, `top`, `right`, `bottom`, `left`, `float` |
| Table | `border-collapse`, `border-spacing` |
| List | `list-style-type` (disc, circle, square, decimal, lower-alpha, upper-alpha, none) |
| Page | `page-break-before`, `page-break-after`, `page-break-inside` |
| Other | `opacity`, `overflow`, `white-space` (normal, pre, pre-wrap) |

## Supported CSS At-Rules

| Rule | Description |
|------|-------------|
| `@import` | Import CSS from local files or URLs |
| `@media print` | Applied to PDF output |
| `@media all` | Applied to PDF output |
| `@media screen` | Ignored (not print) |
| `@page` | Set page `size` and `margin` |

## Supported HTML Elements

| Element | Support |
|---------|---------|
| `<div>`, `<section>`, `<article>`, `<header>`, `<footer>`, `<main>` | ✅ Block layout |
| `<p>`, `<blockquote>`, `<pre>`, `<address>` | ✅ Block + margins |
| `<h1>` – `<h6>` | ✅ Headings with sizing |
| `<span>`, `<a>`, `<strong>`, `<b>`, `<em>`, `<i>`, `<u>`, `<s>`, `<del>` | ✅ Inline styling |
| `<table>`, `<tr>`, `<td>`, `<th>`, `<thead>`, `<tbody>`, `<tfoot>` | ✅ Table layout (colspan, rowspan) |
| `<ul>`, `<ol>`, `<li>` | ✅ Lists with markers |
| `<img>` | ✅ Images (base64/file/URL) |
| `<svg>` | ✅ Basic SVG shapes |
| `<br>` | ✅ Line breaks |
| `<hr>` | ✅ Horizontal rules |
| `<code>`, `<pre>` | ✅ Monospace / preformatted |
| `<font>` | ✅ Legacy font styling |
| `<style>` | ✅ Embedded stylesheets |
| `<link rel="stylesheet">` | ✅ External stylesheets |

## Supported CSS Units

| Unit | Description |
|------|-------------|
| `px` | Pixels (0.75pt at 96dpi) |
| `pt` | Points (1/72 inch) |
| `em` | Relative to element font size |
| `rem` | Relative to root font size (12pt) |
| `%` | Percentage of container |
| `cm` | Centimeters |
| `mm` | Millimeters |
| `in` | Inches |

## Comparison with dompdf

| dompdf Feature | go-htmlpdf | Status |
|---|---|---|
| CSS 2.1 + some CSS3 | CSS 2.1 subset (box model, typography, table, colors) | ✅ |
| @import | Import from file or HTTP | ✅ |
| @media | print and all | ✅ |
| @page rules | size and margin | ✅ |
| HTML 4.0 presentational attributes | align, bgcolor, border, cellpadding, width, font, etc. | ✅ |
| External stylesheets | Local and HTTP | ✅ |
| Complex tables (colspan, rowspan) | Including cell styling and pagination | ✅ |
| Image support (PNG, JPEG, GIF) | Base64, file, HTTP | ✅ |
| No external PDF dependency | gofpdf (pure Go) | ✅ |
| Inline PHP support | Go template engine | ✅ |
| Basic SVG support | Shapes, path, text | ✅ |

## Examples

The `example/` directory contains ready-to-use examples:

| File | Description |
|------|-------------|
| `showcase.html` | Full feature showcase demonstrating all capabilities |
| `invoice.html` | Professional invoice with itemized billing |
| `report.html` | Monthly business report with tables and metrics |
| `certificate.html` | Landscape certificate with decorative borders |

Run all examples:

```bash
cd example
go run main.go
```

## Troubleshooting

**Characters appear as boxes or are missing**

Built-in fonts (Helvetica, Times, Courier) only support Windows-1252 encoding. For Unicode characters (CJK, Cyrillic, Arabic), register a TTF font that contains the required glyphs:

```go
converter.RegisterFont("NotoSans", "normal", "./fonts/NotoSans-Regular.ttf")
```

**Images not loading from URLs**

Ensure `EnableImages: true` is set in options. HTTP images require network access at conversion time. For offline use, embed images as base64 data URIs.

**Tables overflow the page**

Set explicit `width` on table cells using CSS or the `width` HTML attribute. The library respects percentage and absolute widths on `<td>` and `<th>` elements.

**Page breaks in the wrong place**

Use `page-break-before: always` or `page-break-after: always` on block elements. Table rows that would cross a page boundary are handled automatically.

**External CSS not loading**

Set `BaseURL` (for HTTP) or `BasePath` (for local files) in options so relative URLs can be resolved.

## Limitations

- No JavaScript support
- CSS Flexbox/Grid not supported (rendered as block)
- Google Fonts / web fonts not supported (use local TTF files)
- Float layout is limited
- No per-page headers/footers (planned)
- Complex selectors (`:nth-child`, attribute selectors) not yet supported
- BMP image format not supported
- SVG `<path>` with bezier curves is approximated as straight lines
- No CSS `text-indent`, `letter-spacing`, `word-spacing`

## Roadmap

- [ ] CSS Flexbox basic layout
- [ ] Per-page headers and footers
- [ ] Attribute selectors (`[type="text"]`)
- [ ] Hyphenation support
- [ ] Link annotations (clickable URLs in PDF)
- [ ] Table of Contents generation
- [ ] Better float layout
- [ ] CSS variables (`--custom-property`)
- [ ] `:nth-child` pseudo-class
- [ ] BMP image support
- [ ] PDF/A compliance

## Dependencies

- [`golang.org/x/net/html`](https://pkg.go.dev/golang.org/x/net/html) — HTML parser
- [`github.com/jung-kurt/gofpdf`](https://github.com/jung-kurt/gofpdf) — PDF generation (pure Go)

No external binaries, CGo, or runtime internet access required (unless loading images/CSS from URLs).

## Contributing

1. Fork the repository
2. Create a feature branch (`git checkout -b feature/my-feature`)
3. Commit your changes (`git commit -m 'Add feature X'`)
4. Push the branch (`git push origin feature/my-feature`)
5. Open a Pull Request

## License

MIT
