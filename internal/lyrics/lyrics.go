package lyrics

import (
	"log"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/go-ego/gocc"
)

type Word struct {
	Text  string  `json:"Text"`
	Start float64 `json:"Start"`
	End   float64 `json:"End"`
}

type Line struct {
	At          float64
	End         float64 `json:"End,omitempty"`
	Text        string
	Translation string `json:"Translation,omitempty"`
	Words       []Word `json:"Words,omitempty"`
}

type Lines []Line

func (l Line) Equal(other Line) bool {
	return l.At == other.At && l.End == other.End && l.Text == other.Text && l.Translation == other.Translation && slices.Equal(l.Words, other.Words)
}

var simplifiedChinese = sync.OnceValue(func() *gocc.Converter {
	converter, err := gocc.New("t2s")
	if err != nil {
		log.Printf("initialize lyric conversion: %v", err)
	}
	return converter
})

func simplifyText(s string) string {
	if s == "" || strings.ContainsFunc(s, func(r rune) bool {
		return unicode.In(r, unicode.Hiragana, unicode.Katakana)
	}) {
		return s
	}
	converter := simplifiedChinese()
	if converter == nil {
		return s
	}
	return converter.Convert(s)
}

// Simplified returns display lyrics without changing the source lines.
func (l Lines) Simplified() Lines {
	if len(l) == 0 {
		return l
	}
	converter := simplifiedChinese()
	if converter == nil {
		return l
	}
	result := slices.Clone(l)
	for i, line := range result {
		// Preserve Japanese lines that contain kana and share kanji with Chinese.
		if !strings.ContainsFunc(line.Text, func(r rune) bool {
			return unicode.In(r, unicode.Hiragana, unicode.Katakana)
		}) {
			result[i].Text = converter.Convert(line.Text)
			if len(line.Words) > 0 {
				words := slices.Clone(line.Words)
				for j := range words {
					words[j].Text = converter.Convert(words[j].Text)
				}
				result[i].Words = words
			}
		}
		if line.Translation != "" && !strings.ContainsFunc(line.Translation, func(r rune) bool {
			return unicode.In(r, unicode.Hiragana, unicode.Katakana)
		}) {
			result[i].Translation = converter.Convert(line.Translation)
		}
	}
	return result
}

// Some lyric providers use "//" for lines without a translation.
func translationText(text string) string {
	text = strings.TrimSpace(text)
	if text == "//" {
		return ""
	}
	return text
}

// MergeTranslation attaches translated lyric lines to base lines with matching timestamps.
func MergeTranslation(base, translation Lines) Lines {
	if len(base) == 0 || len(translation) == 0 {
		return base
	}
	const tolerance = 0.15
	result := slices.Clone(base)
	ti := 0
	for i, line := range result {
		if strings.TrimSpace(line.Text) == "" {
			continue
		}
		for ti < len(translation) && translation[ti].At < line.At-tolerance {
			ti++
		}
		bestIdx := -1
		bestDiff := tolerance + 1
		for j := ti; j < len(translation) && translation[j].At <= line.At+tolerance; j++ {
			t := translationText(translation[j].Text)
			if t == "" || strings.EqualFold(t, strings.TrimSpace(line.Text)) {
				continue
			}
			diff := translation[j].At - line.At
			if diff < 0 {
				diff = -diff
			}
			if diff < bestDiff {
				bestDiff = diff
				bestIdx = j
			}
		}
		if bestIdx >= 0 {
			result[i].Translation = strings.TrimSpace(translation[bestIdx].Text)
		}
	}
	return result
}

// fillTranslations keeps the selected recording's text and timing. A repeated
// phrase must be the unique nearest match in both directions.
func fillTranslations(base, source Lines) Lines {
	if len(base) == 0 || !source.HasTranslation() {
		return base
	}
	key := func(text string) string {
		text = strings.Map(func(r rune) rune {
			if unicode.IsPunct(r) {
				return -1
			}
			return unicode.ToLower(r)
		}, simplifyText(text))
		return strings.Join(strings.Fields(text), " ")
	}
	nearest := func(lines Lines, at float64, original string) int {
		const tolerance = 0.35
		start := sort.Search(len(lines), func(i int) bool { return lines[i].At >= at-tolerance })
		best, distance := -1, math.Inf(1)
		for i := start; i < len(lines) && lines[i].At <= at+tolerance; i++ {
			if key(lines[i].Text) != original {
				continue
			}
			d := math.Abs(lines[i].At - at)
			if math.Abs(d-distance) < 0.001 {
				best = -1
			} else if d < distance {
				best, distance = i, d
			}
		}
		return best
	}
	var result Lines
	for i, line := range base {
		if base.TranslationAt(i) != "" {
			continue
		}
		original := key(line.Text)
		if original == "" {
			continue
		}
		j := nearest(source, line.At, original)
		if j < 0 || nearest(base, source[j].At, original) != i {
			continue
		}
		translation := source.TranslationAt(j)
		if translation == "" || key(translation) == original {
			continue
		}
		if result == nil {
			result = slices.Clone(base)
		}
		result[i].Translation = translation
	}
	if result == nil {
		return base
	}
	return result
}

// LineAt returns the line at index, if any.
func (l Lines) LineAt(index int) (Line, bool) {
	if index < 0 || index >= len(l) {
		return Line{}, false
	}
	return l[index], true
}

// HasWords reports whether at least one line carries word-level timestamps.
func (l Lines) HasWords() bool {
	for _, line := range l {
		if len(line.Words) > 0 {
			return true
		}
	}
	return false
}

// HasTranslation reports whether any line has a translation.
func (l Lines) HasTranslation() bool {
	for i := range l {
		if l.TranslationAt(i) != "" {
			return true
		}
	}
	return false
}

// TranslationAt returns the translation for the line at index, if any.
func (l Lines) TranslationAt(index int) string {
	if index < 0 || index >= len(l) {
		return ""
	}
	return translationText(l[index].Translation)
}

func parseStamp(tag string) (float64, bool) {
	minutes, seconds, timed := strings.Cut(tag, ":")
	if !timed {
		return 0, false
	}
	min, minErr := strconv.ParseUint(minutes, 10, 32)
	sec, secErr := strconv.ParseFloat(strings.Replace(seconds, ":", ".", 1), 64)
	if minErr != nil || secErr != nil || !(sec >= 0 && sec < 60) {
		return 0, false
	}
	return float64(min)*60 + sec, true
}

// parseEnhancedWords extracts <mm:ss.xxx> word timing from a lyric line body.
// It returns the plain text and valid word segments (nil if timing is absent or incomplete).
func parseEnhancedWords(body string, lineAt float64) (string, []Word) {
	if !strings.Contains(body, "<") {
		return body, nil
	}
	type mark struct {
		start int
		end   int
		at    float64
	}
	var marks []mark
	for i := 0; i < len(body); i++ {
		if body[i] != '<' {
			continue
		}
		closeRel := strings.IndexByte(body[i+1:], '>')
		if closeRel < 0 {
			break
		}
		closeIdx := i + 1 + closeRel
		if at, ok := parseStamp(body[i+1 : closeIdx]); ok {
			marks = append(marks, mark{start: i, end: closeIdx + 1, at: at})
			i = closeIdx
		}
	}
	if len(marks) < 2 {
		return body, nil
	}

	var plain strings.Builder
	cursor := 0
	for _, m := range marks {
		plain.WriteString(body[cursor:m.start])
		cursor = m.end
	}
	plain.WriteString(body[cursor:])
	text := plain.String()

	var words []Word
	for i := 0; i+1 < len(marks); i++ {
		word := body[marks[i].end:marks[i+1].start]
		if word == "" {
			continue
		}
		startAt, endAt := marks[i].at, marks[i+1].at
		if endAt > startAt && endAt-startAt <= 60 {
			words = append(words, Word{Text: word, Start: startAt, End: endAt})
		} else if endAt == startAt && isPunctuationOrSpace(word) && len(words) > 0 {
			words[len(words)-1].Text += word
		}
	}
	if len(words) == 0 {
		return text, nil
	}

	var joined strings.Builder
	for i, w := range words {
		if w.Start < lineAt-0.001 || (i > 0 && w.Start < words[i-1].End-0.001) {
			return text, nil
		}
		joined.WriteString(w.Text)
	}
	if joined.String() != text {
		return text, nil
	}
	return text, words
}

func isPunctuationOrSpace(s string) bool {
	for _, r := range s {
		if !unicode.IsSpace(r) && !unicode.IsPunct(r) && !unicode.IsSymbol(r) {
			return false
		}
	}
	return true
}

func Parse(text string) Lines {
	var lines Lines
	var offset float64
	hasText := false
	for raw := range strings.SplitSeq(strings.TrimPrefix(text, "\ufeff"), "\n") {
		raw = strings.TrimSpace(raw)
		if value, ok := strings.CutPrefix(raw, "[offset:"); ok {
			if ms, err := strconv.ParseInt(strings.TrimSuffix(value, "]"), 10, 32); err == nil {
				offset = float64(ms) / 1000
			}
			continue
		}

		start := len(lines)
		for strings.HasPrefix(raw, "[") {
			tag, rest, ok := strings.Cut(raw[1:], "]")
			if !ok {
				break
			}
			at, timed := parseStamp(tag)
			if !timed {
				break
			}
			lines = append(lines, Line{At: at})
			raw = rest
		}
		if start < len(lines) {
			body := strings.TrimSpace(raw)
			for i := start; i < len(lines); i++ {
				plain, words := parseEnhancedWords(body, lines[i].At)
				plain = strings.TrimSpace(plain)
				hasText = hasText || plain != ""
				lines[i].Text = plain
				if len(words) > 0 && strings.TrimSpace(plain) == plain {
					lines[i].Words = words
					lines[i].End = words[len(words)-1].End
				}
			}
		}
	}
	if !hasText {
		return nil
	}
	for i := range lines {
		lines[i].At = max(0, lines[i].At+offset)
		if lines[i].End > 0 {
			lines[i].End = max(0, lines[i].End+offset)
		}
		for j := range lines[i].Words {
			lines[i].Words[j].Start = max(0, lines[i].Words[j].Start+offset)
			lines[i].Words[j].End = max(0, lines[i].Words[j].End+offset)
		}
	}
	slices.SortStableFunc(lines, func(a, b Line) int {
		if a.At < b.At {
			return -1
		}
		if a.At > b.At {
			return 1
		}
		return 0
	})
	return lines
}

func (l Lines) Current(position float64) (text string, next float64) {
	rows, _, next := l.Surrounding(position)
	return rows[1], next
}

// Surrounding returns the adjacent text, the active line's index (-1 before
// the first line), and the timestamp of the next line.
func (l Lines) Surrounding(position float64) (rows [3]string, index int, next float64) {
	i := sort.Search(len(l), func(i int) bool { return l[i].At > position })
	if i > 0 {
		rows[1] = l[i-1].Text
		for prev := i - 2; prev >= 0; prev-- {
			if rows[0] = l[prev].Text; rows[0] != "" {
				break
			}
		}
	}
	if i < len(l) {
		next = l[i].At
		for _, line := range l[i:] {
			if rows[2] = line.Text; rows[2] != "" {
				break
			}
		}
	}
	return rows, i - 1, next
}

// Upcoming returns up to count non-empty lyric texts after index.
func (l Lines) Upcoming(index, count int) []string {
	if count <= 0 {
		return nil
	}
	start := max(0, index+1)
	if start >= len(l) {
		return nil
	}
	out := make([]string, 0, count)
	for _, line := range l[start:] {
		if line.Text == "" {
			continue
		}
		out = append(out, line.Text)
		if len(out) == count {
			break
		}
	}
	return out
}
