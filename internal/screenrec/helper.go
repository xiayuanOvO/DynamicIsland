package screenrec

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type helperEvent struct {
	Event   string `json:"event"`
	Message string `json:"message"`
	Path    string `json:"path"`
}

func readHelperEvents(stdout io.Reader, outputPath string, started chan<- struct{}) Result {
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 4096), 256*1024)
	var result Result
	ready := false
	for scanner.Scan() {
		var event helperEvent
		if json.Unmarshal(scanner.Bytes(), &event) != nil {
			continue
		}
		switch event.Event {
		case "started":
			if !ready && result.Err == nil {
				ready = true
				close(started)
			}
		case "stopped":
			if ready && result.Err == nil {
				result.Path = event.Path
				if result.Path == "" {
					result.Path = outputPath
				}
			}
		case "error":
			if result.Err == nil {
				if event.Message == "" {
					event.Message = "录屏失败"
				}
				result = Result{Err: errors.New(event.Message)}
			}
		}
	}
	if result.Err == nil && scanner.Err() != nil {
		return Result{Err: fmt.Errorf("无法读取录屏组件状态：%w", scanner.Err())}
	}
	return result
}

func runRecordHelper(ctx context.Context, cmd *exec.Cmd, outputPath string) (*Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		stdin.Close()
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		stdin.Close()
		stdout.Close()
		return nil, fmt.Errorf("无法启动录屏组件：%w", err)
	}

	started := make(chan struct{})
	completed := make(chan struct{})
	done := make(chan Result, 1)
	var result Result
	go func() {
		result = readHelperEvents(stdout, outputPath, started)
		// Close our pipe end before Wait, including when the scanner rejects a line.
		stdout.Close()
		waitErr := cmd.Wait()
		if result.Err == nil {
			switch {
			case waitErr != nil:
				detail := strings.TrimSpace(stderr.String())
				if detail == "" {
					detail = waitErr.Error()
				}
				result = Result{Err: fmt.Errorf("录屏组件异常退出：%s", detail)}
			case result.Path == "":
				result.Err = errors.New("录屏组件退出前未确认保存")
			}
		}
		done <- result
		close(done)
		close(completed)
	}()

	startTimeout := time.NewTimer(8 * time.Second)
	defer startTimeout.Stop()
	select {
	case <-started:
	case <-completed:
		select {
		case <-started:
		default:
			return nil, result.Err
		}
	case <-ctx.Done():
		stdin.Close()
		cmd.Process.Kill()
		return nil, ctx.Err()
	case <-startTimeout.C:
		stdin.Close()
		cmd.Process.Kill()
		return nil, errors.New("启动录屏超时")
	}

	stop := sync.OnceValues(func() (string, error) {
		_, _ = io.WriteString(stdin, "stop\n")
		_ = stdin.Close()
		select {
		case <-completed:
			return result.Path, result.Err
		case <-time.After(10 * time.Second):
			_ = cmd.Process.Kill()
			return "", errors.New("停止录屏超时")
		}
	})
	return &Session{outputPath: outputPath, stopFn: stop, done: done}, nil
}

func prepareRecordingOutput(dir string) (string, error) {
	if dir == "" {
		dir = DefaultOutputDir()
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("无法创建保存目录：%w", err)
	}
	return BuildOutputPath(dir, time.Now()), nil
}
