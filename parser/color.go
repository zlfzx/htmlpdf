package parser

import (
	"math"
	"strconv"
	"strings"
)

// ParseColor parses a CSS color value and returns RGBA values (0-255).
// Unrecognized values yield opaque black; use ParseColorOK to detect them.
func ParseColor(value string) (r, g, b, a int) {
	r, g, b, a, ok := ParseColorOK(value)
	if !ok {
		return 0, 0, 0, 255
	}
	return r, g, b, a
}

// ParseColorOK parses a CSS color value and reports whether it was recognized.
// Supported forms: named colors (CSS Color Module Level 4), "transparent",
// #rgb, #rgba, #rrggbb, #rrggbbaa, rgb()/rgba() and hsl()/hsla() in both
// comma and space-separated syntax.
func ParseColorOK(value string) (r, g, b, a int, ok bool) {
	value = strings.TrimSpace(strings.ToLower(value))
	if value == "" {
		return 0, 0, 0, 0, false
	}

	if value == "transparent" {
		return 0, 0, 0, 0, true
	}

	if c, found := namedColors[value]; found {
		return c[0], c[1], c[2], 255, true
	}

	if strings.HasPrefix(value, "#") {
		return parseHexColor(value[1:])
	}

	if open := strings.IndexByte(value, '('); open > 0 && strings.HasSuffix(value, ")") {
		fn := strings.TrimSpace(value[:open])
		args := splitColorArgs(value[open+1 : len(value)-1])
		switch fn {
		case "rgb", "rgba":
			return parseRGBArgs(args)
		case "hsl", "hsla":
			return parseHSLArgs(args)
		}
	}

	return 0, 0, 0, 0, false
}

func parseHexColor(hex string) (r, g, b, a int, ok bool) {
	for i := 0; i < len(hex); i++ {
		if hexVal(hex[i]) < 0 {
			return 0, 0, 0, 0, false
		}
	}
	a = 255
	switch len(hex) {
	case 3, 4:
		r = hexVal(hex[0]) * 17
		g = hexVal(hex[1]) * 17
		b = hexVal(hex[2]) * 17
		if len(hex) == 4 {
			a = hexVal(hex[3]) * 17
		}
	case 6, 8:
		r = hexVal(hex[0])*16 + hexVal(hex[1])
		g = hexVal(hex[2])*16 + hexVal(hex[3])
		b = hexVal(hex[4])*16 + hexVal(hex[5])
		if len(hex) == 8 {
			a = hexVal(hex[6])*16 + hexVal(hex[7])
		}
	default:
		return 0, 0, 0, 0, false
	}
	return r, g, b, a, true
}

// splitColorArgs splits function arguments on commas, whitespace and "/".
func splitColorArgs(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == '/' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
	})
}

func parseRGBArgs(args []string) (r, g, b, a int, ok bool) {
	if len(args) != 3 && len(args) != 4 {
		return 0, 0, 0, 0, false
	}
	var ch [3]int
	for i := 0; i < 3; i++ {
		v, isPct, valid := parseNumberOrPercent(args[i])
		if !valid {
			return 0, 0, 0, 0, false
		}
		if isPct {
			v = v * 255 / 100
		}
		ch[i] = clampInt(int(math.Round(v)), 0, 255)
	}
	a = 255
	if len(args) == 4 {
		alpha, valid := parseAlpha(args[3])
		if !valid {
			return 0, 0, 0, 0, false
		}
		a = alpha
	}
	return ch[0], ch[1], ch[2], a, true
}

func parseHSLArgs(args []string) (r, g, b, a int, ok bool) {
	if len(args) != 3 && len(args) != 4 {
		return 0, 0, 0, 0, false
	}
	hueStr := strings.TrimSuffix(args[0], "deg")
	h, err := strconv.ParseFloat(hueStr, 64)
	if err != nil {
		return 0, 0, 0, 0, false
	}
	sat, satPct, ok1 := parseNumberOrPercent(args[1])
	lig, ligPct, ok2 := parseNumberOrPercent(args[2])
	if !ok1 || !ok2 || !satPct || !ligPct {
		return 0, 0, 0, 0, false
	}

	h = math.Mod(h, 360)
	if h < 0 {
		h += 360
	}
	s := clampFloat(sat/100, 0, 1)
	l := clampFloat(lig/100, 0, 1)

	// CSS Color 4 hsl-to-rgb algorithm
	f := func(n float64) int {
		k := math.Mod(n+h/30, 12)
		amp := s * math.Min(l, 1-l)
		v := l - amp*math.Max(-1, math.Min(math.Min(k-3, 9-k), 1))
		return clampInt(int(math.Round(v*255)), 0, 255)
	}

	a = 255
	if len(args) == 4 {
		alpha, valid := parseAlpha(args[3])
		if !valid {
			return 0, 0, 0, 0, false
		}
		a = alpha
	}
	return f(0), f(8), f(4), a, true
}

func parseNumberOrPercent(s string) (v float64, isPct, ok bool) {
	if strings.HasSuffix(s, "%") {
		isPct = true
		s = strings.TrimSuffix(s, "%")
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false, false
	}
	return f, isPct, true
}

// parseAlpha parses an alpha component (0-1 or percentage) into 0-255.
// Truncation (not rounding) is kept for backward compatibility: 0.5 -> 127.
func parseAlpha(s string) (int, bool) {
	v, isPct, ok := parseNumberOrPercent(s)
	if !ok {
		return 0, false
	}
	if isPct {
		v /= 100
	}
	return int(clampFloat(v, 0, 1) * 255), true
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
	return -1
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// SplitTopLevel splits a CSS value on whitespace, keeping parenthesized
// groups such as "rgb(0, 0, 0)" or "url(a b.png)" intact.
func SplitTopLevel(s string) []string {
	var parts []string
	depth := 0
	start := -1
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '(':
			depth++
		case c == ')':
			if depth > 0 {
				depth--
			}
		}
		isSpace := c == ' ' || c == '\t' || c == '\n' || c == '\r'
		if isSpace && depth == 0 {
			if start >= 0 {
				parts = append(parts, s[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		parts = append(parts, s[start:])
	}
	return parts
}

// namedColors maps CSS color names (CSS Color Module Level 4) to RGB values.
var namedColors = map[string][3]int{
	"aliceblue":            {240, 248, 255},
	"antiquewhite":         {250, 235, 215},
	"aqua":                 {0, 255, 255},
	"aquamarine":           {127, 255, 212},
	"azure":                {240, 255, 255},
	"beige":                {245, 245, 220},
	"bisque":               {255, 228, 196},
	"black":                {0, 0, 0},
	"blanchedalmond":       {255, 235, 205},
	"blue":                 {0, 0, 255},
	"blueviolet":           {138, 43, 226},
	"brown":                {165, 42, 42},
	"burlywood":            {222, 184, 135},
	"cadetblue":            {95, 158, 160},
	"chartreuse":           {127, 255, 0},
	"chocolate":            {210, 105, 30},
	"coral":                {255, 127, 80},
	"cornflowerblue":       {100, 149, 237},
	"cornsilk":             {255, 248, 220},
	"crimson":              {220, 20, 60},
	"cyan":                 {0, 255, 255},
	"darkblue":             {0, 0, 139},
	"darkcyan":             {0, 139, 139},
	"darkgoldenrod":        {184, 134, 11},
	"darkgray":             {169, 169, 169},
	"darkgreen":            {0, 100, 0},
	"darkgrey":             {169, 169, 169},
	"darkkhaki":            {189, 183, 107},
	"darkmagenta":          {139, 0, 139},
	"darkolivegreen":       {85, 107, 47},
	"darkorange":           {255, 140, 0},
	"darkorchid":           {153, 50, 204},
	"darkred":              {139, 0, 0},
	"darksalmon":           {233, 150, 122},
	"darkseagreen":         {143, 188, 143},
	"darkslateblue":        {72, 61, 139},
	"darkslategray":        {47, 79, 79},
	"darkslategrey":        {47, 79, 79},
	"darkturquoise":        {0, 206, 209},
	"darkviolet":           {148, 0, 211},
	"deeppink":             {255, 20, 147},
	"deepskyblue":          {0, 191, 255},
	"dimgray":              {105, 105, 105},
	"dimgrey":              {105, 105, 105},
	"dodgerblue":           {30, 144, 255},
	"firebrick":            {178, 34, 34},
	"floralwhite":          {255, 250, 240},
	"forestgreen":          {34, 139, 34},
	"fuchsia":              {255, 0, 255},
	"gainsboro":            {220, 220, 220},
	"ghostwhite":           {248, 248, 255},
	"gold":                 {255, 215, 0},
	"goldenrod":            {218, 165, 32},
	"gray":                 {128, 128, 128},
	"green":                {0, 128, 0},
	"greenyellow":          {173, 255, 47},
	"grey":                 {128, 128, 128},
	"honeydew":             {240, 255, 240},
	"hotpink":              {255, 105, 180},
	"indianred":            {205, 92, 92},
	"indigo":               {75, 0, 130},
	"ivory":                {255, 255, 240},
	"khaki":                {240, 230, 140},
	"lavender":             {230, 230, 250},
	"lavenderblush":        {255, 240, 245},
	"lawngreen":            {124, 252, 0},
	"lemonchiffon":         {255, 250, 205},
	"lightblue":            {173, 216, 230},
	"lightcoral":           {240, 128, 128},
	"lightcyan":            {224, 255, 255},
	"lightgoldenrodyellow": {250, 250, 210},
	"lightgray":            {211, 211, 211},
	"lightgreen":           {144, 238, 144},
	"lightgrey":            {211, 211, 211},
	"lightpink":            {255, 182, 193},
	"lightsalmon":          {255, 160, 122},
	"lightseagreen":        {32, 178, 170},
	"lightskyblue":         {135, 206, 250},
	"lightslategray":       {119, 136, 153},
	"lightslategrey":       {119, 136, 153},
	"lightsteelblue":       {176, 196, 222},
	"lightyellow":          {255, 255, 224},
	"lime":                 {0, 255, 0},
	"limegreen":            {50, 205, 50},
	"linen":                {250, 240, 230},
	"magenta":              {255, 0, 255},
	"maroon":               {128, 0, 0},
	"mediumaquamarine":     {102, 205, 170},
	"mediumblue":           {0, 0, 205},
	"mediumorchid":         {186, 85, 211},
	"mediumpurple":         {147, 112, 219},
	"mediumseagreen":       {60, 179, 113},
	"mediumslateblue":      {123, 104, 238},
	"mediumspringgreen":    {0, 250, 154},
	"mediumturquoise":      {72, 209, 204},
	"mediumvioletred":      {199, 21, 133},
	"midnightblue":         {25, 25, 112},
	"mintcream":            {245, 255, 250},
	"mistyrose":            {255, 228, 225},
	"moccasin":             {255, 228, 181},
	"navajowhite":          {255, 222, 173},
	"navy":                 {0, 0, 128},
	"oldlace":              {253, 245, 230},
	"olive":                {128, 128, 0},
	"olivedrab":            {107, 142, 35},
	"orange":               {255, 165, 0},
	"orangered":            {255, 69, 0},
	"orchid":               {218, 112, 214},
	"palegoldenrod":        {238, 232, 170},
	"palegreen":            {152, 251, 152},
	"paleturquoise":        {175, 238, 238},
	"palevioletred":        {219, 112, 147},
	"papayawhip":           {255, 239, 213},
	"peachpuff":            {255, 218, 185},
	"peru":                 {205, 133, 63},
	"pink":                 {255, 192, 203},
	"plum":                 {221, 160, 221},
	"powderblue":           {176, 224, 230},
	"purple":               {128, 0, 128},
	"rebeccapurple":        {102, 51, 153},
	"red":                  {255, 0, 0},
	"rosybrown":            {188, 143, 143},
	"royalblue":            {65, 105, 225},
	"saddlebrown":          {139, 69, 19},
	"salmon":               {250, 128, 114},
	"sandybrown":           {244, 164, 96},
	"seagreen":             {46, 139, 87},
	"seashell":             {255, 245, 238},
	"sienna":               {160, 82, 45},
	"silver":               {192, 192, 192},
	"skyblue":              {135, 206, 235},
	"slateblue":            {106, 90, 205},
	"slategray":            {112, 128, 144},
	"slategrey":            {112, 128, 144},
	"snow":                 {255, 250, 250},
	"springgreen":          {0, 255, 127},
	"steelblue":            {70, 130, 180},
	"tan":                  {210, 180, 140},
	"teal":                 {0, 128, 128},
	"thistle":              {216, 191, 216},
	"tomato":               {255, 99, 71},
	"turquoise":            {64, 224, 208},
	"violet":               {238, 130, 238},
	"wheat":                {245, 222, 179},
	"white":                {255, 255, 255},
	"whitesmoke":           {245, 245, 245},
	"yellow":               {255, 255, 0},
	"yellowgreen":          {154, 205, 50},
}
