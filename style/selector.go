package style

import (
	"github.com/zlfzx/htmlpdf/parser"
)

// MatchSelector checks if an element matches a given CSS selector.
func MatchSelector(el *parser.Element, sel parser.Selector) bool {
	return matchSelectorParts(el, sel.Parts)
}

// matchSelectorParts matches selector parts against an element, handling combinators.
func matchSelectorParts(el *parser.Element, parts []parser.SelectorPart) bool {
	if len(parts) == 0 {
		return true
	}

	// Split parts by combinators, match from right to left
	// Find the rightmost combinator
	lastCombIdx := -1
	for i := len(parts) - 1; i >= 0; i-- {
		if parts[i].Type == parser.SelectorCombinatorDescendant || parts[i].Type == parser.SelectorCombinatorChild {
			lastCombIdx = i
			break
		}
	}

	if lastCombIdx == -1 {
		// No combinator — all parts must match the current element
		return matchSimpleSelector(el, parts)
	}

	// Split into left parts, combinator, and right parts
	leftParts := parts[:lastCombIdx]
	combinator := parts[lastCombIdx]
	rightParts := parts[lastCombIdx+1:]

	// Right parts must match current element
	if !matchSimpleSelector(el, rightParts) {
		return false
	}

	// Handle combinator
	switch combinator.Type {
	case parser.SelectorCombinatorChild:
		// Parent must match left parts
		if el.Parent == nil {
			return false
		}
		return matchSelectorParts(el.Parent, leftParts)

	case parser.SelectorCombinatorDescendant:
		// Any ancestor must match left parts
		ancestor := el.Parent
		for ancestor != nil {
			if matchSelectorParts(ancestor, leftParts) {
				return true
			}
			ancestor = ancestor.Parent
		}
		return false
	}

	return false
}

// matchSimpleSelector checks if an element matches a simple (non-combinatorial) selector.
func matchSimpleSelector(el *parser.Element, parts []parser.SelectorPart) bool {
	for _, part := range parts {
		switch part.Type {
		case parser.SelectorTag:
			if part.Value != "*" && part.Value != el.Tag {
				return false
			}
		case parser.SelectorClass:
			if !hasClass(el, part.Value) {
				return false
			}
		case parser.SelectorID:
			if el.GetID() != part.Value {
				return false
			}
		case parser.SelectorPseudo:
			// Basic pseudo-class support (limited)
			if !matchPseudo(el, part.Value) {
				return false
			}
		}
	}
	return true
}

func hasClass(el *parser.Element, class string) bool {
	for _, c := range el.GetClasses() {
		if c == class {
			return true
		}
	}
	return false
}

func matchPseudo(el *parser.Element, pseudo string) bool {
	switch pseudo {
	case "first-child":
		if el.Parent == nil {
			return true
		}
		for _, child := range el.Parent.Children {
			if child.Type == parser.ElementNode {
				return child.Element == el
			}
		}
	case "last-child":
		if el.Parent == nil {
			return true
		}
		for i := len(el.Parent.Children) - 1; i >= 0; i-- {
			child := el.Parent.Children[i]
			if child.Type == parser.ElementNode {
				return child.Element == el
			}
		}
	}
	return false
}

// CompareSpecificity compares two specificities. Returns -1, 0, or 1.
func CompareSpecificity(a, b [3]int) int {
	for i := 0; i < 3; i++ {
		if a[i] > b[i] {
			return 1
		}
		if a[i] < b[i] {
			return -1
		}
	}
	return 0
}
