//go:build darwin

package screenrec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/egoist/mygo"
)

func helperPath() (string, error) {
	var candidates []string
	if resources, err := mygo.App.Path(mygo.PathResources); err == nil && resources != "" {
		candidates = append(candidates, filepath.Join(resources, "screen-recorder"))
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, "screen-recorder"),
			filepath.Join(dir, "..", "Resources", "screen-recorder"),
			filepath.Join(dir, "resources", "darwin", "screen-recorder"),
		)
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		candidates = append(candidates, filepath.Join(wd, "resources", "darwin", "screen-recorder"))
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Mode()&0111 != 0 {
			return p, nil
		}
	}
	return "", errors.New("未找到 macOS 录屏组件，请先运行 ./scripts/build-macos.sh --prepare-media")
}

func listAudioSources(ctx context.Context) []AudioSource {
	fallback := []AudioSource{
		{ID: AudioNone, Name: "不录音", Kind: AudioNone},
		{ID: AudioSystem, Name: "系统内录", Kind: AudioSystem},
	}
	path, err := helperPath()
	if err != nil {
		return fallback
	}
	runCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(runCtx, path, "list-audio").Output()
	if err != nil {
		return fallback
	}
	var sources []AudioSource
	if err := json.Unmarshal(out, &sources); err != nil || len(sources) == 0 {
		return fallback
	}
	return sources
}

func generateThumbnail(ctx context.Context, videoPath string, maxWidth int) ([]byte, error) {
	path, err := helperPath()
	if err != nil {
		return nil, err
	}
	return exec.CommandContext(ctx, path, "thumbnail", "--input", videoPath, "--max-width", strconv.Itoa(maxWidth)).Output()
}

func buildDarwinRecordArgs(opts Options, outputPath string) []string {
	args := []string{
		"record",
		"--output", outputPath,
	}
	if opts.DisplayID > 0 {
		args = append(args, "--display", strconv.FormatInt(opts.DisplayID, 10))
	}
	if opts.Area != nil && opts.Area.Valid() {
		args = append(args, "--rect", fmt.Sprintf("%d,%d,%d,%d", opts.Area.X, opts.Area.Y, opts.Area.Width, opts.Area.Height))
	}
	audioKind := opts.Audio.Kind
	if audioKind == "" {
		audioKind = AudioNone
	}
	args = append(args, "--audio", audioKind)
	if audioKind == AudioMic && opts.Audio.DeviceID != "" {
		args = append(args, "--mic-id", opts.Audio.DeviceID)
	}
	pid := opts.ExcludePID
	if pid <= 0 {
		pid = os.Getpid()
	}
	args = append(args, "--exclude-pid", strconv.Itoa(pid))
	return args
}

func startRecording(ctx context.Context, opts Options) (*Session, error) {
	path, err := helperPath()
	if err != nil {
		return nil, err
	}
	outputPath, err := prepareRecordingOutput(opts.OutputDir)
	if err != nil {
		return nil, err
	}
	return runRecordHelper(ctx, exec.Command(path, buildDarwinRecordArgs(opts, outputPath)...), outputPath)
}
