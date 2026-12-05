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

func TestWindowsBluetoothDevicePropertyProjection(t *testing.T) {
	const checks = `
$ErrorActionPreference = 'Stop'
$zero = [System.Collections.Generic.KeyValuePair[string, object]]::new('battery', [byte]0)
$categories = [System.Collections.Generic.KeyValuePair[string, object]]::new('categories', [string[]]@('Input.Mouse'))
$level = Get-DeviceProperty $zero 'battery'
$categoryList = Get-DeviceProperty @($zero, $categories) 'categories'
$local = Get-DeviceProperty @{ local = $false } 'local'
if ($level -isnot [byte] -or $level -ne 0 -or
    $categoryList -isnot [string[]] -or $categoryList[0] -ne 'Input.Mouse' -or
    $local -isnot [bool] -or $local -or
    $null -ne (Get-DeviceProperty $zero 'missing')) {
    throw 'Unexpected WinRT property value or type.'
}
`
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := windowsps.Command(ctx, windowsps.Path(), windowsps.Encode(bluetoothPropertyScript+checks))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("bluetooth device property lookup: %v\n%s", err, output)
	}
}
