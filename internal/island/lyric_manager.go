package island

import (
	"context"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"dynamicisland/internal/lyrics"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	lyricManagerWidth  = 560
	lyricManagerHeight = 520
)

var lyricManagerProviders = [...]string{
	lyrics.ProviderAll,
	lyrics.ProviderQQ,
	lyrics.ProviderNetEase,
	lyrics.ProviderLRCLIB,
	lyrics.ProviderKugou,
}

var lyricManagerProviderLabels = [...]string{
	lyrics.ProviderLabel(lyrics.ProviderAll),
	lyrics.ProviderLabel(lyrics.ProviderQQ),
	lyrics.ProviderLabel(lyrics.ProviderNetEase),
	lyrics.ProviderLabel(lyrics.ProviderLRCLIB),
	lyrics.ProviderLabel(lyrics.ProviderKugou),
}

var (
	lyricCheckIcon = svg(`<path d="m5 12.5 4.5 4.5L19 7.5" stroke-width="2"/>`)
	lyricEmptyIcon = svg(`<path d="M9 18V6l11-3v12M9 9l11-3"/><ellipse cx="6" cy="18" rx="3" ry="2.5"/><ellipse cx="17" cy="15" rx="3" ry="2.5"/>`)
)

func lyricManagerProviderIndex(provider string) int {
	for i, p := range lyricManagerProviders {
		if p == provider {
			return i
		}
	}
	return 0
}

type lyricManager struct {
	win          *mygo.Window
	song         lyrics.Song
	title        string
	artist       string
	provider     string
	results      []lyrics.SearchResult
	loading      bool
	searched     bool
	fetchingKey  string
	selectedKey  string
	previewLines lyrics.Lines
	previewErr   string
	hasPreview   bool
	origCached   bool
	origEntry    lyricCacheEntry
	committed    bool
	searchSeq    uint64
	fetchSeq     uint64
	searchFunc   func(context.Context, string, string, string) []lyrics.SearchResult
	fetchFunc    func(context.Context, lyrics.SearchResult) lyrics.Lines
	dispatch     func(func())
}

func (a *island) runLyricManagerAsync(work func() func()) {
	win := a.lyricMgr.win
	dispatch := a.lyricMgr.dispatch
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

func (a *island) openLyricManager() {
	if a.media.track.Title == "" {
		return
	}
	song := songForTrack(a.media.track)
	m := &a.lyricMgr
	if m.win != nil {
		if m.song != song {
			a.restoreLyricPreview()
			a.initLyricManagerSession(song)
			a.runLyricManagerSearch()
		}
		m.win.Show()
		m.win.Focus()
		m.win.Invalidate()
		return
	}

	a.initLyricManagerSession(song)
	var parent *mygo.Window
	if a.player != nil {
		parent = a.player.win
	}
	area := mygo.Screen.PrimaryDisplay().WorkArea
	if parent != nil {
		area = mygo.Screen.DisplayMatching(parent.Bounds()).WorkArea
	}
	m.win = mygo.NewWindow(mygo.WindowOptions{
		Title: "歌词管理", Parent: parent, Content: ui.View(a.lyricManagerView),
		Width: lyricManagerWidth, Height: min(lyricManagerHeight, area.Height-48), UseContentSize: true,
		DisableMaximize: true, DisableFullScreen: true,
		BackgroundColor: "light-dark(" + settingsBackgroundLight + ", " + settingsBackgroundDark + ")",
	})
	m.win.OnClosed(func() {
		if !m.committed {
			a.restoreLyricPreview()
		}
		m.win = nil
		m.loading = false
		m.fetchingKey = ""
		m.searchSeq++
		m.fetchSeq++
	})
	m.win.Focus()
	a.runLyricManagerSearch()
}

func (a *island) initLyricManagerSession(song lyrics.Song) {
	m := &a.lyricMgr
	title, artist := lyrics.DefaultSearchQuery(song)
	origEntry, origCached := a.lyrics.cache[song]
	m.song = song
	m.title = title
	m.artist = artist
	m.provider = lyrics.ProviderAll
	m.results = nil
	m.loading = false
	m.searched = false
	m.fetchingKey = ""
	m.selectedKey = ""
	m.previewLines = nil
	m.previewErr = ""
	m.hasPreview = false
	m.origCached = origCached
	m.origEntry = origEntry
	m.committed = false
	m.searchSeq++
	m.fetchSeq++
}

func (a *island) runLyricManagerSearch() {
	m := &a.lyricMgr
	title := strings.TrimSpace(m.title)
	artist := strings.TrimSpace(m.artist)
	if title == "" && artist == "" {
		return
	}
	provider := m.provider
	if provider == "" {
		provider = lyrics.ProviderAll
	}
	a.restoreLyricPreview()
	m.searchSeq++
	seq := m.searchSeq
	m.fetchSeq++
	m.loading = true
	m.searched = true
	m.results = nil
	m.selectedKey = ""
	m.fetchingKey = ""
	m.previewErr = ""
	searchFn := m.searchFunc
	if searchFn == nil {
		searchFn = lyrics.SearchCandidates
	}
	if m.win != nil {
		m.win.Invalidate()
	}
	a.runLyricManagerAsync(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		results := searchFn(ctx, provider, title, artist)
		return func() {
			if m.searchSeq != seq {
				return
			}
			m.results = results
			m.loading = false
		}
	})
}

func (a *island) previewLyricCandidate(item lyrics.SearchResult) {
	m := &a.lyricMgr
	key := item.Key()
	m.selectedKey = key
	m.previewErr = ""
	m.fetchSeq++
	seq := m.fetchSeq
	if len(item.Lines) > 0 {
		m.fetchingKey = ""
		a.applyLyricPreview(item.Lines)
		return
	}
	m.fetchingKey = key
	fetchFn := m.fetchFunc
	if fetchFn == nil {
		fetchFn = lyrics.FetchCandidate
	}
	if m.win != nil {
		m.win.Invalidate()
	}
	a.runLyricManagerAsync(func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		lines := fetchFn(ctx, item)
		return func() {
			if m.fetchSeq != seq {
				return
			}
			m.fetchingKey = ""
			if len(lines) == 0 {
				a.restoreLyricPreview()
				m.previewErr = "该条暂无可用歌词"
				return
			}
			a.applyLyricPreview(lines)
		}
	})
}

func (a *island) applyLyricPreview(lines lyrics.Lines) {
	m := &a.lyricMgr
	m.previewLines = lines
	m.hasPreview = true
	m.previewErr = ""
	a.lyrics.cacheVersion++
	if a.lyrics.cache == nil {
		a.lyrics.cache = make(map[lyrics.Song]lyricCacheEntry)
	}
	a.lyrics.cache[m.song] = lyricCacheEntry{lines: lines.Simplified()}
	a.resetLyricOverlayState()
}

func (a *island) restoreLyricPreview() {
	m := &a.lyricMgr
	if !m.hasPreview {
		return
	}
	if a.lyrics.cache != nil {
		if m.origCached {
			a.lyrics.cache[m.song] = m.origEntry
		} else {
			delete(a.lyrics.cache, m.song)
		}
	}
	m.hasPreview = false
	m.previewLines = nil
	a.resetLyricOverlayState()
}

func (a *island) commitLyricPreview() {
	m := &a.lyricMgr
	if len(m.previewLines) == 0 {
		return
	}
	if err := a.lyrics.diskCache.Save(m.song, m.previewLines); err != nil {
		log.Printf("save manual lyrics: %v", err)
	} else {
		a.refreshLyricCacheSize()
	}
	a.lyrics.cacheVersion++
	if a.lyrics.cache == nil {
		a.lyrics.cache = make(map[lyrics.Song]lyricCacheEntry)
	}
	a.lyrics.cache[m.song] = lyricCacheEntry{lines: m.previewLines.Simplified()}
	m.committed = true
	a.resetLyricOverlayState()
	if m.win != nil {
		m.win.Close()
	}
}

func (a *island) cancelLyricManager() {
	m := &a.lyricMgr
	a.restoreLyricPreview()
	if m.win != nil {
		m.win.Close()
	}
}

func (a *island) resetLyricOverlayState() {
	a.invalidatePlayer()
	overlay := &a.lyrics
	overlay.index = -1
	overlay.rows = [3]string{}
	overlay.extraNext = [2]string{}
	overlay.words = nil
	overlay.translation = ""
	overlay.prevTranslation = ""
	overlay.outgoing = ""
	overlay.transitionAt = time.Time{}
	overlay.scroll = lyricScroll{}
	overlay.wordLayout = cachedWordLayout{}
	overlay.compactWordLayout = cachedWordLayout{}
	if a.win != nil {
		a.win.Invalidate()
	}
	if overlay.win != nil {
		overlay.win.Invalidate()
	}
}

func formatLyricDuration(seconds float64) string {
	if seconds <= 0 || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return ""
	}
	total := int(math.Round(seconds))
	return fmt.Sprintf("%d:%02d", total/60, total%60)
}

func (a *island) lyricManagerView(c *ui.Context) {
	theme := settingsThemes[a.resolvedTheme()]
	c.SetTheme(theme)
	c.Root().Background(theme.Background)
	if c.Shortcut(0, ui.KeyEscape) {
		a.cancelLyricManager()
		return
	}

	m := &a.lyricMgr
	colors := colorsFor(c.Theme().Dark)
	rowHover := ink.Alpha(0.045)
	rowSelected := c.Theme().Accent.Alpha(0.11)
	rowSelectedBorder := c.Theme().Accent.Alpha(0.42)
	tagBg := ink.Alpha(0.06)
	if c.Theme().Dark {
		rowHover = white.Alpha(0.06)
		rowSelected = c.Theme().Accent.Alpha(0.15)
		rowSelectedBorder = c.Theme().Accent.Alpha(0.45)
		tagBg = white.Alpha(0.08)
	}

	ui.Column(c.Key("lyric-manager")).Fill().Children(func() {
		ui.Column(c.Key("lyric-manager-body")).FillWidth().Grow(1).MinHeight(0).Padding(18, 22, 12).Gap(12).Children(func() {
			// Search & provider filter header (cardless).
			ui.Column(c.Key("search-card")).FillWidth().Shrink(0).Gap(10).Children(func() {
				ui.Row(c.Key("search-row")).FillWidth().Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
					titleField := ui.SearchField(c.Key("title-input"), &m.title).Grow(1).MinWidth(0).Height(34).
						Label("关键词").Placeholder("关键词")
					artistField := ui.TextInput(c.Key("artist-input"), &m.artist).Width(152).Height(34).
						Label("作者").Placeholder("作者")
					submitted := titleField.Submitted() || artistField.Submitted()
					canSearch := (strings.TrimSpace(m.title) != "" || strings.TrimSpace(m.artist) != "") && !m.loading
					searchBtn := ui.Button(c.Key("search-btn"), "搜索").Width(68).Height(34).FontSize(12).Disabled(!canSearch)
					if (searchBtn.Clicked() || submitted) && canSearch {
						a.runLyricManagerSearch()
					}
				})

				providerIdx := lyricManagerProviderIndex(m.provider)
				if ui.Segmented(c.Key("provider-filter"), &providerIdx, lyricManagerProviderLabels[:]...).
					FillEqually().FillWidth().Height(32).FontSize(12).Label("歌词平台").Changed() {
					m.provider = lyricManagerProviders[providerIdx]
					a.runLyricManagerSearch()
				}
			})

			ui.Box(c).FillWidth().Height(1).Shrink(0).Background(colors.hairline)

			// Results list (cardless).
			ui.Column(c.Key("results-card")).FillWidth().Grow(1).MinHeight(0).Clip().Children(func() {
				switch {
				case m.loading:
					ui.Row(c).Fill().Gap(8).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
						ui.Spinner(c).FontSize(15).TextColor(c.Theme().TextMuted).Label("搜索中")
						ui.Text(c, "搜索中…").FontSize(13).TextColor(c.Theme().TextMuted)
					})
				case m.searched && len(m.results) == 0:
					ui.Column(c).Fill().Gap(8).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
						ui.Icon(c, lyricEmptyIcon).Size(26, 26).TextColor(c.Theme().TextMuted.Alpha(0.55)).AccessHidden(true)
						ui.Text(c, "未找到匹配歌词").FontSize(13).TextColor(c.Theme().TextMuted)
					})
				default:
					ui.Scroll(c.Key("results-scroll")).Fill().Padding(6).Gap(3).Children(func() {
						for i, item := range m.results {
							key := item.Key()
							selected := m.selectedKey == key
							fetching := m.fetchingKey == key
							row := ui.ButtonBase(c.Key(fmt.Sprintf("res-%d-%s", i, key))).Column().
								FillWidth().Shrink(0).Padding(10, 12).Gap(3).Radius(10).Cursor(ui.CursorPointer).
								Label(item.Title + " " + item.Artist)
							if selected {
								row.Background(rowSelected).Border(1, rowSelectedBorder)
							} else if row.Hovered() {
								row.Background(rowHover).Border(1, ui.Transparent)
							} else {
								row.Border(1, ui.Transparent)
							}
							row.Children(func() {
								ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
									ui.Text(c, item.Title).Grow(1).MinWidth(0).FontSize(13).FontWeight(600).
										SingleLine().Ellipsis("…").TextColor(c.Theme().Text)
									hasWords := item.Lines.HasWords() || (selected && m.hasPreview && m.previewErr == "" && m.previewLines.HasWords())
									if hasWords {
										ui.Text(c, "逐字").Shrink(0).Padding(2, 6).Radius(5).
											Background(c.Theme().Accent.Alpha(0.14)).Border(1, c.Theme().Accent.Alpha(0.28)).
											FontSize(10).FontWeight(550).TextColor(c.Theme().Accent)
									}
									ui.Text(c, lyrics.ProviderLabel(item.Provider)).Shrink(0).Padding(2, 6).Radius(5).
										Background(tagBg).FontSize(10).TextColor(c.Theme().TextMuted)
									if dur := formatLyricDuration(item.Duration); dur != "" {
										ui.Text(c, dur).Shrink(0).MinWidth(34).TextAlign(ui.End).
											FontSize(11).FontFeatures("tnum").TextColor(c.Theme().TextMuted)
									}
								})
								meta := item.Artist
								if item.Album != "" {
									if meta != "" {
										meta += " · " + item.Album
									} else {
										meta = item.Album
									}
								}
								ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
									ui.Text(c, meta).Grow(1).MinWidth(0).FontSize(11.5).SingleLine().Ellipsis("…").
										TextColor(c.Theme().TextMuted)
									if fetching {
										ui.Row(c).Shrink(0).Gap(4).AlignItems(ui.Center).Children(func() {
											ui.Spinner(c).FontSize(11).TextColor(c.Theme().Accent).Label("加载中")
											ui.Text(c, "加载中…").FontSize(11).TextColor(c.Theme().Accent)
										})
									} else if selected && m.hasPreview && m.previewErr == "" {
										ui.Icon(c, lyricCheckIcon).Size(14, 14).Shrink(0).TextColor(c.Theme().Accent).AccessHidden(true)
									}
								})
							})
							if row.Clicked() {
								a.previewLyricCandidate(item)
							}
						}
					})
				}
			})
		})

		// Footer action bar.
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(c.Theme().Border)
		ui.Row(c.Key("footer-row")).FillWidth().Shrink(0).Padding(12, 20, 14).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, m.previewErr).Grow(1).MinWidth(0).FontSize(12).SingleLine().Ellipsis("…").TextColor(colors.problem)
			if ui.Button(c.Key("cancel-btn"), "取消").Width(76).Height(34).FontSize(12).Clicked() {
				a.cancelLyricManager()
			}
			confirm := ui.PrimaryButton(c.Key("confirm-btn"), "确定").Width(76).Height(34).FontSize(12).
				Disabled(!m.hasPreview || len(m.previewLines) == 0 || m.fetchingKey != "")
			if confirm.Clicked() {
				a.commitLyricPreview()
			}
		})
	})
}
