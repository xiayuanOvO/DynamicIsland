package screenrec

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestReadHelperEvents(t *testing.T) {
	for _, tt := range []struct {
		name    string
		events  string
		started bool
		path    string
		err     string
	}{
		{
			name: "started and saved",
			events: "diagnostic\r\n" +
				"{\"event\":\"started\"}\r\n{\"event\":\"started\"}\r\n" +
				"{\"event\":\"stopped\",\"path\":\"D:\\\\视频\\\\录屏.mp4\"}\r\n",
			started: true,
			path:    `D:\视频\录屏.mp4`,
		},
		{
			name:    "default path",
			events:  "{\"event\":\"started\"}\n{\"event\":\"stopped\"}\n",
			started: true,
			path:    "recording.mp4",
		},
		{
			name:   "startup error",
			events: "{\"event\":\"error\",\"message\":\"无法打开麦克风\"}\n",
			err:    "无法打开麦克风",
		},
		{
			name:    "capture error survives finalization",
			events:  "{\"event\":\"started\"}\n{\"event\":\"error\"}\n{\"event\":\"stopped\"}\n",
			started: true,
			err:     "录屏失败",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			started := make(chan struct{})
			result := readHelperEvents(strings.NewReader(tt.events), "recording.mp4", started)
			select {
			case <-started:
				if !tt.started {
					t.Fatal("unexpected started event")
				}
			default:
				if tt.started {
					t.Fatal("missing started event")
				}
			}
			if result.Path != tt.path {
				t.Errorf("path = %q, want %q", result.Path, tt.path)
			}
			if tt.err == "" && result.Err != nil || tt.err != "" && (result.Err == nil || result.Err.Error() != tt.err) {
				t.Errorf("error = %v, want %q", result.Err, tt.err)
			}
		})
	}
}

func TestRecordHelperProcess(t *testing.T) {
	switch os.Getenv("DYNAMICISLAND_RECORD_HELPER_TEST") {
	case "stop":
		fmt.Println(`{"event":"started"}`)
		input := bufio.NewScanner(os.Stdin)
		if input.Scan() && input.Text() == "stop" {
			fmt.Println(`{"event":"stopped","path":"录屏.mp4"}`)
			os.Exit(0)
		}
		os.Exit(1)
	case "startup-error":
		fmt.Println(`{"event":"error","message":"所选屏幕已不可用"}`)
		os.Exit(1)
	case "missing-finalization":
		fmt.Println(`{"event":"started"}`)
		os.Exit(0)
	}

	for _, tt := range []struct {
		mode     string
		startErr string
		stopErr  string
	}{
		{mode: "stop"},
		{mode: "startup-error", startErr: "所选屏幕已不可用"},
		{mode: "missing-finalization", stopErr: "录屏组件退出前未确认保存"},
	} {
		t.Run(tt.mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			cmd := exec.Command(os.Args[0], "-test.run=^TestRecordHelperProcess$")
			cmd.Env = append(os.Environ(), "DYNAMICISLAND_RECORD_HELPER_TEST="+tt.mode)
			session, err := runRecordHelper(ctx, cmd, "recording.mp4")
			if tt.startErr != "" {
				if err == nil || err.Error() != tt.startErr {
					t.Fatalf("start error = %v, want %q", err, tt.startErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			path, err := session.Stop()
			result := <-session.Done()
			if path != result.Path || err != result.Err {
				t.Fatalf("Stop = (%q, %v), Done = %+v", path, err, result)
			}
			if tt.stopErr != "" {
				if err == nil || err.Error() != tt.stopErr || path != "" {
					t.Fatalf("Stop = (%q, %v), want error %q", path, err, tt.stopErr)
				}
				return
			}
			if err != nil || path != "录屏.mp4" {
				t.Fatalf("Stop = (%q, %v), want saved file", path, err)
			}
		})
	}
}
