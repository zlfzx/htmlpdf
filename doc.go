/*
Package htmlpdf converts HTML+CSS documents to PDF without a headless browser.

It works similarly to dompdf in PHP — parsing HTML/CSS, computing styles,
performing layout, and rendering directly to PDF.

# Quick Start

	converter := htmlpdf.NewDefault()
	f, _ := os.Create("output.pdf")
	defer f.Close()
	converter.ConvertString(html, f)

# Custom Options

	converter := htmlpdf.New(htmlpdf.Options{
	    PageSize:          htmlpdf.A4,
	    Orientation:       htmlpdf.Portrait,
	    Margin:            htmlpdf.Margin{Top: 50, Right: 50, Bottom: 50, Left: 50},
	    DefaultFontFamily: "Helvetica",
	    DefaultFontSize:   12,
	    DPI:               96,
	    EnableImages:      true,
	    BaseURL:           "https://example.com/",
	    BasePath:          "./assets",
	    Title:             "My Document",
	})

# Document Metadata

Options.Title, Options.Author and Options.Subject are written to the PDF
Info dictionary (non-ASCII values as UTF-16BE). Empty values are omitted.

# Custom Fonts

Register TTF fonts for full Unicode support:

	converter := htmlpdf.NewDefault()
	converter.RegisterFont("MyFont", "normal", "/path/to/font.ttf")
	converter.RegisterFont("MyFont", "bold", "/path/to/font-bold.ttf")

Then use in CSS:

	body { font-family: MyFont; }

# Templates

Use Go templates for dynamic content:

	tmpl, _ := htmlpdf.NewTemplate(converter, "invoice", htmlTemplate)
	tmpl.RenderToFile(data, "output.pdf")

# Conversion Methods

	// File to file
	converter.ConvertFile("input.html", "output.pdf")

	// String to writer
	converter.ConvertString(html, writer)

	// String to file
	converter.ConvertStringToFile(html, "output.pdf")

	// String to bytes
	bytes, err := converter.ConvertToBytes(html)

# Supported CSS

The library supports a practical subset of CSS suitable for document generation:

  - Box model: margin, padding, border, width, height
  - Typography: font-family, font-size, font-weight, font-style, line-height, text-align, text-decoration
  - Colors: color, background-color (named colors, hex, rgb/rgba)
  - Display: block, inline, inline-block, table, table-row, table-cell, list-item, none
  - Selectors: tag, .class, #id, descendant, child (>), pseudo-classes (:first-child, :last-child)
  - Units: px, pt, em, rem, %, cm, mm, in
  - Page control: page-break-before, page-break-after, page-break-inside
  - At-rules: @import, @media (print/all), @page (size, margin)

# External Stylesheets

Load CSS from external sources:

	<link rel="stylesheet" href="styles.css" />
	<link rel="stylesheet" href="https://example.com/theme.css" />

Or use @import in CSS:

	@import "base.css";
	@import url("https://example.com/typography.css");

# Images

Supports base64 data URIs, local file paths, and HTTP URLs:

	<img src="data:image/png;base64,..." />
	<img src="logo.png" />
	<img src="https://example.com/image.jpg" style="width: 200px;" />

# SVG

Basic inline SVG rendering is supported:

	<svg width="200" height="100">
	    <rect x="10" y="10" width="80" height="80" fill="blue"/>
	    <circle cx="150" cy="50" r="30" fill="red"/>
	</svg>
*/
package htmlpdf
