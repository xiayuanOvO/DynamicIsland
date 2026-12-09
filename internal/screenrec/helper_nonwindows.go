//go:build !windows

package screenrec

import "os/exec"

func hideHelperWindow(cmd *exec.Cmd) *exec.Cmd { return cmd }
