package island

import (
	"strings"
	"time"

	"dynamicisland/internal/audiolevel"
	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var (
	playerOpenIcon  = svg(`<path d="M4 10V4h6m4 0h6v6m0 4v6h-6m-4 0H4v-6"/>`)
	playerCloseIcon = svg(`<path d="M5 5l14 14M19 5 5 19"/>`)
)

type fullscreenPlayer struct {
	win                             *mygo.Window
	close                           func()
	scene                           playerScene
	art                             playerArtwork
	effect                          int
	energy                          playerEnergy
	orbitBars                       audiolevel.Bars
	capture                         *audiolevel.Capture
	lastFrame, lastInput, lastWheel time.Time
	lastPaint                       time.Time
	pointer                         ui.Point
	opacity, clock, mistClock       float32
	emberClock                      float32
	layout                          int
	menuOpen, volumeOpen            bool
	lyricArea                       ui.Rect
	words                           cachedWordLayout
}

func (a *island) fullscreenButton(c *ui.Context) {
	if !a.expanded || !a.media.track.Playing || strings.TrimSpace(a.media.track.Title) == "" {
		return
	}
	if iconButton(c.Key("fullscreen"), playerOpenIcon, "全屏播放").Radius(13).Clicked() && a.win != nil && a.player == nil {
		// Open after the island has finished building its current frame.
		a.win.Update(a.openPlayer)
	}
}

func (a *island) openPlayer() {
	if a.player != nil {
		return
	}
	b := mygo.Screen.DisplayMatching(a.win.Bounds()).Bounds
	p := &fullscreenPlayer{layout: playerLayoutIndex(a.settings.PlayerLayout), effect: playerEffectIndex(a.settings.PlayerEffect), opacity: 1}
	a.player = p
	a.setExpanded(false)
	a.syncFullscreenVisibility()
	p.win = mygo.NewWindow(p.windowOptions(a, b))
	p.close = func() { p.win.Update(p.win.Close) }
	p.win.OnLeaveFullScreen(p.close)
	p.win.OnClosed(func() {
		p.stopCapture()
		p.scene = playerScene{}
		a.media.scrubbing = false
		a.audioOut.volumeDragging = false
		a.player = nil
		a.syncFullscreenVisibility()
	})
	p.win.Focus()
}

func (p *fullscreenPlayer) windowOptions(a *island, b mygo.Rectangle) mygo.WindowOptions {
	return mygo.WindowOptions{
		Title: "全屏播放", Content: ui.View(func(c *ui.Context) { p.view(c, a) }),
		Position: &mygo.Point{X: b.X, Y: b.Y}, Width: b.Width, Height: b.Height,
		Frameless: true, FullScreen: true, BackgroundColor: "#080a12",
	}
}

func (a *island) invalidatePlayer() {
	if a.player != nil && a.player.win != nil {
		a.player.win.Invalidate()
	}
}

func (p *fullscreenPlayer) stopCapture() {
	if p.capture != nil {
		p.capture.Stop()
		p.capture = nil
	}
}

func (p *fullscreenPlayer) selectEffect(a *island, index int, now time.Time) {
	n := len(playerEffects)
	index = (index + n) % n
	if p.effect == index {
		return
	}
	p.effect = index
	p.lastInput = now
	p.scene.switched = now
	a.settings.PlayerEffect = playerEffects[index].id
	a.settingsSaveAt = now
	a.saveSettings()
}

func (p *fullscreenPlayer) view(c *ui.Context, a *island) {
	defer measurePerformance().finish("构建/全屏音乐")
	hidden := c.WindowHidden()
	var preview playerScene
	if hidden {
		// MyGo draws once on occlusion. Mission Control shows that frame.
		preview = p.scene
		p.menuOpen, p.volumeOpen = false, false
		a.audioOut.volumeDragging = false
		p.lastFrame = time.Time{}
		p.lastPaint = time.Time{}
		p.scene = playerScene{}
	}
	c.SetTheme(islandThemes[themeDark])
	now := c.Now()
	w, h := c.Size()
	reduce := c.Preferences().ReduceMotion
	track := a.media.track
	root := ui.Box(c.Key("player")).Fill().Background(ui.Hex("#080a12"))
	if !hidden {
		x, y, over := root.PointerPosition()
		if p.lastFrame.IsZero() || (over && p.pointer != (ui.Point{X: x, Y: y})) || a.media.scrubbing || p.menuOpen || p.volumeOpen {
			p.lastInput = now
			p.pointer = ui.Point{X: x, Y: y}
		}
		root.ObserveInput(func(ev ui.InputEvent) {
			if ev.Kind == ui.InputPointerDown || ev.Kind == ui.InputKeyDown {
				p.lastInput = ev.Time
			}
		}).HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind != ui.InputScroll || ev.Momentum || ev.DY == 0 {
				return false
			}
			if p.menuOpen || p.volumeOpen || p.lyricArea.Contains(ev.X, ev.Y) {
				return false
			}
			if ev.Time.Sub(p.lastWheel) >= 320*time.Millisecond {
				delta := 1
				if ev.DY < 0 {
					delta = -1
				}
				p.selectEffect(a, p.effect+delta, ev.Time)
				p.lastWheel = ev.Time
			}
			return true
		})
		if c.Shortcut(0, ui.KeyEscape) {
			p.close()
			return
		}
		left, backTab := c.Shortcut(0, ui.KeyLeft), c.Shortcut(ui.Shift, ui.KeyTab)
		right, tab := c.Shortcut(0, ui.KeyRight), c.Shortcut(0, ui.KeyTab)
		if left || backTab {
			p.selectEffect(a, p.effect-1, now)
		}
		if right || tab {
			p.selectEffect(a, p.effect+1, now)
		}
		if c.Shortcut(ui.Shift, ui.KeyLeft) && track.Previous {
			p.lastInput = now
			a.requestMedia(nowplaying.Command{Action: nowplaying.Previous, Source: track.Source})
		}
		if c.Shortcut(ui.Shift, ui.KeyRight) && track.Next {
			p.lastInput = now
			a.requestMedia(nowplaying.Command{Action: nowplaying.Next, Source: track.Source})
		}
		if c.Shortcut(0, ui.KeySpace) && track.Toggle {
			p.lastInput = now
			a.requestMedia(nowplaying.Command{Action: nowplaying.Toggle, Source: track.Source})
		}
		if !p.menuOpen && !p.volumeOpen && c.Shortcut(0, ui.KeyL) {
			p.selectLayout(a, (p.layout+1)%len(playerLayouts), now)
		}
		dt := min(now.Sub(p.lastFrame), 200*time.Millisecond)
		p.lastFrame = now
		remaining := 4*time.Second - now.Sub(p.lastInput)
		step := float32(min(dt, 40*time.Millisecond).Seconds()) / 0.22
		if reduce {
			step = 1
		}
		if remaining > 0 {
			p.opacity = min(1, p.opacity+step)
			c.After(remaining)
		} else {
			p.opacity = max(0, p.opacity-step)
		}
		if (remaining <= 0 && p.opacity > 0) || (remaining > 0 && p.opacity < 1) {
			c.After(time.Second / 30)
		}
	}
	if track.Playing && !reduce && !hidden && p.win != nil {
		if p.capture == nil {
			// The background already samples the spectrum on its paint clock.
			p.capture = audiolevel.Start(nil)
		}
	} else {
		p.stopCapture()
	}
	if reduce {
		p.scene = playerScene{}
		p.energy = playerEnergy{}
		p.orbitBars = audiolevel.Bars{}
		p.lastPaint = time.Time{}
	}
	if !hidden {
		p.updateArtwork(&a.media)
	}
	p.lyricArea = ui.Rect{}
	frame := playerFrame{effect: p.effect}
	mist := playerEffects[p.effect].id == "mist"
	if mist {
		frame.palette = p.mistTones(a.media.artworkColor)
		if frame.palette[0].A != 0 {
			// Keep the mist visible on dark covers and the lyrics readable on bright ones.
			for i, tone := range frame.palette {
				h, s, l := rgbToHSL(tone)
				frame.palette[i] = hslToRGB(h, min(s, 0.65), clamp32(l, 0.36, 0.55))
			}
		}
	} else if playerEffects[p.effect].id == "artwork" && p.art.tones[0].A != 0 {
		frame.palette = p.art.tones
	} else {
		frame.palette = rimGlowPalette(a.media.artworkColor, true)
	}
	root.Children(func() {
		bg := ui.Box(c.Key("background")).Fill().Draw(func(painter *ui.Painter, r ui.Rect) {
			if !hidden {
				a.monitor.frame(painter.Now())
			}
			static := reduce || hidden
			switch {
			case hidden && preview.canvas != nil:
				preview.composite(painter, r)
				if playerEffects[preview.frame.effect].id == "embers" {
					paintEmbers(painter, r, p.emberClock)
				}
			case static && playerEffects[frame.effect].id == "embers":
				painter.FillGradient(r, ui.LinearGradient{From: ui.Hex("#050303"), To: ui.Hex("#42180e"), Angle: 180}, 0)
				paintEmbers(painter, r, 0)
			case static && mist:
				from, to := ui.Hex("#353454"), ui.Hex("#736c9e")
				if frame.palette[0].A != 0 {
					from = frame.palette[0].Mix(ui.RGB(0, 0, 0), 0.48)
					to = frame.palette[1].Mix(frame.palette[2], 0.35)
				}
				painter.FillGradient(r, ui.LinearGradient{From: from, To: to, Angle: 155}, 0)
			case static:
				painter.FillGradient(r, ui.LinearGradient{From: ink.Mix(frame.palette[frame.effect%3], 0.44), To: ink.Mix(frame.palette[(frame.effect+1)%3], 0.10), Angle: 145 + float32(frame.effect)*24}, 0)
			default:
				p.drawBackground(painter, r, frame, track.Playing)
			}
		})
		if mist && playerLayouts[p.layout].id != "focus" {
			art := a.media.artwork
			if p.art.cover != nil {
				art = p.art.cover
			}
			if art != nil {
				bg.Children(func() { ui.Image(c, art).Fill().Fit(ui.Cover).Opacity(0.085) })
			}
		}
		if !hidden && bg.DoubleClicked() {
			p.close()
			return
		}
		frame.center = playerLayouts[p.layout].render(p, c, a, w, h)
		if !hidden && p.opacity > 0 && playerButton(c.Key("close"), playerCloseIcon, "退出全屏").Absolute().Top(18).Right(22).Opacity(p.opacity).Clicked() {
			p.close()
		}
	})
}
