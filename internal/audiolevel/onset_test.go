package audiolevel

import (
	"math"
	"testing"

	"dynamicisland/internal/lyrics"
)

func TestAlignmentFromSyntheticSpectrum(t *testing.T) {
	const rate = 48000
	var lines lyrics.Lines
	for _, at := range []float64{1.5, 3.81, 6.23, 8.54, 10.91, 13.12, 15.46, 17.7} {
		lines = append(lines, lyrics.Line{Text: "phrase", At: at})
	}
	const delay = 0.32
	var analyzer spectrum
	var previous Bars
	alignment := lyrics.NewAlignment(lines)
	for frame := 1; frame < 600; frame++ {
		center := float64(frame) * SampleInterval.Seconds()
		var samples [fftSize]float32
		for i := range samples {
			at := center + float64(i-fftSize/2)/rate
			// A sustained bass tone under a rising stack of voice-band harmonics.
			samples[i] = float32(0.1 * math.Sin(2*math.Pi*90*at))
			for _, line := range lines {
				elapsed := at - line.At - delay
				if elapsed >= 0 && elapsed < 0.6 {
					for h := 2; h < 12; h++ {
						samples[i] += float32(0.15 * math.Sin(2*math.Pi*190*float64(h)*elapsed) / float64(h))
					}
				}
			}
		}
		current := analyzer.measure(&samples, rate)
		offset, done := alignment.Observe(center, onsetStrength(previous, current))
		previous = current
		if done {
			if math.Abs(offset+delay) > 0.06 {
				t.Fatalf("estimated %.3f, want %.3f", offset, -delay)
			}
			return
		}
	}
	t.Fatal("did not complete")
}

func TestOnsetRejectsBassAndBroadbandHits(t *testing.T) {
	var bass, hit Bars
	for i := range hit {
		hit[i] = 0.75
		if i < 12 {
			bass[i] = 0.9
		}
	}
	if onsetStrength(Bars{}, bass) > 0 || onsetStrength(Bars{}, hit) > 0 {
		t.Fatal("percussion counted as a vocal onset")
	}
}
