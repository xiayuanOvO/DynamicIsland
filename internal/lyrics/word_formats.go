package lyrics

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
)

const (
	maxKRCInputBytes  = 2 << 20
	maxKRCOutputBytes = 4 << 20
)

var krcKey = [16]byte{64, 71, 97, 119, 94, 50, 116, 71, 81, 54, 49, 45, 206, 210, 110, 105}

// parseYRC parses NetEase Cloud Music word-timed YRC lyrics.
// Format: [lineStartMs,lineDurMs](wordStartMs,wordDurMs,0)word...
func parseYRC(raw string) Lines {
	raw = strings.TrimPrefix(raw, "\ufeff")
	var lines Lines
	for line := range strings.SplitSeq(raw, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "[") {
			continue
		}
		stamp, body, ok := strings.Cut(line[1:], "]")
		if !ok {
			continue
		}
		startStr, durStr, ok := strings.Cut(stamp, ",")
		if !ok {
			continue
		}
		lineStartMs, err1 := strconv.ParseUint(startStr, 10, 64)
		lineDurMs, err2 := strconv.ParseUint(durStr, 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		parsed, ok := parseTimedWordsLine(body, lineStartMs, lineDurMs, '(', ')', false)
		if ok {
			lines = append(lines, parsed)
		}
	}
	if len(lines) == 0 {
		return nil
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

// decryptKRC decodes a raw binary Kugou KRC payload (krc1 header + XOR + zlib).
func decryptKRC(raw []byte) (string, error) {
	if len(raw) <= 4 || len(raw) > maxKRCInputBytes || string(raw[:4]) != "krc1" {
		return "", errors.New("invalid krc header")
	}
	xored := make([]byte, len(raw)-4)
	for i, b := range raw[4:] {
		xored[i] = b ^ krcKey[i%len(krcKey)]
	}
	zr, err := zlib.NewReader(bytes.NewReader(xored))
	if err != nil {
		return "", err
	}
	defer zr.Close()
	out, err := io.ReadAll(io.LimitReader(zr, maxKRCOutputBytes+1))
	if err != nil {
		return "", err
	}
	if len(out) > maxKRCOutputBytes {
		return "", errors.New("krc text too large")
	}
	return string(out), nil
}

// parseKRC parses decrypted Kugou KRC lyrics, including optional [language:] translations.
// Format: [lineStartMs,lineDurMs]<wordOffsetMs,wordDurMs,0>word...
func parseKRC(raw string) Lines {
	raw = strings.TrimPrefix(raw, "\ufeff")
	var lines Lines
	var translations []string
	var offset float64
	for line := range strings.SplitSeq(raw, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "[") {
			continue
		}
		if value, ok := strings.CutPrefix(line, "[offset:"); ok {
			if ms, err := strconv.ParseInt(strings.TrimSuffix(value, "]"), 10, 32); err == nil {
				offset = float64(ms) / 1000
			}
			continue
		}
		if value, ok := strings.CutPrefix(line, "[language:"); ok {
			translations = parseKRCLanguage(strings.TrimSuffix(value, "]"))
			continue
		}
		stamp, body, ok := strings.Cut(line[1:], "]")
		if !ok {
			continue
		}
		startStr, durStr, ok := strings.Cut(stamp, ",")
		if !ok {
			continue
		}
		lineStartMs, err1 := strconv.ParseUint(startStr, 10, 64)
		lineDurMs, err2 := strconv.ParseUint(durStr, 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		parsed, ok := parseTimedWordsLine(body, lineStartMs, lineDurMs, '<', '>', true)
		if ok {
			lines = append(lines, parsed)
		}
	}
	if len(lines) == 0 {
		return nil
	}
	if len(translations) > 0 {
		for i := range lines {
			if i < len(translations) {
				t := strings.TrimSpace(translations[i])
				if t != "" && !strings.EqualFold(t, lines[i].Text) {
					lines[i].Translation = t
				}
			}
		}
	}
	if offset != 0 {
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

func parseKRCLanguage(encoded string) []string {
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return nil
	}
	var payload struct {
		Content []struct {
			Type         int        `json:"type"`
			LyricContent [][]string `json:"lyricContent"`
		} `json:"content"`
	}
	if json.Unmarshal(data, &payload) != nil {
		return nil
	}
	for _, entry := range payload.Content {
		if entry.Type != 1 || len(entry.LyricContent) == 0 {
			continue
		}
		out := make([]string, len(entry.LyricContent))
		for i, parts := range entry.LyricContent {
			out[i] = strings.TrimSpace(strings.Join(parts, ""))
		}
		return out
	}
	return nil
}

// parseTimedWordsLine parses a line body where each word is preceded by a delimited
// timing tag: (startMs,durMs,0)word for YRC or <offsetMs,durMs,0>word for KRC.
func parseTimedWordsLine(body string, lineStartMs, lineDurMs uint64, openChar, closeChar byte, relative bool) (Line, bool) {
	type tag struct {
		open, close int
		startMs     uint64
		durMs       uint64
	}
	var tags []tag
	for i := 0; i < len(body); i++ {
		if body[i] != openChar {
			continue
		}
		relClose := strings.IndexByte(body[i+1:], closeChar)
		if relClose < 0 {
			break
		}
		closeIdx := i + 1 + relClose
		parts := strings.Split(body[i+1:closeIdx], ",")
		if len(parts) >= 2 && len(parts) <= 3 {
			v0, e0 := strconv.ParseUint(parts[0], 10, 64)
			v1, e1 := strconv.ParseUint(parts[1], 10, 64)
			validThird := true
			if len(parts) == 3 {
				_, e2 := strconv.ParseUint(parts[2], 10, 64)
				validThird = e2 == nil
			}
			if e0 == nil && e1 == nil && validThird {
				ws := v0
				if relative {
					ws = lineStartMs + v0
				}
				tags = append(tags, tag{open: i, close: closeIdx, startMs: ws, durMs: v1})
				i = closeIdx
			}
		}
	}

	lineAt := float64(lineStartMs) / 1000
	lineEnd := float64(lineStartMs+lineDurMs) / 1000
	if len(tags) == 0 {
		text := strings.TrimSpace(body)
		if text == "" {
			return Line{}, false
		}
		return Line{At: lineAt, End: lineEnd, Text: text}, true
	}

	var rawWords []Word
	var plain strings.Builder
	if prefix := body[:tags[0].open]; prefix != "" {
		plain.WriteString(prefix)
	}
	for i, t := range tags {
		nextOpen := len(body)
		if i+1 < len(tags) {
			nextOpen = tags[i+1].open
		}
		wordText := body[t.close+1 : nextOpen]
		if wordText == "" {
			continue
		}
		plain.WriteString(wordText)
		startSec := float64(t.startMs) / 1000
		endSec := float64(t.startMs+t.durMs) / 1000
		if endSec > startSec && endSec-startSec <= 60 {
			rawWords = append(rawWords, Word{Text: wordText, Start: startSec, End: endSec})
		} else if endSec == startSec && len(rawWords) > 0 && isPunctuationOrSpace(wordText) {
			rawWords[len(rawWords)-1].Text += wordText
		}
	}

	text := strings.TrimSpace(plain.String())
	if text == "" {
		return Line{}, false
	}

	words := normalizeLineWords(rawWords, text, lineAt)
	if len(words) > 0 {
		lineEnd = max(lineEnd, words[len(words)-1].End)
	}
	return Line{At: lineAt, End: lineEnd, Text: text, Words: words}, true
}

func normalizeLineWords(words []Word, text string, lineAt float64) []Word {
	if len(words) == 0 {
		return nil
	}
	// Trim leading/trailing whitespace tokens to match strings.TrimSpace(plain).
	for len(words) > 0 {
		trimmed := strings.TrimLeft(words[0].Text, " \t\r\n")
		if trimmed == "" {
			words = words[1:]
			continue
		}
		words[0].Text = trimmed
		break
	}
	for len(words) > 0 {
		trimmed := strings.TrimRight(words[len(words)-1].Text, " \t\r\n")
		if trimmed == "" {
			words = words[:len(words)-1]
			continue
		}
		words[len(words)-1].Text = trimmed
		break
	}
	if len(words) == 0 {
		return nil
	}

	var joined strings.Builder
	for i := range words {
		if words[i].Start < lineAt-0.05 {
			return nil
		}
		if words[i].Start < lineAt {
			words[i].Start = lineAt
		}
		if i > 0 && words[i].Start < words[i-1].End {
			// Allow tiny timestamp overlap common in YRC/KRC by clamping to previous end.
			if words[i-1].End-words[i].Start > 0.25 {
				return nil
			}
			words[i].Start = words[i-1].End
		}
		if words[i].End <= words[i].Start {
			words[i].End = words[i].Start + 0.01
		}
		joined.WriteString(words[i].Text)
	}
	if joined.String() != text {
		return nil
	}
	return words
}
