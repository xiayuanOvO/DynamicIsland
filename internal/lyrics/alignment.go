package lyrics

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"
)

const (
	alignStep       = 0.04 // seconds, close to the 32 ms spectrum cadence
	alignRadius     = 20
	maxAlignment    = alignRadius * alignStep
	minPhrases      = 6
	wordContrast    = 0.14
	sectionContrast = 0.055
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

// Alignment keeps only onset strengths. With anchors at least 120 ms apart, at most
// 14 windows overlap within the 1.6 s search interval.
type Alignment struct {
	anchors                     []float64
	refs                        []float64
	consensus                   float64
	words                       bool
	next                        int
	last                        float64
	windows                     [16]onsetWindow
	votes                       [64]onsetWindow
	count                       int
	pendingAt                   int
	pendingBin                  int
	sections                    [5]int
	sectionScores               [5]onsetWindow
	rawSection                  onsetWindow
	reason                      string
	candidate, contrast, margin float64
	resets                      int
	exhausted                   bool
}

// String reports aggregate evidence only, without lyrics or audio samples.
func (a *Alignment) String() string {
	mode := "phrase"
	if a.words {
		mode = "word"
	}
	return fmt.Sprintf("state=%s mode=%s anchors=%d resets=%d candidate=%.0fms contrast=%.3f margin=%.3f", a.reason, mode, a.count, a.resets, a.candidate*1000, a.contrast, a.margin)
}

func NewAlignment(lines Lines) *Alignment {
	var phrases, refs, words, delays []float64
	for _, line := range lines {
		at := phraseStart(line)
		if at < maxAlignment || !strings.ContainsFunc(line.Text, unicode.IsLetter) || strings.ContainsAny(line.Text, ":：") {
			continue
		}
		if len(phrases) == 0 || at-phrases[len(phrases)-1] >= 2*maxAlignment+alignStep {
			phrases = append(phrases, at)
			refs = append(refs, line.ReferenceAt)
		}
		if line.ReferenceAt > 0 {
			delays = append(delays, line.ReferenceAt-at)
		}
		for _, w := range line.Words {
			if w.Start >= maxAlignment && (len(words) == 0 || w.Start-words[len(words)-1] >= 0.12) && strings.ContainsFunc(w.Text, unicode.IsLetter) {
				words = append(words, w.Start)
			}
		}
	}
	if len(phrases) < minPhrases {
		return nil
	}
	if len(words) >= 32 && len(words) >= 2*len(phrases) {
		a := &Alignment{anchors: words, words: true}
		// A second timeline is useful only if most shared phrases agree.
		if len(delays) >= minPhrases {
			slices.Sort(delays)
			median := delays[len(delays)/2]
			support := 0
			for _, d := range delays {
				if math.Abs(d-median) <= 0.12 {
					support++
				}
			}
			if support*5 >= len(delays)*3 {
				a.consensus = median
			}
		}
		return a
	}
	return &Alignment{anchors: phrases, refs: refs}
}

// UsesWords reports which timeline was selected after validating the lyrics.
func (a *Alignment) UsesWords() bool { return a.words }

// Exhausted reports that playback ran out of anchors without a decision.
func (a *Alignment) Exhausted() bool {
	return a.exhausted
}

// Observe takes raw player seconds. A positive playback offset advances lyrics.
func (a *Alignment) Observe(position, strength float64) (float64, bool) {
	if a.last == 0 || position <= a.last || position-a.last > 0.16 {
		if a.last != 0 {
			a.resets++
		}
		a.exhausted = false
		a.reason = "sampling"
		a.candidate, a.contrast, a.margin = 0, 0, 0
		a.next = sort.SearchFloat64s(a.anchors, position+maxAlignment)
		a.count = 0
		a.pendingAt = 0
		clear(a.sections[:])
		clear(a.sectionScores[:])
		clear(a.rawSection[:])
		clear(a.windows[:])
	}
	a.last = position
	for j := a.next; j < len(a.anchors); j++ {
		delta := position - a.anchors[j]
		if delta < -maxAlignment {
			break
		}
		window := &a.windows[j%len(a.windows)]
		if delta <= maxAlignment {
			i := alignRadius + int(math.Round(delta/alignStep))
			window[i] = max(window[i], strength)
			continue
		}
		a.next++
		var ref float64
		if !a.words && a.refs[j] > 0 {
			ref = a.refs[j] - a.anchors[j]
		}
		offset, ok := a.vote(*window, ref)
		*window = onsetWindow{}
		if ok && a.words && offset != 0 && !a.supportsWordShift(offset) {
			a.reason = "ambiguous-word-shift"
			continue
		}
		if ok {
			return offset, true
		}
	}
	if a.next == len(a.anchors) {
		a.exhausted = true
		a.reason = "insufficient-" + a.reason
		return 0, true
	}
	return 0, false
}

// A beat one word away can win even in several independent sections.
// Require a gain over the original timing across the full window, and a
// distinct peak on words that won't land on a neighbor's original onset.
func (a *Alignment) supportsWordShift(offset float64) bool {
	const tolerance = 2 * alignStep
	var scores onsetWindow
	var count int
	var original, shifted float64
	bin := alignRadius - int(math.Round(offset/alignStep))
	for back := range min(a.count, len(a.votes)) {
		vote := &a.votes[(a.count-1-back)%len(a.votes)]
		original += vote[alignRadius]
		shifted += vote[bin]
		index := a.next - 1 - back
		at := a.anchors[index] - offset
		j := sort.SearchFloat64s(a.anchors, at-tolerance)
		if j == index {
			j++
		}
		if j < len(a.anchors) && a.anchors[j] <= at+tolerance {
			continue
		}
		for i, value := range vote {
			scores[i] += value
		}
		count++
	}
	if count < minPhrases || shifted <= original {
		return false
	}
	_, mean, _ := scores.peak()
	minGain := wordContrast
	if a.reason == "section-consensus" || a.reason == "shared-peak" {
		minGain = sectionContrast
	}
	return scores[bin]-mean >= minGain*float64(count)
}

func (a *Alignment) vote(window onsetWindow, ref float64) (float64, bool) {
	limit, minimum := 12, minPhrases
	if a.words {
		limit, minimum = len(a.votes), 32
	}
	vote := &a.votes[a.count%limit]
	*vote = onsetWindow{}
	a.count++
	peak := slices.Max(window[:])
	if peak >= 0.012 || a.words && peak >= 0.004 {
		for i := range vote {
			value := window[i]
			if a.words {
				a.rawSection[i] += value / peak
			}
			if i > 0 {
				value = max(value, 0.8*window[i-1])
			}
			if i+1 < len(window) {
				value = max(value, 0.8*window[i+1])
			}
			lag := float64(i-alignRadius) * alignStep
			if ref != 0 && math.Abs(lag-ref) < 0.08 {
				value *= 1.12
			}
			vote[i] = min(1, value/peak)
		}
	}
	if a.words && a.count%minimum == 0 {
		if bin, ok := a.sectionConsensus(minimum); ok {
			a.candidate = float64(alignRadius-bin) * alignStep
			if math.Abs(a.candidate) < 0.08 {
				a.reason = "aligned"
				return 0, true
			}
			return a.candidate, true
		}
	}
	n := min(a.count, limit)
	if a.pendingAt > 0 && a.count-a.pendingAt >= minimum {
		n = min(n, a.count-a.pendingAt)
	}
	if n < minimum {
		return 0, false
	}
	// Two chronological halves must agree. A loud snare in one section
	// should not decide the offset for the entire recording.
	var scores onsetWindow
	var halves [2]onsetWindow
	for j := range n {
		for i, v := range a.votes[(a.count-n+j)%limit] {
			scores[i] += v
			halves[j*2/n][i] += v
		}
	}
	winner, mean, rival := scores.peak()
	a.candidate = float64(alignRadius-winner) * alignStep
	a.contrast = (scores[winner] - mean) / float64(n)
	a.margin = (scores[winner] - rival) / float64(n)
	a.reason = "weak-or-ambiguous"
	if a.words {
		contrast := scores[winner] - mean
		lag := float64(winner-alignRadius) * alignStep
		corroborated := a.consensus != 0 && math.Abs(lag-a.consensus) <= 0.08
		// Compare prominence above the local background, so two strong
		// competing peaks cannot win just because the recording is loud.
		minContrast := wordContrast
		if corroborated {
			minContrast = 0.10
		}
		if contrast < minContrast*float64(n) || scores[winner]-rival < 0.30*contrast {
			return 0, false
		}
		a.reason = "sections-disagree"
		for _, half := range halves {
			if corroborated {
				var baseline float64
				for _, v := range half {
					baseline += v / float64(len(half))
				}
				if half[winner]-baseline < 0.03*float64(n) {
					return 0, false
				}
			} else if math.Abs(float64(slices.Index(half[:], slices.Max(half[:]))-winner)) > 2 {
				return 0, false
			}
		}
		// Without independent timing, verify a moderate peak on fresh
		// words. Adjacent sliding windows share nearly all their samples.
		// A stronger but different beat in the next section cannot
		// confirm an earlier candidate just by crossing the fast threshold.
		disagrees := a.pendingAt != 0 && a.count-a.pendingAt <= limit && (winner < a.pendingBin-1 || winner > a.pendingBin+1)
		if !corroborated && (disagrees || contrast < 0.25*float64(n)) {
			a.reason = "awaiting-confirmation"
			if a.pendingAt == 0 || a.count-a.pendingAt > limit {
				a.pendingAt, a.pendingBin = a.count, winner
				return 0, false
			}
			if a.count-a.pendingAt < minimum || disagrees {
				return 0, false
			}
		}
	} else if scores[winner] < 0.68*float64(n) || scores[winner]-rival < 0.22*float64(n) {
		return 0, false
	}
	a.reason = "correction"
	offset := a.candidate
	if math.Abs(offset) < 0.08 {
		a.reason = "aligned"
		offset = 0
	}
	return offset, true
}

func (scores *onsetWindow) peak() (int, float64, float64) {
	winner := slices.Index(scores[:], slices.Max(scores[:]))
	var rival, mean float64
	for i, score := range scores {
		mean += score / float64(len(scores))
		if i < winner-2 || i > winner+2 {
			rival = max(rival, score)
		}
	}
	return winner, mean, rival
}

// Each block votes once, using only fresh word anchors. Overlapping
// sliding windows would count one loud passage many times.
func (a *Alignment) sectionConsensus(size int) (int, bool) {
	var scores onsetWindow
	for j := a.count - size; j < a.count; j++ {
		for i, v := range a.votes[j%len(a.votes)] {
			scores[i] += v
		}
	}
	winner, mean, rival := scores.peak()
	// Score secondary peaks before jitter smoothing. Otherwise two
	// adjacent peaks can create artificial agreement between them.
	copy(a.sectionScores[:], a.sectionScores[1:])
	last := &a.sectionScores[len(a.sectionScores)-1]
	*last = onsetWindow{}
	raw := a.rawSection
	clear(a.rawSection[:])
	best, background, _ := raw.peak()
	var variance float64
	for _, v := range raw {
		variance += (v - background) * (v - background)
	}
	floor := max(0.5*(raw[best]-background), 2*math.Sqrt(variance/float64(len(raw))))
	for i, v := range raw {
		if v-background >= floor && (i == 0 || v > raw[i-1]) && (i+1 == len(raw) || v > raw[i+1]) {
			last[i] = (v - background) / float64(size)
		}
	}
	copy(a.sections[:], a.sections[1:])
	// Zero denotes an inconclusive block, including silence and tied beats.
	a.sections[len(a.sections)-1] = 0
	contrast := (scores[winner] - mean) / float64(size)
	margin := (scores[winner] - rival) / float64(size)
	if contrast >= sectionContrast && margin >= max(0.009, contrast*0.12) {
		a.sections[len(a.sections)-1] = winner + 1
	}
	if a.count < size*len(a.sections) {
		return 0, false
	}
	bins := a.sections
	slices.Sort(bins[:])
	median := bins[len(bins)/2]
	if bins[0] == 0 {
		median = (bins[2] + bins[3] + 1) / 2
	}
	support := 0
	for _, bin := range bins {
		if bin != 0 && bin >= median-2 && bin <= median+2 {
			support++
		}
	}
	if support >= 4 {
		a.reason = "section-consensus"
		a.contrast, a.margin = contrast, margin
		return median - 1, true
	}

	// The second-lowest score is supported by at least four of five
	// disjoint blocks. A single loud section cannot pull this value up.
	var shared onsetWindow
	for i := range shared {
		var values [5]float64
		for j, section := range a.sectionScores {
			values[j] = section[i]
		}
		slices.Sort(values[:])
		shared[i] = values[1]
	}
	bin, _, other := shared.peak()
	if shared[bin] < sectionContrast || shared[bin]-max(0, other) < 0.30*shared[bin] {
		return 0, false
	}
	a.reason = "shared-peak"
	a.contrast, a.margin = shared[bin], shared[bin]-other
	return bin, true
}
