//go:build windows

package screenrec

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

func generateThumbnail(ctx context.Context, videoPath string, maxWidth int) ([]byte, error) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-loglevel", "error", "-ss", "0", "-i", videoPath,
		"-map", "0:v:0", "-vframes", "1", "-vf", fmt.Sprintf("scale=w='min(iw,%d)':h=-1", maxWidth),
		"-c:v", "png", "-f", "image2pipe", "pipe:1")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd.Output()
}

func listAudioSources(ctx context.Context) []AudioSource {
	sources := []AudioSource{
		{ID: AudioNone, Name: "不录音", Kind: AudioNone},
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return sources
	}
	runCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(runCtx, ffmpeg, "-list_devices", "true", "-f", "dshow", "-i", "dummy").CombinedOutput()
	lines := strings.Split(string(out), "\n")
	for _, line := range lines {
		if !strings.Contains(line, "(audio)") {
			continue
		}
		start := strings.IndexByte(line, '"')
		if start < 0 {
			continue
		}
		rest := line[start+1:]
		end := strings.IndexByte(rest, '"')
		if end <= 0 {
			continue
		}
		name := strings.TrimSpace(rest[:end])
		if name == "" {
			continue
		}
		sources = append(sources, AudioSource{
			ID:       "mic:" + name,
			Name:     name,
			Kind:     AudioMic,
			DeviceID: name,
		})
	}
	return sources
}

func startRecording(ctx context.Context, opts Options) (*Session, error) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, errors.New("未找到 ffmpeg，请安装后重试")
	}
	dir := opts.OutputDir
	if dir == "" {
		dir = DefaultOutputDir()
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("无法创建保存目录：%w", err)
	}
	outputPath := BuildOutputPath(dir, time.Now())

	x := opts.DisplayX
	y := opts.DisplayY
	w := opts.DisplayWidth
	h := opts.DisplayHeight
	if opts.Area != nil && opts.Area.Valid() {
		x = opts.DisplayX + opts.Area.X
		y = opts.DisplayY + opts.Area.Y
		w = opts.Area.Width
		h = opts.Area.Height
	}
	if w%2 != 0 {
		w--
	}
	if h%2 != 0 {
		h--
	}

	args := []string{
		"-y",
		"-f", "gdigrab",
		"-framerate", "30",
		"-offset_x", strconv.Itoa(x),
		"-offset_y", strconv.Itoa(y),
		"-video_size", fmt.Sprintf("%dx%d", max(2, w), max(2, h)),
		"-i", "desktop",
	}
	if opts.Audio.Kind == AudioMic && opts.Audio.DeviceID != "" {
		args = append(args, "-f", "dshow", "-i", "audio="+opts.Audio.DeviceID)
	}
	args = append(args,
		"-c:v", "libx264",
		"-preset", "veryfast",
		"-pix_fmt", "yuv420p",
	)
	if opts.Audio.Kind == AudioMic && opts.Audio.DeviceID != "" {
		args = append(args, "-c:a", "aac", "-b:a", "128k")
	}
	args = append(args, outputPath)

	cmd := exec.Command(ffmpeg, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		stdin.Close()
		return nil, err
	}

	doneCh := make(chan Result, 1)
	// Stop waits independently so the Done listener can still read the result.
	completed := make(chan struct{})
	var finalResult Result
	go func() {
		finalResult.Err = cmd.Wait()
		if finalResult.Err == nil {
			finalResult.Path = outputPath
		}
		doneCh <- finalResult
		close(doneCh)
		close(completed)
	}()

	var stopOnce sync.Once
	var stopResult Result
	stopFn := func() (string, error) {
		stopOnce.Do(func() {
			_, _ = io.WriteString(stdin, "q\n")
			_ = stdin.Close()
			select {
			case <-completed:
				stopResult = finalResult
			case <-time.After(10 * time.Second):
				_ = cmd.Process.Kill()
				stopResult = Result{Err: errors.New("停止录屏超时")}
			}
		})
		return stopResult.Path, stopResult.Err
	}

	return &Session{
		outputPath: outputPath,
		stopFn:     stopFn,
		done:       doneCh,
	}, nil
}
