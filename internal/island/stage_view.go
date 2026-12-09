package island

import (
	"fmt"
	"math"
	"strings"
	"time"

	"dynamicisland/internal/battery"
	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo/ui"
)

const (
	stageMainHeight   = 156
	stageFooterHeight = 34
	stageRightWidth   = 204
	stageSplitGap     = 14
)

func (a *island) stageAvailable(id panelWidgetID) bool {
	switch id {
	case widgetMedia:
		return a.media.track.Title != ""
	case widgetClipboard:
		return a.clipboard.Recording
	case widgetTodo, widgetTimer:
		return true
	default:
		return false
	}
}

func (a *island) resolvedStage() panelWidgetID {
	if a.activeStage != "" && a.stageAvailable(a.activeStage) {
		return a.activeStage
	}
	if a.media.track.Title != "" {
		return widgetMedia
	}
	if a.timer.active() || a.timer.phase == timerDone {
		return widgetTimer
	}
	return widgetTodo
}

func (a *island) stageHasRightColumn() bool {
	return len(a.battery.readings) > 0 || a.idle.weather.condition != ""
}

func (a *island) stageOverviewHeight() int {
	return panelHeaderHeight + stageMainHeight + stageFooterHeight
}

func (a *island) idleCapsuleHitItem(localX float32) idleItemID {
	items := a.settings.idleItems()
	base, batteries := a.idleCapsuleMetrics(items)
	targetWidth := max(compactHeight, base+batteries*idleBatteryStep)
	minimumWidth := max(compactHeight, base)
	innerWidth := max(float32(compactHeight), a.shownFrame.width-2*a.notchEarWidth())
	available := min(float32(targetWidth), max(float32(minimumWidth), innerWidth))
	batteries = min(batteries, int((available-float32(base))/idleBatteryStep))
	contentWidth := float32(base + batteries*idleBatteryStep)
	width := max(compactHeight, contentWidth)
	left := max(0, (innerWidth-available)/2) + available - width
	x := left + (width-contentWidth)/2 + idleCapsulePadding
	if a.shownFrame.notch > 0.001 {
		x += a.notchEarWidth()
	}

	for _, item := range items {
		if item.Hidden {
			continue
		}
		var itemW float32
		switch item.ID {
		case idleItemWeather:
			if a.idle.weather.condition == "" {
				continue
			}
			itemW = float32(idleItemSpecs[item.ID].width)
		case idleItemBattery:
			if batteries == 0 {
				continue
			}
			itemW = float32(batteries*idleBatteryStep - idleCapsuleGap)
		default:
			itemW = float32(idleItemSpecs[item.ID].width)
		}
		if localX >= x-2 && localX <= x+itemW+2 {
			return item.ID
		}
		x += itemW + idleCapsuleGap
	}
	return ""
}

func (a *island) openFromCapsuleClick(localX float32) {
	switch a.mode() {
	case islandModePlayback:
		a.activeStage = widgetMedia
		a.setExpanded(true)
	case islandModeTimer:
		a.activeStage = widgetTimer
		a.setExpanded(true)
	case islandModeTodo:
		a.activeStage = widgetTodo
		a.setExpanded(true)
	default:
		if a.idleCapsuleHitItem(localX) == idleItemWeather && a.idle.weather.condition != "" {
			a.openWeather()
			return
		}
		if a.media.track.Title != "" {
			a.activeStage = widgetMedia
		} else {
			a.activeStage = widgetTodo
		}
		a.setExpanded(true)
	}
}

func (a *island) extendHoverGrace() {
	a.leaveSince = time.Now().Add(800 * time.Millisecond)
}

func (a *island) stageBody(c *ui.Context, frame islandFrame) bool {
	opacity := frame.content
	todo, clipboard, weather := frame.todo, frame.clipboard, frame.weather
	if c.Preferences().ReduceMotion {
		todo, clipboard, weather = 0, 0, 0
		if a.todos.open {
			todo = 1
		}
		if a.clipboard.open {
			clipboard = 1
		}
		if a.idle.weatherOpen {
			weather = 1
		}
	}
	if !a.clipboard.Recording {
		clipboard = 0
	}
	progress := max(todo, clipboard, weather)
	overviewOpacity := 1 - animationPhase(progress, 0, panelCardPreviewEnd)

	body := ui.Column(c.Key("body")).Width(panelWidth-2).Shrink(0).
		Opacity(opacity).Translate(0, 10*(1-opacity)).IgnoreInput(!a.expanded || opacity < 0.80)

	showWave := false
	body.Children(func() {
		if progress > panelCardPreviewEnd {
			detailOpacity := animationPhase(progress, panelCardPreviewEnd, panelCardDetailEnd)
			switch {
			case a.todos.open || todo >= max(clipboard, weather):
				detailH := float32(a.todos.detailHeight())
				if todo == 1 && frame.open == 1 {
					detailH = frame.height - panelHeaderHeight
				}
				ui.Column(c.Key("todo-detail")).FillWidth().Height(detailH).Shrink(0).
					Opacity(detailOpacity).IgnoreInput(!a.todos.open || progress < panelCardInputStart).
					Children(func() { a.todoView(c, frame) })
			case a.clipboard.open || clipboard >= weather:
				interactive := a.expanded && opacity >= 0.80 && a.clipboard.open && progress >= panelCardInputStart
				ui.Column(c.Key("clipboard-detail")).FillWidth().Height(clipboardPanelHeight).Shrink(0).
					Opacity(detailOpacity).IgnoreInput(!interactive).
					Children(func() { a.clipboardView(c, interactive, writeClipboardEntry) })
			default:
				ui.Column(c.Key("weather-detail")).FillWidth().Height(weatherDetailHeight).Shrink(0).
					Label("天气卡片").Opacity(detailOpacity).IgnoreInput(!a.idle.weatherOpen || progress < panelCardInputStart).
					Children(func() { a.weatherDetailView(c) })
			}
			return
		}

		hasRight := a.stageHasRightColumn()
		stage := a.resolvedStage()
		ui.Row(c.Key("stage-split")).FillWidth().Height(stageMainHeight).Shrink(0).
			Padding(4, 18, 2).Gap(stageSplitGap).AlignItems(ui.Stretch).
			Opacity(overviewOpacity).IgnoreInput(progress > 0).Children(func() {
			ui.Box(c.Key("stage-left")).Grow(1).MinWidth(0).FillHeight().Clip().Children(func() {
				switch stage {
				case widgetMedia:
					showWave = a.stageMediaPanel(c, opacity > 0)
				case widgetClipboard:
					a.stageClipboardPanel(c)
				case widgetTimer:
					a.stageTimerPanel(c)
				default:
					a.stageTodoPanel(c)
				}
			})
			if hasRight {
				ui.Column(c.Key("stage-right")).Width(stageRightWidth).Shrink(0).FillHeight().
					Justify(ui.SpaceBetween).Gap(6).Children(func() {
					a.stageRightColumn(c)
				})
			}
		})

		ui.Box(c.Key("stage-footer-wrap")).FillWidth().Height(stageFooterHeight).Shrink(0).
			Opacity(overviewOpacity).IgnoreInput(progress > 0).Children(func() {
			a.stageIconRail(c)
		})
	})
	return showWave
}

func (a *island) stageMediaPanel(c *ui.Context, visible bool) bool {
	m := &a.media
	s := a.settings
	track := m.track
	source := track.Source
	var control func(nowplaying.Action, float64)
	var onOpen func()
	if !a.widgetDrag.active() && !a.widgetDrag.suppressClick && !a.editingWidgets {
		control = func(action nowplaying.Action, position float64) {
			a.requestMedia(nowplaying.Command{Action: action, Source: source, Position: position})
		}
		if strings.TrimSpace(source) != "" {
			onOpen = a.openMediaSource
		}
	}

	position, duration := m.playbackProgress(c, visible && control != nil && a.expanded)
	fraction := float32(0)
	if duration > 0 {
		fraction = float32(position / duration)
	}
	effect := s.WaveEffect
	vinyl := s.CoverStyle == coverStyleVinyl

	var bass float32
	if effect == waveEffectPeak && track.Playing && !c.Preferences().ReduceMotion {
		n := min(8, len(m.wave))
		for i := range n {
			bass += m.wave[i]
		}
		if n > 0 {
			bass = min(1, bass/float32(n)*1.5)
		}
	}
	if effect == waveEffectPeak {
		m.updateWavePeaks(c, s.waveFrameInterval())
	}
	glowColor := s.waveColor(m.artworkColor, c.Theme().Dark)

	panel := ui.Column(c.Key("media")).Fill().Padding(6, 4, 4).Justify(ui.SpaceBetween).Label("媒体卡片")
	panel.Children(func() {
		ui.Row(c.Key("track")).FillWidth().Height(76).Shrink(0).Gap(12).AlignItems(ui.Center).Children(func() {
			renderCover := func() ui.Element {
				if vinyl {
					return a.stageVinylDisc(c, 74, track.Playing, onOpen)
				}
				return m.coverButton(c.Key("cover"), 70, onOpen)
			}
			if effect == waveEffectPeak {
				coverWrap := ui.Box(c.Key("beat-cover-wrap")).Size(76, 76).Shrink(0).Center()
				if bass > 0.02 {
					haloAlpha := 0.16 + 0.34*bass
					haloRad := 36 + 14*bass
					coverWrap.Draw(func(p *ui.Painter, r ui.Rect) {
						p.FillRadialGradient(r, ui.RadialGradient{
							Center: ui.Point{X: 0.5, Y: 0.5},
							Radius: haloRad,
							Stops: []ui.GradientStop{
								{Color: glowColor.Alpha(haloAlpha), At: 0},
								{Color: ui.Transparent, At: 1},
							},
						}, 0)
					})
				}
				coverWrap.Children(func() {
					cover := renderCover()
					if bass > 0.02 {
						scale := 1 + 0.035*bass
						cover.Scale(scale, scale)
					}
				})
			} else {
				renderCover()
			}
			ui.Column(c.Key("metadata")).Grow(1).MinWidth(0).Height(72).Justify(ui.SpaceBetween).Clip().Children(func() {
				ui.Row(c.Key("title-row")).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, track.Title).FillWidth().SingleLine().Ellipsis("…").
							FontSize(14.5).FontWeight(700).TextColor(c.Theme().Text)
						if track.Artist != "" {
							ui.Text(c, track.Artist).FillWidth().SingleLine().Ellipsis("…").
								FontSize(11.5).TextColor(c.Theme().TextMuted)
						}
					})
					if visible && control != nil {
						a.fullscreenButton(c)
					}
				})
				ui.Box(c.Key("controls")).FillWidth().Height(32).Shrink(0).Children(func() {
					volExpand := a.mediaVolumeExpandProgress(c, control != nil)
					playOpacity := max(0, min(1, 1-volExpand*1.35))
					ui.Row(c.Key("controls-row")).Fill().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Row(c.Key("playback-controls")).Height(32).Gap(8).AlignItems(ui.Center).
							Opacity(playOpacity).IgnoreInput(volExpand > 0.15).Children(func() {
							if iconButton(c.Key("previous"), previousIcon, "上一首").Size(26, 26).Radius(13).
								Disabled(!track.Previous || m.action != "").Clicked() && control != nil {
								control(nowplaying.Previous, 0)
							}
							playBtn := mediaPlayButton(c, track.Playing, 30).
								Disabled(!track.Toggle || m.action != "")
							if bass > 0.02 {
								playScale := 1 + 0.05*bass
								playBtn.Scale(playScale, playScale)
							}
							if playBtn.Clicked() && control != nil {
								control(nowplaying.Toggle, 0)
							}
							if iconButton(c.Key("next"), nextIcon, "下一首").Size(26, 26).Radius(13).
								Disabled(!track.Next || m.action != "").Clicked() && control != nil {
								control(nowplaying.Next, 0)
							}
						})
						ui.Box(c).Grow(1)
						a.mediaAudioOutputButton(c, control != nil)
					})
					a.mediaVolumeInline(c, control != nil, glowColor, volExpand)
				})
			})
		})

		ui.Column(c.Key("progress")).FillWidth().Gap(2).Children(func() {
			var wave ui.Element
			if control != nil && track.CanSeek() {
				if !m.scrubbing {
					m.scrub = position
				}
				wave = ui.SliderBase(c.Key("seek"), &m.scrub, 0, track.Duration).
					Cursor(ui.CursorPointer).Label("播放进度").Disabled(m.action != "" || !a.expanded)
				changed := wave.Changed()
				button, pressed := wave.PressedButton()
				held := pressed && button == 0
				if m.scrubbing || changed {
					position = m.scrub
					if !held {
						control(nowplaying.Seek, position)
					}
					m.scrubbing = held
				}
			} else {
				wave = ui.Box(c.Key("waveform"))
				m.scrubbing = false
			}
			waveH := float32(26)
			if effect == waveEffectPeak {
				waveH = 30
			} else if effect == waveEffectFluid {
				waveH = 32
			}
			phase := float64(c.Now().UnixNano()) / 1e9
			if !track.Playing || c.Preferences().ReduceMotion {
				phase = 0
			} else if effect == waveEffectFluid && visible {
				scheduleWaveFrame(c, s.waveFrameInterval())
			}
			wave.FillWidth().Height(waveH).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
				color := s.waveColor(m.artworkColor, c.Theme().Dark)
				switch effect {
				case waveEffectPeak:
					paintPeakSpectrum(p, r, m.wave[:], m.wavePeaks[:], fraction, color)
				case waveEffectFluid:
					paintFluidAuroraWave(p, r, m.wave[:], fraction, phase, color)
				default:
					paintMediaBars(p, r, m.wave[:], 1, fraction, color)
				}
			})
			ui.Row(c.Key("times")).FillWidth().Height(14).Shrink(0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, mediaTime(position)).FontSize(10).FontFeatures("tnum").TextColor(c.Theme().TextMuted)
				ui.Box(c).Grow(1)
				if duration > 0 {
					ui.Text(c, mediaTime(duration)).FontSize(10).FontFeatures("tnum").TextColor(c.Theme().TextMuted)
				}
			})
		})
	})
	return visible
}

func paintVinylPreview(c *ui.Context, m *islandMedia, size float32) {
	disc := ui.Box(c.Key("cover")).Size(size, size).Shrink(0).Radius(size / 2).Clip().Center().Label("专辑封面")
	disc.Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		outerR := r.W / 2
		p.FillRadialGradient(r, ui.RadialGradient{
			Center: ui.Point{X: 0.35, Y: 0.28},
			Radius: outerR * 1.1,
			Stops: []ui.GradientStop{
				{Color: ui.Hex("#2b2d36"), At: 0},
				{Color: ui.Hex("#14151a"), At: 0.55},
				{Color: ui.Hex("#0a0b0e"), At: 1},
			},
		}, outerR)
		for _, frac := range []float32{0.94, 0.85, 0.76} {
			var groove ui.Path
			groove.Circle(cx, cy, outerR*frac)
			p.StrokePath(&groove, 0.75, white.Alpha(0.085))
		}
		var rim ui.Path
		rim.Circle(cx, cy, outerR-0.5)
		p.StrokePath(&rim, 1, white.Alpha(0.18))
	})
	disc.Children(func() {
		artSize := size * 0.64
		art := ui.Box(c.Key("vinyl-art")).Size(artSize, artSize).Radius(artSize / 2).Clip().Center().IgnoreInput(true)
		m.populateCover(c, art, artSize)
		ui.Box(c.Key("vinyl-spindle")).Absolute().
			Left((size-11)/2).Top((size-11)/2).Size(11, 11).Radius(5.5).Center().
			Background(ui.Hex("#121318").Alpha(0.92)).Border(1.25, white.Alpha(0.55)).IgnoreInput(true).Children(func() {
			ui.Box(c).Size(4, 4).Radius(2).Background(white.Alpha(0.25))
		})
	})
}

func (a *island) stageVinylDisc(c *ui.Context, size float32, playing bool, onOpen func()) ui.Element {
	m := &a.media
	now := c.Now()
	if !c.Preferences().ReduceMotion && a.expanded {
		dt := float32(now.Sub(m.vinylFrameAt).Seconds())
		if m.vinylFrameAt.IsZero() || dt <= 0 || dt > 0.1 {
			dt = 1.0 / 60.0
		}
		targetSpeed := float32(0)
		if playing {
			targetSpeed = 30
		}
		m.vinylSpeed += (targetSpeed - m.vinylSpeed) * min(1, 4.5*dt)
		if !playing && math.Abs(float64(m.vinylSpeed)) < 0.15 {
			m.vinylSpeed = 0
		}
		m.vinylAngle = float32(math.Mod(float64(m.vinylAngle+m.vinylSpeed*dt), 360))
		m.vinylFrameAt = now
		if m.vinylSpeed > 0.15 || playing {
			c.AnimationFrame()
		}
	} else {
		m.vinylFrameAt = time.Time{}
	}

	disc := ui.ButtonBase(c.Key("cover")).Size(size, size).Shrink(0).Radius(size / 2).Clip().Center().Label("专辑封面")
	if onOpen != nil {
		disc.Cursor(ui.CursorPointer)
		if disc.Hovered() {
			disc.Scale(1.04, 1.04)
		}
	}
	disc.Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		outerR := r.W / 2
		p.FillRadialGradient(r, ui.RadialGradient{
			Center: ui.Point{X: 0.35, Y: 0.28},
			Radius: outerR * 1.1,
			Stops: []ui.GradientStop{
				{Color: ui.Hex("#2b2d36"), At: 0},
				{Color: ui.Hex("#14151a"), At: 0.55},
				{Color: ui.Hex("#0a0b0e"), At: 1},
			},
		}, outerR)
		for _, frac := range []float32{0.94, 0.85, 0.76} {
			var groove ui.Path
			groove.Circle(cx, cy, outerR*frac)
			p.StrokePath(&groove, 0.75, white.Alpha(0.085))
		}
		var rim ui.Path
		rim.Circle(cx, cy, outerR-0.5)
		p.StrokePath(&rim, 1, white.Alpha(0.18))
	})
	disc.Children(func() {
		artSize := size * 0.64
		spinner := ui.Box(c.Key("vinyl-spin")).Size(artSize, artSize).Radius(artSize / 2).Clip().Center().
			Rotate(m.vinylAngle).IgnoreInput(true)
		m.populateCover(c, spinner, artSize)
		ui.Box(c.Key("vinyl-spindle")).Absolute().
			Left((size-12)/2).Top((size-12)/2).Size(12, 12).Radius(6).Center().
			Background(ui.Hex("#121318").Alpha(0.92)).Border(1.25, white.Alpha(0.55)).IgnoreInput(true).Children(func() {
			ui.Box(c).Size(4, 4).Radius(2).Background(white.Alpha(0.25))
		})
	})
	if onOpen != nil && disc.Clicked() {
		onOpen()
	}
	return disc
}

func paintPeakSpectrum(p *ui.Painter, r ui.Rect, levels, peaks []float32, fraction float32, color ui.Color) {
	defer measurePerformance().finish("绘制/峰值频谱")
	n := len(levels)
	if n == 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	step := r.W / float32(n)
	barW := max(1.5, step-2)
	remaining := p.Theme().Text.Alpha(0.16)
	baseY := r.Y + r.H - 2
	maxBarH := r.H - 6

	for i := range n {
		x := r.X + float32(i)*step + (step-barW)/2
		played := (float32(i)+0.5)/float32(n) <= fraction
		h := 3 + maxBarH*min(1, max(0, levels[i]))
		rect := ui.Rect{X: x, Y: baseY - h, W: barW, H: h}
		if played {
			p.FillGradient(rect, ui.LinearGradient{
				Angle: 0,
				Stops: []ui.GradientStop{
					{Color: color.Alpha(0.45), At: 0},
					{Color: color.Alpha(0.95), At: 0.72},
					{Color: white.Alpha(0.92), At: 1},
				},
			}, barW/2)
		} else {
			p.Fill(rect, remaining, barW/2)
		}
		if i < len(peaks) && peaks[i] > 0.04 {
			peakH := 3 + maxBarH*min(1, max(0, peaks[i]))
			dotY := max(r.Y, baseY-peakH-3)
			dotColor := p.Theme().Text.Alpha(0.32)
			if played {
				dotColor = color.Alpha(0.95)
			}
			p.Fill(ui.Rect{X: x, Y: dotY, W: barW, H: 2}, dotColor, 1)
		}
	}

	if fraction > 0 && fraction < 1 {
		px := r.X + r.W*fraction
		p.Fill(ui.Rect{X: px - 3, Y: r.Y + 2, W: 6, H: r.H - 4}, color.Alpha(0.28), 3)
		p.Fill(ui.Rect{X: px - 1, Y: r.Y + 1, W: 2, H: r.H - 2}, white.Alpha(0.92), 1)
	}
}

func (m *islandMedia) updateWavePeaks(c *ui.Context, interval time.Duration) {
	now := c.Now()
	elapsed := now.Sub(m.peakFrameAt)
	if !m.peakFrameAt.IsZero() && elapsed < interval {
		if m.wavePeaks != m.wave {
			c.After(interval - elapsed)
		}
		return
	}
	if m.peakFrameAt.IsZero() || elapsed > 100*time.Millisecond {
		elapsed = time.Second / 60
	}
	dt := float32(elapsed.Seconds())
	m.peakFrameAt = now
	for i := range m.wave {
		if m.wave[i] >= m.wavePeaks[i] {
			m.wavePeaks[i] = m.wave[i]
		} else {
			m.wavePeaks[i] = max(m.wave[i], m.wavePeaks[i]-0.58*dt)
		}
	}
	if m.wavePeaks != m.wave {
		scheduleWaveFrame(c, interval)
	}
}

func paintCompactBlurredPeakSpectrum(p *ui.Painter, r ui.Rect, levels, peaks []float32, fraction float32, color ui.Color) {
	defer measurePerformance().finish("绘制/歌词律动")
	const bandsPerBar = 2
	n := len(levels) / bandsPerBar
	if n == 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	dark := p.Theme().Dark
	step := r.W / float32(n)
	barW := max(2.0, step-2.2)
	baseY := r.Y + r.H - 1
	maxBarH := r.H - 5

	playedAlphaScale := float32(0.30)
	unplayedAlphaScale := float32(0.14)
	glowAlphaScale := float32(0.24)
	if dark {
		playedAlphaScale = 0.36
		unplayedAlphaScale = 0.16
		glowAlphaScale = 0.30
	}

	for i := range n {
		var level, peak float32
		baseIdx := i * bandsPerBar
		for j := range bandsPerBar {
			if baseIdx+j < len(levels) && levels[baseIdx+j] > level {
				level = levels[baseIdx+j]
			}
			if baseIdx+j < len(peaks) && peaks[baseIdx+j] > peak {
				peak = peaks[baseIdx+j]
			}
		}

		// Fade smoothly in from the left so the spectrum settles naturally in the bottom-right corner.
		pos := (float32(i) + 0.5) / float32(n)
		edgeFade := float32(1)
		if pos < 0.38 {
			t := pos / 0.38
			edgeFade = 0.14 + 0.86*t*t
		} else if pos > 0.90 {
			t := (1 - pos) / 0.10
			edgeFade = 0.65 + 0.35*t
		}

		x := r.X + float32(i)*step + (step-barW)/2
		played := fraction <= 0 || pos <= fraction
		h := 2.5 + maxBarH*min(1, max(0, level))
		rect := ui.Rect{X: x, Y: baseY - h, W: barW, H: h}

		if played {
			p.Shadow(rect, barW/2, 0, 0, 6.5, 0.8, color.Alpha(glowAlphaScale*edgeFade))
			p.FillGradient(rect, ui.LinearGradient{
				Angle: 0,
				Stops: []ui.GradientStop{
					{Color: color.Alpha(playedAlphaScale * 0.45 * edgeFade), At: 0},
					{Color: color.Alpha(playedAlphaScale * edgeFade), At: 0.72},
					{Color: white.Alpha(playedAlphaScale * 0.95 * edgeFade), At: 1},
				},
			}, barW/2)
		} else {
			muted := p.Theme().Text.Alpha(unplayedAlphaScale * edgeFade)
			p.Shadow(rect, barW/2, 0, 0, 5.0, 0.4, p.Theme().Text.Alpha(unplayedAlphaScale*0.75*edgeFade))
			p.Fill(rect, muted, barW/2)
		}

		if peak > 0.04 {
			peakH := 2.5 + maxBarH*min(1, max(0, peak))
			dotY := max(r.Y+1, baseY-peakH-2.5)
			dotRect := ui.Rect{X: x, Y: dotY, W: barW, H: 1.8}
			dotColor := p.Theme().Text.Alpha(unplayedAlphaScale * 1.45 * edgeFade)
			if played {
				dotColor = color.Alpha(playedAlphaScale * 1.15 * edgeFade)
			}
			p.Shadow(dotRect, 0.9, 0, 0, 4.0, 0.4, dotColor.Alpha(0.75*float32(dotColor.A)/255))
			p.Fill(dotRect, dotColor, 0.9)
		}
	}

	if fraction > 0.06 && fraction < 0.96 {
		px := r.X + r.W*fraction
		edgeFade := float32(1)
		if fraction < 0.38 {
			t := fraction / 0.38
			edgeFade = 0.25 + 0.75*t*t
		}
		cursor := ui.Rect{X: px - 0.75, Y: r.Y + 2, W: 1.5, H: r.H - 3}
		p.Shadow(cursor, 0.75, 0, 0, 5.5, 0.8, color.Alpha(glowAlphaScale*1.1*edgeFade))
		p.Fill(cursor, white.Alpha(0.45*edgeFade), 0.75)
	}
}

func paintFluidAuroraWave(p *ui.Painter, r ui.Rect, levels []float32, fraction float32, phase float64, color ui.Color) {
	defer measurePerformance().finish("绘制/流体频谱")
	if r.W <= 0 || r.H <= 0 {
		return
	}
	midY := r.Y + r.H/2
	maxAmp := r.H * 0.44
	const samples = 44

	sampleEnergy := func(u float64, offset int) float64 {
		if len(levels) == 0 {
			return 0.12
		}
		idx := int(u*float64(len(levels)-1)) + offset
		if idx < 0 {
			idx = 0
		}
		if idx >= len(levels) {
			idx = len(levels) - 1
		}
		return float64(levels[idx])
	}

	buildRibbon := func(freq, speed, phaseShift, ampScale float64, bandOffset int) (stroke, fill ui.Path) {
		pts := make([]ui.Point, samples+1)
		for i := range samples + 1 {
			u := float64(i) / float64(samples)
			env := math.Sin(math.Pi * u)
			energy := 0.14 + 0.86*sampleEnergy(u, bandOffset)
			y := float64(midY) + math.Sin(u*math.Pi*freq-phase*speed+phaseShift)*float64(maxAmp)*ampScale*env*energy
			pts[i] = ui.Point{X: r.X + float32(u)*r.W, Y: float32(y)}
		}
		stroke.MoveTo(pts[0].X, pts[0].Y)
		fill.MoveTo(pts[0].X, midY)
		fill.LineTo(pts[0].X, pts[0].Y)
		for i := 1; i < len(pts); i++ {
			mx := (pts[i-1].X + pts[i].X) / 2
			my := (pts[i-1].Y + pts[i].Y) / 2
			stroke.QuadTo(pts[i-1].X, pts[i-1].Y, mx, my)
			fill.QuadTo(pts[i-1].X, pts[i-1].Y, mx, my)
		}
		last := pts[len(pts)-1]
		stroke.LineTo(last.X, last.Y)
		fill.LineTo(last.X, last.Y)
		fill.LineTo(last.X, midY)
		fill.Close()
		return stroke, fill
	}

	p.Fill(ui.Rect{X: r.X, Y: midY - 0.5, W: r.W, H: 1}, p.Theme().Text.Alpha(0.10), 0.5)

	backStroke, backFill := buildRibbon(4.5, 2.4, 1.3, 0.82, 4)
	frontStroke, frontFill := buildRibbon(6.0, 3.6, 0.0, 1.0, 0)

	p.FillPath(&backFill, p.Theme().Text.Alpha(0.06))
	p.StrokePath(&backStroke, 1.1, p.Theme().Text.Alpha(0.18))
	p.FillPath(&frontFill, p.Theme().Text.Alpha(0.09))
	p.StrokePath(&frontStroke, 1.5, p.Theme().Text.Alpha(0.28))

	playedW := r.W * min(1, max(0, fraction))
	if playedW > 0.5 {
		p.Clip(ui.Rect{X: r.X, Y: r.Y, W: playedW, H: r.H}, 0, func() {
			p.FillPathGradient(&backFill, ui.LinearGradient{
				Angle: 180,
				Stops: []ui.GradientStop{
					{Color: color.Alpha(0.32), At: 0},
					{Color: color.Alpha(0.06), At: 1},
				},
			})
			p.StrokePath(&backStroke, 1.25, color.Alpha(0.55))

			p.FillPathGradient(&frontFill, ui.LinearGradient{
				Angle: 180,
				Stops: []ui.GradientStop{
					{Color: color.Alpha(0.48), At: 0},
					{Color: color.Alpha(0.10), At: 1},
				},
			})
			p.StrokePathGradient(&frontStroke, 1.85, ui.LinearGradient{
				Angle: 90,
				Stops: []ui.GradientStop{
					{Color: color.Alpha(0.85), At: 0},
					{Color: white.Alpha(0.92), At: 0.78},
					{Color: color, At: 1},
				},
			})
		})
	}

	if fraction > 0 && fraction < 1 {
		px := r.X + playedW
		p.Fill(ui.Rect{X: px - 4, Y: midY - 4, W: 8, H: 8}, color.Alpha(0.35), 4)
		p.Fill(ui.Rect{X: px - 2, Y: midY - 2, W: 4, H: 4}, white.Alpha(0.95), 2)
	}
}

func (a *island) stageTodoPanel(c *ui.Context) {
	colors := colorsFor(c.Theme().Dark)
	card := ui.ButtonBase(c.Key("todo-card")).Column().Fill().Padding(6, 6, 4).Gap(6).
		Radius(12).Cursor(ui.CursorPointer).Label("查看待办事项")
	if card.Hovered() {
		card.Background(colors.cardHover)
	}
	quickAdded := false
	pendingCount := 0
	for _, item := range a.todos.items {
		if item.Done {
			break
		}
		pendingCount++
	}
	card.Children(func() {
		ui.Row(c.Key("todo-preview-heading")).FillWidth().Height(22).Shrink(0).
			Gap(6).AlignItems(ui.Center).Children(func() {
			widgetHeaderBadge(c, todoIcon, 13)
			ui.Text(c, "待办事项").SingleLine().FontSize(12).FontWeight(650).TextColor(c.Theme().TextMuted)
			if pendingCount > 0 {
				ui.Text(c, fmt.Sprintf("%d", pendingCount)).Shrink(0).FontSize(11).FontWeight(700).FontFeatures("tnum").
					TextColor(c.Theme().Accent)
			}
			ui.Box(c).Grow(1)
			if iconButton(c.Key("quick-add-todo"), plusIcon, "新建待办").Size(22, 22).Radius(6).
				Disabled(a.todos.loadFailed).Clicked() {
				quickAdded = true
				a.openNewTodo(c.Now())
			}
		})
		if pendingCount == 0 {
			ui.Box(c).FillWidth().Grow(1).Center().Children(func() {
				ui.Text(c, "暂无待办").FontSize(12).TextColor(c.Theme().TextMuted)
			})
			return
		}
		ui.Scroll(c.Key("todo-preview-list")).FillWidth().Grow(1).MinHeight(0).Children(func() {
			for _, item := range a.todos.items {
				if item.Done {
					break
				}
				ui.Row(c.Key(item.ID)).FillWidth().Height(30).Shrink(0).Gap(7).AlignItems(ui.Center).Children(func() {
					done := item.Done
					if ui.Checkbox(c.Key("done"), &done, "").Label("完成状态 " + item.Title).Changed() {
						item.Done = done
						if ok, nextDue := a.changeTodoAt(item, false, c.Now()); ok && !nextDue.IsZero() {
							c.Toast("已完成，下次：" + formatTodoNextDue(nextDue, c.Now()))
						}
					}
					ui.Text(c, item.Title).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").
						FontSize(12.5).FontWeight(550).TextColor(c.Theme().Text)
					if !item.Due.IsZero() {
						dueText := item.Due.Local().Format("15:04")
						if item.overdue(c.Now()) {
							ui.Text(c, dueText).Shrink(0).Padding(1, 6).Radius(6).
								Background(colors.problem.Alpha(0.16)).FontSize(9.5).FontWeight(650).FontFeatures("tnum").
								TextColor(colors.problem)
						} else {
							ui.Text(c, dueText).Shrink(0).FontSize(10).FontWeight(500).FontFeatures("tnum").
								TextColor(c.Theme().TextMuted)
						}
					}
				})
			}
		})
	})
	if card.Clicked() && !quickAdded {
		a.openTodos()
	}
}

func (a *island) stageClipboardPanel(c *ui.Context) {
	history := &a.clipboard
	if !history.previewLoaded && history.store != nil {
		a.refreshClipboardPreview()
	}
	colors := colorsFor(c.Theme().Dark)
	card := ui.Column(c.Key("clipboard-card")).Fill().Padding(6, 6, 4).Gap(6).Radius(12)
	if card.Hovered() {
		card.Background(colors.cardHover)
	}
	card.Children(func() {
		heading := ui.ButtonBase(c.Key("clipboard-preview-heading")).Row().FillWidth().Height(22).Shrink(0).
			Gap(6).AlignItems(ui.Center).Justify(ui.Start).Cursor(ui.CursorPointer).Label("查看剪贴板历史")
		heading.Children(func() {
			widgetHeaderBadge(c, clipboardIcon, 13)
			ui.Text(c, "剪贴板历史").SingleLine().FontSize(12).FontWeight(650).TextColor(c.Theme().TextMuted)
		})
		if heading.Clicked() {
			a.openClipboard(false)
		}
		if len(history.preview) == 0 {
			empty := ui.ButtonBase(c.Key("clipboard-preview-empty")).FillWidth().Grow(1).Center().
				Cursor(ui.CursorPointer).Label("查看剪贴板历史")
			empty.Children(func() {
				ui.Text(c, "暂无记录").FontSize(12).TextColor(c.Theme().TextMuted)
			})
			if empty.Clicked() {
				a.openClipboard(false)
			}
			return
		}
		ui.Scroll(c.Key("clipboard-preview-list")).FillWidth().Grow(1).MinHeight(0).Children(func() {
			for i, entry := range history.preview {
				if i >= clipboardPreviewRows {
					break
				}
				text := entry.Preview
				if entry.Width != 0 && text == "" {
					text = "图片"
				}
				item := ui.ButtonBase(c.Key(entry.ID)).Row().FillWidth().Height(30).Shrink(0).
					Padding(0, 6).Gap(7).AlignItems(ui.Center).Radius(7).Cursor(ui.CursorPointer).
					Label("复制 " + text)
				if item.Hovered() {
					item.Background(colors.pillHover)
				}
				item.Children(func() {
					ui.Text(c, text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").
						FontSize(12).FontWeight(500).TextColor(c.Theme().Text)
					if !entry.CopiedAt.IsZero() {
						ui.Text(c, entry.CopiedAt.Local().Format("15:04")).Shrink(0).
							FontSize(10).FontFeatures("tnum").TextColor(c.Theme().TextMuted)
					}
				})
				if item.Clicked() {
					a.useClipboardEntry(c, entry, false, writeClipboardEntry)
				}
			}
		})
	})
}

func (a *island) stageRightColumn(c *ui.Context) {
	colors := colorsFor(c.Theme().Dark)
	text := c.Theme().Text
	mutedText := c.Theme().TextMuted
	hasWeather := a.idle.weather.condition != ""
	hasBattery := len(a.battery.readings) > 0

	if hasWeather {
		w := a.idle.weather
		cityName, located := a.weatherLocationLabel()
		high, low, hasRange := a.weatherTodayRange(c.Now())
		weatherBtn := ui.ButtonBase(c.Key("stage-weather")).Column().FillWidth().
			Padding(6, 10).Radius(12).Gap(2).Justify(ui.Center).
			Cursor(ui.CursorPointer).Label("查看天气详情")
		if !hasBattery {
			weatherBtn.Grow(1)
		} else {
			weatherBtn.Height(72).Shrink(0)
		}
		if weatherBtn.Hovered() {
			weatherBtn.Background(colors.cardHover)
		}
		weatherBtn.Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Row(c).Grow(1).MinWidth(0).Gap(3).AlignItems(ui.Center).Children(func() {
					ui.Text(c, cityName).SingleLine().Ellipsis("…").FontSize(11.5).FontWeight(650).TextColor(mutedText)
					if located {
						ui.Icon(c, locationArrowIcon).Size(9.5, 9.5).Shrink(0).TextColor(c.Theme().Accent)
					}
				})
				if w.icon != nil {
					ui.Image(c, weatherSurfaceIcon(c, w.icon)).Size(20, 20).Shrink(0).Fit(ui.Contain)
				}
				ui.Text(c, fmt.Sprintf("%d°", w.temperature)).FontSize(26).FontWeight(350).FontFeatures("tnum").
					SingleLine().TextColor(text)
			})
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, w.condition).SingleLine().Ellipsis("…").FontSize(11).FontWeight(600).TextColor(text.Alpha(0.85))
				ui.Box(c).Grow(1)
				if hasRange {
					ui.Text(c, fmt.Sprintf("%d° / %d°", high, low)).SingleLine().
						FontSize(10.5).FontWeight(500).FontFeatures("tnum").TextColor(mutedText)
				}
			})
		})
		if weatherBtn.Clicked() {
			a.openWeather()
		}
	}

	if hasBattery {
		wrap := ui.Box(c.Key("stage-batteries")).FillWidth().Padding(2, 6).Label("设备电量")
		if !hasWeather {
			wrap.Grow(1).Center()
		} else {
			wrap.Height(68).Shrink(0).Center()
		}
		wrap.Children(func() {
			if len(a.battery.readings) > 3 {
				ui.ScrollHorizontal(c.Key("stage-battery-scroll")).FillWidth().Height(62).Scrollbars(false).
					Gap(8).AlignItems(ui.Center).Children(func() {
					for _, reading := range a.battery.readings {
						stageRightBatteryGauge(c, reading)
					}
				})
				return
			}
			ui.Row(c.Key("stage-battery-row")).FillWidth().Justify(ui.SpaceAround).AlignItems(ui.Center).Children(func() {
				for _, reading := range a.battery.readings {
					stageRightBatteryGauge(c, reading)
				}
			})
		})
	}
}

func stageRightBatteryGauge(c *ui.Context, reading battery.Reading) {
	const ringSize, iconSize, stroke float32 = 38, 15, 3.2
	radius := ringSize/2 - 2.8
	name := batteryDeviceName(reading)
	display, value := "—", "电量未知"
	known := reading.Percent != battery.UnknownPercent
	if known {
		display = fmt.Sprintf("%d%%", reading.Percent)
		value = display
	}
	if reading.Charging {
		value += " · 充电中"
	}
	text := c.Theme().Text
	color := batteryRingColor(reading, known, c.Theme().Dark, text.Alpha(0.35))
	item := ui.Column(c.Key(reading.ID)).Width(54).Height(60).Shrink(0).Gap(4).
		AlignItems(ui.Center).Justify(ui.Center).Label(name).Value(value)
	if known {
		item.Role(ui.RoleMeter).Range(0, 100, float64(reading.Percent))
	} else {
		item.Role(ui.RoleText).Label(name + " · " + value)
	}
	item.Children(func() {
		ui.Box(c).Size(ringSize, ringSize).Shrink(0).Center().AccessHidden(true).
			Draw(func(p *ui.Painter, r ui.Rect) {
				drawBatteryRing(p, r, radius, stroke, reading.Percent, known, color, text, false)
			}).Children(func() {
			ui.Icon(c, batteryDeviceIcon(reading)).Size(iconSize, iconSize).TextColor(text).IgnoreInput(true)
			if reading.Charging {
				ui.Box(c).Absolute().Right(-1).Bottom(-1).Size(13, 13).Radius(6.5).
					Background(lightColors.charging).Border(1.25, white).Center().IgnoreInput(true).Children(func() {
					ui.Icon(c, chargingIcon).Size(7.5, 7.5).TextColor(white)
				})
			}
		})
		ui.Text(c, display).FontSize(11).FontWeight(650).FontFeatures("tnum").SingleLine().
			TextColor(text).AccessHidden(true)
	})
}

func (a *island) stageIconRail(c *ui.Context) {
	colors := colorsFor(c.Theme().Dark)
	active := a.resolvedStage()
	stages := []struct {
		id    panelWidgetID
		label string
		icon  *ui.SVG
	}{
		{widgetMedia, "媒体", mediaIcon},
		{widgetTodo, "待办", todoIcon},
		{widgetTimer, "倒计时", timerIcon},
		{widgetClipboard, "剪贴板", clipboardIcon},
	}

	ui.Row(c.Key("overview-footer")).Fill().Justify(ui.Center).AlignItems(ui.Center).Gap(8).
		Children(func() {
		for _, item := range stages {
			if !a.stageAvailable(item.id) {
				continue
			}
			isActive := active == item.id
			btn := ui.ButtonBase(c.Key("stage-icon-"+string(item.id))).Size(34, 24).Shrink(0).
				Radius(7).Center().Cursor(ui.CursorPointer).Label(item.label)
			if isActive {
				btn.Background(c.Theme().Accent.Alpha(0.14)).TextColor(c.Theme().Accent)
			} else {
				btn.TextColor(c.Theme().TextMuted)
				if btn.Hovered() {
					btn.Background(colors.cardHover).TextColor(c.Theme().Text)
				}
			}
			btn.Children(func() {
				ui.Icon(c, item.icon).Size(14, 14)
				if item.id == widgetTimer && a.timer.active() && !isActive {
					ui.Box(c.Key("stage-timer-dot")).Absolute().Top(4).Right(5).Size(5, 5).Radius(2.5).
						Background(c.Theme().Accent).IgnoreInput(true)
				}
			})
			if btn.Clicked() {
				a.activeStage = item.id
				a.extendHoverGrace()
			}
		}

		ui.Box(c).Size(1, 12).Shrink(0).Margin(0, 2).Background(colors.hairline)

		settingsBtn := ui.ButtonBase(c.Key("open-settings")).Size(28, 24).Shrink(0).
			Radius(7).Center().TextColor(c.Theme().TextMuted).Cursor(ui.CursorPointer).Label("设置")
		if settingsBtn.Hovered() {
			settingsBtn.Background(colors.cardHover).TextColor(c.Theme().Text)
		}
		settingsBtn.Children(func() {
			ui.Icon(c, settingsIcon).Size(14, 14)
		})
		if settingsBtn.Clicked() {
			a.openSettings()
		}
	})
}
