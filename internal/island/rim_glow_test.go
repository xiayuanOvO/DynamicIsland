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

	visible, animate := state.update(now, false, true, false, palette, audiolevel.Bars{})
	if visible || animate {
		t.Fatalf("expected inactive rim glow to stay idle, got visible=%v animate=%v", visible, animate)
	}

	// Fade in while playing.
	for i := range 10 {
		visible, animate = state.update(now.Add(time.Duration(i+1)*16*time.Millisecond), true, false, false, palette, audiolevel.Bars{})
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
		visible, animate = state.update(tCursor, false, false, false, palette, audiolevel.Bars{})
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
		flowState.update(ts, true, false, false, palette, loud)
		reactiveState.update(ts, true, true, false, palette, loud)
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

	visible, animate := state.update(now, true, true, true, palette, audiolevel.Bars{})
	if !visible || animate {
		t.Fatalf("expected reduce-motion rim glow to be static and visible, got visible=%v animate=%v", visible, animate)
	}
	if state.angle != rimGlowStaticAngleDeg {
		t.Fatalf("expected static angle %v, got %v", rimGlowStaticAngleDeg, state.angle)
	}

	visible, animate = state.update(now.Add(16*time.Millisecond), false, true, true, palette, audiolevel.Bars{})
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
	for _, want := range []int{rimGlowFlow, rimGlowLyricWave, rimGlowOff} {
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
