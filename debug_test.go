package htmlpdf

import (
"bytes"
"fmt"
"strings"
"testing"

"github.com/zlfzx/htmlpdf/layout"
"github.com/zlfzx/htmlpdf/parser"
"github.com/zlfzx/htmlpdf/style"
"github.com/zlfzx/htmlpdf/font"
"github.com/zlfzx/htmlpdf/image"
)

func TestDebugPaymentLayout(t *testing.T) {
	html := `<html><body><p><strong>Payment Information:</strong></p><p>Next paragraph</p></body></html>`
	
	doc, _ := parser.ParseHTML(strings.NewReader(html))
	sheets := parser.ExtractStyles(doc)
	styledTree := style.ComputeStyles(doc, sheets, style.Config{
DefaultFontFamily: "Helvetica",
DefaultFontSize:   10,
})

	fm := font.NewManager("Helvetica")
	imgLoader := image.NewLoader("", "", 96, false)

	layoutTree := layout.BuildLayoutTree(styledTree, layout.Config{
ContainerWidth:  495,
ContainerHeight: 720,
FontManager:     fm,
ImageLoader:     imgLoader,
})

	// Print all text boxes
	var printBoxes func(box *layout.Box, depth int)
	printBoxes = func(box *layout.Box, depth int) {
		indent := strings.Repeat("  ", depth)
		if box.Type == layout.TextBox {
			fmt.Printf("%sTEXT: %q at (%.1f, %.1f) w=%.1f h=%.1f\n", indent, box.Text, box.X, box.Y, box.Width, box.Height)
		} else {
			typeName := fmt.Sprintf("Box[%d]", box.Type)
			fmt.Printf("%s%s at (%.1f, %.1f) w=%.1f h=%.1f\n", indent, typeName, box.X, box.Y, box.Width, box.Height)
		}
		for _, child := range box.Children {
			printBoxes(child, depth+1)
		}
	}
	printBoxes(layoutTree, 0)

	// Also test full conversion
	converter := New(Options{
PageSize: A4,
Margin: Margin{Top: 40, Right: 50, Bottom: 40, Left: 50},
DefaultFontFamily: "Helvetica",
DefaultFontSize: 10,
EnableImages: true,
})
	var buf bytes.Buffer
	converter.ConvertString(html, &buf)
	t.Logf("PDF size: %d bytes", buf.Len())
}
