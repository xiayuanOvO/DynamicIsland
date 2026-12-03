package windowsps

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

func Path() string {
	return filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
}

func Encode(script string) string {
	chars := utf16.Encode([]rune(script))
	buf := make([]byte, len(chars)*2)
	for i, char := range chars {
		binary.LittleEndian.PutUint16(buf[i*2:], char)
	}
	return base64.StdEncoding.EncodeToString(buf)
}

func Command(ctx context.Context, path, encodedScript string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, "-NoLogo", "-NoProfile", "-NonInteractive", "-EncodedCommand", encodedScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd
}
