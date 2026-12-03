package battery

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
)

func decodeWindowsBluetooth(output []byte) []Reading {
	type device struct {
		ID, Name   string
		Categories []string
		Percent    *int
	}
	var devices []device
	for line := range bytes.Lines(output) {
		var snapshot []device
		if json.Unmarshal(line, &snapshot) == nil && snapshot != nil {
			devices = snapshot
		}
	}
	if devices == nil {
		return nil
	}
	readings := make([]Reading, 0, len(devices))
	for _, d := range devices {
		if d.ID == "" || d.Name == "" {
			continue
		}
		kind := Other
		for _, category := range d.Categories {
			switch strings.ToLower(category) {
			case "input.mouse":
				kind = Mouse
			case "input.keyboard":
				kind = Keyboard
			case "input.touchpad":
				kind = Trackpad
			case "audio.headphone", "audio.headset":
				kind = Headphones
			}
			if kind != Other {
				break
			}
		}
		percent := UnknownPercent
		if d.Percent != nil && *d.Percent >= 0 && *d.Percent <= 100 {
			percent = *d.Percent
		}
		readings = append(readings, Reading{ID: "bt:" + d.ID, Name: d.Name, Kind: kind, Percent: percent})
	}
	slices.SortFunc(readings, func(a, b Reading) int {
		if order := strings.Compare(a.Name, b.Name); order != 0 {
			return order
		}
		return strings.Compare(a.ID, b.ID)
	})
	return readings
}
