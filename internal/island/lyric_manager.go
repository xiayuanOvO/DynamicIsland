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
	lyricManagerWidth  = 540
	lyricManagerHeight = 500
)

var lyricManagerProviders = [...]string{
	lyrics.ProviderAll,
	lyrics.ProviderQQ,
	lyrics.ProviderNetEase,
	lyrics.ProviderLRCLIB,
	lyrics.ProviderKugou,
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
	area := mygo.Screen.PrimaryDisplay().WorkArea
	m.win = mygo.NewWindow(mygo.WindowOptions{
		Title: "歌词管理", Content: ui.View(a.lyricManagerView),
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
	m.searchSeq++
	seq := m.searchSeq
	m.loading = true
	m.searched = true
	m.results = nil
	m.previewErr = ""
	searchFn := m.searchFunc
	if searchFn == nil {
		searchFn = lyrics.SearchCandidates
	}
	win := m.win
	if win != nil {
		win.Invalidate()
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		results := searchFn(ctx, provider, title, artist)
		apply := func() {
			if m.searchSeq != seq {
				return
			}
			m.results = results
			m.loading = false
		}
		if win != nil {
			win.Update(apply)
		} else {
			apply()
		}
	}()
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
	win := m.win
	if win != nil {
		win.Invalidate()
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		lines := fetchFn(ctx, item)
		apply := func() {
			if m.fetchSeq != seq {
				return
			}
			m.fetchingKey = ""
			if len(lines) == 0 {
				m.previewErr = "该条暂无可用歌词"
				return
			}
			a.applyLyricPreview(lines)
		}
		if win != nil {
			win.Update(apply)
		} else {
			apply()
		}
	}()
}

func (a *island) applyLyricPreview(lines lyrics.Lines) {
	m := &a.lyricMgr
	m.previewLines = lines
	m.hasPreview = true
	m.previewErr = ""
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
	overlay := &a.lyrics
	overlay.index = -1
	overlay.rows = [3]string{}
	overlay.words = nil
	overlay.translation = ""
	overlay.prevTranslation = ""
	overlay.outgoing = ""
	overlay.transitionAt = time.Time{}
	if a.win != nil {
		a.win.Invalidate()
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
	ui.Column(c.Key("lyric-manager")).Fill().Padding(16).Gap(12).Children(func() {
		// Search bar: keyword, artist, search button.
		ui.Row(c.Key("search-row")).FillWidth().Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
			titleField := ui.TextInput(c.Key("title-input"), &m.title).Grow(1).MinWidth(0).Height(32).
				Label("关键词").Placeholder("关键词")
			artistField := ui.TextInput(c.Key("artist-input"), &m.artist).Width(148).Height(32).
				Label("作者").Placeholder("作者")
			submitted := titleField.Submitted() || artistField.Submitted()
			canSearch := (strings.TrimSpace(m.title) != "" || strings.TrimSpace(m.artist) != "") && !m.loading
			searchBtn := ui.Button(c.Key("search-btn"), "搜索").Height(32).Disabled(!canSearch)
			if (searchBtn.Clicked() || submitted) && canSearch {
				a.runLyricManagerSearch()
			}
		})

		// Provider filter row.
		ui.Row(c.Key("provider-row")).FillWidth().Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
			for _, provider := range lyricManagerProviders {
				active := m.provider == provider
				btn := ui.ButtonBase(c.Key("provider-"+provider)).Height(28).Padding(0, 10).Radius(8).
					AlignItems(ui.Center).Justify(ui.Center).Cursor(ui.CursorPointer).
					Label(lyrics.ProviderLabel(provider))
				if active {
					btn.Background(c.Theme().Accent).Border(1, c.Theme().Accent)
				} else if btn.Hovered() {
					btn.Background(colors.glass.Alpha(0.75)).Border(1, c.Theme().Border)
				} else {
					btn.Background(colors.settingsCard).Border(1, c.Theme().Border)
				}
				btn.Children(func() {
					textColor := c.Theme().Text
					if active {
						textColor = white
					}
					ui.Text(c, lyrics.ProviderLabel(provider)).FontSize(12).FontWeight(550).TextColor(textColor)
				})
				if btn.Clicked() && !active {
					m.provider = provider
					a.runLyricManagerSearch()
				}
			}
		})

		// Results card.
		ui.Column(c.Key("results-card")).FillWidth().Grow(1).MinHeight(0).Radius(12).
			Background(colors.settingsCard).Border(1, c.Theme().Border).Clip().Children(func() {
			switch {
			case m.loading:
				ui.Box(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					ui.Text(c, "搜索中…").FontSize(13).TextColor(c.Theme().TextMuted)
				})
			case m.searched && len(m.results) == 0:
				ui.Box(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					ui.Text(c, "未找到匹配歌词").FontSize(13).TextColor(c.Theme().TextMuted)
				})
			default:
				ui.Scroll(c.Key("results-scroll")).Fill().Padding(6).Gap(2).Children(func() {
					for i, item := range m.results {
						key := item.Key()
						selected := m.selectedKey == key
						fetching := m.fetchingKey == key
						row := ui.ButtonBase(c.Key(fmt.Sprintf("res-%d-%s", i, key))).Column().
							FillWidth().Shrink(0).Padding(8, 10).Gap(2).Radius(8).Cursor(ui.CursorPointer).
							Label(item.Title + " " + item.Artist)
						if selected {
							row.Background(c.Theme().Accent.Alpha(0.16)).Border(1, c.Theme().Accent.Alpha(0.55))
						} else if row.Hovered() {
							row.Background(colors.glass.Alpha(0.65))
						}
						row.Children(func() {
							ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
								ui.Text(c, item.Title).Grow(1).MinWidth(0).FontSize(13).FontWeight(600).
									SingleLine().Ellipsis("…").TextColor(c.Theme().Text)
								if dur := formatLyricDuration(item.Duration); dur != "" {
									ui.Text(c, dur).Shrink(0).FontSize(11).TextColor(c.Theme().TextMuted)
								}
								hasWords := item.Lines.HasWords() || (selected && m.hasPreview && m.previewErr == "" && m.previewLines.HasWords())
								if hasWords {
									ui.Text(c, "逐字").Shrink(0).Padding(2, 6).Radius(5).
										Background(c.Theme().Accent.Alpha(0.14)).FontSize(10).TextColor(c.Theme().Accent)
								}
								ui.Text(c, lyrics.ProviderLabel(item.Provider)).Shrink(0).Padding(2, 6).Radius(5).
									Background(colors.glass.Alpha(0.7)).FontSize(10).TextColor(c.Theme().TextMuted)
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
								ui.Text(c, meta).Grow(1).MinWidth(0).FontSize(11).SingleLine().Ellipsis("…").
									TextColor(c.Theme().TextMuted)
								if fetching {
									ui.Text(c, "加载中…").Shrink(0).FontSize(11).TextColor(c.Theme().Accent)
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

		// Footer: brief status + Cancel / Confirm buttons.
		ui.Row(c.Key("footer-row")).FillWidth().Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
			status := m.previewErr
			if status == "" && m.fetchingKey != "" {
				status = "加载歌词中…"
			}
			ui.Text(c, status).Grow(1).MinWidth(0).FontSize(12).SingleLine().Ellipsis("…").TextColor(c.Theme().TextMuted)
			if ui.Button(c.Key("cancel-btn"), "取消").Width(76).Height(32).Clicked() {
				a.cancelLyricManager()
			}
			confirm := ui.Button(c.Key("confirm-btn"), "确定").Width(76).Height(32).
				Disabled(!m.hasPreview || len(m.previewLines) == 0 || m.fetchingKey != "")
			if confirm.Clicked() {
				a.commitLyricPreview()
			}
		})
	})
}
