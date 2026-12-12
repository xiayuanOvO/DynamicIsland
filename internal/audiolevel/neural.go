package audiolevel

import (
	"math"
	"time"
)

// An eight-frame window straddles the estimated syllable boundary.
// Use the original frame times, so looking ahead doesn't shift the lyrics.
type neuralDetector struct {
	previous Bars
	flux     [7][12]float32
	times    [8]time.Time
}

func (d *neuralDetector) observe(bars Bars, center time.Time) Onset {
	if last := d.times[7]; !last.IsZero() && (center.Sub(last) > 5*SampleInterval || !center.After(last)) {
		*d = neuralDetector{}
	}
	copy(d.times[:], d.times[1:])
	d.times[7] = center
	copy(d.flux[:], d.flux[1:])
	f := &d.flux[6]
	*f = [12]float32{}
	// Sum rising and falling energy separately in six log-frequency bands.
	start := 0
	for band, end := range [...]int{9, 17, 24, 32, 40, 50} {
		for i := start; i < end; i++ {
			diff := bars[i] - d.previous[i]
			f[band*2] += max(0, diff)
			f[band*2+1] += max(0, -diff)
		}
		start = end
	}
	d.previous = bars
	if d.times[0].IsZero() {
		return Onset{}
	}
	// Vowel energy peaked 34–38 ms after annotated Mandarin syllable
	// starts. Use partial compensation to also handle sharp vowel attacks.
	const attackLag = 24 * time.Millisecond
	at := d.times[3].Add(d.times[4].Sub(d.times[3])/2 - attackLag)
	hidden := onsetHidden[84]
	for frame, row := range d.flux {
		for i, x := range row {
			weights := &onsetHidden[frame*12+i]
			for j := range hidden {
				hidden[j] += x * weights[j]
			}
		}
	}
	z := onsetOutput[12]
	for j, h := range hidden {
		z += max(0, h) * onsetOutput[j]
	}
	// The alignment vote normalizes each window by its strongest attack.
	// Drop weak predictions first so a quiet beat cannot become a full vote.
	return Onset{At: at, Strength: max(0, 1/(1+math.Exp(-float64(z)))-0.2)}
}
