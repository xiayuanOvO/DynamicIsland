//go:build windows

package screenrec

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

func helperPath() (string, error) {
	const name = "screen-recorder.exe"
	var candidates []string
	exe, _ := os.Executable()
	if exe != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), name))
	}
	if resources, err := mygo.App.Path(mygo.PathResources); err == nil && resources != "" {
		candidates = append(candidates, filepath.Join(resources, name))
	}
	if exe != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "resources", "windows", name))
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(wd, "resources", "windows", name))
	}
	for _, path := range candidates {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path, nil
		}
	}
	return "", errors.New("未找到 Windows 录屏组件，请重新安装应用或运行 scripts\\build.ps1 构建")
}

func hideHelperWindow(cmd *exec.Cmd) *exec.Cmd {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd
}

func listAudioSources(ctx context.Context) []AudioSource {
	fallback := append(DefaultAudioSources(), AudioSource{ID: AudioSystem, Name: "系统内录", Kind: AudioSystem})
	path, err := helperPath()
	if err != nil {
		return fallback
	}
	runCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := hideHelperWindow(exec.CommandContext(runCtx, path, "list-audio")).Output()
	if err != nil {
		return fallback
	}
	var sources []AudioSource
	if json.Unmarshal(out, &sources) != nil || len(sources) == 0 {
		return fallback
	}
	return sources
}

func generateThumbnail(ctx context.Context, videoPath string, maxWidth int) ([]byte, error) {
	path, err := helperPath()
	if err != nil {
		return nil, err
	}
	out, err := hideHelperWindow(exec.CommandContext(ctx, path, "thumbnail", "--input", videoPath,
		"--max-width", strconv.Itoa(maxWidth))).Output()
	if err != nil {
		var event helperEvent
		if json.Unmarshal(out, &event) == nil && event.Event == "error" && event.Message != "" {
			return nil, errors.New(event.Message)
		}
		return nil, err
	}
	return out, nil
}

var getMonitorInfo = windows.NewLazySystemDLL("user32.dll").NewProc("GetMonitorInfoW")

func startRecording(ctx context.Context, opts Options) (*Session, error) {
	path, err := helperPath()
	if err != nil {
		return nil, err
	}
	display := Rect{X: opts.DisplayX, Y: opts.DisplayY, Width: opts.DisplayWidth, Height: opts.DisplayHeight}
	if opts.DisplayID != 0 {
		// On Windows MyGo's display ID is an HMONITOR.
		var info struct {
			size          uint32
			monitor, work windows.Rect
			flags         uint32
		}
		info.size = uint32(unsafe.Sizeof(info))
		if ok, _, _ := getMonitorInfo.Call(uintptr(opts.DisplayID), uintptr(unsafe.Pointer(&info))); ok == 0 {
			return nil, errors.New("所选屏幕已不可用")
		}
		display = Rect{X: int(info.monitor.Left), Y: int(info.monitor.Top),
			Width: int(info.monitor.Right - info.monitor.Left), Height: int(info.monitor.Bottom - info.monitor.Top)}
	}
	outputPath, err := prepareRecordingOutput(opts.OutputDir)
	if err != nil {
		return nil, err
	}
	args, err := buildWindowsRecordArgs(opts, outputPath, display)
	if err != nil {
		return nil, err
	}
	return runRecordHelper(ctx, hideHelperWindow(exec.Command(path, args...)), outputPath)
}
