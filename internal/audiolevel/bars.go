package audiolevel

import (
	"math"
	"math/bits"
	"math/cmplx"
	"time"
)

const fftSize = 4096

type Bars [52]float32

// Ignore changes smaller than a pixel, but always let a silent bar settle at zero.
func barChanged(height, level float32) bool {
	const deadband = 0.045
	delta := level - height
	return delta <= -deadband || delta >= deadband || (level == 0 && height != 0)
}

func (b *Bars) Update(levels Bars, elapsed time.Duration) {
	if elapsed <= 0 {
		return
	}
	attack := float32(-math.Expm1(-float64(elapsed) / float64(24*time.Millisecond)))
	release := float32(-math.Expm1(-float64(elapsed) / float64(105*time.Millisecond)))
	for i, level := range levels {
		if !barChanged(b[i], level) {
			continue
		}
		delta := level - b[i]
		amount := release
		if delta > 0 {
			amount = attack
		}
		height := b[i] + delta*amount
		if level == 0 && height < 0.002 {
			height = 0
		}
		b[i] = height
	}
}

var hannWindow = func() [fftSize]float64 {
	var window [fftSize]float64
	for i := range window {
		window[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/(fftSize-1))
	}
	return window
}()

var twiddles = func() [fftSize / 2]complex128 {
	var roots [fftSize / 2]complex128
	for i := range roots {
		roots[i] = cmplx.Rect(1, -2*math.Pi*float64(i)/fftSize)
	}
	return roots
}()

var spectrumLogCeiling = math.Log(26)

type spectrum struct {
	frequency  [fftSize]complex128
	bandEdges  [len(Bars{}) + 1]int
	sampleRate int
}

func (s *spectrum) measure(samples *[fftSize]float32, rate int) Bars {
	if samples == nil || *samples == [fftSize]float32{} {
		return Bars{}
	}
	for i, sample := range samples {
		value := float64(sample)
		if math.IsNaN(value) || math.IsInf(value, 0) {
			value = 0
		}
		index := bits.Reverse16(uint16(i)) >> 4
		s.frequency[index] = complex(value*hannWindow[i], 0)
	}
	for width := 2; width <= fftSize; width *= 2 {
		half := width / 2
		for start := 0; start < fftSize; start += width {
			for offset := 0; offset < half; offset++ {
				left, right := start+offset, start+offset+half
				a := s.frequency[left]
				b := s.frequency[right] * twiddles[offset*fftSize/width]
				s.frequency[left], s.frequency[right] = a+b, a-b
			}
		}
	}

	var bars Bars
	if s.sampleRate != rate {
		const low = 55.0
		high := min(16000, float64(rate)*0.48)
		scale := fftSize / float64(rate)
		for i := range s.bandEdges {
			hz := low * math.Pow(high/low, float64(i)/float64(len(bars)))
			s.bandEdges[i] = int(math.Round(hz * scale))
		}
		s.sampleRate = rate
	}
	for i := range bars {
		var peak float64
		for bin := max(1, s.bandEdges[i]); bin <= s.bandEdges[i+1]; bin++ {
			peak = max(peak, cmplx.Abs(s.frequency[bin]))
		}
		// Hann-window normalization keeps the result comparable across bins.
		amplitude := peak * 4 / fftSize
		bars[i] = float32(min(1, math.Log1p(45*amplitude)/spectrumLogCeiling))
	}
	return bars
}
