package island

import (
	"path/filepath"
	"testing"
	"time"

	"dynamicisland/internal/audiolevel"
	"github.com/egoist/mygo/ui"
)

func TestPlaybackRimGlowLifecycle(t *testing.T) {
	var state playbackRimGlowState
	palette := rimGlowPalette(ui.Hex("#3b82f6"), true)
	now := time.Date(2026, 12, 4, 17, 0, 0, 0, time.UTC)

	visible, animate := state.update(now, time.Second/30, false, true, false, palette, audiolevel.Bars{})
	if visible || animate {
		t.Fatalf("expected inactive rim glow to stay idle, got visible=%v animate=%v", visible, animate)
	}

	// Fade in while playing.
	for i := range 10 {
		visible, animate = state.update(now.Add(time.Duration(i+1)*16*time.Millisecond), time.Second/30, true, false, false, palette, audiolevel.Bars{})
	}
	if !visible || !animate {
		t.Fatalf("expected active rim glow to render and animate, got visible=%v animate=%v", visible, animate)
	}
	if state.intensity <= 0.3 {
		t.Fatalf("expected rim glow intensity to rise during playback, got %f", state.intensity)
	}
	if state.angle <= 0 {
		t.Fatalf("expected rim glow angle to advance, got %f", state.angle)
	}

	// Fade out completely after playback stops.
	tCursor := now.Add(160 * time.Millisecond)
	for range 200 {
		tCursor = tCursor.Add(16 * time.Millisecond)
		visible, animate = state.update(tCursor, time.Second/30, false, false, false, palette, audiolevel.Bars{})
		if !visible && !animate {
			break
		}
	}
	if visible || animate || state.intensity != 0 {
		t.Fatalf("expected rim glow to settle at zero after pause, got visible=%v animate=%v intensity=%f", visible, animate, state.intensity)
	}
}

func TestPlaybackRimGlowReactiveVsFlow(t *testing.T) {
	var flowState, reactiveState playbackRimGlowState
	palette := rimGlowPalette(ui.Hex("#ff5c39"), true)
	now := time.Date(2026, 12, 4, 17, 0, 0, 0, time.UTC)

	var loud audiolevel.Bars
	for i := range loud {
		if i < 14 {
			loud[i] = 0.85
		} else {
			loud[i] = 0.45
		}
	}

	for i := range 12 {
		ts := now.Add(time.Duration(i+1) * 16 * time.Millisecond)
		flowState.update(ts, time.Second/30, true, false, false, palette, loud)
		reactiveState.update(ts, time.Second/30, true, true, false, palette, loud)
	}

	if reactiveState.pulse <= 0.4 {
		t.Fatalf("expected reactive rim glow pulse to follow bass energy, got %f", reactiveState.pulse)
	}
	if flowState.pulse != 0 {
		t.Fatalf("expected flow mode pulse to stay zero, got %f", flowState.pulse)
	}
	if reactiveState.angle <= flowState.angle {
		t.Fatalf("expected reactive mode to rotate faster on loud audio: reactive=%f flow=%f", reactiveState.angle, flowState.angle)
	}
}

func TestPlaybackRimGlowReduceMotion(t *testing.T) {
	var state playbackRimGlowState
	palette := rimGlowPalette(ui.Hex("#22c55e"), false)
	now := time.Date(2026, 12, 4, 17, 0, 0, 0, time.UTC)

	visible, animate := state.update(now, time.Second/30, true, true, true, palette, audiolevel.Bars{})
	if !visible || animate {
		t.Fatalf("expected reduce-motion rim glow to be static and visible, got visible=%v animate=%v", visible, animate)
	}
	if state.angle != rimGlowStaticAngleDeg {
		t.Fatalf("expected static angle %v, got %v", rimGlowStaticAngleDeg, state.angle)
	}

	visible, animate = state.update(now.Add(16*time.Millisecond), time.Second/30, false, true, true, palette, audiolevel.Bars{})
	if visible || animate {
		t.Fatalf("expected reduce-motion rim glow to turn off immediately when inactive, got visible=%v animate=%v", visible, animate)
	}
}

func TestRimGlowPaletteAndSettingsNormalization(t *testing.T) {
	fallback := rimGlowPalette(ui.Transparent, true)
	for i, c := range fallback {
		if c.A != 255 {
			t.Fatalf("expected opaque fallback palette color[%d], got %+v", i, c)
		}
	}
	if fallback[0] == fallback[1] || fallback[0] == fallback[2] {
		t.Fatalf("expected distinct multi-stop aurora colors, got %+v", fallback)
	}

	path := filepath.Join(t.TempDir(), "settings.json")
	for _, want := range []int{rimGlowFlow, rimGlowLyricWave, rimGlowGradientWave, rimGlowOff} {
		saved := appSettings{Color: accent, RimGlow: want}
		if err := saved.save(path); err != nil {
			t.Fatalf("save settings (%d): %v", want, err)
		}
		loaded, err := loadSettings(path)
		if err != nil {
			t.Fatalf("load settings (%d): %v", want, err)
		}
		if loaded.RimGlow != want {
			t.Fatalf("expected RimGlow=%d, got %d", want, loaded.RimGlow)
		}
	}

	invalid := appSettings{Color: accent, RimGlow: 99}
	if err := invalid.save(path); err != nil {
		t.Fatalf("save invalid settings: %v", err)
	}
	normalized, err := loadSettings(path)
	if err != nil {
		t.Fatalf("load invalid settings: %v", err)
	}
	if normalized.RimGlow != rimGlowReactive {
		t.Fatalf("expected invalid RimGlow to normalize to %d, got %d", rimGlowReactive, normalized.RimGlow)
	}
}

func TestBottomGradientWaveSmoothingAndRender(t *testing.T) {
	var wave audiolevel.Bars
	wave[4] = 1.0
	wave[12] = 0.8
	wave[24] = 0.5

	samples := smoothWaveSamples(wave, 28)
	if len(samples) != 28 {
		t.Fatalf("expected 28 smoothed samples, got %d", len(samples))
	}
	var maxSample float32
	for _, v := range samples {
		if v < 0 || v > 1 {
			t.Fatalf("expected smoothed sample in [0,1], got %f", v)
		}
		if v > maxSample {
			maxSample = v
		}
	}
	if maxSample <= 0.1 {
		t.Fatalf("expected non-trivial smoothed wave energy, got max=%f", maxSample)
	}

	palette := rimGlowPalette(ui.Hex("#38bdf8"), true)
	img := ui.Render(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			paintBottomGradientWave(p, r, 0, false, true, 1, 0.7, 0.8, palette, wave)
		})
	}, compactMediaLyricWidth, idleCapsuleHeight, 1)

	nonEmpty := 0
	for y := idleCapsuleHeight - 10; y < idleCapsuleHeight; y++ {
		for x := 10; x < compactMediaLyricWidth-10; x++ {
			if img.RGBAAt(x, y).A > 0 {
				nonEmpty++
			}
		}
	}
	if nonEmpty == 0 {
		t.Fatal("expected bottom gradient wave to paint visible pixels along the bottom edge")
	}
}
