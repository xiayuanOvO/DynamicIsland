package audiolevel

import (
	"math"
	"math/cmplx"
	"time"
)

// Only retain magnitude envelopes. The visualization still uses the full mix.
type vocalDetector struct {
	rate                 int
	last, midpoint       time.Time
	pending              [12]int
	strength             float64
	background, previous [fftSize/2 + 1]float64
}

// Spectral flux measures the change between two FFT windows. Timestamp
// that midpoint even though confirmation needs the following frame.
func (v *vocalDetector) observe(s *spectrum, levels Bars, rate int, center time.Time) Onset {
	if v.last.IsZero() || center.Sub(v.last) > 5*SampleInterval || v.rate != rate {
		*v = vocalDetector{rate: rate, last: center}
	}
	at := v.midpoint
	v.midpoint = v.last.Add(center.Sub(v.last) / 2)
	v.last = center
	return Onset{At: at, Strength: v.onset(s, levels, rate)}
}

// onset returns the previous frame’s confirmed pitched foreground attack.
// Apply the same mask to both frames so switching pitch alone creates no attack.
func (v *vocalDetector) onset(s *spectrum, levels Bars, rate int) float64 {
	if levels == (Bars{}) {
		// measure skips the FFT for silence, so its frequency bins are stale.
		v.strength = 0
		clear(v.previous[:])
		clear(v.background[:])
		return 0
	}
	hz := float64(rate) / fftSize
	limit := min(fftSize/2, int(4000/hz))
	var magnitude, peaks [fftSize/2 + 1]float64
	for bin := 1; bin <= limit; bin++ {
		magnitude[bin] = cmplx.Abs(s.frequency[bin]) * 4 / fftSize
	}
	// Remove sustained tones and the local broadband floor. Keep peaks in
	// narrow bands rather than combining all instruments into 52 bars.
	for bin := 5; bin <= limit-5; bin++ {
		m := magnitude[bin]
		if m <= magnitude[bin-1] || m < magnitude[bin+1] {
			continue
		}
		var noise float64
		for distance := 3; distance <= 5; distance++ {
			noise += magnitude[bin-distance] + magnitude[bin+distance]
		}
		floor := max(v.background[bin], 2.5*noise/6)
		peaks[bin] = math.Log1p(45*max(0, m-floor)) / spectrumLogCeiling
	}
	// Confirm the previous attack one frame later, at its original time.
	// A short broadband transient rarely retains a harmonic series.
	var strength float64
	if v.strength > 0 {
		matches := 0
		for _, k := range v.pending {
			if k > 0 && max(peaks[k-1], peaks[k], peaks[k+1]) >= 0.015 {
				matches++
			}
		}
		if matches >= 3 {
			strength = v.strength
		}
	}
	v.strength = 0
	// Search for a common fundamental even if it is missing from the mix.
	// At high sample rates keep harmonic neighborhoods disjoint.
	var bestScore float64
	for pitch := max(90.0, 3*hz); pitch <= 550; pitch += 3 {
		var score, flux float64
		var mask [12]int
		hits := 0
		for h := 1; h <= 12; h++ {
			freq := pitch * float64(h)
			if freq < 250 {
				continue
			}
			bin := int(math.Round(freq / hz))
			if bin > limit-1 {
				break
			}
			k := bin
			if peaks[bin-1] > peaks[k] {
				k = bin - 1
			}
			if peaks[bin+1] > peaks[k] {
				k = bin + 1
			}
			if peaks[k] < 0.015 {
				continue
			}
			mask[hits] = k
			hits++
			score += min(0.25, peaks[k])
			prior := max(v.previous[k-1], v.previous[k], v.previous[k+1])
			flux += max(0, peaks[k]-prior)
		}
		if hits >= 3 && score > bestScore {
			bestScore = score
			v.pending = mask
			v.strength = flux / 12
		}
	}
	for bin := 1; bin <= limit; bin++ {
		v.background[bin] += 0.06 * (magnitude[bin] - v.background[bin])
		v.previous[bin] = peaks[bin]
	}
	return strength
}
