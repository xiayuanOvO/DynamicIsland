package island

import (
	"context"
	"dynamicisland/internal/lyrics"
	"log"
	"math"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	lyricTransitionSlide = iota
	lyricTransitionFade
	lyricTransitionZoom
	lyricTransitionNone
)

const (
	wordLiftMinSeconds          = 0.32
	lyricTransitionDuration     = 520 * time.Millisecond
	lyricOverlayHeight          = 120
	lyricOverlayBilingualHeight = 144
	lyricEmptyRetryTTL          = 2 * time.Minute
	lyricDefaultFontSize        = 21
	lyricMinFontSize            = 16
	lyricMaxFontSize            = 28
	lyricMinLines               = 1
	lyricDefaultLines           = 3
	lyricMaxLines               = 5
	lyricMinGap                 = -28
	lyricDefaultGap             = 10
	lyricMaxGap                 = 60
	lyricScrollDelay            = 500 * time.Millisecond
	lyricScrollHold             = 250 * time.Millisecond
	lyricScrollMaxRate          = 280 // DIPs per second
)

type lyricStyle struct {
	FontSize int       `json:"fontSize,omitempty"`
	Color    *ui.Color `json:"color,omitempty"`
}

func (s lyricStyle) fontSize() int {
	if s.FontSize == 0 {
		return lyricDefaultFontSize
	}
	return s.FontSize
}

func (s lyricStyle) highlightColor() ui.Color {
	if s.Color == nil {
		return white
	}
	return *s.Color
}

type lyricCacheEntry struct {
	autoOffset float64
	lines      lyrics.Lines
	retryAfter time.Time
}

type lyricOverlay struct {
	alignment         lyricAlignment
	needsAudio        bool
	win               *mygo.Window
	cache             map[lyrics.Song]lyricCacheEntry
	offsets           map[string]float64
	diskCache         lyrics.Cache
	loadLyrics        func(context.Context, string, lyrics.Song) (lyrics.Lines, bool)
	dispatch          func(func())
	cacheVersion      uint64
	cacheBytes        int64
	cacheSizeErr      error
	cacheClearErr     error
	loading           bool
	song              lyrics.Song
	index             int
	rows              [3]string
	extraNext         [2]string
	words             []lyrics.Word
	translation       string
	prevTranslation   string
	showTranslation   bool
	lineCount         int
	gap               int
	hasGap            bool
	outgoing          string
	currentSince      time.Time
	lineEndsAt        time.Time
	sampledAt         time.Time
	sampledPos        float64
	playRate          float64
	lyricOffset       float64
	scroll            lyricScroll
	wordLayout        cachedWordLayout
	compactWordLayout cachedWordLayout
	previousOffset    float32
	transitionAt      time.Time
	transition        int
	style             lyricStyle
	anchor            mygo.Rectangle
	side              dockSide
}

func (a *island) refetchCurrentLyrics() {
	if a.media.track.Title == "" {
		return
	}
	song := songForTrack(a.media.track)
	overlay := &a.lyrics
	if err := overlay.diskCache.Delete(song); err != nil {
		log.Printf("delete lyric cache: %v", err)
	}
	delete(overlay.cache, song)
	overlay.cacheVersion++
	overlay.loading = false
	overlay.index = -1
	overlay.rows = [3]string{}
	overlay.extraNext = [2]string{}
	overlay.words = nil
	overlay.translation = ""
	overlay.prevTranslation = ""
	overlay.outgoing = ""
	overlay.transitionAt = time.Time{}
	a.refreshLyricCacheSize()
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *island) usesCompactLyrics() bool {
	return a.settings.CompactMediaStyle == compactMediaLyric && !a.dock.side.isSide()
}

func (a *island) usesCompactLyricWave() bool {
	return a.usesCompactLyrics() && a.settings.RimGlow == rimGlowLyricWave
}

func (a *island) usesPlaybackLyrics() bool {
	return !a.settings.HideLyricOverlay || a.usesCompactLyrics()
}

func (a *island) playbackLines(c *ui.Context, song lyrics.Song) lyrics.Lines {
	overlay := &a.lyrics
	now := c.Now()
	entry, cached := overlay.cache[song]
	if cached && len(entry.lines) == 0 && !entry.retryAfter.IsZero() {
		if !now.Before(entry.retryAfter) {
			cached = false
		} else {
			c.After(entry.retryAfter.Sub(now))
		}
	}
	lines := entry.lines
	if !cached && !overlay.loading {
		overlay.loading = true
		folder := filepath.Join(filepath.Dir(a.statePath), "lyrics")
		version := overlay.cacheVersion
		loader := overlay.loadLyrics
		if loader == nil {
			loader = overlay.diskCache.Load
		}
		requestedAt := now
		go func() {
			timer := measurePerformance()
			lines, downloaded := loader(context.Background(), folder, song)
			autoOffset := overlay.diskCache.LoadAlignment(song, lines)
			timer.finish("后台/歌词加载")
			apply := func() {
				overlay.loading = false
				a.invalidatePlayer()
				if version != overlay.cacheVersion {
					// An in-flight lookup can finish for playback without overwriting manual previews or cleared cache.
					if overlay.song != song || (overlay.cache != nil && len(overlay.cache[song].lines) > 0) {
						return
					}
				} else if downloaded {
					if err := overlay.diskCache.Save(song, lines); err != nil {
						log.Printf("cache lyrics: %v", err)
					} else if a.settingsWindow != nil {
						a.refreshLyricCacheSize()
					}
				}
				if overlay.cache == nil || len(overlay.cache) >= 32 {
					overlay.cache = make(map[lyrics.Song]lyricCacheEntry)
				}
				var retryAfter time.Time
				if len(lines) == 0 {
					retryAfter = requestedAt.Add(lyricEmptyRetryTTL)
				}
				overlay.cache[song] = lyricCacheEntry{lines: lines, autoOffset: autoOffset, retryAfter: retryAfter}
			}
			if overlay.dispatch != nil {
				overlay.dispatch(apply)
			} else if a.win != nil {
				a.win.Update(apply)
			} else {
				apply()
			}
		}()
	}
	a.alignLyrics(c, song, entry)
	return lines
}

func (a *island) updateLyrics(c *ui.Context, frame islandFrame, width, height int) {
	overlay := &a.lyrics
	overlay.needsAudio = false
	track := a.media.track
	now := c.Now()
	var song lyrics.Song
	index := -1
	var rows [3]string
	var extraNext [2]string
	var words []lyrics.Word
	var translation string
	var anchor mygo.Rectangle
	var side dockSide
	var lineEndsAt time.Time
	var sampledAt time.Time
	var sampledPos, playRate, lyricOffset float64
	previewing := a.lyricMgr.hasPreview && track.Title != "" && songForTrack(track) == a.lyricMgr.song
	if (a.mode() == islandModePlayback || previewing) && a.usesPlaybackLyrics() && track.HasPosition() && (a.win == nil || a.win.IsVisible()) {
		song = songForTrack(track)
		lines := a.playbackLines(c, song)
		showOverlay := !a.expanded && frame.open == 0
		keepCompact := a.usesCompactLyrics() && (!a.expanded || frame.open < 0.6)
		if (showOverlay || keepCompact) && (track.Rate > 0 || previewing) {
			offset := a.lyricOffset(song)
			position := track.Elapsed(now) + offset
			var next float64
			rows, index, next = lines.Surrounding(position)
			if upcoming := lines.Upcoming(index, 3); len(upcoming) > 1 {
				extraNext[0] = upcoming[1]
				if len(upcoming) > 2 {
					extraNext[1] = upcoming[2]
				}
			}
			if line, ok := lines.LineAt(index); ok {
				words = line.Words
			}
			sampledAt, sampledPos, playRate, lyricOffset = track.Sampled, track.Position, track.Rate, offset
			if a.settings.ShowLyricTranslation {
				translation = lines.TranslationAt(index)
			}
			if track.Rate > 0 && next > position && (track.Duration <= 0 || next <= track.Duration+max(0, offset)) {
				delay := (next - position) / track.Rate
				c.After(max(time.Millisecond, time.Duration(delay*float64(time.Second))))
			}
			if rows[1] != "" {
				end := track.Duration
				if next > position && (end <= 0 || next < end) {
					end = next
				}
				if track.Rate > 0 && end > 0 {
					// Anchor to the player sample so repainting alone does not change the deadline.
					lineEndsAt = track.Sampled.Add(time.Duration((end - (track.Position + offset)) / track.Rate * float64(time.Second)))
				}
				if showOverlay && !a.settings.HideLyricOverlay {
					anchor = a.windowBounds(width, height)
					if a.dock.side.isSide() {
						side = a.dock.side
					}
				}
			}
		}
	}
	transition := a.settings.LyricTransition
	transitionChanged := transition != overlay.transition
	styleChanged := overlay.style != a.settings.LyricStyle
	showTranslationChanged := overlay.showTranslation != a.settings.ShowLyricTranslation
	lineCount := a.settings.lyricLines()
	lineCountChanged := overlay.effectiveLineCount() != lineCount
	gap := a.settings.lyricGap()
	gapChanged := !overlay.hasGap || overlay.gap != gap
	overlay.style = a.settings.LyricStyle
	overlay.showTranslation = a.settings.ShowLyricTranslation
	overlay.lineCount = lineCount
	overlay.gap, overlay.hasGap = gap, true
	if transitionChanged {
		overlay.transition, overlay.transitionAt = transition, time.Time{}
	}
	overlay.sampledAt, overlay.sampledPos, overlay.playRate, overlay.lyricOffset = sampledAt, sampledPos, playRate, lyricOffset
	wordsChanged := len(words) != len(overlay.words) || (len(words) > 0 && (words[0] != overlay.words[0] || words[len(words)-1] != overlay.words[len(overlay.words)-1]))
	if song != overlay.song || index != overlay.index || rows != overlay.rows || extraNext != overlay.extraNext || translation != overlay.translation || wordsChanged {
		// Start from settled rows when advancing to the next visible line of the same song.
		if !transitionChanged && transition != lyricTransitionNone && !c.Preferences().ReduceMotion &&
			song == overlay.song && index == overlay.index+1 && overlay.rows[1] != "" && rows[1] != "" &&
			now.Sub(overlay.transitionAt) >= lyricTransitionDuration {
			overlay.outgoing, overlay.transitionAt = overlay.rows[0], now
			overlay.prevTranslation = overlay.translation
			overlay.previousOffset = overlay.scroll.offset(now)
		} else {
			overlay.outgoing, overlay.transitionAt = "", time.Time{}
			overlay.prevTranslation = ""
		}
		overlay.currentSince = now
		overlay.scroll = lyricScroll{}
		overlay.song, overlay.index, overlay.rows, overlay.extraNext, overlay.words, overlay.translation = song, index, rows, extraNext, words, translation
	} else if !transitionChanged && !styleChanged && !showTranslationChanged && !lineCountChanged && !gapChanged && anchor == overlay.anchor && side == overlay.side && lineEndsAt.Equal(overlay.lineEndsAt) {
		return
	}
	overlay.anchor, overlay.side, overlay.lineEndsAt = anchor, side, lineEndsAt

	// Window creation and movement happen after the island's frame is built.
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		var bounds mygo.Rectangle
		if overlay.anchor.Width > 0 && !a.settings.HideLyricOverlay && a.win.IsVisible() && !a.expanded {
			display := a.dock.display
			if overlay.side == dockNone {
				display = mygo.Screen.DisplayMatching(overlay.anchor)
			}
			bilingual := overlay.showTranslation && (overlay.translation != "" || overlay.prevTranslation != "")
			bounds = lyricBoundsWithGap(overlay.anchor, display.WorkArea, overlay.side, overlay.style.fontSize(), bilingual, overlay.effectiveLineCount(), overlay.gap)
		}
		a.placeOverlay(&overlay.win, bounds, "歌词", overlay.view)
	})
}

func (o *lyricOverlay) effectiveLineCount() int {
	if o.lineCount < lyricMinLines || o.lineCount > lyricMaxLines {
		return lyricDefaultLines
	}
	return o.lineCount
}

func lyricBounds(island, area mygo.Rectangle, side dockSide, fontSize int) mygo.Rectangle {
	return lyricBoundsForLines(island, area, side, fontSize, false, lyricDefaultLines)
}

func lyricBoundsWithTranslation(island, area mygo.Rectangle, side dockSide, fontSize int, bilingual bool) mygo.Rectangle {
	return lyricBoundsForLines(island, area, side, fontSize, bilingual, lyricDefaultLines)
}

func lyricBoundsForLines(island, area mygo.Rectangle, side dockSide, fontSize int, bilingual bool, lineCount int) mygo.Rectangle {
	return lyricBoundsWithGap(island, area, side, fontSize, bilingual, lineCount, lyricDefaultGap)
}

func lyricBoundsWithGap(island, area mygo.Rectangle, side dockSide, fontSize int, bilingual bool, lineCount int, gap int) mygo.Rectangle {
	const sideGap = 10
	gap = min(lyricMaxGap, max(lyricMinGap, gap))
	if lineCount < lyricMinLines || lineCount > lyricMaxLines {
		lineCount = lyricDefaultLines
	}
	width := min(436, area.Width)
	baseHeight := lyricOverlayHeight + (lineCount-lyricDefaultLines)*28
	if bilingual {
		baseHeight += lyricOverlayBilingualHeight - lyricOverlayHeight
	}
	height := min(int(math.Ceil(float64(baseHeight*fontSize)/lyricDefaultFontSize)), area.Height)
	x, y := island.X+(island.Width-width)/2, island.Y+island.Height+gap
	switch side {
	case dockLeft:
		x = max(area.X, island.X+island.Width+sideGap)
		width = min(width, area.X+area.Width-x)
	case dockRight:
		right := min(area.X+area.Width, island.X-sideGap)
		width = min(width, right-area.X)
		x = right - width
	default:
		x = min(max(x, area.X), area.X+area.Width-width)
		if y+height > area.Y+area.Height {
			y = island.Y - max(sideGap, gap) - height
		}
	}
	if side != dockNone {
		y = island.Y + (island.Height-height)/2
	}
	y = min(max(y, area.Y), area.Y+area.Height-height)
	return mygo.Rectangle{X: x, Y: y, Width: width, Height: height}
}

func (o *lyricOverlay) positionAt(now time.Time) float64 {
	pos := o.sampledPos + o.lyricOffset
	if !o.sampledAt.IsZero() && o.playRate > 0 {
		pos += max(0, now.Sub(o.sampledAt).Seconds()) * o.playRate
	}
	return pos
}
