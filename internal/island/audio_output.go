package island

import (
	"fmt"
	"log"
	"math"
	"sync"
	"time"

	"dynamicisland/internal/audioout"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	audioOutputRefreshTTL = 5 * time.Second
	volumeDragSetThrottle = 40 * time.Millisecond
	volumeChangeEpsilon   = 0.005
	volumeExpandDuration  = 160 * time.Millisecond
	volumeHoverCloseGrace = 180 * time.Millisecond
	volumeInlineSliderW   = float32(90)
	volumeInlinePercentW  = float32(28)
	volumeInlineGap       = float32(6)
)

var volumeWatchInterval = 180 * time.Millisecond

type audioOutputComponent struct {
	devices    []audioout.Device
	loadedAt   time.Time
	loading    bool
	listFailed bool
	switching  bool

	volume         audioout.VolumeState
	volumeLoaded   bool
	volumeSlider   float64
	volumeDragging bool
	lastVolumeSet  time.Time
	volumeHovering bool
	volumeHoverAt  time.Time
	volumeExpand   float32
	volumeExpandAt time.Time
	stopWatch      func()

	// Test hooks.
	listFn    func() ([]audioout.Device, error)
	setFn     func(string) error
	getVolFn  func() (audioout.VolumeState, error)
	setVolFn  func(float32) error
	setMuteFn func(bool) error
	dispatch  func(func())
	popupFn   func([]audioout.Device)
}

func (a *island) audioOutListFunc() func() ([]audioout.Device, error) {
	if a.audioOut.listFn != nil {
		return a.audioOut.listFn
	}
	return audioout.List
}

func (a *island) audioOutSetFunc() func(string) error {
	if a.audioOut.setFn != nil {
		return a.audioOut.setFn
	}
	return audioout.SetDefault
}

func (a *island) audioVolGetFunc() func() (audioout.VolumeState, error) {
	if a.audioOut.getVolFn != nil {
		return a.audioOut.getVolFn
	}
	return audioout.GetVolume
}

func (a *island) audioVolSetFunc() func(float32) error {
	if a.audioOut.setVolFn != nil {
		return a.audioOut.setVolFn
	}
	return audioout.SetVolume
}

func (a *island) audioMuteSetFunc() func(bool) error {
	if a.audioOut.setMuteFn != nil {
		return a.audioOut.setMuteFn
	}
	return audioout.SetMuted
}

func (ao *audioOutputComponent) stopVolumeWatch() {
	if ao.stopWatch != nil {
		ao.stopWatch()
		ao.stopWatch = nil
	}
}

func (a *island) runAudioOutAsync(work func() func()) {
	dispatch := a.audioOut.dispatch
	win := a.win
	if win == nil && dispatch == nil {
		if apply := work(); apply != nil {
			apply()
		}
		return
	}
	go func() {
		apply := work()
		if apply == nil {
			return
		}
		if dispatch != nil {
			dispatch(apply)
		} else {
			win.Update(apply)
		}
	}()
}

func (a *island) refreshAudioOutputs(now time.Time, force bool, onLoaded func([]audioout.Device)) {
	ao := &a.audioOut
	if ao.loading {
		return
	}
	if !force && !ao.loadedAt.IsZero() && now.Sub(ao.loadedAt) < audioOutputRefreshTTL {
		if onLoaded != nil {
			onLoaded(ao.devices)
		}
		return
	}
	ao.loading = true
	listFn := a.audioOutListFunc()
	a.runAudioOutAsync(func() func() {
		devices, err := listFn()
		return func() {
			ao.loading = false
			ao.listFailed = err != nil
			a.invalidatePlayer()
			if err != nil {
				log.Printf("list audio outputs: %v", err)
				return
			}
			ao.devices = devices
			ao.loadedAt = time.Now()
			if onLoaded != nil {
				onLoaded(devices)
			}
			if a.win != nil {
				a.win.Invalidate()
			}
		}
	})
}

func (a *island) selectAudioOutput(id string) {
	ao := &a.audioOut
	if id == "" || ao.switching {
		return
	}
	ao.switching = true
	setFn := a.audioOutSetFunc()
	a.runAudioOutAsync(func() func() {
		defer measurePerformance().finish("操作/切换音频输出")
		err := setFn(id)
		return func() {
			ao.switching = false
			a.invalidatePlayer()
			if err != nil {
				log.Printf("set audio output %q: %v", id, err)
				return
			}
			for i := range ao.devices {
				ao.devices[i].Default = ao.devices[i].ID == id
			}
			ao.loadedAt = time.Now()
			a.refreshSystemVolume(false)
			if a.win != nil {
				a.win.Invalidate()
			}
		}
	})
}

func (a *island) popupAudioOutputMenu(devices []audioout.Device) {
	if a.audioOut.popupFn != nil {
		a.audioOut.popupFn(devices)
		return
	}
	if a.win == nil || len(devices) == 0 {
		return
	}
	items := make([]*mygo.MenuItem, 0, len(devices))
	for _, dev := range devices {
		d := dev
		items = append(items, &mygo.MenuItem{
			Label:   d.Name,
			Type:    mygo.MenuItemRadio,
			Checked: d.Default,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				a.selectAudioOutput(d.ID)
				a.extendHoverGrace()
			},
		})
	}
	a.extendHoverGrace()
	mygo.NewMenu(items).Popup(a.win)
}

func (a *island) audioOutputIcon() (*ui.SVG, string) {
	if cur, ok := audioout.DefaultDevice(a.audioOut.devices); ok {
		label := "切换音频输出 · " + cur.Name
		if cur.Transport == audioout.TransportBluetooth {
			return headphonesIcon, label
		}
		return airplayAudioIcon, label
	}
	return airplayAudioIcon, "切换音频输出"
}

func (a *island) mediaAudioOutputButton(c *ui.Context, interactive bool) {
	if a.expanded && a.audioOut.loadedAt.IsZero() && !a.audioOut.loading {
		a.refreshAudioOutputs(c.Now(), false, nil)
	}
	icon, label := a.audioOutputIcon()
	btn := iconButton(c.Key("audio-output"), icon, label).Size(26, 26).Radius(13).
		Disabled(!interactive || a.audioOut.switching)
	if btn.Clicked() && interactive {
		a.extendHoverGrace()
		a.refreshAudioOutputs(c.Now(), true, func(devices []audioout.Device) {
			a.popupAudioOutputMenu(devices)
		})
	}
}

func audioVolumeIcon(vol audioout.VolumeState) *ui.SVG {
	if vol.Muted || vol.Level <= volumeChangeEpsilon {
		return speakerMuteIcon
	}
	if vol.Level < 0.5 {
		return speakerLowIcon
	}
	return speakerIcon
}

func formatVolumePercent(vol audioout.VolumeState) string {
	if vol.Muted {
		return "静音"
	}
	pct := int(math.Round(float64(vol.Level) * 100))
	if pct < 0 {
		pct = 0
	} else if pct > 100 {
		pct = 100
	}
	return fmt.Sprintf("%d%%", pct)
}

func volumeStateChanged(prev, next audioout.VolumeState) bool {
	return next.Muted != prev.Muted || math.Abs(float64(next.Level-prev.Level)) >= volumeChangeEpsilon
}

func (a *island) applyObservedVolume(next audioout.VolumeState, now time.Time, allowHUD bool) {
	ao := &a.audioOut
	if next.Level < 0 {
		next.Level = 0
	} else if next.Level > 1 {
		next.Level = 1
	}
	if !ao.volumeLoaded {
		a.invalidatePlayer()
		ao.volume = next
		ao.volumeLoaded = true
		ao.volumeSlider = float64(next.Level * 100)
		if a.win != nil {
			a.win.Invalidate()
		}
		return
	}
	if ao.volumeDragging {
		return
	}
	if !volumeStateChanged(ao.volume, next) {
		return
	}
	a.invalidatePlayer()
	ao.volume = next
	ao.volumeSlider = float64(next.Level * 100)
	if allowHUD && !a.expanded && !a.hiddenForFullscreen {
		a.showVolumeCapsuleHUD(next, now)
	} else if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *island) refreshSystemVolume(allowHUD bool) {
	getFn := a.audioVolGetFunc()
	a.runAudioOutAsync(func() func() {
		vol, err := getFn()
		if err != nil {
			return nil
		}
		return func() {
			a.applyObservedVolume(vol, time.Now(), allowHUD)
		}
	})
}

func (a *island) watchSystemVolume() {
	a.audioOut.stopVolumeWatch()
	getFn := a.audioVolGetFunc()
	native := a.audioOut.getVolFn == nil
	dispatch := a.audioOut.dispatch
	win := a.win
	if win == nil && dispatch == nil {
		return
	}
	stopCh := make(chan struct{})
	var once sync.Once
	a.audioOut.stopWatch = func() {
		once.Do(func() { close(stopCh) })
	}
	go func() {
		send := func(vol audioout.VolumeState, allowHUD bool) {
			apply := func() {
				a.applyObservedVolume(vol, time.Now(), allowHUD)
			}
			if dispatch != nil {
				dispatch(apply)
			} else if win != nil {
				win.Update(apply)
			}
		}
		var last audioout.VolumeState
		var hasLast bool
		refresh := func() {
			vol, err := getFn()
			if err == nil && (!hasLast || volumeStateChanged(last, vol)) {
				send(vol, hasLast)
				last, hasLast = vol, true
			}
		}
		if native && audioout.WatchVolumeChanges(stopCh, refresh) {
			return
		}
		refresh()
		ticker := time.NewTicker(volumeWatchInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				refresh()
			}
		}
	}()
}

func (a *island) setSystemVolume(level float32, now time.Time) {
	if level < 0 {
		level = 0
	} else if level > 1 {
		level = 1
	}
	ao := &a.audioOut
	ao.volume.Level = level
	if level > 0 {
		ao.volume.Muted = false
	}
	ao.volumeLoaded = true
	ao.volumeSlider = float64(level * 100)
	ao.lastVolumeSet = now

	setFn := a.audioVolSetFunc()
	a.runAudioOutAsync(func() func() {
		if err := setFn(level); err != nil {
			log.Printf("set system volume %.2f: %v", level, err)
		}
		return nil
	})
}

func (a *island) toggleSystemMute(now time.Time) {
	ao := &a.audioOut
	prev := ao.volume.Muted
	next := !prev
	ao.volume.Muted = next
	ao.volumeLoaded = true
	ao.lastVolumeSet = now

	setMuteFn := a.audioMuteSetFunc()
	a.runAudioOutAsync(func() func() {
		err := setMuteFn(next)
		if err == nil {
			return nil
		}
		log.Printf("set system mute %v: %v", next, err)
		return func() {
			ao.volume.Muted = prev
			a.invalidatePlayer()
			if a.win != nil {
				a.win.Invalidate()
			}
		}
	})
}

func (a *island) mediaVolumeExpandProgress(c *ui.Context, interactive bool) float32 {
	ao := &a.audioOut
	now := c.Now()
	if !a.expanded || !interactive {
		ao.volumeHovering = false
		ao.volumeDragging = false
		ao.volumeExpand = 0
		ao.volumeExpandAt = time.Time{}
		return 0
	}
	wantOpen := ao.volumeDragging || ao.volumeHovering
	if !wantOpen && !ao.volumeHoverAt.IsZero() {
		if remaining := volumeHoverCloseGrace - now.Sub(ao.volumeHoverAt); remaining > 0 {
			wantOpen = true
			c.After(remaining)
		} else {
			ao.volumeHoverAt = time.Time{}
		}
	}
	target := float32(0)
	if wantOpen {
		target = 1
	}
	if c.Preferences().ReduceMotion {
		ao.volumeExpand = target
		ao.volumeExpandAt = now
		return ao.volumeExpand
	}
	if ao.volumeExpand == target {
		ao.volumeExpandAt = now
		return ao.volumeExpand
	}
	if ao.volumeExpandAt.IsZero() {
		ao.volumeExpandAt = now
	}
	dt := now.Sub(ao.volumeExpandAt)
	ao.volumeExpandAt = now
	step := float32(dt) / float32(volumeExpandDuration)
	if step < 0 {
		step = 0
	}
	if target > ao.volumeExpand {
		ao.volumeExpand = min(1, ao.volumeExpand+step)
	} else {
		ao.volumeExpand = max(0, ao.volumeExpand-step)
	}
	if ao.volumeExpand != target {
		c.AnimationFrame()
	}
	return ao.volumeExpand
}

func (a *island) mediaVolumeInline(c *ui.Context, interactive bool, accent ui.Color, expand float32) {
	ao := &a.audioOut
	if a.expanded && !ao.volumeLoaded {
		a.refreshSystemVolume(false)
	}
	vol := ao.volume
	muteLabel := "静音"
	if vol.Muted {
		muteLabel = "取消静音"
	}
	eased := ui.EaseOut(expand)
	trayFullW := volumeInlinePercentW + volumeInlineGap + volumeInlineSliderW

	wrap := ui.Row(c.Key("media-volume-inline")).Absolute().Right(30).Top(0).Height(32).
		AlignItems(ui.Center).Gap(volumeInlineGap)
	wrap.Children(func() {
		if eased > 0.01 {
			trayW := trayFullW * eased
			ui.Row(c.Key("volume-tray")).Width(trayW).Height(26).Shrink(0).
				Gap(volumeInlineGap).AlignItems(ui.Center).Justify(ui.End).
				Opacity(eased).Clip().IgnoreInput(expand < 0.35).Children(func() {
				ui.Text(c.Key("volume-pct"), formatVolumePercent(vol)).Width(volumeInlinePercentW).Shrink(0).
					SingleLine().TextAlign(ui.End).FontSize(10).FontFeatures("tnum").
					TextColor(c.Theme().TextMuted)

				a.volumeControl(c, interactive && a.expanded, accent, volumeInlineSliderW, 20)
			})
		}

		muteBtn := iconButton(c.Key("volume-mute"), audioVolumeIcon(vol), muteLabel).Size(26, 26).Radius(13).
			Disabled(!interactive)
		if muteBtn.Clicked() && interactive {
			a.extendHoverGrace()
			a.toggleSystemMute(c.Now())
		}
	})

	prevHovering := ao.volumeHovering
	hovered := interactive && wrap.Hovered()
	if hovered || ao.volumeDragging {
		ao.volumeHovering = true
		ao.volumeHoverAt = c.Now()
		a.extendHoverGrace()
		if !prevHovering && ao.volumeExpand < 1 {
			c.AnimationFrame()
		}
	} else {
		ao.volumeHovering = false
		if prevHovering && ao.volumeExpand > 0 {
			c.After(volumeHoverCloseGrace)
		}
	}
}

func (a *island) volumeControl(c *ui.Context, interactive bool, accent ui.Color, width, height float32) ui.Element {
	ao := &a.audioOut
	if !ao.volumeDragging {
		ao.volumeSlider = float64(ao.volume.Level * 100)
	}
	slider := ui.SliderBase(c.Key("volume-slider"), &ao.volumeSlider, 0, 100).
		Width(width).Shrink(0).Height(height).Cursor(ui.CursorPointer).Label("系统音量").
		Disabled(!interactive)
	changed := slider.Changed()
	button, pressed := slider.PressedButton()
	held := pressed && button == 0
	hovered := slider.Hovered()
	if changed || (ao.volumeDragging && !held) {
		if a.expanded {
			a.extendHoverGrace()
		}
		level := float32(ao.volumeSlider / 100)
		if !held || ao.lastVolumeSet.IsZero() || c.Now().Sub(ao.lastVolumeSet) >= volumeDragSetThrottle {
			a.setSystemVolume(level, c.Now())
		} else {
			ao.volume.Level = level
			if level > 0 {
				ao.volume.Muted = false
			}
		}
	}
	ao.volumeDragging = held

	slider.Draw(func(p *ui.Painter, r ui.Rect) {
		fraction := float32(ao.volumeSlider / 100)
		if ao.volume.Muted {
			fraction = 0
		}
		fraction = max(0, min(1, fraction))
		trackH := float32(4)
		if hovered || held {
			trackH = 5
		}
		cy := r.Y + r.H/2
		track := ui.Rect{X: r.X, Y: cy - trackH/2, W: r.W, H: trackH}
		p.Fill(track, c.Theme().Text.Alpha(0.14), trackH/2)
		if fraction > 0.005 {
			fillW := max(trackH, r.W*fraction)
			fillColor := accent.Alpha(0.88)
			if !interactive {
				fillColor = c.Theme().Text.Alpha(0.45)
			}
			p.Fill(ui.Rect{X: track.X, Y: track.Y, W: fillW, H: trackH}, fillColor, trackH/2)
		}
		if hovered || held {
			knob := float32(9)
			kx := track.X + r.W*fraction
			kx = max(track.X+knob/2, min(track.X+r.W-knob/2, kx))
			p.Fill(ui.Rect{X: kx - knob/2, Y: cy - knob/2, W: knob, H: knob}, c.Theme().Text.Alpha(0.95), knob/2)
		}
	})
	return slider
}
