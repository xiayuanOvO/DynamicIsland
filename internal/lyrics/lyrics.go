package lyrics

import (
	"log"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/go-ego/gocc"
)

type Line struct {
	At          float64
	Text        string
	Translation string `json:"Translation,omitempty"`
}

type Lines []Line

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
		}
		if line.Translation != "" && !strings.ContainsFunc(line.Translation, func(r rune) bool {
			return unicode.In(r, unicode.Hiragana, unicode.Katakana)
		}) {
			result[i].Translation = converter.Convert(line.Translation)
		}
	}
	return result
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
			t := strings.TrimSpace(translation[j].Text)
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

// TranslationAt returns the translation for the line at index, if any.
func (l Lines) TranslationAt(index int) string {
	if index < 0 || index >= len(l) {
		return ""
	}
	return l[index].Translation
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
			minutes, seconds, timed := strings.Cut(tag, ":")
			if !ok || !timed {
				break
			}
			min, minErr := strconv.ParseUint(minutes, 10, 32)
			sec, secErr := strconv.ParseFloat(strings.Replace(seconds, ":", ".", 1), 64)
			if minErr != nil || secErr != nil || !(sec >= 0 && sec < 60) {
				break
			}
			lines = append(lines, Line{At: float64(min)*60 + sec})
			raw = rest
		}
		if start < len(lines) {
			text := strings.TrimSpace(raw)
			hasText = hasText || text != ""
			for i := start; i < len(lines); i++ {
				lines[i].Text = text
			}
		}
	}
	if !hasText {
		return nil
	}
	for i := range lines {
		lines[i].At = max(0, lines[i].At+offset)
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
