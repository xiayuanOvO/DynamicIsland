package battery

import (
	"context"
	_ "embed"
	"slices"
	"unsafe"

	"dynamicisland/internal/windowsps"
	"golang.org/x/sys/windows"
)

//go:embed bluetooth_windows.ps1
var bluetoothScript string

//go:embed bluetooth_property_windows.ps1
var bluetoothPropertyScript string

var encodedBluetoothScript = windowsps.Encode(bluetoothPropertyScript + "\n" + bluetoothScript)
var getSystemPowerStatus = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetSystemPowerStatus")

func Read(ctx context.Context) Snapshot { return ReadIncremental(ctx, nil) }

func ReadIncremental(ctx context.Context, onPartial func(Snapshot)) Snapshot {
	snapshot := Snapshot{computer: readWindowsComputer()}
	if onPartial != nil && snapshot.computer != nil {
		onPartial(Snapshot{computer: slices.Clone(snapshot.computer)})
	}
	cmd := windowsps.Command(ctx, windowsps.Path(), encodedBluetoothScript)
	// A BLE timeout can leave a complete PnP snapshot in stdout.
	output, _ := cmd.Output()
	snapshot.bluetooth = decodeWindowsBluetooth(output)
	return snapshot
}

func readWindowsComputer() []Reading {
	const charging, noBattery, unknownStatus = 8, 128, 255
	var status struct {
		acLine, flags, percent, saver byte
		remaining, fullLifetime       uint32
	}
	ok, _, _ := getSystemPowerStatus.Call(uintptr(unsafe.Pointer(&status)))
	if ok == 0 {
		return nil
	}
	if status.flags != unknownStatus && status.flags&noBattery != 0 {
		return []Reading{}
	}
	if status.percent > 100 {
		return nil
	}
	return []Reading{{
		ID: "computer", Name: "本机", Kind: Computer, Percent: int(status.percent),
		Charging: status.flags != unknownStatus && status.flags&charging != 0,
	}}
}
