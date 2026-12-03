//go:build darwin

package nowplaying

import (
	"context"
	"errors"
	"os/exec"
	"strings"
)

var openDarwinBundle = func(ctx context.Context, bundleID string) error {
	return exec.CommandContext(ctx, "/usr/bin/open", "-b", bundleID).Run()
}

func normalizeDarwinSource(source string) string {
	id := strings.TrimSpace(strings.TrimPrefix(source, "applescript:"))
	if id == "" || strings.HasPrefix(id, "-") || strings.ContainsAny(id, " \t\r\n\x00") {
		return ""
	}
	return id
}

// ActivateSource brings the macOS application identified by source to the foreground.
func ActivateSource(ctx context.Context, source string) error {
	bundleID := normalizeDarwinSource(source)
	if bundleID == "" {
		return errors.New("invalid media source")
	}
	return openDarwinBundle(ctx, bundleID)
}
