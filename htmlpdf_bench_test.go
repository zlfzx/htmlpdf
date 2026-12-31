package htmlpdf

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

func BenchmarkConvert_SimpleHTML(b *testing.B) {
	html := `<html><body><h1>Hello</h1><p>World</p></body></html>`
	converter := NewDefault()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var buf bytes.Buffer
		converter.ConvertString(html, &buf)
	}
}

func BenchmarkConvert_WithCSS(b *testing.B) {
	html := `<html><head><style>
		body { font-size: 12pt; color: #333; }
		h1 { color: blue; border-bottom: 2px solid blue; }
		p { margin-bottom: 10px; }
		.box { border: 1px solid #ddd; padding: 10px; background-color: #f8f8f8; }
	</style></head><body>
		<h1>Title</h1>
		<div class="box"><p>Content</p></div>
		<p>Paragraph one</p>
		<p>Paragraph two</p>
	</body></html>`

	converter := NewDefault()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var buf bytes.Buffer
		converter.ConvertString(html, &buf)
	}
}

func BenchmarkConvert_Table(b *testing.B) {
	html := `<html><body><table>
		<tr><th>Col1</th><th>Col2</th><th>Col3</th></tr>
		<tr><td>A</td><td>B</td><td>C</td></tr>
		<tr><td>D</td><td>E</td><td>F</td></tr>
		<tr><td>G</td><td>H</td><td>I</td></tr>
		<tr><td>J</td><td>K</td><td>L</td></tr>
	</table></body></html>`

	converter := NewDefault()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var buf bytes.Buffer
		converter.ConvertString(html, &buf)
	}
}

func BenchmarkConvert_LargeDocument(b *testing.B) {
	var sb strings.Builder
	sb.WriteString("<html><head><style>body{font-size:11pt} p{margin:5px 0} .box{border:1px solid #ccc;padding:10px}</style></head><body>")
	for i := 0; i < 50; i++ {
		sb.WriteString("<div class='box'><p>Paragraph with some longer text content that will wrap across multiple lines in the PDF output document.</p></div>")
	}
	sb.WriteString("</body></html>")
	html := sb.String()

	converter := NewDefault()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var buf bytes.Buffer
		converter.ConvertString(html, &buf)
	}
}

// benchPNG returns a 200x60 PNG data URI, similar to a company logo.
func benchPNG(b *testing.B) string {
	b.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 200, 60))
	for y := 0; y < 60; y++ {
		for x := 0; x < 200; x++ {
			// Deterministic noise so the PNG does not compress to nothing.
			n := uint32(x*7919+y*104729) * 2654435761
			img.Set(x, y, color.RGBA{uint8(n >> 24), uint8(n >> 16), uint8(n >> 8), 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		b.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// A logo repeated on every page: measures image de-duplication.
func BenchmarkConvert_RepeatedImage(b *testing.B) {
	logo := benchPNG(b)
	var sb strings.Builder
	for i := 0; i < 20; i++ {
		sb.WriteString(`<div style="page-break-after: always"><img src="` + logo + `"><p>Page content</p></div>`)
	}
	html := sb.String()
	converter := NewDefault()
	var size int
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var buf bytes.Buffer
		converter.ConvertString(html, &buf)
		size = buf.Len()
	}
	b.ReportMetric(float64(size), "pdf-bytes")
}

// A long list and a large table: measures per-item layout cost.
func BenchmarkConvert_LongListAndTable(b *testing.B) {
	var sb strings.Builder
	sb.WriteString("<ol>")
	for i := 0; i < 2000; i++ {
		sb.WriteString("<li>Item text</li>")
	}
	sb.WriteString("</ol><table>")
	for i := 0; i < 1000; i++ {
		sb.WriteString("<tr><td>Name of the product</td><td>Some description here</td><td>12.50</td></tr>")
	}
	sb.WriteString("</table>")
	html := sb.String()
	converter := NewDefault()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var buf bytes.Buffer
		converter.ConvertString(html, &buf)
	}
}

// Prose with page breaks: measures text layout, pagination and PDF size.
func BenchmarkConvert_Prose(b *testing.B) {
	para := strings.Repeat("Lorem ipsum dolor sit amet, consectetur adipiscing elit, sed do eiusmod tempor. ", 6)
	var sb strings.Builder
	for i := 0; i < 300; i++ {
		sb.WriteString("<p>" + para + "</p>")
		if i%30 == 29 {
			sb.WriteString(`<div style="page-break-after: always"></div>`)
		}
	}
	html := sb.String()
	converter := NewDefault()
	var size int
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var buf bytes.Buffer
		converter.ConvertString(html, &buf)
		size = buf.Len()
	}
	b.ReportMetric(float64(size), "pdf-bytes")
}

// Many conversions in parallel on one Converter: measures lock contention.
func BenchmarkConvert_Parallel(b *testing.B) {
	html := strings.Repeat("<p>Lorem ipsum dolor sit amet consectetur adipiscing elit sed do eiusmod</p>", 100)
	converter := NewDefault()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			var buf bytes.Buffer
			converter.ConvertString(html, &buf)
		}
	})
}
