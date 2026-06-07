package parser

import (
	"strconv"
	"strings"
	"unicode"
)

// Stylesheet represents a parsed CSS stylesheet.
type Stylesheet struct {
	Rules     []Rule
	Imports   []string   // URLs from @import rules
	PageRules []PageRule // @page rules
}

// PageRule represents declarations from a @page rule.
type PageRule struct {
	Declarations []Declaration
}

// Rule represents a CSS rule (selector + declarations).
type Rule struct {
	Selectors    []Selector
	Declarations []Declaration
}

// Selector represents a CSS selector.
type Selector struct {
	// Raw selector text
	Text string
	// Parsed components
	Parts []SelectorPart
	// Specificity (a, b, c)
	Specificity [3]int
}

// SelectorPart represents one part of a compound selector.
type SelectorPart struct {
	Type  SelectorPartType
	Value string
}

// SelectorPartType identifies the kind of selector component.
type SelectorPartType int

const (
	SelectorTag SelectorPartType = iota
	SelectorClass
	SelectorID
	SelectorPseudo
	SelectorCombinatorDescendant
	SelectorCombinatorChild
)

// Declaration represents a single CSS property: value pair.
type Declaration struct {
	Property  string
	Value     string
	Important bool
}

// ParseCSS parses a CSS string into a Stylesheet.
func ParseCSS(css string) Stylesheet {
	p := &cssParser{input: css, pos: 0}
	return p.parseStylesheet()
}

// ParseInlineStyle parses an inline style attribute value.
func ParseInlineStyle(style string) []Declaration {
	p := &cssParser{input: style, pos: 0}
	return p.parseDeclarations()
}

type cssParser struct {
	input string
	pos   int
}

func (p *cssParser) parseStylesheet() Stylesheet {
	var sheet Stylesheet
	p.skipWhitespaceAndComments()

	for p.pos < len(p.input) {
		// Check for @-rules
		if p.pos < len(p.input) && p.input[p.pos] == '@' {
			atRule := p.parseAtRule()
			if atRule != nil {
				switch ar := atRule.(type) {
				case *importRule:
					sheet.Imports = append(sheet.Imports, ar.url)
				case *PageRule:
					sheet.PageRules = append(sheet.PageRules, *ar)
				case *mediaRule:
					// For print/all media, include the rules
					if ar.applicable {
						sheet.Rules = append(sheet.Rules, ar.rules...)
					}
				}
			}
			p.skipWhitespaceAndComments()
			continue
		}

		rule := p.parseRule()
		if len(rule.Selectors) > 0 || len(rule.Declarations) > 0 {
			sheet.Rules = append(sheet.Rules, rule)
		}
		p.skipWhitespaceAndComments()
	}

	return sheet
}

// importRule represents a parsed @import rule.
type importRule struct {
	url string
}

// mediaRule represents a parsed @media rule.
type mediaRule struct {
	applicable bool
	rules      []Rule
}

// parseAtRule parses an @-rule.
func (p *cssParser) parseAtRule() interface{} {
	p.consume() // skip '@'
	keyword := p.consumeIdent()

	switch strings.ToLower(keyword) {
	case "import":
		return p.parseImportRule()
	case "page":
		return p.parsePageRuleInternal()
	case "media":
		return p.parseMediaRule()
	default:
		// Unknown @-rule: skip to end of block or semicolon
		p.skipUnknownAtRule()
		return nil
	}
}

func (p *cssParser) parseImportRule() *importRule {
	p.skipWhitespace()

	var url string
	if p.pos < len(p.input) {
		if p.input[p.pos] == '"' || p.input[p.pos] == '\'' {
			// @import "url";
			quote := p.consume()
			url = p.consumeUntil(quote)
			p.consume() // skip closing quote
		} else if p.pos+4 <= len(p.input) && strings.ToLower(p.input[p.pos:p.pos+4]) == "url(" {
			// @import url("...");
			p.pos += 4
			p.skipWhitespace()
			if p.pos < len(p.input) && (p.input[p.pos] == '"' || p.input[p.pos] == '\'') {
				quote := p.consume()
				url = p.consumeUntil(quote)
				p.consume() // skip closing quote
			} else {
				url = p.consumeUntil(')')
			}
			if p.pos < len(p.input) && p.input[p.pos] == ')' {
				p.consume()
			}
		}
	}

	// Skip to semicolon
	for p.pos < len(p.input) && p.input[p.pos] != ';' {
		p.pos++
	}
	if p.pos < len(p.input) {
		p.consume() // skip ';'
	}

	if url != "" {
		return &importRule{url: url}
	}
	return nil
}

func (p *cssParser) parsePageRuleInternal() *PageRule {
	p.skipWhitespace()

	// Skip optional page selector (e.g., :first, :left, :right)
	for p.pos < len(p.input) && p.input[p.pos] != '{' {
		p.pos++
	}
	if p.pos < len(p.input) {
		p.consume() // skip '{'
	}

	decls := p.parseDeclarationsBlock()
	return &PageRule{Declarations: decls}
}

func (p *cssParser) parseMediaRule() *mediaRule {
	p.skipWhitespace()

	// Read media query
	mediaQuery := strings.TrimSpace(p.consumeUntil('{'))
	if p.pos < len(p.input) {
		p.consume() // skip '{'
	}

	// Check if this media query applies (all, print, or screen)
	applicable := isApplicableMedia(mediaQuery)

	// Parse rules inside the media block
	var rules []Rule
	p.skipWhitespaceAndComments()
	for p.pos < len(p.input) && p.peek() != '}' {
		rule := p.parseRule()
		if len(rule.Selectors) > 0 || len(rule.Declarations) > 0 {
			rules = append(rules, rule)
		}
		p.skipWhitespaceAndComments()
	}
	if p.pos < len(p.input) {
		p.consume() // skip '}'
	}

	return &mediaRule{applicable: applicable, rules: rules}
}

func (p *cssParser) skipUnknownAtRule() {
	// Skip to the end of the block or semicolon
	depth := 0
	for p.pos < len(p.input) {
		ch := p.input[p.pos]
		if ch == '{' {
			depth++
		} else if ch == '}' {
			if depth == 0 {
				p.pos++
				return
			}
			depth--
			if depth == 0 {
				p.pos++
				return
			}
		} else if ch == ';' && depth == 0 {
			p.pos++
			return
		}
		p.pos++
	}
}

func (p *cssParser) consumeIdent() string {
	start := p.pos
	for p.pos < len(p.input) && isIdentChar(rune(p.input[p.pos])) {
		p.pos++
	}
	return p.input[start:p.pos]
}

// isApplicableMedia checks if a media query applies to print output.
func isApplicableMedia(query string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" || query == "all" || query == "print" {
		return true
	}
	// Check comma-separated list
	parts := strings.Split(query, ",")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "all" || part == "print" {
			return true
		}
	}
	return false
}

func (p *cssParser) parseRule() Rule {
	var rule Rule

	// Parse selectors until we hit '{'
	selectorText := p.consumeUntil('{')
	p.consume() // skip '{'

	// Parse declarations until '}'
	rule.Declarations = p.parseDeclarationsBlock()

	// Parse selector text into individual selectors
	selectorParts := strings.Split(selectorText, ",")
	for _, s := range selectorParts {
		s = strings.TrimSpace(s)
		if s != "" {
			sel := parseSelector(s)
			rule.Selectors = append(rule.Selectors, sel)
		}
	}

	return rule
}

func (p *cssParser) parseDeclarationsBlock() []Declaration {
	var decls []Declaration
	p.skipWhitespaceAndComments()

	for p.pos < len(p.input) && p.peek() != '}' {
		decl := p.parseDeclaration()
		if decl.Property != "" {
			decls = append(decls, decl)
		}
		p.skipWhitespaceAndComments()
	}

	if p.pos < len(p.input) {
		p.consume() // skip '}'
	}

	return decls
}

func (p *cssParser) parseDeclarations() []Declaration {
	var decls []Declaration
	p.skipWhitespaceAndComments()

	for p.pos < len(p.input) {
		decl := p.parseDeclaration()
		if decl.Property != "" {
			decls = append(decls, decl)
		}
		p.skipWhitespaceAndComments()
	}

	return decls
}

func (p *cssParser) parseDeclaration() Declaration {
	p.skipWhitespaceAndComments()

	property := strings.TrimSpace(p.consumeUntil(':'))
	if p.pos >= len(p.input) {
		return Declaration{}
	}
	p.consume() // skip ':'

	p.skipWhitespace()
	value := strings.TrimSpace(p.consumeUntilAny(";}", false))

	if p.pos < len(p.input) && p.peek() == ';' {
		p.consume() // skip ';'
	}

	// Check for !important
	important := false
	if strings.HasSuffix(strings.ToLower(value), "!important") {
		important = true
		value = strings.TrimSpace(strings.TrimSuffix(value, "!important"))
		value = strings.TrimSpace(strings.TrimSuffix(value, "! important"))
	}

	return Declaration{
		Property:  strings.ToLower(strings.TrimSpace(property)),
		Value:     value,
		Important: important,
	}
}

func parseSelector(text string) Selector {
	sel := Selector{Text: text}
	text = strings.TrimSpace(text)

	parts := tokenizeSelector(text)
	sel.Parts = parts
	sel.Specificity = calculateSpecificity(parts)

	return sel
}

func tokenizeSelector(text string) []SelectorPart {
	var parts []SelectorPart
	i := 0

	for i < len(text) {
		ch := text[i]

		switch {
		case ch == '#':
			// ID selector
			i++
			start := i
			for i < len(text) && isIdentChar(rune(text[i])) {
				i++
			}
			parts = append(parts, SelectorPart{Type: SelectorID, Value: text[start:i]})

		case ch == '.':
			// Class selector
			i++
			start := i
			for i < len(text) && isIdentChar(rune(text[i])) {
				i++
			}
			parts = append(parts, SelectorPart{Type: SelectorClass, Value: text[start:i]})

		case ch == ':':
			// Pseudo selector
			i++
			start := i
			for i < len(text) && isIdentChar(rune(text[i])) {
				i++
			}
			parts = append(parts, SelectorPart{Type: SelectorPseudo, Value: text[start:i]})

		case ch == '>':
			// Child combinator
			i++
			for i < len(text) && text[i] == ' ' {
				i++
			}
			parts = append(parts, SelectorPart{Type: SelectorCombinatorChild})

		case ch == ' ':
			// Descendant combinator (skip multiple spaces)
			for i < len(text) && text[i] == ' ' {
				i++
			}
			if i < len(text) && text[i] != '>' {
				parts = append(parts, SelectorPart{Type: SelectorCombinatorDescendant})
			}

		case isIdentStart(rune(ch)):
			// Tag selector
			start := i
			for i < len(text) && isIdentChar(rune(text[i])) {
				i++
			}
			parts = append(parts, SelectorPart{Type: SelectorTag, Value: strings.ToLower(text[start:i])})

		case ch == '*':
			// Universal selector
			parts = append(parts, SelectorPart{Type: SelectorTag, Value: "*"})
			i++

		default:
			i++
		}
	}

	return parts
}

func calculateSpecificity(parts []SelectorPart) [3]int {
	var spec [3]int
	for _, part := range parts {
		switch part.Type {
		case SelectorID:
			spec[0]++
		case SelectorClass, SelectorPseudo:
			spec[1]++
		case SelectorTag:
			if part.Value != "*" {
				spec[2]++
			}
		}
	}
	return spec
}

func isIdentStart(ch rune) bool {
	return unicode.IsLetter(ch) || ch == '-' || ch == '_'
}

func isIdentChar(ch rune) bool {
	return unicode.IsLetter(ch) || unicode.IsDigit(ch) || ch == '-' || ch == '_'
}

func (p *cssParser) peek() byte {
	if p.pos < len(p.input) {
		return p.input[p.pos]
	}
	return 0
}

func (p *cssParser) consume() byte {
	if p.pos < len(p.input) {
		ch := p.input[p.pos]
		p.pos++
		return ch
	}
	return 0
}

func (p *cssParser) consumeUntil(ch byte) string {
	start := p.pos
	for p.pos < len(p.input) && p.input[p.pos] != ch {
		p.pos++
	}
	return p.input[start:p.pos]
}

func (p *cssParser) consumeUntilAny(chars string, consume bool) string {
	start := p.pos
	for p.pos < len(p.input) && !strings.ContainsRune(chars, rune(p.input[p.pos])) {
		p.pos++
	}
	result := p.input[start:p.pos]
	if consume && p.pos < len(p.input) {
		p.pos++
	}
	return result
}

func (p *cssParser) skipWhitespace() {
	for p.pos < len(p.input) && (p.input[p.pos] == ' ' || p.input[p.pos] == '\t' ||
		p.input[p.pos] == '\n' || p.input[p.pos] == '\r') {
		p.pos++
	}
}

func (p *cssParser) skipWhitespaceAndComments() {
	for {
		p.skipWhitespace()
		if p.pos+1 < len(p.input) && p.input[p.pos] == '/' && p.input[p.pos+1] == '*' {
			p.pos += 2
			for p.pos+1 < len(p.input) {
				if p.input[p.pos] == '*' && p.input[p.pos+1] == '/' {
					p.pos += 2
					break
				}
				p.pos++
			}
		} else {
			break
		}
	}
}

// ParseColor parses a CSS color value and returns RGBA values (0-255).
func ParseColor(value string) (r, g, b, a int) {
	value = strings.TrimSpace(strings.ToLower(value))
	a = 255

	// Named colors
	if c, ok := namedColors[value]; ok {
		return c[0], c[1], c[2], 255
	}

	// Hex colors
	if strings.HasPrefix(value, "#") {
		hex := value[1:]
		switch len(hex) {
		case 3:
			r = hexVal(hex[0]) * 17
			g = hexVal(hex[1]) * 17
			b = hexVal(hex[2]) * 17
		case 6:
			r = hexVal(hex[0])*16 + hexVal(hex[1])
			g = hexVal(hex[2])*16 + hexVal(hex[3])
			b = hexVal(hex[4])*16 + hexVal(hex[5])
		case 8:
			r = hexVal(hex[0])*16 + hexVal(hex[1])
			g = hexVal(hex[2])*16 + hexVal(hex[3])
			b = hexVal(hex[4])*16 + hexVal(hex[5])
			a = hexVal(hex[6])*16 + hexVal(hex[7])
		}
		return
	}

	// rgb() / rgba()
	if strings.HasPrefix(value, "rgb") {
		inner := extractParens(value)
		parts := strings.Split(inner, ",")
		if len(parts) >= 3 {
			r = parseIntVal(strings.TrimSpace(parts[0]))
			g = parseIntVal(strings.TrimSpace(parts[1]))
			b = parseIntVal(strings.TrimSpace(parts[2]))
			if len(parts) >= 4 {
				af, _ := strconv.ParseFloat(strings.TrimSpace(parts[3]), 64)
				a = int(af * 255)
			}
		}
		return
	}

	// Default black
	return 0, 0, 0, 255
}

func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return 0
}

func extractParens(s string) string {
	start := strings.Index(s, "(")
	end := strings.LastIndex(s, ")")
	if start >= 0 && end > start {
		return s[start+1 : end]
	}
	return ""
}

func parseIntVal(s string) int {
	v, _ := strconv.Atoi(s)
	return v
}

// namedColors maps CSS color names to RGB values.
var namedColors = map[string][3]int{
	"black":   {0, 0, 0},
	"white":   {255, 255, 255},
	"red":     {255, 0, 0},
	"green":   {0, 128, 0},
	"blue":    {0, 0, 255},
	"yellow":  {255, 255, 0},
	"cyan":    {0, 255, 255},
	"magenta": {255, 0, 255},
	"gray":    {128, 128, 128},
	"grey":    {128, 128, 128},
	"orange":  {255, 165, 0},
	"purple":  {128, 0, 128},
	"pink":    {255, 192, 203},
	"brown":   {165, 42, 42},
	"navy":    {0, 0, 128},
	"teal":    {0, 128, 128},
	"silver":  {192, 192, 192},
	"maroon":  {128, 0, 0},
	"olive":   {128, 128, 0},
	"lime":    {0, 255, 0},
	"aqua":    {0, 255, 255},
	"fuchsia": {255, 0, 255},
}
