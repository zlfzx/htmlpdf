package htmlpdf

import (
	"bytes"
	"strings"
	"testing"
)

func TestConvertString_Basic(t *testing.T) {
	html := `<html><body><p>Hello World</p></body></html>`
	converter := NewDefault()

	var buf bytes.Buffer
	err := converter.ConvertString(html, &buf)
	if err != nil {
		t.Fatalf("ConvertString failed: %v", err)
	}

	// PDF should start with %PDF
	if !bytes.HasPrefix(buf.Bytes(), []byte("%PDF")) {
		t.Error("output does not start with %PDF header")
	}

	// Should have reasonable size
	if buf.Len() < 100 {
		t.Errorf("PDF output too small: %d bytes", buf.Len())
	}
}

func TestConvertString_WithCSS(t *testing.T) {
	html := `<html><head><style>
		body { font-size: 14pt; color: #333; }
		h1 { color: blue; }
		.box { border: 1px solid red; padding: 10px; }
	</style></head><body>
		<h1>Title</h1>
		<div class="box"><p>Content in a box</p></div>
	</body></html>`

	converter := NewDefault()
	var buf bytes.Buffer
	err := converter.ConvertString(html, &buf)
	if err != nil {
		t.Fatalf("ConvertString failed: %v", err)
	}

	if !bytes.HasPrefix(buf.Bytes(), []byte("%PDF")) {
		t.Error("output is not a valid PDF")
	}
}

func TestConvertString_Table(t *testing.T) {
	html := `<html><body>
		<table>
			<tr><th>Name</th><th>Value</th></tr>
			<tr><td>A</td><td>1</td></tr>
			<tr><td>B</td><td>2</td></tr>
		</table>
	</body></html>`

	converter := NewDefault()
	var buf bytes.Buffer
	err := converter.ConvertString(html, &buf)
	if err != nil {
		t.Fatalf("ConvertString with table failed: %v", err)
	}

	if buf.Len() < 100 {
		t.Error("PDF output too small for table content")
	}
}

func TestConvertString_ColspanRowspan(t *testing.T) {
	html := `<html><body>
		<table border="1">
			<tr><th colspan="2">Header</th></tr>
			<tr><td rowspan="2">Left</td><td>Right 1</td></tr>
			<tr><td>Right 2</td></tr>
		</table>
	</body></html>`

	converter := NewDefault()
	var buf bytes.Buffer
	err := converter.ConvertString(html, &buf)
	if err != nil {
		t.Fatalf("ConvertString with colspan/rowspan failed: %v", err)
	}
}

func TestConvertString_Lists(t *testing.T) {
	html := `<html><body>
		<ul><li>Item 1</li><li>Item 2</li><li>Item 3</li></ul>
		<ol><li>First</li><li>Second</li></ol>
	</body></html>`

	converter := NewDefault()
	var buf bytes.Buffer
	err := converter.ConvertString(html, &buf)
	if err != nil {
		t.Fatalf("ConvertString with lists failed: %v", err)
	}
}

func TestConvertString_PageBreak(t *testing.T) {
	html := `<html><body>
		<p>Page 1 content</p>
		<div style="page-break-before: always;"></div>
		<p>Page 2 content</p>
	</body></html>`

	converter := NewDefault()
	var buf bytes.Buffer
	err := converter.ConvertString(html, &buf)
	if err != nil {
		t.Fatalf("ConvertString with page break failed: %v", err)
	}

	// Should produce a multi-page PDF (look for multiple Page objects)
	content := buf.String()
	pageCount := strings.Count(content, "/Type /Page\n")
	if pageCount < 2 {
		t.Errorf("expected at least 2 pages, found %d page markers", pageCount)
	}
}

func TestConvertString_InlineSVG(t *testing.T) {
	html := `<html><body>
		<svg width="100" height="100">
			<rect x="10" y="10" width="80" height="80" fill="blue"/>
			<circle cx="50" cy="50" r="20" fill="red"/>
		</svg>
	</body></html>`

	converter := NewDefault()
	var buf bytes.Buffer
	err := converter.ConvertString(html, &buf)
	if err != nil {
		t.Fatalf("ConvertString with SVG failed: %v", err)
	}
}

func TestConvertString_Base64Image(t *testing.T) {
	// 1x1 red pixel PNG
	html := `<html><body>
		<img src="data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8/5+hHgAHggJ/PchI7wAAAABJRU5ErkJggg==" style="width: 50px; height: 50px;" />
	</body></html>`

	converter := New(Options{
		PageSize:     A4,
		EnableImages: true,
		DPI:          96,
	})
	var buf bytes.Buffer
	err := converter.ConvertString(html, &buf)
	if err != nil {
		t.Fatalf("ConvertString with base64 image failed: %v", err)
	}
}

func TestConvertString_AtPageRule(t *testing.T) {
	html := `<html><head><style>
		@page { margin: 1cm; }
		body { font-size: 12pt; }
	</style></head><body><p>Hello</p></body></html>`

	converter := NewDefault()
	var buf bytes.Buffer
	err := converter.ConvertString(html, &buf)
	if err != nil {
		t.Fatalf("ConvertString with @page failed: %v", err)
	}
}

func TestConvertString_AtMediaPrint(t *testing.T) {
	html := `<html><head><style>
		@media print { .no-print { display: none; } }
		p { color: black; }
	</style></head><body>
		<p>Visible</p>
		<p class="no-print">Hidden in print</p>
	</body></html>`

	converter := NewDefault()
	var buf bytes.Buffer
	err := converter.ConvertString(html, &buf)
	if err != nil {
		t.Fatalf("ConvertString with @media print failed: %v", err)
	}
}

func TestConvertString_EmptyHTML(t *testing.T) {
	converter := NewDefault()
	var buf bytes.Buffer
	err := converter.ConvertString("", &buf)
	if err != nil {
		t.Fatalf("ConvertString with empty HTML failed: %v", err)
	}
	// Should still produce valid PDF
	if !bytes.HasPrefix(buf.Bytes(), []byte("%PDF")) {
		t.Error("empty HTML did not produce valid PDF")
	}
}

func TestConvertString_UnicodeText(t *testing.T) {
	// em dash and other cp1252 characters
	html := `<html><body><p>Hello — World – "quotes"</p></body></html>`
	converter := NewDefault()
	var buf bytes.Buffer
	err := converter.ConvertString(html, &buf)
	if err != nil {
		t.Fatalf("ConvertString with unicode text failed: %v", err)
	}
}

func TestConvertString_HTMLAttributes(t *testing.T) {
	html := `<html><body>
		<table border="1" cellpadding="5" cellspacing="0">
			<tr><td align="center" bgcolor="#f00" width="50%">Red</td><td>Normal</td></tr>
		</table>
		<font face="Times" size="5" color="blue">Big blue text</font>
	</body></html>`

	converter := NewDefault()
	var buf bytes.Buffer
	err := converter.ConvertString(html, &buf)
	if err != nil {
		t.Fatalf("ConvertString with HTML attributes failed: %v", err)
	}
}

func TestConvertToBytes(t *testing.T) {
	html := `<html><body><p>Test</p></body></html>`
	converter := NewDefault()

	data, err := converter.ConvertToBytes(html)
	if err != nil {
		t.Fatalf("ConvertToBytes failed: %v", err)
	}
	if len(data) < 100 {
		t.Error("ConvertToBytes produced too small output")
	}
	if !bytes.HasPrefix(data, []byte("%PDF")) {
		t.Error("ConvertToBytes did not produce valid PDF")
	}
}

func TestNew_Options(t *testing.T) {
	converter := New(Options{
		PageSize:          Letter,
		Orientation:       Landscape,
		Margin:            Margin{Top: 30, Right: 30, Bottom: 30, Left: 30},
		DefaultFontFamily: "Times",
		DefaultFontSize:   14,
		DPI:               150,
		EnableImages:      false,
		Title:             "Test Doc",
	})

	if converter == nil {
		t.Fatal("New returned nil")
	}
	if converter.opts.PageSize != Letter {
		t.Error("page size not set correctly")
	}
	if converter.opts.Orientation != Landscape {
		t.Error("orientation not set correctly")
	}
	if converter.opts.DefaultFontSize != 14 {
		t.Error("font size not set correctly")
	}
}

func TestConvertString_DocumentMetadata(t *testing.T) {
	opts := DefaultOptions()
	opts.Title = "Quarterly Report (Q4) \\ Final"
	opts.Author = "John Doe"
	opts.Subject = "Generated Report"

	data, err := New(opts).ConvertToBytes("<html><body><p>Test</p></body></html>")
	if err != nil {
		t.Fatalf("ConvertToBytes failed: %v", err)
	}

	// ASCII values are written as literal strings; ( ) \ are escaped.
	for _, want := range []string{
		"/Title (Quarterly Report \\(Q4\\) \\\\ Final)",
		"/Author (John Doe)",
		"/Subject (Generated Report)",
	} {
		if !bytes.Contains(data, []byte(want)) {
			t.Errorf("PDF Info dictionary lacks %q", want)
		}
	}
}

func TestConvertString_DocumentMetadataUTF8(t *testing.T) {
	opts := DefaultOptions()
	opts.Title = "Rapport annuel : été"

	data, err := New(opts).ConvertToBytes("<html><body><p>Test</p></body></html>")
	if err != nil {
		t.Fatalf("ConvertToBytes failed: %v", err)
	}

	// Non-ASCII values are stored as UTF-16BE with a BOM (PDF 1.7 §7.9.2.2).
	if !bytes.Contains(data, []byte("/Title (\xfe\xff\x00R\x00a\x00p\x00p\x00o\x00r\x00t")) {
		t.Error("PDF Info dictionary lacks the UTF-16BE encoded title")
	}
}

func TestConvertString_NoDocumentMetadata(t *testing.T) {
	data, err := NewDefault().ConvertToBytes("<html><body><p>Test</p></body></html>")
	if err != nil {
		t.Fatalf("ConvertToBytes failed: %v", err)
	}
	for _, key := range []string{"/Title", "/Author", "/Subject"} {
		if bytes.Contains(data, []byte(key+" (")) {
			t.Errorf("PDF Info dictionary has %s although none was set", key)
		}
	}
}

func TestConvertString_LargeDocument(t *testing.T) {
	// Generate a large HTML document with many paragraphs
	var sb strings.Builder
	sb.WriteString("<html><body>")
	for i := 0; i < 100; i++ {
		sb.WriteString("<p>This is paragraph number ")
		sb.WriteString(strings.Repeat("word ", 20))
		sb.WriteString("</p>")
	}
	sb.WriteString("</body></html>")

	converter := NewDefault()
	var buf bytes.Buffer
	err := converter.ConvertString(sb.String(), &buf)
	if err != nil {
		t.Fatalf("ConvertString with large document failed: %v", err)
	}

	// Should produce multiple pages
	content := buf.String()
	pageCount := strings.Count(content, "/Type /Page\n")
	if pageCount < 2 {
		t.Errorf("large document should have multiple pages, got %d", pageCount)
	}
}
