// Package parser handles HTML and CSS parsing.
package parser

import (
	"io"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Document represents a parsed HTML document tree.
type Document struct {
	Root *Element
}

// Element represents an HTML element node.
type Element struct {
	Tag        string
	Attributes map[string]string
	Children   []*Node
	Parent     *Element
}

// NodeType indicates what kind of content a node contains.
type NodeType int

const (
	ElementNode NodeType = iota
	TextNode
)

// Node represents a node in the document tree — either an element or text.
type Node struct {
	Type    NodeType
	Element *Element
	Text    string
}

// ParseHTML parses an HTML document from reader and returns a simplified document tree.
func ParseHTML(r io.Reader) (*Document, error) {
	doc, err := html.Parse(r)
	if err != nil {
		return nil, err
	}

	root := buildTree(doc)
	return &Document{Root: root}, nil
}

// buildTree recursively converts the html.Node tree to our Element tree.
func buildTree(n *html.Node) *Element {
	// Find the root element
	if n.Type == html.DocumentNode {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode {
				return convertElement(c, nil)
			}
		}
		// If no element node found, wrap everything in a virtual root
		root := &Element{Tag: "html", Attributes: make(map[string]string)}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			addChildren(root, c)
		}
		return root
	}

	return convertElement(n, nil)
}

// convertElement recursively converts an html.Node element to our Element type.
func convertElement(n *html.Node, parent *Element) *Element {
	elem := &Element{
		Tag:        n.Data,
		Attributes: make(map[string]string),
		Parent:     parent,
	}

	// Copy attributes
	for _, attr := range n.Attr {
		elem.Attributes[attr.Key] = attr.Val
	}

	// Process children
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		addChildren(elem, c)
	}

	return elem
}

// addChildren adds child nodes to the given parent element.
func addChildren(parent *Element, c *html.Node) {
	switch c.Type {
	case html.ElementNode:
		child := convertElement(c, parent)
		parent.Children = append(parent.Children, &Node{
			Type:    ElementNode,
			Element: child,
		})
	case html.TextNode:
		text := c.Data
		// Skip empty text nodes
		if strings.TrimSpace(text) != "" {
			parent.Children = append(parent.Children, &Node{
				Type: TextNode,
				Text: text,
			})
		}
	}
}

// ExtractStyles extracts all CSS from the document (style elements, link elements, and inline styles).
func ExtractStyles(doc *Document) []Stylesheet {
	return ExtractStylesWithLoader(doc, nil, "")
}

// StylesheetLoader is a function type that loads a stylesheet from a URL or path.
type StylesheetLoader func(url string) (string, error)

// ExtractStylesWithLoader extracts all CSS from the document, using a loader for external stylesheets.
func ExtractStylesWithLoader(doc *Document, loader StylesheetLoader, baseURL string) []Stylesheet {
	var sheets []Stylesheet
	state := &importState{visited: make(map[string]bool)}

	// Walk the tree looking for <link> and <style> elements
	walkElement(doc.Root, func(el *Element) {
		if el.Tag == "link" {
			rel := strings.ToLower(el.Attributes["rel"])
			href := el.Attributes["href"]
			if rel == "stylesheet" && href != "" && loader != nil {
				resolvedURL := resolveURL(baseURL, href)
				state.visited[resolvedURL] = true
				css, err := loader(resolvedURL)
				if err == nil && css != "" {
					sheet := ParseCSS(css)
					// Process @imports recursively
					sheets = append(sheets, resolveImports(sheet, loader, resolvedURL, 0, state)...)
					sheets = append(sheets, sheet)
				}
			}
		} else if el.Tag == "style" {
			// Collect text content of the style element
			var cssText strings.Builder
			for _, child := range el.Children {
				if child.Type == TextNode {
					cssText.WriteString(child.Text)
				}
			}
			if css := cssText.String(); css != "" {
				sheet := ParseCSS(css)
				// Process @imports
				if loader != nil {
					sheets = append(sheets, resolveImports(sheet, loader, baseURL, 0, state)...)
				}
				sheets = append(sheets, sheet)
			}
		}
	})

	return sheets
}

const (
	// maxImportDepth bounds @import nesting.
	maxImportDepth = 10
	// maxImports bounds the total number of @import loads per document.
	maxImports = 100
)

// importState tracks @import loading across a whole document so that cyclic
// or exploding imports cannot recurse forever.
type importState struct {
	visited map[string]bool
	loads   int
}

// resolveImports loads all @import stylesheets recursively. Already-loaded
// URLs are skipped, and nesting depth and total loads are bounded.
func resolveImports(sheet Stylesheet, loader StylesheetLoader, baseURL string, depth int, state *importState) []Stylesheet {
	if depth >= maxImportDepth {
		return nil
	}
	var imported []Stylesheet
	for _, importURL := range sheet.Imports {
		resolvedURL := resolveURL(baseURL, importURL)
		if state.visited[resolvedURL] || state.loads >= maxImports {
			continue
		}
		state.visited[resolvedURL] = true
		state.loads++
		css, err := loader(resolvedURL)
		if err != nil || css == "" {
			continue
		}
		importedSheet := ParseCSS(css)
		imported = append(imported, resolveImports(importedSheet, loader, resolvedURL, depth+1, state)...)
		imported = append(imported, importedSheet)
	}
	return imported
}

// resolveURL resolves a relative URL against a base URL.
func resolveURL(base, relative string) string {
	if relative == "" {
		return base
	}
	// If relative is already absolute, return as-is
	if strings.HasPrefix(relative, "http://") || strings.HasPrefix(relative, "https://") || strings.HasPrefix(relative, "/") {
		return relative
	}
	// Simple resolution: join base directory with relative path
	if base == "" {
		return relative
	}
	// Remove filename from base to get directory
	lastSlash := strings.LastIndex(base, "/")
	if lastSlash >= 0 {
		return base[:lastSlash+1] + relative
	}
	return relative
}

// walkElement recursively walks the element tree calling fn on each element.
func walkElement(el *Element, fn func(*Element)) {
	if el == nil {
		return
	}
	fn(el)
	for _, child := range el.Children {
		if child.Type == ElementNode {
			walkElement(child.Element, fn)
		}
	}
}

// FindBody finds the <body> element in the document tree.
func FindBody(doc *Document) *Element {
	var body *Element
	walkElement(doc.Root, func(el *Element) {
		if el.Tag == "body" && body == nil {
			body = el
		}
	})
	if body == nil {
		return doc.Root
	}
	return body
}

// GetID returns the id attribute of an element, or empty string.
func (e *Element) GetID() string {
	return e.Attributes["id"]
}

// GetClasses returns the list of CSS classes on an element.
func (e *Element) GetClasses() []string {
	class := e.Attributes["class"]
	if class == "" {
		return nil
	}
	return strings.Fields(class)
}

// GetInlineStyle returns the inline style attribute value, including
// styles derived from presentational HTML attributes.
func (e *Element) GetInlineStyle() string {
	inlineStyle := e.Attributes["style"]

	// Convert HTML presentational attributes to CSS declarations.
	// These have lower priority than real inline styles (appended first).
	presStyle := e.presentationalStyle()
	if presStyle != "" {
		if inlineStyle != "" {
			// Inline style overrides presentational attributes
			return presStyle + "; " + inlineStyle
		}
		return presStyle
	}
	return inlineStyle
}

// StyleAttribute returns the value of the style attribute only.
func (e *Element) StyleAttribute() string {
	return e.Attributes["style"]
}

// PresentationalStyle returns CSS declarations derived from HTML
// presentational attributes (align, bgcolor, width, cellpadding, ...).
// Per CSS 2.1 §6.4.4 these rank below all author style sheets.
func (e *Element) PresentationalStyle() string {
	return e.presentationalStyle()
}

// presentationalStyle converts HTML 4.0 presentational attributes to CSS.
func (e *Element) presentationalStyle() string {
	var decls []string

	// Common attributes
	if v := e.Attributes["align"]; v != "" {
		switch strings.ToLower(v) {
		case "left", "right", "center", "justify":
			decls = append(decls, "text-align: "+strings.ToLower(v))
		}
	}

	if v := e.Attributes["valign"]; v != "" {
		switch strings.ToLower(v) {
		case "top", "middle", "bottom", "baseline":
			decls = append(decls, "vertical-align: "+strings.ToLower(v))
		}
	}

	if v := e.Attributes["bgcolor"]; v != "" {
		if !strings.HasPrefix(v, "#") && len(v) == 6 && isHexString(v) {
			v = "#" + v
		}
		decls = append(decls, "background-color: "+v)
	}

	if v := e.Attributes["color"]; v != "" {
		if !strings.HasPrefix(v, "#") && len(v) == 6 && isHexString(v) {
			v = "#" + v
		}
		decls = append(decls, "color: "+v)
	}

	// Width and height attributes (for table, td, th, img, etc.)
	if v := e.Attributes["width"]; v != "" {
		switch e.Tag {
		case "table", "td", "th", "img", "col", "colgroup":
			if strings.HasSuffix(v, "%") {
				decls = append(decls, "width: "+v)
			} else {
				// Pure number = pixels
				decls = append(decls, "width: "+stripPx(v)+"px")
			}
		}
	}

	if v := e.Attributes["height"]; v != "" {
		switch e.Tag {
		case "table", "td", "th", "img", "tr":
			if strings.HasSuffix(v, "%") {
				decls = append(decls, "height: "+v)
			} else {
				decls = append(decls, "height: "+stripPx(v)+"px")
			}
		}
	}

	// Table-specific attributes
	if e.Tag == "table" {
		if v := e.Attributes["border"]; v != "" {
			decls = append(decls, "border: "+stripPx(v)+"px solid")
		}
		if v := e.Attributes["cellpadding"]; v != "" {
			// cellpadding applies to td/th — handled separately
		}
		if v := e.Attributes["cellspacing"]; v != "" {
			decls = append(decls, "border-spacing: "+stripPx(v)+"px")
		}
	}

	// td/th cellpadding inheritance from parent table
	if e.Tag == "td" || e.Tag == "th" {
		if e.Parent != nil {
			tableEl := findAncestor(e, "table")
			if tableEl != nil {
				if v := tableEl.Attributes["cellpadding"]; v != "" {
					decls = append(decls, "padding: "+stripPx(v)+"px")
				}
				// If table has border attribute, apply border to cells too
				if v := tableEl.Attributes["border"]; v != "" && v != "0" {
					decls = append(decls, "border: 1px solid")
				}
			}
		}
	}

	// Image-specific
	if e.Tag == "img" {
		if v := e.Attributes["hspace"]; v != "" {
			decls = append(decls, "margin-left: "+stripPx(v)+"px")
			decls = append(decls, "margin-right: "+stripPx(v)+"px")
		}
		if v := e.Attributes["vspace"]; v != "" {
			decls = append(decls, "margin-top: "+stripPx(v)+"px")
			decls = append(decls, "margin-bottom: "+stripPx(v)+"px")
		}
	}

	// HR-specific
	if e.Tag == "hr" {
		if v := e.Attributes["size"]; v != "" {
			decls = append(decls, "border-top-width: "+stripPx(v)+"px")
		}
		if _, ok := e.Attributes["noshade"]; ok {
			decls = append(decls, "border-top-style: solid")
		}
	}

	// Font tag
	if e.Tag == "font" {
		if v := e.Attributes["face"]; v != "" {
			decls = append(decls, "font-family: "+v)
		}
		if v := e.Attributes["size"]; v != "" {
			decls = append(decls, "font-size: "+fontSizeFromAttr(v))
		}
		if v := e.Attributes["color"]; v != "" {
			if !strings.HasPrefix(v, "#") && len(v) == 6 && isHexString(v) {
				v = "#" + v
			}
			decls = append(decls, "color: "+v)
		}
	}

	if len(decls) == 0 {
		return ""
	}
	return strings.Join(decls, "; ")
}

// findAncestor walks up the tree to find an ancestor with the given tag.
func findAncestor(el *Element, tag string) *Element {
	current := el.Parent
	for current != nil {
		if current.Tag == tag {
			return current
		}
		current = current.Parent
	}
	return nil
}

// stripPx removes "px" suffix if present, returning just the number.
func stripPx(v string) string {
	v = strings.TrimSpace(v)
	v = strings.TrimSuffix(v, "px")
	return v
}

// isHexString checks if a string is a valid hex color (without #).
func isHexString(s string) bool {
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return len(s) > 0
}

// fontSizeFromAttr converts HTML font size attribute (1-7) to CSS font-size.
func fontSizeFromAttr(size string) string {
	size = strings.TrimSpace(size)
	switch size {
	case "1":
		return "8pt"
	case "2":
		return "10pt"
	case "3":
		return "12pt"
	case "4":
		return "14pt"
	case "5":
		return "18pt"
	case "6":
		return "24pt"
	case "7":
		return "36pt"
	case "+1":
		return "larger"
	case "+2":
		return "x-large"
	case "-1":
		return "smaller"
	case "-2":
		return "x-small"
	default:
		return "12pt"
	}
}

// IsBlock returns true if the element is a block-level element by default.
func (e *Element) IsBlock() bool {
	switch e.Tag {
	case "div", "p", "h1", "h2", "h3", "h4", "h5", "h6",
		"ul", "ol", "li", "table", "tr", "thead", "tbody", "tfoot",
		"section", "article", "nav", "aside", "header", "footer",
		"main", "figure", "figcaption", "blockquote", "pre",
		"form", "fieldset", "hr", "address", "details", "summary":
		return true
	}
	return false
}

// IsInline returns true if the element is an inline element by default.
func (e *Element) IsInline() bool {
	return !e.IsBlock()
}

// IsVoid returns true if the element is a void element (no closing tag).
func (e *Element) IsVoid() bool {
	a := atom.Lookup([]byte(e.Tag))
	switch a {
	case atom.Area, atom.Base, atom.Br, atom.Col, atom.Embed,
		atom.Hr, atom.Img, atom.Input, atom.Link, atom.Meta,
		atom.Param, atom.Source, atom.Track, atom.Wbr:
		return true
	}
	return false
}
