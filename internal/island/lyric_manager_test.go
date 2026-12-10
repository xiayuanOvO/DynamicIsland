package island

import (
	"context"
	"testing"
	"time"

	"dynamicisland/internal/lyrics"
	"dynamicisland/internal/nowplaying"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestLyricManagerPreviewCommitAndCancel(t *testing.T) {
	dir := t.TempDir()
	song := lyrics.Song{Title: "周杰伦 - 晴天", Duration: 269}
	origLines := lyrics.Lines{{At: 1, Text: "原始歌词"}}
	pickedLines := lyrics.Lines{{At: 1, Text: "新選歌詞", Translation: "這是譯文", Words: []lyrics.Word{{Text: "新選", Start: 1, End: 2}, {Text: "歌詞", Start: 2, End: 3}}}}

	a := &island{
		lyrics: lyricOverlay{
			cache:     map[lyrics.Song]lyricCacheEntry{song: {lines: origLines}},
			diskCache: lyrics.NewCache(dir),
		},
	}
	a.initLyricManagerSession(song)
	if a.lyricMgr.title != "晴天" || a.lyricMgr.artist != "周杰伦" {
		t.Fatalf("expected split defaults 晴天 / 周杰伦, got %q / %q", a.lyricMgr.title, a.lyricMgr.artist)
	}

	cand := lyrics.SearchResult{
		Provider: lyrics.ProviderQQ,
		ID:       "97773",
		Title:    "晴天",
		Artist:   "周杰伦",
		Album:    "叶惠美",
		Duration: 269,
		Lines:    pickedLines,
	}

	// Single-click previews immediately in memory cache without writing disk yet.
	a.previewLyricCandidate(cand)
	if !a.lyricMgr.hasPreview {
		t.Fatal("expected preview state after selecting candidate")
	}
	if got := a.lyrics.cache[song].lines; len(got) != 1 || !got[0].Equal(pickedLines[0]) {
		t.Fatalf("expected original preview in cache, got %+v", got)
	}
	if size, err := a.lyrics.diskCache.Size(); err != nil || size != 0 {
		t.Fatalf("preview should not persist to disk before confirm, got size=%d err=%v", size, err)
	}

	// Cancel restores original cached lyrics.
	a.cancelLyricManager()
	if got := a.lyrics.cache[song].lines; len(got) != 1 || got[0].Text != "原始歌词" {
		t.Fatalf("cancel should restore original lyrics, got %+v", got)
	}

	// Select again and confirm persists to disk cache.
	a.initLyricManagerSession(song)
	a.previewLyricCandidate(cand)
	a.commitLyricPreview()
	if got := a.lyrics.cache[song].lines; len(got) != 1 || !got[0].Equal(pickedLines[0]) {
		t.Fatalf("committed lyrics changed: %+v", got)
	}
	if !a.lyricMgr.committed {
		t.Fatal("expected committed flag after confirm")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	loaded, downloaded := a.lyrics.diskCache.Load(ctx, "", song)
	if downloaded || len(loaded) != 1 || !loaded[0].Equal(pickedLines[0]) {
		t.Fatalf("confirmed lyrics should persist to disk cache, got %+v (downloaded=%v)", loaded, downloaded)
	}
}

func TestLyricManagerViewRendersSearchResultsAndActions(t *testing.T) {
	song := lyrics.Song{Title: "晴天", Artist: "周杰伦", Duration: 269}
	cand := lyrics.SearchResult{
		Provider: lyrics.ProviderQQ,
		ID:       "97773",
		Title:    "晴天",
		Artist:   "周杰伦",
		Album:    "叶惠美",
		Duration: 269,
		Lines:    lyrics.Lines{{At: 1, Text: "故事的小黄花", Words: []lyrics.Word{{Text: "故事", Start: 1, End: 2}}}},
	}
	a := &island{
		lyrics: lyricOverlay{
			cache:     make(map[lyrics.Song]lyricCacheEntry),
			diskCache: lyrics.NewCache(t.TempDir()),
		},
	}
	a.initLyricManagerSession(song)
	a.lyricMgr.searched = true
	a.lyricMgr.results = []lyrics.SearchResult{cand}

	view := ui.NewTester(a.lyricManagerView, lyricManagerWidth, lyricManagerHeight)
	for _, want := range []string{"搜索", "全部", "QQ 音乐", "网易云", "晴天", "4:29", "逐字", "取消", "确定"} {
		if !view.HasText(want) {
			t.Fatalf("lyric manager view missing expected text %q", want)
		}
	}
	view.Click("晴天 周杰伦")
	view.Frame()
	if !a.lyricMgr.hasPreview || view.HasText("已预览") {
		t.Fatalf("clicking result row should preview without redundant label (hasPreview=%v)", a.lyricMgr.hasPreview)
	}
}

func TestLyricManagerViewProviderSwitchAndStates(t *testing.T) {
	song := lyrics.Song{Title: "晴天", Artist: "周杰伦", Duration: 269}
	searched := make(chan string, 1)
	a := &island{
		lyrics: lyricOverlay{
			cache:     make(map[lyrics.Song]lyricCacheEntry),
			diskCache: lyrics.NewCache(t.TempDir()),
		},
	}
	a.initLyricManagerSession(song)
	a.lyricMgr.searchFunc = func(_ context.Context, provider, _, _ string) []lyrics.SearchResult {
		select {
		case searched <- provider:
		default:
		}
		return nil
	}
	a.lyricMgr.searched = true

	// Empty state renders without results.
	view := ui.NewTester(a.lyricManagerView, lyricManagerWidth, lyricManagerHeight)
	if !view.HasText("未找到匹配歌词") {
		t.Fatal("expected empty state message when no results")
	}

	// Switching provider via Segmented triggers search for that provider.
	view.Click("QQ 音乐")
	view.Frame()
	if a.lyricMgr.provider != lyrics.ProviderQQ {
		t.Fatalf("expected provider %q after clicking segment, got %q", lyrics.ProviderQQ, a.lyricMgr.provider)
	}
	if got := <-searched; got != lyrics.ProviderQQ {
		t.Fatalf("expected search triggered with provider %q, got %q", lyrics.ProviderQQ, got)
	}

	// Loading and error states render cleanly in dark theme as well.
	a.settings.Theme = themeDark
	a.lyricMgr.loading = true
	a.lyricMgr.previewErr = "该条暂无可用歌词"
	view.Frame()
	if !view.HasText("搜索中…") || !view.HasText("该条暂无可用歌词") {
		t.Fatal("expected loading and error text in dark theme")
	}
}

func TestLyricManagerPreviewResetsOnResearchFailedFetchAndWorksWhilePaused(t *testing.T) {
	song := lyrics.Song{Title: "晴天", Artist: "周杰伦", Duration: 269}
	origLines := lyrics.Lines{{At: 1, Text: "原始歌词"}}
	previewLines := lyrics.Lines{{At: 1, Text: "预览歌词"}, {At: 20, Text: "下一句"}, {At: 40, Text: "第三句"}, {At: 60, Text: "第四句"}}

	a := &island{
		lyrics: lyricOverlay{
			cache:     map[lyrics.Song]lyricCacheEntry{song: {lines: origLines}},
			diskCache: lyrics.NewCache(t.TempDir()),
			extraNext: [2]string{"旧第四行", "旧第五行"},
		},
	}
	a.media.track = nowplaying.Track{
		Title: "晴天", Artist: "周杰伦", Duration: 269,
		Position: 5, Rate: 0, Playing: false, Sampled: time.Now(),
	}
	a.initLyricManagerSession(song)

	good := lyrics.SearchResult{Provider: lyrics.ProviderQQ, ID: "1", Title: "晴天", Artist: "周杰伦", Lines: previewLines}
	a.previewLyricCandidate(good)
	if !a.lyricMgr.hasPreview || a.lyrics.extraNext != ([2]string{}) {
		t.Fatalf("expected active preview and cleared extraNext, got hasPreview=%v extraNext=%v", a.lyricMgr.hasPreview, a.lyrics.extraNext)
	}

	// Paused playback still renders the previewed lyric line and overlay anchor.
	frame := islandFrame{width: compactMediaWidth, height: idleCapsuleHeight}
	view := ui.NewTester(func(c *ui.Context) {
		a.updateLyrics(c, frame, compactMediaWidth, idleCapsuleHeight)
	}, compactMediaWidth, idleCapsuleHeight)
	view.Frame()
	if a.lyrics.rows[1] != "预览歌词" || a.lyrics.anchor == (mygo.Rectangle{}) {
		t.Fatalf("expected paused preview to render lyric and anchor, got row=%q anchor=%v", a.lyrics.rows[1], a.lyrics.anchor)
	}

	// Failed fetch restores original lyrics and clears hasPreview.
	failedDone := make(chan struct{})
	a.lyricMgr.fetchFunc = func(_ context.Context, _ lyrics.SearchResult) lyrics.Lines {
		defer close(failedDone)
		return nil
	}
	bad := lyrics.SearchResult{Provider: lyrics.ProviderNetEase, ID: "2", Title: "晴天", Artist: "翻唱"}
	a.previewLyricCandidate(bad)
	<-failedDone
	if a.lyricMgr.fetchingKey != "" {
		t.Fatalf("failed preview should clear fetchingKey, got %q", a.lyricMgr.fetchingKey)
	}
	if a.lyricMgr.hasPreview || a.lyricMgr.previewErr == "" {
		t.Fatalf("failed preview should clear hasPreview and set error, got hasPreview=%v err=%q", a.lyricMgr.hasPreview, a.lyricMgr.previewErr)
	}
	if got := a.lyrics.cache[song].lines; len(got) != 1 || got[0].Text != "原始歌词" {
		t.Fatalf("failed preview should restore original lyrics, got %+v", got)
	}

	// Re-searching restores original lyrics and clears prior selection/preview.
	a.previewLyricCandidate(good)
	a.lyricMgr.searchFunc = func(_ context.Context, _, _, _ string) []lyrics.SearchResult { return nil }
	a.runLyricManagerSearch()
	if a.lyricMgr.hasPreview || a.lyricMgr.selectedKey != "" {
		t.Fatalf("re-search should clear preview and selection, got hasPreview=%v selected=%q", a.lyricMgr.hasPreview, a.lyricMgr.selectedKey)
	}
	if got := a.lyrics.cache[song].lines; len(got) != 1 || got[0].Text != "原始歌词" {
		t.Fatalf("re-search should restore original lyrics, got %+v", got)
	}
}
