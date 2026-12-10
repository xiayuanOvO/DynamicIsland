package island

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"log"
	"strings"
	"time"

	"dynamicisland/internal/audiolevel"
	"dynamicisland/internal/lyrics"
	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/webp"
)

const (
	mediaCardHeight     = 124
	largeMediaCoverSize = 132
	maxArtworkDimension = largeMediaCoverSize * 2
)

func (s appSettings) cardHeight() int {
	if s.MediaCardStyle == mediaCardLargeCover {
		return largeMediaCoverSize + 24
	}
	return mediaCardHeight
}

type islandMedia struct {
	adapter         string
	stopWatch       func()
	track           nowplaying.Track
	catalogDuration float64
	artwork         ui.ImageSource
	artworkColor    ui.Color
	artworkHash     [32]byte
	artworkCacheDir string
	artworkLoading  bool
	artworkFailed   bool
	action          nowplaying.Action
	pending         nowplaying.Command
	scrubbing       bool
	scrub           float64
	capture         *audiolevel.Capture
	wave            audiolevel.Bars
	waveFrameAt     time.Time
	wavePeaks       audiolevel.Bars
	peakFrameAt     time.Time
	vinylAngle      float32
	vinylSpeed      float32
	vinylFrameAt    time.Time
	rimGlow         playbackRimGlowState
	activateSource  func(context.Context, string) error
}

var (
	playIcon     = svg(`<path d="m8 5 12 7-12 7V5Z" fill="currentColor"/>`)
	pauseIcon    = svg(`<path d="M9 6v12m6-12v12" stroke-width="3"/>`)
	previousIcon = svg(`<path d="M5 6v12m13-12L8 12l10 6V6Z"/>`)
	nextIcon     = svg(`<path d="M19 6v12M6 6l10 6-10 6V6Z"/>`)
)

func (a *island) watchMedia() {
	m := &a.media
	if m.adapter == "" || m.stopWatch != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	m.stopWatch = func() {
		cancel()
		nowplaying.Close()
		select {
		case <-done:
		case <-time.After(time.Second):
		}
	}
	adapter, cacheDir := m.adapter, m.artworkCacheDir
	go func() {
		defer close(done)
		var lastSong nowplaying.Track
		var lastHash [32]byte
		nowplaying.Watch(ctx, adapter, func(track nowplaying.Track) {
			cover, coverColor, hash, keepCover := resolveArtwork(track, lastSong, lastHash, cacheDir)
			lastSong = track
			lastSong.Artwork = nil
			if cover != nil {
				lastHash = hash
			} else if !keepCover {
				lastHash = [32]byte{}
			}
			track.Artwork = nil
			if a.win == nil {
				return
			}
			a.win.Update(func() {
				a.applyMediaTrack(track, cover, coverColor, hash, keepCover)
			})
		})
	}()
}

func (a *island) updateMedia(c *ui.Context) {
	a.maybeLoadArtwork((*mygo.Window).Update)
}

func (a *island) maybeLoadArtwork(update func(*mygo.Window, func())) {
	m := &a.media
	track := m.track
	load := track.ArtworkLoader
	if load == nil || !(a.expanded || track.Playing) || m.artwork != nil || m.artworkLoading || m.artworkFailed {
		return
	}
	m.artworkLoading = true
	key, cacheDir := track.ArtworkKey(), m.artworkCacheDir
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		data := load(ctx)
		cover, color := decodeArtwork(data)
		if cover != nil {
			saveArtwork(cacheDir, key, data)
		}
		hash := sha256.Sum256(data)
		update(a.win, func() {
			m.artworkLoading = false
			if m.track.ArtworkKey() != key {
				return
			}
			if cover == nil {
				m.artworkFailed = true
			} else if m.artwork == nil {
				a.setArtwork(cover, color, hash)
			}
		})
	}()
}

func (a *island) applyMediaTrack(track nowplaying.Track, cover ui.ImageSource, coverColor ui.Color, hash [32]byte, keepCover bool) bool {
	m := &a.media
	oldSong := m.track
	track.EstimateNetEasePosition(m.track)
	trackChanged := !m.track.SameSong(track)
	if trackChanged {
		m.scrubbing = false
		m.catalogDuration = 0
		if track.Duration <= 0 && track.IsNetEase() && track.Artist != "" {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				duration := lyrics.NetEaseDuration(ctx, lyrics.Song{Title: track.Title, Artist: track.Artist, Album: track.Album})
				if duration > 0 {
					a.win.Update(func() {
						if m.track.SameSong(track) {
							m.catalogDuration = duration
							a.invalidatePlayer()
							if a.settingsWindow != nil {
								a.settingsWindow.Invalidate()
							}
						}
					})
				}
			}()
		}
	}
	if oldSong.ArtworkKey() != track.ArtworkKey() {
		m.artworkFailed = false
	}
	m.track = track
	a.invalidatePlayer()
	if a.settingsWindow != nil && oldSong.Playing != track.Playing {
		a.settingsWindow.Invalidate()
	}
	if cover != nil {
		a.setArtwork(cover, coverColor, hash)
	} else if !keepCover && m.artwork != nil {
		a.setArtwork(nil, ui.Transparent, [32]byte{})
	}
	a.maybeLoadArtwork((*mygo.Window).Update)
	return trackChanged
}

func (a *island) requestMedia(command nowplaying.Command) {
	if command.Action == "" {
		return
	}
	m := &a.media
	if m.action != "" {
		m.pending = command
		return
	}
	m.action = command.Action
	adapter, oldHash, oldSong, cacheDir := m.adapter, m.artworkHash, m.track, m.artworkCacheDir
	withArtwork := m.artwork == nil || oldSong.Title == ""
	readAfter := strings.HasPrefix(command.Source, "applescript:")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		timer := measurePerformance()
		controlErr := nowplaying.Control(ctx, adapter, command)
		timer.finish("操作/媒体控制/" + string(command.Action))
		cancel()

		var (
			track      nowplaying.Track
			readErr    error
			hasRead    bool
			cover      ui.ImageSource
			coverColor ui.Color
			hash       [32]byte
			keepCover  bool
		)
		if controlErr == nil && readAfter {
			readCtx, readCancel := context.WithTimeout(context.Background(), 5*time.Second)
			track, readErr = nowplaying.Read(readCtx, adapter, withArtwork)
			readCancel()
			if readErr == nil {
				hasRead = true
				cover, coverColor, hash, keepCover = resolveArtwork(track, oldSong, oldHash, cacheDir)
				track.Artwork = nil
			}
		}
		a.win.Update(func() {
			m.action = ""
			a.invalidatePlayer()
			trackChanged := false
			if hasRead {
				trackChanged = a.applyMediaTrack(track, cover, coverColor, hash, keepCover)
			}
			if controlErr != nil {
				log.Printf("media control: %v", controlErr)
			}
			if pending := m.pending; pending.Action != "" {
				m.pending = nowplaying.Command{}
				if pending.Source == m.track.Source && (pending.Action != nowplaying.Seek || !trackChanged) {
					a.requestMedia(pending)
				}
			}
		})
	}()
}

func (a *island) setArtwork(cover ui.ImageSource, color ui.Color, hash [32]byte) {
	if a.settingsWindow != nil {
		a.settingsWindow.Invalidate()
	}
	a.invalidatePlayer()
	a.media.artwork, a.media.artworkColor, a.media.artworkHash = cover, color, hash
}

func decodeArtwork(data []byte) (ui.ImageSource, ui.Color) {
	defer measurePerformance().finish("后台/封面解码")
	if len(data) == 0 || len(data) > maxArtworkBytes {
		return nil, ui.Transparent
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		cover, _ := ui.DecodeImage(data)
		return cover, ui.Transparent
	}
	color := dominantArtworkColor(img)
	scaled := downscaleArtwork(img, maxArtworkDimension)
	return ui.NewBitmap(scaled), color
}

func downscaleArtwork(src image.Image, maxDim int) image.Image {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 || (sw <= maxDim && sh <= maxDim) {
		return src
	}
	dw, dh := maxDim, maxDim
	if sw >= sh {
		dh = max(1, sh*maxDim/sw)
	} else {
		dw = max(1, sw*maxDim/sh)
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		sy := b.Min.Y + y*sh/dh
		for x := range dw {
			sx := b.Min.X + x*sw/dw
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}

func dominantArtworkColor(img image.Image) ui.Color {
	type sample struct{ weight, red, green, blue uint32 }
	var bins [512]sample
	var dominant sample
	bounds := img.Bounds()
	columns, rows := min(bounds.Dx(), 24), min(bounds.Dy(), 24)
	for row := range rows {
		y := bounds.Min.Y + (2*row+1)*bounds.Dy()/(2*rows)
		for col := range columns {
			x := bounds.Min.X + (2*col+1)*bounds.Dx()/(2*columns)
			red, green, blue, alpha := img.At(x, y).RGBA()
			if alpha < 0x8000 {
				continue
			}
			red, green, blue = red*255/alpha, green*255/alpha, blue*255/alpha
			weight := 64 + max(red, green, blue) - min(red, green, blue)
			bin := &bins[(red>>5)*64+(green>>5)*8+(blue>>5)]
			bin.weight += weight
			bin.red += red * weight
			bin.green += green * weight
			bin.blue += blue * weight
			if bin.weight > dominant.weight {
				dominant = *bin
			}
		}
	}
	if dominant.weight == 0 {
		return ui.Transparent
	}
	return ui.RGB(uint8(dominant.red/dominant.weight), uint8(dominant.green/dominant.weight), uint8(dominant.blue/dominant.weight))
}

func (s *appSettings) waveFrameInterval() time.Duration {
	if s.WaveFPS == 0 {
		return 0
	}
	return time.Second / time.Duration(s.WaveFPS)
}

func scheduleWaveFrame(c *ui.Context, delay time.Duration) {
	if delay == 0 {
		c.AnimationFrame()
		return
	}
	c.After(delay)
}

func (a *island) updateWave(c *ui.Context, showWave bool) {
	m := &a.media
	if !showWave {
		if a.lyrics.needsAudio && a.player == nil && a.win != nil && a.win.IsVisible() {
			if m.capture == nil {
				m.capture = audiolevel.Start(a.win.Invalidate)
			}
			return
		}
		m.stopWave()
		return
	}
	now := c.Now()
	interval := a.settings.waveFrameInterval()
	var levels audiolevel.Bars
	var changing bool
	if a.mode() == islandModePlayback {
		if m.capture == nil {
			m.capture = audiolevel.Start(a.win.Invalidate)
		}
		// The rim schedules its next frame even when the spectrum settles.
		// Starting a second clock on the first audio sample interleaves them.
		if a.settings.hasPlaybackRim() && !c.Preferences().ReduceMotion {
			elapsed := now.Sub(m.rimGlow.frameAt)
			if elapsed >= interval {
				if m.rimGlow.frameAt.IsZero() {
					elapsed = time.Second / 60
				}
				m.wave.Update(m.capture.Snapshot(), elapsed)
				m.waveFrameAt = now
			}
			return
		}
		levels, changing = m.capture.Levels(m.wave)
	} else {
		if m.capture != nil {
			m.capture.Stop()
			m.capture = nil
		}
		changing = m.wave != (audiolevel.Bars{})
	}
	if !changing {
		if m.wave == (audiolevel.Bars{}) {
			m.waveFrameAt = time.Time{}
		}
		return
	}
	elapsed := now.Sub(m.waveFrameAt)
	if m.waveFrameAt.IsZero() {
		elapsed = time.Second / 60
	} else if elapsed < interval {
		c.After(interval - elapsed)
		return
	}
	m.wave.Update(levels, elapsed)
	m.waveFrameAt = now
	scheduleWaveFrame(c, interval)
}

func (m *islandMedia) stopWave() {
	if m.capture != nil {
		m.capture.Stop()
		m.capture = nil
	}
	m.wave, m.wavePeaks = audiolevel.Bars{}, audiolevel.Bars{}
	m.waveFrameAt, m.peakFrameAt = time.Time{}, time.Time{}
}

func (a *island) openMediaSource() {
	source := strings.TrimSpace(a.media.track.Source)
	if source == "" {
		return
	}
	activate := a.media.activateSource
	if activate == nil {
		activate = nowplaying.ActivateSource
	}
	a.setExpanded(false)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := activate(ctx, source); err != nil {
			log.Printf("activate media source %q: %v", source, err)
		}
	}()
}

func mediaPlaceholderColors(c *ui.Context) (top, bottom, border, icon ui.Color) {
	if c.Theme().Dark {
		return white.Alpha(0.12), white.Alpha(0.05), white.Alpha(0.10), c.Theme().TextMuted.Alpha(0.82)
	}
	return c.Theme().Text.Alpha(0.07), c.Theme().Text.Alpha(0.03), c.Theme().Text.Alpha(0.08), c.Theme().TextMuted.Alpha(0.76)
}

func (m *islandMedia) populateCover(c *ui.Context, el ui.Element, size float32) ui.Element {
	if m.artwork != nil {
		border := ink.Alpha(0.08)
		if c.Theme().Dark {
			border = white.Alpha(0.16)
		}
		return el.Background(colorsFor(c.Theme().Dark).glass.Alpha(0.4)).Border(0.75, border).Center().Children(func() {
			ui.Image(c, m.artwork).Fill().Fit(ui.Cover)
		})
	}
	top, bottom, border, iconColor := mediaPlaceholderColors(c)
	return el.Gradient(top, bottom, 145).Border(0.75, border).Center().Children(func() {
		ui.Icon(c, mediaIcon).Size(size*0.44, size*0.44).TextColor(iconColor)
	})
}

func paintMediaAmbientGlow(c *ui.Context, el ui.Element, artworkColor ui.Color, center ui.Point) {
	if artworkColor.A == 0 {
		return
	}
	alpha := float32(0.055)
	if c.Theme().Dark {
		alpha = 0.095
	}
	glow := artworkColor.Alpha(alpha)
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Clip(r, 0, func() {
			p.FillRadialGradient(r, ui.RadialGradient{
				Center: center,
				Radius: max(r.W, r.H) * 0.72,
				Stops: []ui.GradientStop{
					{Color: glow, At: 0},
					{Color: ui.Transparent, At: 1},
				},
			}, 0)
		})
	})
}

func mediaPlayButton(c *ui.Context, playing bool, size float32) ui.Element {
	icon, label := playIcon, "播放"
	if playing {
		icon, label = pauseIcon, "暂停"
	}
	btn := iconButton(c.Key("toggle"), icon, label).Size(size, size).Radius(size / 2)
	if playing {
		btn.Background(c.Theme().Accent).TextColor(c.Theme().AccentText)
		if btn.Hovered() {
			btn.Background(c.Theme().AccentHover).TextColor(c.Theme().AccentText)
		}
	} else {
		btn.Background(c.Theme().SurfaceHover).TextColor(c.Theme().Text)
		if btn.Hovered() {
			btn.Background(c.Theme().Accent).TextColor(c.Theme().AccentText)
		}
	}
	return btn
}

func (m *islandMedia) cover(c *ui.Context, size float32) ui.Element {
	box := ui.Box(c).Size(size, size).Shrink(0).Radius(min(18, size*0.225)).Clip().Label("专辑封面")
	return m.populateCover(c, box, size)
}

func (m *islandMedia) coverButton(c *ui.Context, size float32, onOpen func()) ui.Element {
	if onOpen == nil || strings.TrimSpace(m.track.Source) == "" {
		return m.cover(c, size)
	}
	btn := ui.ButtonBase(c).Size(size, size).Shrink(0).Radius(min(18, size*0.225)).Clip().
		Cursor(ui.CursorPointer).Label("专辑封面")
	if btn.Hovered() {
		btn.Scale(1.03, 1.03)
	}
	m.populateCover(c, btn, size)
	if btn.Clicked() {
		onOpen()
	}
	return btn
}

func (a *island) mediaWidget(c *ui.Context, size widgetSize, width, height float32) bool {
	source := a.media.track.Source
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
	var fullscreen func(*ui.Context)
	if control != nil {
		fullscreen = a.fullscreenButton
	}
	switch size {
	case widgetSizeSmall:
		a.settings.renderSmallMediaCard(c, &a.media, a.expanded, width, height, control, onOpen, fullscreen)
		return false
	case widgetSizeLarge:
		a.settings.renderLargeMediaCard(c, &a.media, a.expanded, width, height, control, onOpen, fullscreen)
		return true
	default:
		return a.settings.renderMediaCardWithHeight(c, &a.media, a.expanded, height, control, onOpen, fullscreen)
	}
}

func (m *islandMedia) playbackProgress(c *ui.Context, visible bool) (position, duration float64) {
	track := m.track
	hasPosition := !track.IsNetEase() || track.HasPosition()
	if hasPosition {
		position = track.Elapsed(c.Now())
	}
	duration = track.Duration
	if duration <= 0 && m.catalogDuration > 0 {
		duration = m.catalogDuration
		position = min(position, duration)
	}
	switch {
	case m.action == nowplaying.Seek:
		position = m.scrub
	case m.pending.Action == nowplaying.Seek:
		position = m.pending.Position
	case visible && hasPosition && track.Playing && track.Rate > 0 && !m.scrubbing && (duration <= 0 || position < duration):
		c.After(200 * time.Millisecond)
	}
	return position, duration
}

func (s appSettings) renderSmallMediaCard(c *ui.Context, m *islandMedia, expanded bool, width, height float32, control func(nowplaying.Action, float64), onOpen func(), fullscreen func(*ui.Context)) {
	track := m.track
	position, duration := m.playbackProgress(c, control != nil && expanded)
	fraction := float32(0)
	if duration > 0 {
		fraction = float32(position / duration)
	}
	card := styleWidgetCard(c, ui.Column(c.Key("media")).Size(width, height).Shrink(0).IgnoreInput(control == nil).
		Padding(10, 12).Gap(5).Justify(ui.SpaceBetween)).Label("媒体卡片")
	paintMediaAmbientGlow(c, card, m.artworkColor, ui.Point{X: 0.22, Y: 0.20})
	card.Children(func() {
		ui.Row(c.Key("track")).FillWidth().Height(40).Shrink(0).Gap(9).AlignItems(ui.Center).Children(func() {
			m.coverButton(c.Key("cover"), 40, onOpen)
			ui.Column(c.Key("metadata")).Grow(1).MinWidth(0).Gap(2).Clip().Children(func() {
				ui.Text(c, track.Title).FillWidth().SingleLine().Ellipsis("…").FontSize(12.5).FontWeight(650).
					TextColor(c.Theme().Text)
				if track.Artist != "" {
					ui.Text(c, track.Artist).FillWidth().SingleLine().Ellipsis("…").FontSize(10.5).
						TextColor(c.Theme().TextMuted)
				}
			})
		})
		ui.Column(c.Key("progress")).FillWidth().Gap(2).Children(func() {
			var bar ui.Element
			if control != nil && track.CanSeek() {
				if !m.scrubbing {
					m.scrub = position
				}
				bar = ui.SliderBase(c.Key("seek"), &m.scrub, 0, track.Duration).
					Cursor(ui.CursorPointer).Label("播放进度").Disabled(m.action != "" || !expanded)
				changed := bar.Changed()
				button, pressed := bar.PressedButton()
				held := pressed && button == 0
				if m.scrubbing || changed {
					position = m.scrub
					if !held {
						control(nowplaying.Seek, position)
					}
					m.scrubbing = held
				}
			} else {
				bar = ui.Box(c.Key("waveform"))
				m.scrubbing = false
			}
			bar.FillWidth().Height(8).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
				color := s.waveColor(m.artworkColor, c.Theme().Dark)
				trackRect := ui.Rect{X: r.X, Y: r.Y + (r.H-4)/2, W: r.W, H: 4}
				p.Fill(trackRect, p.Theme().Text.Alpha(0.14), 2)
				trackRect.W *= min(1, max(0, fraction))
				p.Fill(trackRect, color.Alpha(0.92), min(2, trackRect.W/2))
			})
			ui.Row(c.Key("times")).FillWidth().Height(11).Shrink(0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, mediaTime(position)).FontSize(9.5).FontFeatures("tnum").TextColor(c.Theme().TextMuted)
				ui.Box(c).Grow(1)
				if duration > 0 {
					ui.Text(c, mediaTime(duration)).FontSize(9.5).FontFeatures("tnum").TextColor(c.Theme().TextMuted)
				}
			})
		})
		ui.Row(c.Key("controls")).FillWidth().Height(32).Shrink(0).Gap(7).Center().Children(func() {
			if iconButton(c.Key("previous"), previousIcon, "上一首").Disabled(!track.Previous || m.action != "").Clicked() && control != nil {
				control(nowplaying.Previous, 0)
			}
			if mediaPlayButton(c, track.Playing, 32).
				Disabled(!track.Toggle || m.action != "").Clicked() && control != nil {
				control(nowplaying.Toggle, 0)
			}
			if iconButton(c.Key("next"), nextIcon, "下一首").Disabled(!track.Next || m.action != "").Clicked() && control != nil {
				control(nowplaying.Next, 0)
			}
			if fullscreen != nil {
				fullscreen(c)
			}
		})
	})
}

func (s appSettings) renderLargeMediaCard(c *ui.Context, m *islandMedia, expanded bool, width, height float32, control func(nowplaying.Action, float64), onOpen func(), fullscreen func(*ui.Context)) {
	track := m.track
	position, duration := m.playbackProgress(c, control != nil && expanded)
	fraction := float32(0)
	if duration > 0 {
		fraction = float32(position / duration)
	}
	const coverSize = 108
	card := styleWidgetCard(c, ui.Column(c.Key("media")).Size(width, height).Shrink(0).IgnoreInput(control == nil).
		Padding(14, 18).Gap(8).AlignItems(ui.Center).Justify(ui.SpaceBetween)).Label("媒体卡片")
	paintMediaAmbientGlow(c, card, m.artworkColor, ui.Point{X: 0.50, Y: 0.28})
	card.Children(func() {
		if s.CoverStyle == coverStyleVinyl {
			paintVinylPreview(c, m, coverSize)
		} else {
			m.coverButton(c.Key("cover"), coverSize, onOpen)
		}
		ui.Column(c.Key("metadata")).FillWidth().MinWidth(0).Gap(2).AlignItems(ui.Center).Clip().Children(func() {
			ui.Text(c, track.Title).FillWidth().SingleLine().Ellipsis("…").TextAlign(ui.Center).
				FontSize(15.5).FontWeight(650).TextColor(c.Theme().Text)
			if track.Artist != "" {
				ui.Text(c, track.Artist).FillWidth().SingleLine().Ellipsis("…").TextAlign(ui.Center).
					FontSize(11.5).TextColor(c.Theme().TextMuted)
			}
		})
		ui.Column(c.Key("progress")).FillWidth().Gap(2).Children(func() {
			var wave ui.Element
			if control != nil && track.CanSeek() {
				if !m.scrubbing {
					m.scrub = position
				}
				wave = ui.SliderBase(c.Key("seek"), &m.scrub, 0, track.Duration).
					Cursor(ui.CursorPointer).Label("播放进度").Disabled(m.action != "" || !expanded)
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
			wave.FillWidth().Height(24).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
				color := s.waveColor(m.artworkColor, c.Theme().Dark)
				paintMediaBars(p, r, m.wave[:], 1, fraction, color)
			})
			ui.Row(c.Key("times")).FillWidth().Height(14).Shrink(0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, mediaTime(position)).FontSize(10).FontFeatures("tnum").TextColor(c.Theme().TextMuted)
				ui.Box(c).Grow(1)
				if duration > 0 {
					ui.Text(c, mediaTime(duration)).FontSize(10).FontFeatures("tnum").TextColor(c.Theme().TextMuted)
				}
			})
		})
		ui.Row(c.Key("controls")).FillWidth().Height(36).Gap(18).Center().Children(func() {
			if iconButton(c.Key("previous"), previousIcon, "上一首").Size(30, 30).Disabled(!track.Previous || m.action != "").Clicked() && control != nil {
				control(nowplaying.Previous, 0)
			}
			if mediaPlayButton(c, track.Playing, 36).
				Disabled(!track.Toggle || m.action != "").Clicked() && control != nil {
				control(nowplaying.Toggle, 0)
			}
			if iconButton(c.Key("next"), nextIcon, "下一首").Size(30, 30).Disabled(!track.Next || m.action != "").Clicked() && control != nil {
				control(nowplaying.Next, 0)
			}
			if fullscreen != nil {
				fullscreen(c)
			}
		})
	})
}

func (a *island) mediaCardPreview(c *ui.Context) {
	preview := islandMedia{track: a.media.track, artwork: a.media.artwork, artworkColor: a.media.artworkColor, catalogDuration: a.media.catalogDuration}
	if preview.track.Title == "" {
		preview.track = nowplaying.Track{
			Title: "示例曲目", Artist: "示例艺人", Position: 63, Duration: 228,
			Playing: true, Previous: true, Next: true, Toggle: true,
		}
	}
	for i := range preview.wave {
		preview.wave[i] = [...]float32{0.18, 0.38, 0.52, 0.30, 0.60, 0.46, 0.22}[i%7]
	}
	a.settings.renderMediaCard(c, &preview, false, nil)
}

func (s appSettings) renderMediaCard(c *ui.Context, m *islandMedia, expanded bool, control func(nowplaying.Action, float64)) {
	s.renderMediaCardWithHeight(c, m, expanded, float32(s.cardHeight()), control, nil, nil)
}

func (s appSettings) renderMediaCardWithHeight(c *ui.Context, m *islandMedia, expanded bool, height float32, control func(nowplaying.Action, float64), onOpen func(), fullscreen func(*ui.Context)) bool {
	track := m.track
	large := s.MediaCardStyle == mediaCardLargeCover
	position, duration := m.playbackProgress(c, control != nil && expanded)
	metadata := func() {
		details := ui.Column(c.Key("metadata")).Grow(1).MinWidth(0).Gap(3).Clip()
		titleSize, artistSize := float32(15.5), float32(12)
		if large {
			details.FillWidth()
			titleSize, artistSize = 16, 12
		}
		details.Children(func() {
			ui.Text(c, track.Title).FillWidth().SingleLine().Ellipsis("…").FontSize(titleSize).FontWeight(700).
				TextColor(c.Theme().Text)
			if track.Artist != "" {
				ui.Text(c, track.Artist).FillWidth().SingleLine().Ellipsis("…").FontSize(artistSize).
					TextColor(c.Theme().TextMuted)
			}
		})
	}
	compactPreview := control == nil && !large
	controls := func() {
		btnSize, playSize := float32(30), float32(36)
		if compactPreview {
			btnSize, playSize = 26, 30
		}
		ui.Row(c.Key("transport-pill")).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
			if iconButton(c.Key("previous"), previousIcon, "上一首").Size(btnSize, btnSize).Radius(btnSize/2).Disabled(!track.Previous || m.action != "").Clicked() && control != nil {
				control(nowplaying.Previous, 0)
			}
			if mediaPlayButton(c, track.Playing, playSize).
				Disabled(!track.Toggle || m.action != "").Clicked() && control != nil {
				control(nowplaying.Toggle, 0)
			}
			if iconButton(c.Key("next"), nextIcon, "下一首").Size(btnSize, btnSize).Radius(btnSize/2).Disabled(!track.Next || m.action != "").Clicked() && control != nil {
				control(nowplaying.Next, 0)
			}
			if fullscreen != nil {
				fullscreen(c)
			}
		})
	}
	progress := func() {
		var wave ui.Element
		if control != nil && track.CanSeek() {
			if !m.scrubbing {
				m.scrub = position
			}
			wave = ui.SliderBase(c.Key("seek"), &m.scrub, 0, track.Duration).
				Cursor(ui.CursorPointer).Label("播放进度").Disabled(m.action != "" || !expanded)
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
		fraction := float32(0)
		if duration > 0 {
			fraction = float32(position / duration)
		}
		waveHeight := float32(28)
		if large {
			waveHeight = 14
		}
		wave.FillWidth().Height(waveHeight).Shrink(0).Draw(func(p *ui.Painter, r ui.Rect) {
			color := s.waveColor(m.artworkColor, c.Theme().Dark)
			if large {
				bar := ui.Rect{X: r.X, Y: r.Y + (r.H-4)/2, W: r.W, H: 4}
				p.Fill(bar, p.Theme().Text.Alpha(0.14), 2)
				bar.W *= min(1, max(0, fraction))
				p.Fill(bar, color.Alpha(0.94), min(2, bar.W/2))
			} else {
				switch s.WaveEffect {
				case waveEffectPeak:
					paintPeakSpectrum(p, r, m.wave[:], m.wave[:], fraction, color)
				case waveEffectFluid:
					paintFluidAuroraWave(p, r, m.wave[:], fraction, 0.8, color)
				default:
					paintMediaBars(p, r, m.wave[:], 1, fraction, color)
				}
			}
		})
		ui.Row(c.Key("times")).FillWidth().Height(14).Shrink(0).AlignItems(ui.Center).Children(func() {
			ui.Text(c, mediaTime(position)).FontSize(10).FontFeatures("tnum").TextColor(c.Theme().TextMuted)
			ui.Box(c).Grow(1)
			if duration > 0 {
				ui.Text(c, mediaTime(duration)).FontSize(10).FontFeatures("tnum").TextColor(c.Theme().TextMuted)
			}
		})
	}
	card := styleWidgetCard(c, ui.Row(c.Key("media")).FillWidth().Height(height).Shrink(0).IgnoreInput(control == nil).
		Padding(16, 22).Gap(18).AlignItems(ui.Center)).Label("媒体卡片")
	paintMediaAmbientGlow(c, card, m.artworkColor, ui.Point{X: 0.14, Y: 0.50})
	coverSize := min(float32(98), height-32)
	if compactPreview {
		coverSize = 68
	} else if large {
		coverSize = min(float32(largeMediaCoverSize), height-22)
	}
	card.Children(func() {
		if s.CoverStyle == coverStyleVinyl {
			paintVinylPreview(c, m, coverSize)
		} else {
			m.coverButton(c.Key("cover"), coverSize, onOpen)
		}
		if large {
			ui.Column(c.Key("large-details")).Grow(1).MinWidth(0).Height(coverSize).
				Gap(7).Justify(ui.Center).Children(func() {
				metadata()
				ui.Column(c.Key("progress")).FillWidth().Gap(2).Children(progress)
				ui.Row(c.Key("controls")).FillWidth().Height(40).Center().Children(controls)
			})
		} else {
			ui.Column(c.Key("stage-right")).Grow(1).MinWidth(0).Height(coverSize).
				Justify(ui.SpaceBetween).Children(func() {
				ui.Row(c.Key("track")).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
					metadata()
					controls()
				})
				ui.Column(c.Key("progress")).FillWidth().Gap(2).Children(progress)
			})
		}
	})
	return !large
}

func paintMediaBars(p *ui.Painter, r ui.Rect, levels []float32, bandsPerBar int, fraction float32, color ui.Color) {
	defer measurePerformance().finish("绘制/频谱")
	bars := float32(len(levels) / bandsPerBar)
	step := r.W / bars
	played, remaining := color.Alpha(0.88), color.Alpha(0.30)
	if color == islandThemes[themeLight].Accent || color == islandThemes[themeDark].Accent {
		remaining = p.Theme().Text.Alpha(0.17)
	}
	for i := 0; i < len(levels); i += bandsPerBar {
		x := float32(i / bandsPerBar)
		level := levels[i]
		for _, band := range levels[i+1 : i+bandsPerBar] {
			level = max(level, band)
		}
		height := float32(5) + 17*level
		fill := remaining
		if (x+0.5)/bars <= fraction {
			fill = played
		}
		p.Fill(ui.Rect{X: r.X + x*step + 1, Y: r.Y + (r.H-height)/2, W: max(0, step-2), H: height}, fill, 2)
	}
}

func mediaTime(seconds float64) string {
	s := int(seconds)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}
