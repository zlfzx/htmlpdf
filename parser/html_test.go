package parser

import (
	"strings"
	"testing"
)

func TestParseHTML_BasicDocument(t *testing.T) {
	html := `<html><head></head><body><p>Hello</p></body></html>`
	doc, err := ParseHTML(strings.NewReader(html))
	if err != nil {
		t.Fatalf("ParseHTML failed: %v", err)
	}
	if doc.Root == nil {
		t.Fatal("Root is nil")
	}
	if doc.Root.Tag != "html" {
		t.Errorf("expected root tag 'html', got %q", doc.Root.Tag)
	}
}

func TestParseHTML_FindBody(t *testing.T) {
	html := `<html><head><title>Test</title></head><body><div>Content</div></body></html>`
	doc, _ := ParseHTML(strings.NewReader(html))
	body := FindBody(doc)

	if body == nil {
		t.Fatal("FindBody returned nil")
	}
	if body.Tag != "body" {
		t.Errorf("expected body tag, got %q", body.Tag)
	}
}

func TestParseHTML_Attributes(t *testing.T) {
	html := `<html><body><div id="main" class="container wide" style="color: red;"></div></body></html>`
	doc, _ := ParseHTML(strings.NewReader(html))
	body := FindBody(doc)

	if len(body.Children) == 0 {
		t.Fatal("body has no children")
	}

	div := body.Children[0].Element
	if div.GetID() != "main" {
		t.Errorf("expected id 'main', got %q", div.GetID())
	}

	classes := div.GetClasses()
	if len(classes) != 2 || classes[0] != "container" || classes[1] != "wide" {
		t.Errorf("unexpected classes: %v", classes)
	}

	if div.GetInlineStyle() == "" {
		t.Error("expected inline style to not be empty")
	}
}

func TestParseHTML_TextNodes(t *testing.T) {
	html := `<html><body><p>Hello <strong>World</strong></p></body></html>`
	doc, _ := ParseHTML(strings.NewReader(html))
	body := FindBody(doc)

	p := body.Children[0].Element
	if p.Tag != "p" {
		t.Fatalf("expected p tag, got %q", p.Tag)
	}

	// Should have text "Hello " and element <strong>
	if len(p.Children) < 2 {
		t.Fatalf("expected at least 2 children, got %d", len(p.Children))
	}

	if p.Children[0].Type != TextNode {
		t.Error("expected first child to be text node")
	}
	if !strings.Contains(p.Children[0].Text, "Hello") {
		t.Errorf("expected text containing 'Hello', got %q", p.Children[0].Text)
	}
}

func TestParseHTML_PresentationalAttributes(t *testing.T) {
	html := `<html><body><table border="1" cellpadding="5"><tr><td align="center" bgcolor="#ff0000">Hi</td></tr></table></body></html>`
	doc, _ := ParseHTML(strings.NewReader(html))
	body := FindBody(doc)

	table := body.Children[0].Element
	if table.Tag != "table" {
		t.Fatalf("expected table, got %q", table.Tag)
	}

	// Table should have presentational style from border attribute
	style := table.GetInlineStyle()
	if !strings.Contains(style, "border") {
		t.Errorf("expected border in inline style, got %q", style)
	}

	// Find the td — browser inserts implicit <tbody>, so navigate accordingly
	var td *Element
	walkElement(table, func(el *Element) {
		if el.Tag == "td" && td == nil {
			td = el
		}
	})

	if td == nil {
		t.Fatal("could not find <td> element")
	}

	tdStyle := td.GetInlineStyle()

	if !strings.Contains(tdStyle, "text-align: center") {
		t.Errorf("expected text-align in td style, got %q", tdStyle)
	}
	if !strings.Contains(tdStyle, "background-color: #ff0000") {
		t.Errorf("expected background-color in td style, got %q", tdStyle)
	}
	if !strings.Contains(tdStyle, "padding: 5px") {
		t.Errorf("expected padding from cellpadding in td style, got %q", tdStyle)
	}
}

func TestExtractStyles(t *testing.T) {
	html := `<html><head><style>p { color: red; } .big { font-size: 20px; }</style></head><body><p>Test</p></body></html>`
	doc, _ := ParseHTML(strings.NewReader(html))
	sheets := ExtractStyles(doc)

	if len(sheets) != 1 {
		t.Fatalf("expected 1 stylesheet, got %d", len(sheets))
	}
	if len(sheets[0].Rules) != 2 {
		t.Fatalf("expected 2 rules, got %d", len(sheets[0].Rules))
	}
}
