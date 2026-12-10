package lyrics

import (
	"fmt"
	"math"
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
	if a.count != 0 {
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
