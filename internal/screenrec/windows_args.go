package screenrec

import (
	"errors"
	"fmt"
)

func buildWindowsRecordArgs(opts Options, outputPath string, display Rect) ([]string, error) {
	args := []string{"record", "--output", outputPath}
	if display.Width > 0 && display.Height > 0 {
		args = append(args, "--display-rect", fmt.Sprintf("%d,%d,%d,%d", display.X, display.Y, display.Width, display.Height))
	}
	if opts.Area != nil {
		area := *opts.Area
		if !area.Valid() || area.X < 0 || area.Y < 0 {
			return nil, errors.New("录屏选区无效")
		}
		if opts.DisplayWidth > 0 && opts.DisplayHeight > 0 {
			if area.X > opts.DisplayWidth-area.Width || area.Y > opts.DisplayHeight-area.Height {
				return nil, errors.New("录屏选区超出屏幕")
			}
			// MyGo selects in DIPs. Convert both edges to physical pixels before aligning the size.
			right := ((area.X+area.Width)*display.Width + opts.DisplayWidth/2) / opts.DisplayWidth
			bottom := ((area.Y+area.Height)*display.Height + opts.DisplayHeight/2) / opts.DisplayHeight
			area.X = (area.X*display.Width + opts.DisplayWidth/2) / opts.DisplayWidth
			area.Y = (area.Y*display.Height + opts.DisplayHeight/2) / opts.DisplayHeight
			area.Width, area.Height = right-area.X, bottom-area.Y
		}
		area.Width &^= 1
		area.Height &^= 1
		args = append(args, "--rect", fmt.Sprintf("%d,%d,%d,%d", area.X, area.Y, area.Width, area.Height))
	}
	audio := opts.Audio.Kind
	if audio == "" {
		audio = AudioNone
	}
	args = append(args, "--audio", audio)
	if audio == AudioMic && opts.Audio.DeviceID != "" {
		args = append(args, "--mic-id", opts.Audio.DeviceID)
	}
	return args, nil
}
