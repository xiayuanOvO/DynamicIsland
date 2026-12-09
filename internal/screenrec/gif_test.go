package screenrec

import (
	"bytes"
	"context"
	"image/gif"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestConvertGIF(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("FFmpeg unavailable")
	}
	dir := t.TempDir()
	video := filepath.Join(dir, "演示 1.mp4")
	cmd := exec.Command("ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i",
		"testsrc2=size=960x540:rate=24:duration=1", "-c:v", "mpeg4", video)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate clip: %v %s", err, out)
	}
	original, err := os.ReadFile(video)
	if err != nil {
		t.Fatal(err)
	}
	path, err := ConvertGIF(t.Context(), video)
	if err != nil || path != filepath.Join(dir, "演示 1.gif") {
		t.Fatalf("convert: %q, %v", path, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	anim, err := gif.DecodeAll(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if anim.Config.Width != 800 || anim.Config.Height != 450 || len(anim.Image) != 12 || anim.LoopCount != 0 {
		t.Errorf("got %dx%d, %d frames, loop count %d", anim.Config.Width, anim.Config.Height, len(anim.Image), anim.LoopCount)
	}
	if _, err := ConvertGIF(t.Context(), video); err == nil {
		t.Error("expected existing GIF to block conversion")
	}
	for file, want := range map[string][]byte{path: data, video: original} {
		if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s changed: %v", file, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "canceled.mp4"), original, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for name, ctx := range map[string]context.Context{"canceled": ctx, "missing": t.Context()} {
		if _, err := ConvertGIF(ctx, filepath.Join(dir, name+".mp4")); err == nil {
			t.Errorf("%s: expected conversion error", name)
		}
		if _, err := os.Stat(filepath.Join(dir, name+".gif")); !os.IsNotExist(err) {
			t.Errorf("%s: partial GIF left behind: %v", name, err)
		}
	}
}
