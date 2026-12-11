package island

import (
	"dynamicisland/internal/nowplaying"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

func (a *island) stageMediaPanel(c *ui.Context, visible bool) bool {
	m := &a.media
	s := a.settings
	track := m.track
	source := track.Source
	control := func(action nowplaying.Action, position float64) {
		a.requestMedia(nowplaying.Command{Action: action, Source: source, Position: position})
	}
	var onOpen func()
	if strings.TrimSpace(source) != "" {
		onOpen = a.openMediaSource
	}

	position, duration := m.playbackProgress(c, visible && a.expanded)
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
	if effect == waveEffectPeak && visible {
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
					if visible {
						a.fullscreenButton(c)
					}
				})
				ui.Box(c.Key("controls")).FillWidth().Height(32).Shrink(0).Children(func() {
					volExpand := a.mediaVolumeExpandProgress(c, true)
					playOpacity := max(0, min(1, 1-volExpand*1.35))
					ui.Row(c.Key("controls-row")).Fill().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Row(c.Key("playback-controls")).Height(32).Gap(8).AlignItems(ui.Center).
							Opacity(playOpacity).IgnoreInput(volExpand > 0.15).Children(func() {
							if iconButton(c.Key("previous"), previousIcon, "上一首").Size(26, 26).Radius(13).
								Disabled(!track.Previous || m.action != "").Clicked() {
								control(nowplaying.Previous, 0)
							}
							playBtn := mediaPlayButton(c, track.Playing, 30).
								Disabled(!track.Toggle || m.action != "")
							if bass > 0.02 {
								playScale := 1 + 0.05*bass
								playBtn.Scale(playScale, playScale)
							}
							if playBtn.Clicked() {
								control(nowplaying.Toggle, 0)
							}
							if iconButton(c.Key("next"), nextIcon, "下一首").Size(26, 26).Radius(13).
								Disabled(!track.Next || m.action != "").Clicked() {
								control(nowplaying.Next, 0)
							}
						})
						ui.Box(c).Grow(1)
						a.mediaAudioOutputButton(c, true)
					})
					a.mediaVolumeInline(c, true, glowColor, volExpand)
				})
			})
		})

		ui.Column(c.Key("progress")).FillWidth().Gap(2).Children(func() {
			var wave ui.Element
			if track.CanSeek() {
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
			if !visible || !track.Playing || c.Preferences().ReduceMotion {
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

func paintVinylSurface(p *ui.Painter, r ui.Rect) {
	drawVinylSurface(p, r, false)
}

func drawVinylSurface(p *ui.Painter, r ui.Rect, nativeRings bool) {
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
	ring := func(radius, width, alpha float32) {
		// Large path masks compete with glyphs in MyGo's atlas. A round
		// border is a single GPU primitive, stroked inside its outer edge.
		if nativeRings {
			stroke := max(1, float32(math.Round(float64(width*p.Scale())))) / p.Scale()
			r := radius + stroke/2
			p.Stroke(ui.Rect{X: cx - r, Y: cy - r, W: 2 * r, H: 2 * r}, white.Alpha(alpha*width/stroke), r, stroke)
			return
		}
		var path ui.Path
		path.Circle(cx, cy, radius)
		p.StrokePath(&path, width, white.Alpha(alpha))
	}
	for _, frac := range []float32{0.94, 0.85, 0.76} {
		ring(outerR*frac, 0.75, 0.085)
	}
	ring(outerR-0.5, 1, 0.18)
}

func paintVinylPreview(c *ui.Context, m *islandMedia, size float32) {
	disc := ui.Box(c.Key("cover")).Size(size, size).Shrink(0).Radius(size / 2).Clip().Center().Label("专辑封面")
	disc.Draw(paintVinylSurface)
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
	disc.Draw(paintVinylSurface)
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
