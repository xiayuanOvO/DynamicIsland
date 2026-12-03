package battery

import (
	"bytes"
	"context"
	"testing"
	"time"

	"dynamicisland/internal/windowsps"
)

func TestWindowsBluetoothProbeReturnsSnapshot(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := windowsps.Command(ctx, windowsps.Path(), encodedBluetoothScript)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if decodeWindowsBluetooth(output) == nil {
		t.Fatalf("bluetooth probe returned no snapshot: %v\n%s\n%s", err, output, stderr.String())
	}
}
