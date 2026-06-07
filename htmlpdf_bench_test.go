package htmlpdf

import (
	"bytes"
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
