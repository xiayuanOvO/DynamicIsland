//go:build !darwin && !windows

package screenrec

import (
	"context"
	"errors"
)

func listAudioSources(context.Context) []AudioSource {
	return DefaultAudioSources()
}

func startRecording(context.Context, Options) (*Session, error) {
	return nil, errors.New("当前系统暂不支持录屏")
}
