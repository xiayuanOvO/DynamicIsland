package island

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dynamicisland/internal/screenrec"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
)

func TestRecordPreviewSize(t *testing.T) {
	for _, tt := range []struct {
		name                  string
		width, height         int
		wantWidth, wantHeight int
	}{
		{"landscape", 1920, 1080, 220, 127},
		{"portrait", 1080, 1920, 120, 140},
		{"square", 1024, 1024, 140, 140},
		{"wide", 7680, 480, 220, 64},
		{"tall", 480, 7680, 120, 140},
		{"placeholder", 0, 0, 220, 127},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if w, h := recordPreviewSize(tt.width, tt.height); w != tt.wantWidth || h != tt.wantHeight {
				t.Fatalf("size = %d×%d, want %d×%d", w, h, tt.wantWidth, tt.wantHeight)
			}
		})
	}
}

func TestRecordPreviewBounds(t *testing.T) {
	bounds := mygo.Rectangle{X: -1600, Y: -900, Width: 1600, Height: 900}
	for _, tt := range []struct {
		name string
		work mygo.Rectangle
		x, y int
	}{
		{"bottom taskbar on an upper display", mygo.Rectangle{X: -1600, Y: -900, Width: 1600, Height: 850}, -240, -197},
		{"right dock", mygo.Rectangle{X: -1600, Y: -875, Width: 1510, Height: 875}, -330, -147},
		{"no work area", mygo.Rectangle{}, -240, -147},
	} {
		t.Run(tt.name, func(t *testing.T) {
			display := mygo.Display{Bounds: bounds, WorkArea: tt.work}
			want := mygo.Rectangle{X: tt.x, Y: tt.y, Width: 220, Height: 127}
			if got := recordPreviewBounds(display, 220, 127); got != want {
				t.Fatalf("bounds = %+v, want %+v", got, want)
			}
		})
	}
}

func TestRecordPreviewCountdown(t *testing.T) {
	type step struct {
		elapsed time.Duration
		paused  bool
		wait    time.Duration
		expired bool
	}
	now := time.Now()
	for _, tt := range []struct {
		name  string
		steps []step
	}{
		{"automatic dismissal", []step{
			{4 * time.Second, false, time.Second, false},
			{5 * time.Second, false, 0, true},
		}},
		{"hover or menu pauses and restarts", []step{
			{4 * time.Second, true, 0, false},
			{10 * time.Second, true, 0, false},
			{11 * time.Second, false, 2 * time.Second, false},
			{12 * time.Second, true, 0, false},
			{13 * time.Second, false, 2 * time.Second, false},
			{14 * time.Second, false, time.Second, false},
			{15 * time.Second, false, 0, true},
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			preview := &recordPreviewToast{dismissAt: now.Add(5 * time.Second)}
			for _, step := range tt.steps {
				if wait, expired := preview.countdown(now.Add(step.elapsed), step.paused); wait != step.wait || expired != step.expired {
					t.Fatalf("at %s, paused=%v: countdown = %s, %v; want %s, %v", step.elapsed, step.paused, wait, expired, step.wait, step.expired)
				}
			}
		})
	}
}

func TestRecordPreviewReplacementAndShutdown(t *testing.T) {
	oldCtx, cancelOld := context.WithCancel(context.Background())
	defer cancelOld()
	old := &recordPreviewToast{cancel: cancelOld, display: mygo.Display{ID: 1}}

	// Make the next recording start after shutdown to check that neither its
	// session nor a late save can revive a dismissed preview.
	start := make(chan struct{})
	stopped := make(chan struct{})
	a := island{recording: screenRecordComponent{
		phase:   recordPhasePrepare,
		preview: old,
		display: mygo.Display{ID: 2},
		startFn: func(context.Context, screenrec.Options) (*screenrec.Session, error) {
			<-start
			return screenrec.NewTestSession("second.mp4", func() (string, error) {
				close(stopped)
				return "second.mp4", nil
			}, nil), nil
		},
		previewFn: func(path string, display mygo.Display) {
			t.Errorf("unexpected preview of %q on display %d", path, display.ID)
		},
	}}
	a.startScreenRecording()
	current := a.recording.preview
	if oldCtx.Err() != context.Canceled || current == nil || current == old || current.display.ID != 2 {
		t.Errorf("new recording failed to replace the old preview: old=%v, current=%+v", oldCtx.Err(), current)
	}
	a.recordSaved(old, "first.mp4")
	a.showRecordPreview(old, "first.mp4", nil)
	a.shutdownScreenRecord()
	if a.recording.preview != nil || a.recording.phase != recordPhaseIdle {
		t.Error("shutdown did not clear the preview and return to idle")
	}
	a.recordSaved(current, "second.mp4")
	close(start)
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("late recording startup left a session running after shutdown")
	}
}

func TestRecordSessionCompletionPreviewAndError(t *testing.T) {
	for _, tt := range []struct {
		name   string
		result screenrec.Result
		want   string
	}{
		{"saved", screenrec.Result{Path: "capture.mp4"}, "capture.mp4"},
		{"failed", screenrec.Result{Err: errors.New("capture failed")}, "录屏失败 / capture failed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			done := make(chan screenrec.Result, 1)
			sess := screenrec.NewTestSession("capture.mp4", nil, done)
			preview := &recordPreviewToast{display: mygo.Display{ID: 9}}
			result := make(chan string, 1)
			a := island{recording: screenRecordComponent{
				phase: recordPhaseRecording, session: sess, preview: preview,
				previewFn: func(path string, display mygo.Display) {
					if display.ID != preview.display.ID {
						t.Errorf("preview display = %d, want %d", display.ID, preview.display.ID)
					}
					result <- path
				},
				notifyFn: func(title, body string) { result <- title + " / " + body },
			}}
			a.watchRecordSession(sess, preview)
			done <- tt.result
			close(done)
			select {
			case got := <-result:
				if got != tt.want {
					t.Fatalf("completion = %q, want %q", got, tt.want)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("timed out waiting for recording completion")
			}
			if a.recording.session != nil || a.recording.phase != recordPhaseIdle {
				t.Error("recording did not return to idle")
			}
			if tt.result.Err != nil && a.recording.preview != nil {
				t.Error("failed recording retained a preview")
			}
		})
	}
}

func TestRecordSavedCopiesVideoFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "录屏 #1.mp4")
	if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	p := &recordPreviewToast{}
	var copies, previews int
	var notice string
	a := island{recording: screenRecordComponent{
		preview:   p,
		previewFn: func(string, mygo.Display) { previews++ },
		notifyFn:  func(title, body string) { notice = title },
		writeClipboardFn: func(data transfer.Data) error {
			copies++
			files, err := data.Files()
			if err != nil || len(files) != 1 || files[0] != path {
				t.Fatalf("unexpected clipboard files: %q, %v", files, err)
			}
			return nil
		},
	}}
	a.recordSaved(p, path)
	a.settings.RecordAutoCopy = true
	a.recordSaved(&recordPreviewToast{}, path)
	a.recordSaved(p, "")
	if copies != 0 || previews != 1 {
		t.Fatalf("disabled, stale or empty save: %d copies, %d previews", copies, previews)
	}
	a.recordSaved(p, path)
	if copies != 1 || previews != 2 || p.status != "已复制视频" {
		t.Fatalf("got %d copies, %d previews, status %q", copies, previews, p.status)
	}
	a.recording.writeClipboardFn = func(transfer.Data) error { return errors.New("busy") }
	a.recordSaved(p, path)
	if notice != "视频复制失败" || previews != 3 || a.recording.lastSaved != path {
		t.Fatalf("clipboard failure: %q, %d previews, saved %q", notice, previews, a.recording.lastSaved)
	}
}
