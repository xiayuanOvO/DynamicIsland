//go:build darwin

package screenrec

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

type helperEvent struct {
	Event   string `json:"event"`
	Message string `json:"message"`
	Path    string `json:"path"`
}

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
	dir := opts.OutputDir
	if dir == "" {
		dir = DefaultOutputDir()
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("无法创建保存目录：%w", err)
	}
	outputPath := BuildOutputPath(dir, time.Now())
	args := buildDarwinRecordArgs(opts, outputPath)

	cmd := exec.Command(path, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		stdin.Close()
		stdout.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		stdin.Close()
		stdout.Close()
		stderr.Close()
		return nil, err
	}

	var stderrBuf strings.Builder
	stderrDone := make(chan struct{})
	go func() {
		defer close(stderrDone)
		data, _ := io.ReadAll(io.LimitReader(stderr, 4096))
		stderrBuf.Write(data)
	}()

	scanner := bufio.NewScanner(stdout)
	startedCh := make(chan error, 1)
	doneCh := make(chan Result, 1)
	// Stop waits independently so the Done listener can still read the result.
	completed := make(chan struct{})
	var finalResult Result

	go func() {
		started := false
		hasFinal := false
		defer func() {
			doneCh <- finalResult
			close(doneCh)
			close(completed)
		}()

		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			var ev helperEvent
			if err := json.Unmarshal([]byte(line), &ev); err != nil {
				continue
			}
			switch ev.Event {
			case "started":
				if !started {
					started = true
					startedCh <- nil
				}
			case "stopped":
				p := ev.Path
				if p == "" {
					p = outputPath
				}
				finalResult = Result{Path: p}
				hasFinal = true
			case "error":
				msg := ev.Message
				if msg == "" {
					msg = "录屏失败"
				}
				err := errors.New(msg)
				if !started {
					started = true
					startedCh <- err
				}
				finalResult = Result{Err: err}
				hasFinal = true
			}
		}

		waitErr := cmd.Wait()
		<-stderrDone
		if !started {
			msg := strings.TrimSpace(stderrBuf.String())
			if msg == "" && waitErr != nil {
				msg = waitErr.Error()
			}
			if msg == "" {
				msg = "无法启动录屏"
			}
			startedCh <- errors.New(msg)
			finalResult = Result{Err: errors.New(msg)}
			return
		}
		if !hasFinal {
			if waitErr != nil {
				finalResult = Result{Err: waitErr}
			} else {
				finalResult = Result{Path: outputPath}
			}
		}
	}()

	startTimeout := time.NewTimer(8 * time.Second)
	defer startTimeout.Stop()

	select {
	case err := <-startedCh:
		if err != nil {
			_ = stdin.Close()
			return nil, err
		}
	case <-ctx.Done():
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		return nil, ctx.Err()
	case <-startTimeout.C:
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		return nil, errors.New("启动录屏超时")
	}

	var stopOnce sync.Once
	var stopResult Result
	stopFn := func() (string, error) {
		stopOnce.Do(func() {
			_, _ = io.WriteString(stdin, "stop\n")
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
