package island

import (
	"context"
	"dynamicisland/internal/screenrec"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
)

const (
	recordScopeFull = iota
	recordScopeArea
)

type screenRecordPhase int

const (
	recordPhaseIdle screenRecordPhase = iota
	recordPhasePrepare
	recordPhaseStarting
	recordPhaseRecording
)

type screenRecordComponent struct {
	phase screenRecordPhase

	registeredShortcut string
	prepareHotkeys     []string
	hotkeyFailed       bool
	editingShortcut    bool
	shortcutProblem    string

	overlayWin *mygo.Window
	toolbarWin *mygo.Window
	frameWin   *mygo.Window
	barWin     *mygo.Window

	display       mygo.Display
	scope         int // recordScopeFull or recordScopeArea
	recordingArea *screenrec.Rect
	frameActive   bool

	dragging      bool
	dragMode      recordDragMode
	hoverMode     recordDragMode
	dragOrigin    screenrec.Rect
	dragStartX    float32
	dragStartY    float32
	dragEndX      float32
	dragEndY      float32
	selection     screenrec.Rect
	windowTargets []recordWindowTarget
	probe         *recordSnapProbe
	hoverWindow   screenrec.Rect

	audioSources []screenrec.AudioSource
	audioLoading bool
	audioLoaded  bool

	session   *screenrec.Session
	preview   *recordPreviewToast
	startedAt time.Time
	lastSaved string
	errMsg    string

	// Test hooks.
	listAudioFn      func(context.Context) []screenrec.AudioSource
	startFn          func(context.Context, screenrec.Options) (*screenrec.Session, error)
	notifyFn         func(title, body string)
	chooseDirFn      func(current string) string
	writeClipboardFn func(transfer.Data) error
	previewFn        func(path string, display mygo.Display)
	dispatch         func(func())
}

func (a *island) dispatchRecordUI(fn func()) {
	if a.recording.dispatch != nil {
		a.recording.dispatch(fn)
	} else if a.win != nil {
		a.win.Update(fn)
	} else {
		fn()
	}
}

func (a *island) runRecordAsync(work func() func()) {
	if a.win == nil && a.recording.dispatch == nil {
		if apply := work(); apply != nil {
			apply()
		}
		return
	}
	go func() {
		if apply := work(); apply != nil {
			a.dispatchRecordUI(apply)
		}
	}()
}

func (a *island) triggerScreenRecord() {
	switch a.recording.phase {
	case recordPhaseRecording:
		a.stopScreenRecording()
	case recordPhasePrepare:
		a.cancelScreenRecordPrepare()
	case recordPhaseStarting:
		return
	default:
		a.openScreenRecordPrepare()
	}
}

func (a *island) canStartRecording() bool {
	r := &a.recording
	if r.phase != recordPhasePrepare {
		return false
	}
	if r.scope == recordScopeArea {
		return r.selection.Valid()
	}
	return true
}

func (a *island) startScreenRecording() {
	r := &a.recording
	if !a.canStartRecording() {
		return
	}
	a.closeRecordPreview()
	preview := &recordPreviewToast{display: r.display}
	r.preview = preview
	var area *screenrec.Rect
	if r.scope == recordScopeArea {
		rect := r.selection
		area = &rect
	}
	if a.settings.RecordScope != r.scope {
		a.settings.RecordScope = r.scope
		a.persistRecordSettings()
	}
	audio := screenrec.ResolveAudioSource(a.ensureRecordAudioSources(), a.settings.RecordAudioID)
	opts := screenrec.Options{
		DisplayID:     r.display.ID,
		DisplayX:      r.display.Bounds.X,
		DisplayY:      r.display.Bounds.Y,
		DisplayWidth:  r.display.Bounds.Width,
		DisplayHeight: r.display.Bounds.Height,
		Area:          area,
		Audio:         audio,
		OutputDir:     a.recordOutputDir(),
		ExcludePID:    os.Getpid(),
	}

	r.phase = recordPhaseStarting
	r.recordingArea = area
	r.errMsg = ""
	a.closeRecordOverlay()

	startFn := r.startFn
	if startFn == nil {
		startFn = screenrec.Start
	}

	go func() {
		timer := measurePerformance()
		sess, err := startFn(context.Background(), opts)
		timer.finish("操作/启动录屏")
		onDone := func() {
			if r.preview != preview {
				if sess != nil {
					go func() { _, _ = sess.Stop() }()
				}
				return
			}
			if err != nil {
				log.Printf("start screen record: %v", err)
				r.phase = recordPhaseIdle
				r.recordingArea = nil
				r.session = nil
				a.closeRecordPreview()
				a.notifyScreenRecord("录屏启动失败", err.Error())
				return
			}
			r.phase = recordPhaseRecording
			r.session = sess
			r.startedAt = time.Now()
			if r.recordingArea != nil {
				a.openRecordFrame(*r.recordingArea)
			}
			a.openRecordBar()
			a.watchRecordSession(sess, preview)
		}
		a.dispatchRecordUI(onDone)
	}()
}

func (a *island) watchRecordSession(sess *screenrec.Session, preview *recordPreviewToast) {
	done := sess.Done()
	if done == nil {
		return
	}
	go func() {
		res, ok := <-done
		if !ok {
			return
		}
		finish := func() {
			if a.recording.session != sess {
				return
			}
			a.recording.session = nil
			a.recording.phase = recordPhaseIdle
			a.closeRecordActiveUI()
			if res.Err != nil {
				log.Printf("screen record ended with error: %v", res.Err)
				a.closeRecordPreview()
				a.notifyScreenRecord("录屏失败", res.Err.Error())
				return
			}
			a.recordSaved(preview, res.Path)
		}
		a.dispatchRecordUI(finish)
	}()
}

func (a *island) stopScreenRecording() {
	r := &a.recording
	sess := r.session
	if sess == nil {
		r.phase = recordPhaseIdle
		a.closeRecordActiveUI()
		return
	}
	r.session = nil
	r.phase = recordPhaseIdle
	preview := r.preview
	a.closeRecordActiveUI()

	go func() {
		timer := measurePerformance()
		path, err := sess.Stop()
		timer.finish("操作/停止录屏")
		finish := func() {
			if err != nil {
				log.Printf("stop screen record: %v", err)
				if r.preview == preview {
					a.closeRecordPreview()
				}
				a.notifyScreenRecord("录屏保存失败", err.Error())
				return
			}
			a.recordSaved(preview, path)
		}
		a.dispatchRecordUI(finish)
	}()
}

func (a *island) shutdownScreenRecord() {
	a.recording.phase = recordPhaseIdle
	a.closeRecordPreview()
	a.closeRecordOverlay()
	a.closeRecordActiveUI()
	if a.recording.session != nil {
		sess := a.recording.session
		a.recording.session = nil
		_, _ = sess.Stop()
	}
}

func (a *island) notifyScreenRecord(title, body string) {
	if a.recording.notifyFn != nil {
		a.recording.notifyFn(title, body)
		return
	}
	notice := mygo.NewNotification(mygo.NotificationOptions{
		ID:    fmt.Sprintf("screenrec-%d", time.Now().UnixNano()),
		Group: "screenrec",
		Title: title,
		Body:  body,
	})
	go func() { _ = notice.Show() }()
}

func (a *island) revealLastRecording() {
	if a.recording.lastSaved != "" {
		mygo.Shell.ShowItemInFolder(a.recording.lastSaved)
	}
}
