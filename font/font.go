// Package font handles font registration, measurement, and TTF embedding.
package font

import (
	"math"
	"strings"
	"sync"

	"github.com/jung-kurt/gofpdf"
)

// Manager handles font registration and text measurement.
type Manager struct {
	mu            sync.RWMutex
	customFonts   map[string]*FontDef
	measurePDF    *gofpdf.Fpdf
	defaultFamily string
}

// FontDef represents a registered custom font.
type FontDef struct {
	Family string
	Style  string // "" for normal, "B" for bold, "I" for italic, "BI" for bold+italic
	Path   string // path to .ttf file
}

// FontStyle represents a font style combination.
type FontStyle struct {
	Family string
	Bold   bool
	Italic bool
}

// NewManager creates a new font manager.
func NewManager(defaultFamily string) *Manager {
	// Create a PDF instance just for measurement
	pdf := gofpdf.New("P", "mm", "A4", "")
	pdf.AddPage()

	return &Manager{
		customFonts:   make(map[string]*FontDef),
		measurePDF:    pdf,
		defaultFamily: defaultFamily,
	}
}

// RegisterFont registers a TTF font for use in PDF generation.
// family is the CSS font-family name.
// style is "normal", "bold", "italic", or "bolditalic".
// ttfPath is the filesystem path to the .ttf file.
func (m *Manager) RegisterFont(family, fontStyle, ttfPath string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	pdfStyle := normalizeFontStyle(fontStyle)
	key := strings.ToLower(family) + "|" + pdfStyle

	m.customFonts[key] = &FontDef{
		Family: family,
		Style:  pdfStyle,
		Path:   ttfPath,
	}
}

// RegisterFontFamily registers a complete font family (normal, bold, italic, bolditalic).
func (m *Manager) RegisterFontFamily(family string, normalPath, boldPath, italicPath, boldItalicPath string) {
	if normalPath != "" {
		m.RegisterFont(family, "normal", normalPath)
	}
	if boldPath != "" {
		m.RegisterFont(family, "bold", boldPath)
	}
	if italicPath != "" {
		m.RegisterFont(family, "italic", italicPath)
	}
	if boldItalicPath != "" {
		m.RegisterFont(family, "bolditalic", boldItalicPath)
	}
}

// GetFontDef returns the font definition for a family+style combo, or nil if not found.
func (m *Manager) GetFontDef(family, pdfStyle string) *FontDef {
	m.mu.RLock()
	defer m.mu.RUnlock()

	key := strings.ToLower(family) + "|" + pdfStyle
	if def, ok := m.customFonts[key]; ok {
		return def
	}

	// Fallback: try without style
	key = strings.ToLower(family) + "|"
	if def, ok := m.customFonts[key]; ok {
		return def
	}

	return nil
}

// IsCustomFont checks if a font family has been registered as a custom font.
func (m *Manager) IsCustomFont(family string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	prefix := strings.ToLower(family) + "|"
	for key := range m.customFonts {
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

// AllCustomFonts returns all registered custom font definitions.
func (m *Manager) AllCustomFonts() []*FontDef {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var result []*FontDef
	for _, def := range m.customFonts {
		result = append(result, def)
	}
	return result
}

// MeasureString measures the width of a string in points using the specified font.
func (m *Manager) MeasureString(text string, family string, style FontStyle, sizePt float64) float64 {
	if text == "" {
		return 0
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	pdfFamily := MapFontFamily(family)
	pdfStyle := ""
	if style.Bold {
		pdfStyle += "B"
	}
	if style.Italic {
		pdfStyle += "I"
	}

	m.measurePDF.SetFont(pdfFamily, pdfStyle, sizePt)
	widthMM := m.measurePDF.GetStringWidth(text)

	// Convert mm back to points (1mm = 2.83465pt)
	return widthMM * 2.83465
}

// MeasureChar measures the width of a single character.
func (m *Manager) MeasureChar(ch rune, family string, style FontStyle, sizePt float64) float64 {
	return m.MeasureString(string(ch), family, style, sizePt)
}

// CharWidth returns a quick estimated character width for the given font size.
// Used for initial approximation when actual measurement is not needed.
func CharWidth(fontSize float64, family string, bold bool) float64 {
	// Approximate ratios based on common fonts
	ratio := 0.5 // default monospace-like
	switch {
	case isSerifFont(family):
		ratio = 0.48
	case isSansSerifFont(family):
		ratio = 0.50
	case isMonoFont(family):
		ratio = 0.60
	}
	if bold {
		ratio *= 1.05
	}
	return math.Round(fontSize*ratio*100) / 100
}

// SpaceWidth returns the width of a space character for the given font.
func (m *Manager) SpaceWidth(family string, style FontStyle, sizePt float64) float64 {
	return m.MeasureString(" ", family, style, sizePt)
}

// MapFontFamily maps CSS font families to gofpdf built-in font names.
func MapFontFamily(family string) string {
	lower := strings.ToLower(strings.TrimSpace(family))
	switch lower {
	case "arial", "helvetica", "sans-serif":
		return "Helvetica"
	case "times", "times new roman", "serif":
		return "Times"
	case "courier", "courier new", "monospace":
		return "Courier"
	case "symbol":
		return "Symbol"
	case "zapfdingbats":
		return "ZapfDingbats"
	default:
		// Could be a custom font — return as-is
		return family
	}
}

func normalizeFontStyle(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "bold", "b":
		return "B"
	case "italic", "i":
		return "I"
	case "bolditalic", "bold-italic", "bi":
		return "BI"
	default:
		return ""
	}
}

func isSerifFont(family string) bool {
	lower := strings.ToLower(family)
	return lower == "times" || lower == "times new roman" || lower == "serif" || lower == "georgia"
}

func isSansSerifFont(family string) bool {
	lower := strings.ToLower(family)
	return lower == "arial" || lower == "helvetica" || lower == "sans-serif" || lower == "verdana"
}

func isMonoFont(family string) bool {
	lower := strings.ToLower(family)
	return lower == "courier" || lower == "courier new" || lower == "monospace" || lower == "consolas"
}
