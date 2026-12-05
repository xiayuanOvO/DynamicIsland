package island

import (
	"log"
	"time"

	"dynamicisland/internal/audioout"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const audioOutputRefreshTTL = 5 * time.Second

type audioOutputComponent struct {
	devices   []audioout.Device
	loadedAt  time.Time
	loading   bool
	switching bool

	// Test hooks.
	listFn   func() ([]audioout.Device, error)
	setFn    func(string) error
	dispatch func(func())
	popupFn  func([]audioout.Device)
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
		err := setFn(id)
		return func() {
			ao.switching = false
			if err != nil {
				log.Printf("set audio output %q: %v", id, err)
				return
			}
			for i := range ao.devices {
				ao.devices[i].Default = ao.devices[i].ID == id
			}
			ao.loadedAt = time.Now()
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
		return speakerIcon, label
	}
	return speakerIcon, "切换音频输出"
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
