package audiolevel

import (
	"math"
	"math/rand/v2"
	"testing"
	"time"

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
	var vocals vocalDetector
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
		onset := vocals.observe(&analyzer, current, rate, time.Unix(0, int64(frame)*int64(SampleInterval)))
		if onset.At.IsZero() {
			continue
		}
		offset, done := alignment.Observe(onset.At.Sub(time.Unix(0, 0)).Seconds(), onset.Strength)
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
	var s spectrum
	var v vocalDetector
	var samples [fftSize]float32
	for frame := range 8 {
		for i := range samples {
			samples[i] = float32(0.3 * math.Sin(2*math.Pi*90*float64(i)/48000))
		}
		if frame == 3 {
			samples[fftSize/2] += 1
		}
		if strength := v.onset(&s, s.measure(&samples, 48000), 48000); strength != 0 {
			t.Fatalf("percussion counted as a vocal onset: %f", strength)
		}
	}
}

func TestVocalOnsetAgainstAccompaniment(t *testing.T) {
	for _, rate := range []int{44100, 48000} {
		var analyzer spectrum
		var detector vocalDetector
		rng := rand.New(rand.NewPCG(8, 21))
		var samples [fftSize]float32
		var drum, rise float64
		for frame := range 110 {
			for i := range samples {
				at := float64(frame)*0.032 + float64(i-fftSize/2)/float64(rate)
				v := 0.15*math.Sin(2*math.Pi*900*at) + 0.16*math.Sin(2*math.Pi*93*at)
				if at >= 1 && at < 1.05 {
					v += 0.4 * (rng.Float64() - 0.5)
				}
				if at >= 2 && at < 2.6 {
					for h := 1; h <= 10; h++ {
						v += 0.055 * math.Sin(2*math.Pi*float64(h)*217*at) / float64(h)
					}
				}
				samples[i] = float32(v)
			}
			bars := analyzer.measure(&samples, rate)
			strength := detector.onset(&analyzer, bars, rate)
			if frame < 55 {
				drum = max(drum, strength)
			} else {
				rise = max(rise, strength)
			}
		}
		t.Logf("rate %d drum %.4f vocal %.4f", rate, drum, rise)
		if drum >= 0.004 || rise < 0.012 {
			t.Errorf("rate %d: percussion %.4f, voice %.4f", rate, drum, rise)
		}
	}
}

func BenchmarkVocalSeparation(b *testing.B) {
	var samples [fftSize]float32
	for i := range samples {
		for h := 1; h <= 12; h++ {
			samples[i] += float32(0.1 * math.Sin(2*math.Pi*float64(i*h)*193/48000) / float64(h))
		}
	}
	var s spectrum
	var detector vocalDetector
	bars := s.measure(&samples, 48000)
	b.ReportAllocs()
	for b.Loop() {
		detector.onset(&s, bars, 48000)
	}
}

func TestWordAlignmentWithLouderDrums(t *testing.T) {
	const rate = 48000
	const delay = 0.24
	var lines lyrics.Lines
	rng := rand.New(rand.NewPCG(6, 57))
	// Mix a repeating rhythm, held chord and changing vowel-like harmonics.
	mix := make([]float32, rate*75)
	for i := range mix {
		at := float64(i) / rate
		beat := math.Mod(at, 0.48)
		v := 0.09*math.Sin(2*math.Pi*330*at) + 0.07*math.Sin(2*math.Pi*494*at)
		if beat < 0.1 {
			v += math.Exp(-beat*35) * (0.42*math.Sin(2*math.Pi*93*at) + 0.4*(rng.Float64()-0.5))
		}
		mix[i] = float32(v)
	}
	at := 1.4
	for j := range 160 {
		if j%7 == 0 {
			lines = append(lines, lyrics.Line{At: at, Text: "示例歌词"})
		}
		line := &lines[len(lines)-1]
		line.Words = append(line.Words, lyrics.Word{Start: at, End: at + 0.2, Text: "字"})

		pitch := 166 + float64(j%7)*23
		for i := range rate / 5 {
			elapsed := float64(i) / rate
			phase := 2 * math.Pi * (pitch*elapsed + 12*elapsed*elapsed)
			envelope := min(1, elapsed/0.025, (0.2-elapsed)/0.04)
			for h := 1; h <= 10; h++ {
				mix[int((at+delay)*rate)+i] += float32(0.065 * envelope * math.Sin(phase*float64(h)) / float64(h))
			}
		}
		at += 0.29 + 0.13*rng.Float64()
	}
	for _, mode := range []string{"harmonic", "syllable"} {
		t.Run(mode, func(t *testing.T) {
			var s spectrum
			var detector neuralDetector
			var harmonic vocalDetector
			a := lyrics.NewAlignment(lines)
			for i := 0; i+fftSize <= len(mix); i += rate * 32 / 1000 {
				levels := s.measure((*[fftSize]float32)(mix[i:]), rate)
				center := float64(i+fftSize/2) / rate
				at := time.Unix(0, int64(center*1e9))
				var onset Onset
				if mode == "syllable" {
					onset = detector.observe(levels, at)
				} else {
					onset = harmonic.observe(&s, levels, rate, at)
				}
				if onset.At.IsZero() {
					continue
				}
				off, done := a.Observe(onset.At.Sub(time.Unix(0, 0)).Seconds(), onset.Strength)
				if done {
					t.Logf("mixed signal: %s", a)
					if math.Abs(off+delay) > 0.041 {
						t.Fatalf("got %.3f, want %.3f", off, -delay)
					}
					return
				}
			}
			t.Fatal("no decision")
		})
	}
}

func TestVocalOnsetUsesOriginalWindowTimes(t *testing.T) {
	var detector vocalDetector
	var s spectrum
	var samples [fftSize]float32
	for i := range samples {
		for h := 1; h <= 8; h++ {
			samples[i] += float32(0.12 * math.Sin(2*math.Pi*float64(i*h)*192/48000) / float64(h))
		}
	}
	start := time.Unix(10, 0)
	detector.observe(&s, Bars{}, 48000, start)
	bars := s.measure(&samples, 48000)
	attack := detector.observe(&s, bars, 48000, start.Add(36*time.Millisecond))
	if attack.Strength != 0 {
		t.Fatal("unconfirmed attack")
	}
	confirmed := detector.observe(&s, bars, 48000, start.Add(67*time.Millisecond))
	if confirmed.Strength < 0.012 || !confirmed.At.Equal(start.Add(18*time.Millisecond)) {
		t.Fatalf("unexpected confirmed attack: %+v", confirmed)
	}
	if silent := detector.observe(&s, Bars{}, 48000, start.Add(101*time.Millisecond)); silent.Strength != 0 {
		t.Fatal("silence reused old spectrum")
	}
	if resumed := detector.observe(&s, bars, 48000, start.Add(time.Second)); !resumed.At.IsZero() || resumed.Strength != 0 {
		t.Fatal("stale onset after gap")
	}
}
