// Package searchnorm provides unified text normalization and matching for in-memory and SQLite search.
package searchnorm

import (
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Query holds a pre-normalized search query for repeated matching.
type Query struct {
	Norm            string
	Compact         string
	Words           []string
	Translit        string
	TranslitCompact string
	TranslitWords   []string
	HasInput        bool
}

// Doc holds pre-normalized fields of a searchable item.
type Doc struct {
	CompactFields         []string
	NormAll               string
	TranslitCompactFields []string
	TranslitAll           string
}

// Field holds normalized and transliterated forms of a single field for relevance ranking.
type Field struct {
	Norm            string
	Compact         string
	Translit        string
	TranslitCompact string
}

var latinHomoglyphs = map[rune]rune{
	'a': 'а',
	'b': 'в',
	'c': 'с',
	'e': 'е',
	'h': 'н',
	'k': 'к',
	'm': 'м',
	'o': 'о',
	'p': 'р',
	't': 'т',
	'x': 'х',
	'y': 'у',
}

// Normalize folds case, strips all diacritics, turns separators into single spaces,
// and normalizes Latin lookalike homoglyphs in mixed Cyrillic text.
func Normalize(value string) string {
	if value == "" {
		return ""
	}
	lower := strings.ToLower(value)
	decomposed := norm.NFKD.String(lower)

	var words []string
	var cur strings.Builder
	hasCyrillic := false

	flush := func() {
		if cur.Len() > 0 {
			words = append(words, cur.String())
			cur.Reset()
		}
	}

	for _, r := range decomposed {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if unicode.In(r, unicode.Cyrillic) {
				hasCyrillic = true
			}
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()

	if len(words) == 0 {
		return ""
	}
	if hasCyrillic {
		for i, w := range words {
			words[i] = foldWordHomoglyphs(w)
		}
	}
	return strings.Join(words, " ")
}

// Compact strips spaces from an already-normalized string.
func Compact(normalized string) string {
	return strings.ReplaceAll(normalized, " ", "")
}

// NormalizeCompact normalizes value and removes spaces between tokens.
func NormalizeCompact(value string) string {
	return Compact(Normalize(value))
}

var cyrillicTranslit = map[rune]string{
	'а': "a",
	'б': "b",
	'в': "v",
	'г': "g",
	'д': "d",
	'е': "e",
	'ж': "zh",
	'з': "z",
	'и': "i",
	'к': "k",
	'л': "l",
	'м': "m",
	'н': "n",
	'о': "o",
	'п': "p",
	'р': "r",
	'с': "s",
	'т': "t",
	'у': "u",
	'ф': "f",
	'х': "h",
	'ц': "ts",
	'ч': "ch",
	'ш': "sh",
	'щ': "sh",
	'ъ': "",
	'ы': "i",
	'ь': "",
	'э': "e",
	'ю': "iu",
	'я': "ia",
}

func hasPrefixRunes(runes []rune, pos int, prefix string) bool {
	var i int
	for _, r := range prefix {
		if pos+i >= len(runes) || runes[pos+i] != r {
			return false
		}
		i++
	}
	return true
}

// Transliterate maps an already-normalized string to a canonical Cyrillic/Latin phonetic form.
func Transliterate(normalized string) string {
	if normalized == "" {
		return ""
	}
	runes := []rune(normalized)
	var out strings.Builder
	out.Grow(len(normalized))
	for i := 0; i < len(runes); {
		switch {
		case hasPrefixRunes(runes, i, "shch"):
			out.WriteString("sh")
			i += 4
			continue
		case hasPrefixRunes(runes, i, "sch"):
			out.WriteString("sh")
			i += 3
			continue
		case hasPrefixRunes(runes, i, "ph"):
			out.WriteString("f")
			i += 2
			continue
		case hasPrefixRunes(runes, i, "kh"):
			out.WriteString("h")
			i += 2
			continue
		case hasPrefixRunes(runes, i, "ck"):
			out.WriteString("k")
			i += 2
			continue
		case hasPrefixRunes(runes, i, "ch"):
			out.WriteString("ch")
			i += 2
			continue
		}
		r := runes[i]
		if mapped, ok := cyrillicTranslit[r]; ok {
			out.WriteString(mapped)
		} else {
			switch r {
			case 'w':
				out.WriteByte('v')
			case 'y':
				out.WriteByte('i')
			case 'x':
				out.WriteString("ks")
			case 'q':
				out.WriteByte('k')
			case 'c':
				if i+1 < len(runes) && (runes[i+1] == 'e' || runes[i+1] == 'i' || runes[i+1] == 'y') {
					out.WriteByte('s')
				} else {
					out.WriteByte('k')
				}
			default:
				out.WriteRune(r)
			}
		}
		i++
	}
	return strings.Join(strings.Fields(out.String()), " ")
}

// PrepareQuery builds a reusable normalized query from raw user input.
func PrepareQuery(raw string) Query {
	normalized := Normalize(raw)
	if normalized == "" {
		return Query{HasInput: strings.TrimSpace(raw) != ""}
	}
	q := Query{
		Norm:     normalized,
		Compact:  Compact(normalized),
		Words:    strings.Split(normalized, " "),
		HasInput: true,
	}
	if tr := Transliterate(normalized); tr != "" {
		q.Translit = tr
		q.TranslitCompact = Compact(tr)
		q.TranslitWords = strings.Split(tr, " ")
	}
	return q
}

// PrepareDoc precomputes normalized and compact searchable representations for fields.
func PrepareDoc(fields ...string) Doc {
	normFields := make([]string, 0, len(fields))
	compactFields := make([]string, 0, len(fields))
	translitFields := make([]string, 0, len(fields))
	translitCompactFields := make([]string, 0, len(fields))
	for _, field := range fields {
		n := Normalize(field)
		if n == "" {
			continue
		}
		normFields = append(normFields, n)
		compactFields = append(compactFields, Compact(n))
		if tr := Transliterate(n); tr != "" {
			translitFields = append(translitFields, tr)
			translitCompactFields = append(translitCompactFields, Compact(tr))
		}
	}
	return Doc{
		CompactFields:         compactFields,
		NormAll:               strings.Join(normFields, " "),
		TranslitCompactFields: translitCompactFields,
		TranslitAll:           strings.Join(translitFields, " "),
	}
}

// IndexNorm returns direct and transliterated normalized text joined for substring search.
func (d Doc) IndexNorm() string {
	if d.TranslitAll == "" || d.TranslitAll == d.NormAll {
		return d.NormAll
	}
	if d.NormAll == "" {
		return d.TranslitAll
	}
	return d.NormAll + " " + d.TranslitAll
}

// IndexCompact returns direct and transliterated compact fields joined for substring search.
func (d Doc) IndexCompact() string {
	direct := strings.Join(d.CompactFields, " ")
	translit := strings.Join(d.TranslitCompactFields, " ")
	if translit == "" || translit == direct {
		return direct
	}
	if direct == "" {
		return translit
	}
	return direct + " " + translit
}

func matchesForm(compactFields []string, allNorm, qCompact string, qWords []string) bool {
	if qCompact != "" {
		if slices.ContainsFunc(compactFields, func(cf string) bool {
			return strings.Contains(cf, qCompact)
		}) {
			return true
		}
	}
	if allNorm == "" || len(qWords) == 0 {
		return false
	}
	for _, word := range qWords {
		if !strings.Contains(allNorm, word) {
			return false
		}
	}
	return true
}

// PrepareField precomputes normalized and transliterated forms for a single field.
func PrepareField(raw string) Field {
	n := Normalize(raw)
	if n == "" {
		return Field{}
	}
	f := Field{
		Norm:    n,
		Compact: Compact(n),
	}
	if tr := Transliterate(n); tr != "" {
		f.Translit = tr
		f.TranslitCompact = Compact(tr)
	}
	return f
}

// PrepareFields precomputes normalized and transliterated forms for non-empty values.
func PrepareFields(values []string) []Field {
	if len(values) == 0 {
		return nil
	}
	out := make([]Field, 0, len(values))
	for _, v := range values {
		if f := PrepareField(v); f.Norm != "" {
			out = append(out, f)
		}
	}
	return out
}

func matchFormTier(fieldNorm, fieldCompact, qNorm, qCompact string, qWords []string) int {
	if qNorm == "" || fieldNorm == "" {
		return -1
	}
	if fieldNorm == qNorm || (qCompact != "" && fieldCompact == qCompact) {
		return 0
	}
	if strings.HasPrefix(fieldNorm, qNorm) || (qCompact != "" && strings.HasPrefix(fieldCompact, qCompact)) {
		return 1
	}
	if len(qWords) > 0 {
		fieldWords := strings.Split(fieldNorm, " ")
		allWordPrefixes := true
		for _, qw := range qWords {
			if !slices.ContainsFunc(fieldWords, func(fw string) bool {
				return strings.HasPrefix(fw, qw)
			}) {
				allWordPrefixes = false
				break
			}
		}
		if allWordPrefixes {
			return 2
		}
	}
	if qCompact != "" && strings.Contains(fieldCompact, qCompact) {
		return 3
	}
	if len(qWords) > 0 {
		for _, qw := range qWords {
			if !strings.Contains(fieldNorm, qw) {
				return -1
			}
		}
		return 3
	}
	return -1
}

func rankField(f Field, q Query) int {
	best := -1
	if t := matchFormTier(f.Norm, f.Compact, q.Norm, q.Compact, q.Words); t >= 0 {
		best = t * 2
	}
	if q.Translit != "" && f.Translit != "" {
		if t := matchFormTier(f.Translit, f.TranslitCompact, q.Translit, q.TranslitCompact, q.TranslitWords); t >= 0 {
			candidate := t*2 + 1
			if best < 0 || candidate < best {
				best = candidate
			}
		}
	}
	return best
}

// RankFields returns the best match rank (0..7, lower is better) across fields, or -1 if none match.
func RankFields(fields []Field, q Query) int {
	best := -1
	for _, f := range fields {
		if r := rankField(f, q); r >= 0 && (best < 0 || r < best) {
			best = r
		}
	}
	return best
}

// RelevanceRank scores how well an item's name, aliases, and fallback doc match q (0..17, lower is better).
func RelevanceRank(name Field, aliases []Field, doc Doc, q Query) int {
	if q.Norm == "" {
		return 0
	}
	if r := rankField(name, q); r >= 0 {
		return r
	}
	if r := RankFields(aliases, q); r >= 0 {
		return 8 + r
	}
	if doc.MatchesDirect(q) {
		return 16
	}
	return 17
}

// MatchesDirect reports whether d matches q without transliteration.
func (d Doc) MatchesDirect(q Query) bool {
	if q.Norm == "" {
		return !q.HasInput
	}
	return matchesForm(d.CompactFields, d.NormAll, q.Compact, q.Words)
}

// Matches reports whether d matches q directly or via Cyrillic/Latin transliteration.
func (d Doc) Matches(q Query) bool {
	if d.MatchesDirect(q) {
		return true
	}
	if q.Norm == "" || q.Translit == "" {
		return false
	}
	return matchesForm(d.TranslitCompactFields, d.TranslitAll, q.TranslitCompact, q.TranslitWords)
}

func foldWordHomoglyphs(word string) string {
	hasCyrillic := false
	hasLatin := false
	allConvertible := true
	runeCount := 0
	for _, r := range word {
		runeCount++
		switch {
		case unicode.In(r, unicode.Cyrillic):
			hasCyrillic = true
		case r >= 'a' && r <= 'z':
			hasLatin = true
			if _, ok := latinHomoglyphs[r]; !ok {
				allConvertible = false
			}
		case unicode.IsDigit(r):
		default:
			allConvertible = false
		}
	}
	if !hasLatin {
		return word
	}
	if !allConvertible || (!hasCyrillic && runeCount > 2) {
		return word
	}
	var out strings.Builder
	out.Grow(len(word))
	for _, r := range word {
		if mapped, ok := latinHomoglyphs[r]; ok {
			out.WriteRune(mapped)
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}
