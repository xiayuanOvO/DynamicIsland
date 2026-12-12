package audiolevel

import (
	"math"
	"math/rand/v2"
	"testing"
	"time"
	"unsafe"
)

func TestNeuralDetectorWindow(t *testing.T) {
	var d neuralDetector
	start := time.Unix(10, 0)
	for i := range 10 {
		onset := d.observe(Bars{}, start.Add(time.Duration(i)*SampleInterval))
		if onset.Strength != 0 {
			t.Fatal("silence produced an onset")
		}
		if i < 7 {
			if !onset.At.IsZero() {
				t.Fatal("incomplete context")
			}
			continue
		}
		want := start.Add(time.Duration(2*i-7)*SampleInterval/2 - 24*time.Millisecond)
		if !onset.At.Equal(want) {
			t.Fatalf("timestamp %v, want %v", onset.At, want)
		}
	}
	if !d.observe(Bars{1}, start.Add(time.Second)).At.IsZero() {
		t.Fatal("reused context across capture gap")
	}
}

func TestNeuralDetectorRejectsDrumLoop(t *testing.T) {
	var s spectrum
	var d neuralDetector
	rng := rand.New(rand.NewPCG(4, 66))
	for frame := range 360 {
		var samples [fftSize]float32
		for i := range samples {
			at := float64(frame)*.032 + float64(i-fftSize/2)/48000
			x := math.Mod(at+.2, .35)
			if x < .09 {
				samples[i] = float32((.35*math.Sin(2*math.Pi*90*x) + .3*(rng.Float64()-.5)) * math.Exp(-30*x))
			}
		}
		onset := d.observe(s.measure(&samples, 48000), time.Unix(0, int64(frame)*int64(SampleInterval)))
		if onset.Strength >= .004 {
			t.Fatalf("drum loop triggered %.4f at frame %d", onset.Strength, frame)
		}
	}
}

func BenchmarkSyllableDetector(b *testing.B) {
	var d neuralDetector
	var bars [32]Bars
	rng := rand.New(rand.NewPCG(17, 8))
	for i := range bars {
		for j := range bars[i] {
			bars[i][j] = rng.Float32() * .3
		}
	}
	now := time.Unix(0, 0)
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		now = now.Add(SampleInterval)
		d.observe(bars[i%len(bars)], now)
		i++
	}
	b.ReportMetric(float64(unsafe.Sizeof(d)), "state-B")
	b.ReportMetric(float64(unsafe.Sizeof(onsetHidden)+unsafe.Sizeof(onsetOutput)), "weights-B")
}
