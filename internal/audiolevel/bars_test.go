package audiolevel

import (
	"math"
	"math/cmplx"
	"testing"
)

func TestSpectrumBandEdgesFollowSampleRate(t *testing.T) {
	var samples [fftSize]float32
	for i := range samples {
		phase := 2 * math.Pi * float64(i) / fftSize
		samples[i] = float32(0.16*math.Sin(18*phase) + 0.09*math.Cos(181*phase) + 0.04*math.Sin(921*phase))
	}

	var analyzer spectrum
	for _, rate := range []int{48000, 48000, 44100, 8000, 384000, 48000} {
		got := analyzer.measure(&samples, rate)
		if got == (Bars{}) {
			t.Fatalf("rate %d: expected nonzero spectrum for test signal", rate)
		}
		const low = 55.0
		high, scale := min(16000, float64(rate)*0.48), fftSize/float64(rate)
		for i, level := range got {
			first := low * math.Pow(high/low, float64(i)/float64(len(got)))
			last := low * math.Pow(high/low, float64(i+1)/float64(len(got)))
			from, to := int(math.Round(first*scale)), int(math.Round(last*scale))
			var peak float64
			for bin := max(1, from); bin <= to; bin++ {
				peak = max(peak, cmplx.Abs(analyzer.frequency[bin]))
			}
			amplitude := peak * 4 / fftSize
			want := float32(min(1, math.Log1p(45*amplitude)/math.Log(26)))
			if level != want {
				t.Fatalf("rate %d, band %d: got %g, want %g", rate, i, level, want)
			}
		}
	}
}

func TestSpectrumSkipsFFTForSilence(t *testing.T) {
	const rate = 48000
	var impulse, silence [fftSize]float32
	impulse[fftSize/2] = 1
	var analyzer spectrum
	want := analyzer.measure(&impulse, rate)
	if want == (Bars{}) {
		t.Fatal("expected nonzero spectrum for an impulse")
	}
	frequency := analyzer.frequency
	for _, samples := range []*[fftSize]float32{&silence, nil} {
		if got := analyzer.measure(samples, rate); got != (Bars{}) {
			t.Fatal("silence should publish zero bars")
		}
		if analyzer.frequency != frequency {
			t.Fatal("silence should leave the FFT buffer untouched")
		}
	}
	if got := analyzer.measure(&impulse, rate); got != want {
		t.Fatal("the first signal after silence should be measured normally")
	}
}
