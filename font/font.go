// Package font handles font registration, measurement, and TTF embedding.
package font

import (
	"fmt"
	"math"
	"strings"
	"sync"

	"codeberg.org/go-pdf/fpdf"
)

// Manager handles font registration and text measurement.
type Manager struct {
	mu            sync.RWMutex
	customFonts   map[string]*FontDef
	measurePDF    *fpdf.Fpdf
	defaultFamily string
	// measureFonts maps "path|style" of a custom font to the internal family
	// name it was loaded under in measurePDF ("" if loading failed).
	measureFonts map[string]string

	// Caches, cleared whenever a font is registered. They let concurrent
	// conversions measure text without serializing on measurePDF.
	cacheMu  sync.RWMutex
	resolved map[resolveKey]*resolvedFont
	faces    map[string]*face // by fpdf family + "|" + style
	cp1252   func(string) string
}

type resolveKey struct {
	family       string
	bold, italic bool
}

// resolvedFont is the cached result of Resolve plus the face used to measure it.
type resolvedFont struct {
	name, style string
	custom      bool
	face        *face
}

// face holds glyph widths (in 1/1000 em) for one font face.
type face struct {
	// fpdf family and style used to measure this face in measurePDF.
	name, style string
	utf8        bool
	// ascii holds widths for runes < 128, filled when the face is created,
	// so ASCII text is measured without locks.
	ascii [128]int
	mu    sync.RWMutex
	other map[rune]int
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
	pdf := fpdf.New("P", "mm", "A4", "")
	// fpdf joins font paths onto its font directory (default "."), which
	// would turn absolute paths into cwd-relative ones.
	pdf.SetFontLocation("")
	pdf.AddPage()

	return &Manager{
		customFonts:   make(map[string]*FontDef),
		measurePDF:    pdf,
		defaultFamily: defaultFamily,
		measureFonts:  make(map[string]string),
		resolved:      make(map[resolveKey]*resolvedFont),
		faces:         make(map[string]*face),
		cp1252:        pdf.UnicodeTranslatorFromDescriptor(""),
	}
}

// clearCachesLocked drops cached resolutions and faces. Caller holds m.mu.
func (m *Manager) clearCachesLocked() {
	m.cacheMu.Lock()
	m.resolved = make(map[resolveKey]*resolvedFont)
	m.faces = make(map[string]*face)
	m.cacheMu.Unlock()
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
	m.clearCachesLocked()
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
// family may be a CSS fallback list such as "Roboto, Arial, sans-serif".
//
// Text in a core (non-UTF-8) font is measured as it will be rendered, i.e.
// after translation to the cp1252 encoding used for core fonts.
//
// Glyph widths are cached per font face, so measuring is lock-free for ASCII
// text once a face has been seen and safe to call concurrently.
func (m *Manager) MeasureString(text string, family string, style FontStyle, sizePt float64) float64 {
	if text == "" {
		return 0
	}
	f := m.resolveCached(family, style.Bold, style.Italic).face

	units := 0
	if f.utf8 {
		for _, r := range text {
			units += m.glyphWidth(f, r)
		}
	} else {
		// Core fonts: one byte per character after cp1252 translation;
		// a NUL byte ends the string, as in fpdf.
		for _, r := range text {
			if r == 0 {
				break
			}
			units += m.glyphWidth(f, r)
		}
	}
	return unitsToPoints(units, sizePt)
}

// unitsToPoints converts a width in 1/1000 em to points. The arithmetic
// mirrors fpdf's GetStringWidth in mm followed by the mm→pt conversion used
// before caching, so results are bit-for-bit identical.
func unitsToPoints(units int, sizePt float64) float64 {
	const k = 72.0 / 25.4 // fpdf scale factor for "mm"
	widthMM := float64(units) * (sizePt / k) / 1000
	return widthMM * 2.83465
}

// glyphWidth returns the width of r in f, computing and caching it on a miss.
func (m *Manager) glyphWidth(f *face, r rune) int {
	if r >= 0 && r < 128 {
		return f.ascii[r]
	}
	f.mu.RLock()
	w, ok := f.other[r]
	f.mu.RUnlock()
	if ok {
		return w
	}
	m.mu.Lock()
	w = m.measureRuneLocked(f, r)
	m.mu.Unlock()
	f.mu.Lock()
	f.other[r] = w
	f.mu.Unlock()
	return w
}

// measureRuneLocked measures one rune of face f. Caller holds m.mu.
func (m *Manager) measureRuneLocked(f *face, r rune) int {
	m.measurePDF.SetFont(f.name, f.style, 12)
	s := string(r)
	if !f.utf8 {
		s = m.cp1252(s)
	}
	w := m.measurePDF.GetStringSymbolWidth(s)
	if m.measurePDF.Err() {
		m.measurePDF.ClearError()
		return 0
	}
	return w
}

// resolveCached resolves a family/style and returns the cached result,
// creating the measuring face on first use.
func (m *Manager) resolveCached(family string, bold, italic bool) *resolvedFont {
	key := resolveKey{family, bold, italic}
	m.cacheMu.RLock()
	rf, ok := m.resolved[key]
	m.cacheMu.RUnlock()
	if ok {
		return rf
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	name, pdfStyle, custom := m.resolveLocked(family, bold, italic)

	// Determine the font actually loaded for measuring.
	measureName, measureStyle := name, pdfStyle
	if custom {
		def := m.customFonts[strings.ToLower(name)+"|"+pdfStyle]
		measureName, measureStyle = m.loadMeasureFontLocked(def), ""
		if measureName == "" {
			// Font file could not be loaded; measure with a core font instead.
			measureName, measureStyle = "Helvetica", corePDFStyle(bold, italic)
		}
	}
	utf8 := custom && measureName != "Helvetica"
	rf = &resolvedFont{name: name, style: pdfStyle, custom: custom, face: m.faceLocked(measureName, measureStyle, utf8, bold, italic)}

	m.cacheMu.Lock()
	m.resolved[key] = rf
	m.cacheMu.Unlock()
	return rf
}

// faceLocked returns the cached face for an fpdf font, creating it and
// pre-measuring ASCII. utf8 reports whether the font was added with
// AddUTF8Font. Caller holds m.mu.
func (m *Manager) faceLocked(name, style string, utf8, bold, italic bool) *face {
	faceKey := strings.ToLower(name) + "|" + style
	m.cacheMu.RLock()
	f, ok := m.faces[faceKey]
	m.cacheMu.RUnlock()
	if ok {
		return f
	}

	m.measurePDF.SetFont(name, style, 12)
	if m.measurePDF.Err() {
		// Never leave the shared measuring document in an error state:
		// fpdf turns every later call into a no-op once an error is set.
		m.measurePDF.ClearError()
		name, style, utf8 = "Helvetica", corePDFStyle(bold, italic), false
	}

	f = &face{name: name, style: style, utf8: utf8, other: make(map[rune]int)}
	for r := rune(0); r < 128; r++ {
		f.ascii[r] = m.measureRuneLocked(f, r)
	}

	m.cacheMu.Lock()
	m.faces[faceKey] = f
	m.cacheMu.Unlock()
	return f
}

// loadMeasureFontLocked loads a custom font into the measuring document and
// returns the internal family name to use with SetFont ("" on failure).
// Each distinct file gets its own internal name so re-registering a family
// with a different file takes effect. Caller must hold m.mu.
func (m *Manager) loadMeasureFontLocked(def *FontDef) string {
	if def == nil {
		return ""
	}
	key := def.Path + "|" + def.Style
	if name, ok := m.measureFonts[key]; ok {
		return name
	}
	name := fmt.Sprintf("htmlpdfmeasure%d", len(m.measureFonts))
	m.measurePDF.AddUTF8Font(name, "", def.Path)
	if m.measurePDF.Err() {
		m.measurePDF.ClearError()
		name = ""
	}
	m.measureFonts[key] = name
	return name
}

// Resolve picks the first usable family from a CSS font-family list and
// returns the name and style to pass to fpdf.SetFont, plus whether it is a
// registered custom (UTF-8) font. Unknown families fall back to the
// manager's default family, then to Helvetica, so SetFont never fails on an
// unregistered name.
func (m *Manager) Resolve(family string, bold, italic bool) (name, pdfStyle string, custom bool) {
	rf := m.resolveCached(family, bold, italic)
	return rf.name, rf.style, rf.custom
}

func (m *Manager) resolveLocked(family string, bold, italic bool) (string, string, bool) {
	for _, candidate := range []string{family, m.defaultFamily} {
		for _, f := range strings.Split(candidate, ",") {
			f = strings.Trim(strings.TrimSpace(f), `"'`)
			if f == "" {
				continue
			}
			if st, ok := m.customStyleLocked(f, bold, italic); ok {
				return f, st, true
			}
			if core, ok := coreFamily(f); ok {
				return core, corePDFStyle(bold, italic), false
			}
		}
	}
	return "Helvetica", corePDFStyle(bold, italic), false
}

// customStyleLocked returns the best registered style for a custom family,
// degrading bold/italic when that variant was not registered.
func (m *Manager) customStyleLocked(family string, bold, italic bool) (string, bool) {
	prefix := strings.ToLower(family) + "|"
	want := corePDFStyle(bold, italic)
	candidates := []string{want}
	if want == "BI" {
		candidates = append(candidates, "B", "I")
	}
	candidates = append(candidates, "")
	for _, st := range candidates {
		if _, ok := m.customFonts[prefix+st]; ok {
			return st, true
		}
	}
	// Registered with only some other variant (e.g. bold only).
	for _, st := range []string{"B", "I", "BI"} {
		if _, ok := m.customFonts[prefix+st]; ok {
			return st, true
		}
	}
	return "", false
}

func corePDFStyle(bold, italic bool) string {
	st := ""
	if bold {
		st += "B"
	}
	if italic {
		st += "I"
	}
	return st
}

// coreFamily maps a CSS family name to one of the PDF core fonts.
func coreFamily(family string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(family)) {
	case "arial", "helvetica", "sans-serif":
		return "Helvetica", true
	case "times", "times new roman", "serif":
		return "Times", true
	case "courier", "courier new", "monospace":
		return "Courier", true
	case "symbol":
		return "Symbol", true
	case "zapfdingbats":
		return "ZapfDingbats", true
	}
	return "", false
}

// MeasureChar measures the width of a single character.
func (m *Manager) MeasureChar(ch rune, family string, style FontStyle, sizePt float64) float64 {
	return m.MeasureString(string(ch), family, style, sizePt)
}

// CharWidth returns a quick estimated character width for the given font size.
// Used for initial approximation when actual measurement is not needed.
func CharWidth(fontSize float64, family string, bold bool) float64 {
	// Approximate ratios based on common fonts
	if i := strings.IndexByte(family, ','); i >= 0 {
		family = strings.TrimSpace(family[:i])
	}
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

// MapFontFamily maps CSS font families to fpdf built-in font names.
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
