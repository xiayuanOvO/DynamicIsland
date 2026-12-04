package screenrec

import (
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestNormalizeFromPoints(t *testing.T) {
	r := NormalizeFromPoints(300, 220, 100, 80, 1920, 1080)
	if r != (Rect{X: 100, Y: 80, Width: 200, Height: 140}) {
		t.Fatalf("unexpected normalized rect: %+v", r)
	}
	if !r.Valid() {
		t.Fatal("expected normalized rect to be valid")
	}

	clamped := NormalizeFromPoints(-20, -10, 2500, 1200, 1920, 1080)
	if clamped != (Rect{X: 0, Y: 0, Width: 1920, Height: 1080}) {
		t.Fatalf("unexpected clamped rect: %+v", clamped)
	}

	tiny := NormalizeFromPoints(10, 10, 18, 18, 1920, 1080)
	if tiny.Valid() {
		t.Fatalf("expected tiny rect to be invalid: %+v", tiny)
	}
}

func TestBuildOutputPath(t *testing.T) {
	ts := time.Date(2026, 12, 3, 18, 5, 9, 0, time.Local)
	got := BuildOutputPath("/tmp/recs", ts)
	want := filepath.Join("/tmp/recs", "录屏-20261203-180509.mp4")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestResolveAudioSource(t *testing.T) {
	sources := []AudioSource{
		{ID: AudioNone, Name: "不录音", Kind: AudioNone},
		{ID: AudioSystem, Name: "系统内录", Kind: AudioSystem},
		{ID: "mic:built-in", Name: "内置麦克风", Kind: AudioMic, DeviceID: "built-in"},
	}
	if got := ResolveAudioSource(sources, "mic:built-in"); got.Name != "内置麦克风" {
		t.Fatalf("expected mic source, got %+v", got)
	}
	if got := ResolveAudioSource(sources, "missing"); got.ID != AudioNone {
		t.Fatalf("expected fallback to first source, got %+v", got)
	}
}

func TestBuildWindowsRecordArgs(t *testing.T) {
	physicalDisplay := Rect{X: -2560, Y: -150, Width: 2561, Height: 1441}
	opts := Options{DisplayWidth: 2049, DisplayHeight: 1153}
	const output = `D:\录屏\测试.mp4`

	got, err := buildWindowsRecordArgs(opts, output, physicalDisplay)
	want := []string{"record", "--output", output, "--display-rect", "-2560,-150,2561,1441", "--audio", "none"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("full-screen args = %q, %v, want %q", got, err, want)
	}

	opts.Area = &Rect{X: 4, Y: 8, Width: 101, Height: 201}
	opts.Audio = AudioSource{Kind: AudioMic, DeviceID: "设备 {mic}"}
	got, err = buildWindowsRecordArgs(opts, output, physicalDisplay)
	want = []string{"record", "--output", output, "--display-rect", "-2560,-150,2561,1441",
		"--rect", "5,10,126,250", "--audio", "mic", "--mic-id", "设备 {mic}"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("area args = %q, %v, want %q", got, err, want)
	}

	got, err = buildWindowsRecordArgs(Options{Area: &Rect{X: 7, Y: 9, Width: 21, Height: 51},
		Audio: AudioSource{Kind: AudioSystem}}, output, Rect{})
	want = []string{"record", "--output", output, "--rect", "7,9,20,50", "--audio", "system"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("primary display args = %q, %v, want %q", got, err, want)
	}

	opts.Area.X = opts.DisplayWidth
	if _, err := buildWindowsRecordArgs(opts, output, physicalDisplay); err == nil {
		t.Fatal("out-of-bounds selection was accepted")
	}
}
