package lyrics

import (
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"
)

const (
	alignStep    = 0.04 // seconds, close to the 32 ms spectrum cadence
	alignRadius  = 20
	maxAlignment = alignRadius * alignStep
	minPhrases   = 6
)

func phraseStart(line Line) float64 {
	if len(line.Words) > 0 {
		return line.Words[0].Start
	}
	return line.At
}

// Use only unambiguous phrases shared with another provider. Repeated
// choruses can otherwise pair a line with the wrong part of a recording.
func withTimingReferences(best scoredLyrics, candidates []scoredLyrics) Lines {
	var result Lines
	most := 0
	for _, other := range candidates {
		if other.priority == best.priority || len(other.lines) < minPhrases {
			continue
		}
		times := make(map[string]float64, len(other.lines))
		for _, line := range other.lines {
			key := strings.Join(strings.Fields(line.Text), "")
			if _, exists := times[key]; exists {
				times[key] = 0
			} else {
				times[key] = phraseStart(line)
			}
		}
		refs := make([]float64, len(best.lines))
		count := 0
		for i, line := range best.lines {
			key := strings.Join(strings.Fields(line.Text), "")
			if at := times[key]; key != "" && at > 0 && math.Abs(at-phraseStart(line)) <= maxAlignment {
				refs[i] = at
				count++
			}
		}
		if count >= minPhrases && count > most {
			most = count
			result = slices.Clone(best.lines)
			for i, at := range refs {
				result[i].ReferenceAt = at
			}
		}
	}
	if result != nil {
		return result
	}
	return best.lines
}

type onsetWindow [2*alignRadius + 1]float64

// Alignment estimates a single offset from independent, non-overlapping
// phrase windows. Only relative strengths are retained, never PCM.
type Alignment struct {
	lines  Lines
	next   int
	last   float64
	window onsetWindow
	votes  [12]onsetWindow
	count  int
}

func NewAlignment(lines Lines) *Alignment {
	var phrases Lines
	for _, line := range lines {
		at := phraseStart(line)
		if at < maxAlignment || !strings.ContainsFunc(line.Text, unicode.IsLetter) ||
			strings.ContainsAny(line.Text, ":：") || len(phrases) > 0 && at-phraseStart(phrases[len(phrases)-1]) < 2*maxAlignment+alignStep {
			continue
		}
		phrases = append(phrases, line)
	}
	if len(phrases) < minPhrases {
		return nil
	}
	return &Alignment{lines: phrases}
}

// Observe takes unadjusted playback seconds and a vocal-band onset strength.
// A positive playback offset advances lyrics, opposite to the observed delay.
func (a *Alignment) Observe(position, strength float64) (offset float64, done bool) {
	if a.last == 0 || position <= a.last || position-a.last > 0.16 {
		a.next = sort.Search(len(a.lines), func(i int) bool { return phraseStart(a.lines[i])-maxAlignment >= position })
		a.count = 0
		a.window = onsetWindow{}
	}
	a.last = position
	if a.next == len(a.lines) {
		return 0, true
	}
	line := a.lines[a.next]
	delta := position - phraseStart(line)
	if delta < -maxAlignment {
		return 0, false
	}
	if delta <= maxAlignment {
		i := alignRadius + int(math.Round(delta/alignStep))
		a.window[i] = max(a.window[i], strength)
		return 0, false
	}

	a.next++
	window := a.window
	a.window = onsetWindow{}
	peak := slices.Max(window[:])
	vote := &a.votes[a.count%len(a.votes)]
	*vote = onsetWindow{}
	a.count++
	if peak >= 0.012 {
		for i := range vote {
			// Allow one frame of jitter. A second timeline can reinforce a
			// measured peak but cannot manufacture evidence in silence.
			value := window[i]
			if i > 0 {
				value = max(value, 0.8*window[i-1])
			}
			if i+1 < len(window) {
				value = max(value, 0.8*window[i+1])
			}
			lag := float64(i-alignRadius) * alignStep
			if line.ReferenceAt > 0 && math.Abs(phraseStart(line)+lag-line.ReferenceAt) < 0.08 {
				value *= 1.12
			}
			vote[i] = min(1, value/peak)
		}
	}
	n := min(a.count, len(a.votes))
	if n >= minPhrases {
		var scores onsetWindow
		for _, row := range a.votes[:n] {
			for i, v := range row {
				scores[i] += v
			}
		}
		winner := slices.Index(scores[:], slices.Max(scores[:]))
		var rival float64
		for i, score := range scores {
			if i < winner-2 || i > winner+2 {
				rival = max(rival, score)
			}
		}
		// A beat grid produces several comparable peaks. Require a unique
		// winner with support across the majority of independent phrases.
		if scores[winner] >= 0.68*float64(n) && scores[winner]-rival >= 0.22*float64(n) {
			offset = float64(alignRadius-winner) * alignStep
			if math.Abs(offset) < 0.08 {
				offset = 0
			}
			return offset, true
		}
	}
	return 0, a.next == len(a.lines) || a.count >= 24
}
