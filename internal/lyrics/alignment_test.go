package lyrics

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
)

func testPhrases() Lines {
	var lines Lines
	for i := range 14 {
		at := 2.0 + float64(i)*2.71
		lines = append(lines, Line{At: at - 0.1, Text: fmt.Sprintf("phrase %d", i), Words: []Word{{Start: at, End: at + 1, Text: "phrase"}}})
	}
	return lines
}

func TestAlignmentRequiresConsistentOnsets(t *testing.T) {
	for _, tc := range []struct {
		name string
		lag  func(int) float64
		want float64
	}{
		{"early lyrics", func(i int) float64 { return 0.32 + float64(i%3-1)*0.02 }, -0.32},
		{"late lyrics", func(i int) float64 { return -0.24 }, 0.24},
		{"already aligned", func(i int) float64 { return 0 }, 0},
		{"silence", func(i int) float64 { return 5 }, 0},
		{"inconsistent", func(i int) float64 { return float64(i%5-2) * 0.22 }, 0},
		{"drifting", func(i int) float64 { return 0.12 + float64(i)*0.08 }, 0},
		{"ambiguous beat", func(i int) float64 { return 0.32 }, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines := testPhrases()
			a := NewAlignment(lines)
			for i := 1; i < 1300; i++ {
				pos := float64(i) * 0.032
				var rise float64
				for j, line := range lines {
					d := pos - line.Words[0].Start
					if math.Abs(d-tc.lag(j)) < 0.0161 && math.Abs(d) < 1 || tc.name == "ambiguous beat" && math.Abs(d+0.32) < 0.0161 {
						rise = 0.1
					}
				}
				if offset, done := a.Observe(pos, rise); done {
					state := "insufficient-"
					if tc.name == "already aligned" {
						state = "aligned"
					} else if tc.want != 0 {
						state = "correction"
					}
					if a.Exhausted() != (state == "insufficient-") {
						t.Fatalf("incorrect exhaustion state: %s", a)
					}
					if report := a.String(); !strings.Contains(report, "state="+state) || strings.Contains(report, lines[0].Text) {
						t.Fatalf("unexpected diagnostic: %s", report)
					}
					if pos < lines[minPhrases-1].At || math.Abs(offset-tc.want) > 0.041 {
						t.Fatalf("at %.3f got %.3f, want %.3f", pos, offset, tc.want)
					}
					return
				}
			}
			t.Fatal("analysis never finished")
		})
	}
}

func TestAlignmentSeekDiscardsEvidence(t *testing.T) {
	lines := testPhrases()
	a := NewAlignment(lines)
	for i := 1; i < 460; i++ {
		pos := float64(i) * 0.032
		var rise float64
		for _, l := range lines {
			if math.Abs(pos-phraseStart(l)-0.4) < 0.0161 {
				rise = 0.08
			}
		}
		a.Observe(pos, rise)
	}
	if a.count != 5 {
		t.Fatalf("got %d observations before seek", a.count)
	}
	a.Observe(21, 0)
	if a.count != 0 || a.resets != 1 || a.reason != "sampling" {
		t.Fatal("seek kept old evidence")
	}
}

func TestTimingReferenceRequiresIndependentSource(t *testing.T) {
	base := testPhrases()
	second := testPhrases()
	for i := range second {
		second[i].Words[0].Start += 0.32
	}
	best := scoredLyrics{lines: base, priority: providerPriorityQQ}
	got := chooseBestOnline([]scoredLyrics{best, {lines: second, priority: providerPriorityKugou}})
	if got[0].ReferenceAt != 2.32 || base[0].ReferenceAt != 0 || phraseStart(got[0]) != 2 {
		t.Fatalf("unexpected reference: %+v", got[0])
	}
	if NewAlignment(base[:3]) != nil {
		t.Fatal("too few phrases for calibration")
	}
}

func TestAlignmentCacheBoundToRecordingAndTimeline(t *testing.T) {
	cache := NewCache(t.TempDir())
	song := Song{Title: "Test", Artist: "Singer", Duration: 200}
	lines := testPhrases()
	if err := cache.SaveAlignment(song, lines, -0.32); err != nil {
		t.Fatal(err)
	}
	if got := cache.LoadAlignment(song, lines); got != -0.32 {
		t.Fatalf("cached offset %v", got)
	}
	other := song
	other.Duration++
	if cache.LoadAlignment(other, lines) != 0 {
		t.Fatal("offset leaked into another recording")
	}
	lines[1].Words[0].Start += 0.5
	if cache.LoadAlignment(song, lines) != 0 {
		t.Fatal("offset leaked into a different word timeline")
	}
	if err := cache.Delete(song); err != nil {
		t.Fatal(err)
	}
	if cache.LoadAlignment(song, testPhrases()) != 0 {
		t.Fatal("deleted offset still present")
	}
}

func TestAlignmentUsesQuietInteriorWords(t *testing.T) {
	lines := testPhrases()
	for j := range lines {
		at := phraseStart(lines[j])
		lines[j].Words = nil
		for k := range 7 {
			lines[j].Words = append(lines[j].Words, Word{Start: at, Text: "字"})
			at += 0.18 + float64((j*13+k*7+j*k)%17)*0.018
		}
	}
	for _, tc := range []struct {
		name string
		lag  float64
	}{
		{"soft vocals", 0.32},
		{"vocals before lyrics", -0.24},
		{"competing peaks", 0},
		{"beat only", 0},
		{"late evidence", 0.28},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := NewAlignment(lines)
			for frame := 1; frame < 1300; frame++ {
				pos := float64(frame) * 0.032
				var rise float64
				if math.Abs(math.Remainder(pos, 0.49)) < 0.016 {
					rise = 0.011
				}
				for j, line := range lines {
					if tc.name == "beat only" || tc.name == "late evidence" && j < 7 {
						continue
					}
					for _, word := range line.Words[1:] {
						d := pos - word.Start
						if tc.name == "competing peaks" {
							if math.Abs(math.Abs(d)-0.32) < 0.016 {
								rise = 0.009
							}
						} else if math.Abs(d-tc.lag) < 0.016 {
							rise = max(rise, 0.009)
						}
					}
				}
				if offset, done := a.Observe(pos, rise); done {
					if math.Abs(offset+tc.lag) > 0.041 {
						t.Fatalf("at %.2f got %.2f, want %.2f", pos, offset, -tc.lag)
					}
					return
				}
			}
			t.Fatal("analysis never finished")
		})
	}
}

func TestAlignmentRejectsUnrelatedNoise(t *testing.T) {
	rng := rand.New(rand.NewPCG(23, 5))
	for trial := range 100 {
		a := &Alignment{words: true}
		for j := range 300 {
			a.anchors = append(a.anchors, 2+float64(j)*.35+rng.Float64()*.14)
		}
		for f := 1; f < 3400; f++ {
			v := rng.Float64()
			if off, done := a.Observe(float64(f)*.032, v*v*v*.04); done {
				if off != 0 {
					t.Fatalf("unrelated noise moved lyrics by %.2f in trial %d", off, trial)
				}
				break
			}
		}
	}
}

func TestWordReferenceCannotMoveSilentLyrics(t *testing.T) {
	lines := testPhrases()
	for i := range lines {
		at := phraseStart(lines[i])
		lines[i].ReferenceAt = at + 0.24
		for k := 1; k < 6; k++ {
			lines[i].Words = append(lines[i].Words, Word{Text: "字", Start: at + float64(k)*0.31})
		}
	}
	a := NewAlignment(lines)
	if !a.words || math.Abs(a.consensus-0.24) > 0.001 {
		t.Fatal("missing timing reference")
	}
	for i := 1; i < 1300; i++ {
		if off, done := a.Observe(float64(i)*0.032, 0); done {
			if off != 0 {
				t.Fatal("reference alone moved silent lyrics")
			}
			return
		}
	}
	t.Fatal("analysis never finished")
}

func TestAlignmentIndependentSections(t *testing.T) {
	for _, tc := range []struct {
		name string
		bins [5]int
		want float64
	}{
		{"consistent delay", [5]int{15, 16, 16, 17, 17}, -0.64},
		{"one silent block", [5]int{-17, -16, 0, -16, -15}, 0.64},
		{"one outlier", [5]int{16, 17, -9, 15, 16}, -0.64},
		{"changing direction", [5]int{16, 15, -7, 16, -14}, 0},
		{"drifting", [5]int{8, 10, 12, 14, 16}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &Alignment{words: true}
			for _, bin := range tc.bins {
				for j := range 32 {
					var window onsetWindow
					// Three quiet onsets in a block are too few for a single
					// block to correct the entire track.
					if bin != 0 && j%11 == 0 {
						window[alignRadius+bin] = 0.008
					}
					offset, done := a.vote(window, 0)
					if done {
						if a.count != 160 || tc.want == 0 || math.Abs(offset-tc.want) > 0.001 || a.reason != "section-consensus" {
							t.Fatalf("unexpected correction %.2f: %s", offset, a)
						}
						return
					}
				}
			}
			if tc.want != 0 {
				t.Fatalf("missed stable offset: %s", a)
			}
		})
	}
}

func TestAlignmentFindsSharedPeakBehindChangingBeats(t *testing.T) {
	for _, tc := range []struct {
		name    string
		lag     int
		support int
		tied    bool
		want    float64
	}{
		{"early words", 6, 5, false, -0.24},
		{"late words", -4, 4, false, 0.16},
		{"too few sections", 6, 3, false, 0},
		{"two shared peaks", 6, 5, true, 0},
		{"only shifting beats", 6, 0, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &Alignment{words: true}
			for section, beat := range []int{8, 14, 19, 8, 11} {
				for j := range 32 {
					var window onsetWindow
					if j%8 == 0 {
						window[alignRadius+beat] = 0.01
						if section < tc.support {
							window[alignRadius+tc.lag] = 0.008
							if tc.tied {
								window[alignRadius-tc.lag] = 0.008
							}
						}
					}
					offset, done := a.vote(window, 0)
					if done {
						if a.count != 160 || tc.want == 0 || math.Abs(offset-tc.want) > 0.001 {
							t.Fatalf("unexpected offset %.3f at %d words: %s", offset, a.count, a)
						}
						return
					}
				}
			}
			if tc.want != 0 {
				t.Fatalf("missed shared offset %.3f: %s", tc.want, a)
			}
		})
	}
}

func TestAlignmentTracksVoiceAcrossChangingAccompaniment(t *testing.T) {
	rng := rand.New(rand.NewPCG(98, 22))
	var lines Lines
	var rises [4000]float64
	at := 2.0
	for _, delay := range []float64{0.32, 0.56, 0.76, 0.32, 0.44} {
		for j := range 32 {
			if j%8 == 0 {
				lines = append(lines, Line{At: at, Text: "示例歌词"})
			}
			line := &lines[len(lines)-1]
			line.Words = append(line.Words, Word{Start: at, Text: "字"})
			if j%3 == 0 {
				rises[int(math.Round((at+delay)/0.032))] = 0.04
				rises[int(math.Round((at+0.24)/0.032))] = 0.032
			}
			at += 0.24 + rng.Float64()*0.32
		}
	}
	a := NewAlignment(lines)
	for frame := 1; frame < len(rises); frame++ {
		if off, done := a.Observe(float64(frame)*0.032, rises[frame]); done {
			if math.Abs(off+0.24) > 0.001 || a.reason != "shared-peak" {
				t.Fatalf("got %.3f at frame %d: %s", off, frame, a)
			}
			return
		}
	}
	t.Fatal("did not finish")
}

// A regular accompaniment can produce a convincing peak one syllable
// away while leaving every word after a pause unsupported.
func TestAlignmentChecksWordsAwayFromNeighboringOnsets(t *testing.T) {
	for _, lag := range []float64{-0.36, 0.36} {
		for _, shifted := range []bool{false, true} {
			t.Run(fmt.Sprintf("lag=%.2f/shifted=%t", lag, shifted), func(t *testing.T) {
				var lines Lines
				var rises [4500]float64
				for i := range 24 {
					at := 2 + float64(i)*4.8
					line := Line{At: at, Text: "示例歌词"}
					for j := range 10 {
						line.Words = append(line.Words, Word{Text: "字", Start: at})
						if shifted || (lag < 0 && j > 0) || (lag > 0 && j < 9) {
							rises[int(math.Round((at+lag)/.032))] = .08
						}
						at += []float64{.30, .42, .33, .39, .41, .31, .30, .42, .37}[j%9]
					}
					lines = append(lines, line)
				}
				a := NewAlignment(lines)
				for frame := 1; frame < len(rises); frame++ {
					if got, done := a.Observe(float64(frame)*.032, rises[frame]); done {
						if shifted && math.Abs(got+lag) > .041 || !shifted && got != 0 {
							t.Fatalf("offset %.2f: %s", got, a)
						}
						return
					}
				}
				t.Fatal("no decision")
			})
		}
	}
}
