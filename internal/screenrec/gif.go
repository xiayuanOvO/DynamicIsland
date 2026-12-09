package screenrec

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// ConvertGIF saves a looping animation next to the original recording.
func ConvertGIF(ctx context.Context, video string) (string, error) {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil && runtime.GOOS == "darwin" {
		// Finder-launched apps usually don't inherit Homebrew's PATH.
		for _, path := range []string{"/opt/homebrew/bin/ffmpeg", "/usr/local/bin/ffmpeg"} {
			if bin, err = exec.LookPath(path); err == nil {
				break
			}
		}
	}
	if err != nil {
		return "", errors.New("请先安装 FFmpeg 并将其加入 PATH")
	}

	path := strings.TrimSuffix(video, filepath.Ext(video)) + ".gif"
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return "", errors.New("同名 GIF 已存在，请先移走或重命名")
	}
	if err != nil {
		return "", errors.New("无法创建 GIF，请检查录屏目录的写入权限")
	}

	// Per-frame palettes keep memory usage independent of recording length.
	const filter = "fps=12,scale=w='min(800,iw)':h='min(800,ih)':force_original_aspect_ratio=decrease:flags=lanczos," +
		"split[a][b];[a]palettegen=stats_mode=single[p];[b][p]paletteuse=new=1:dither=bayer"
	cmd := hideHelperWindow(exec.CommandContext(ctx, bin, "-nostdin", "-v", "error", "-i", video,
		"-an", "-vf", filter, "-loop", "0", "-f", "gif", "pipe:1"))
	cmd.Stdout = file
	runErr := cmd.Run()
	closeErr := file.Close()
	if runErr != nil || closeErr != nil {
		os.Remove(path)
		return "", errors.New("请检查原视频能否播放以及磁盘剩余空间")
	}
	return path, nil
}
