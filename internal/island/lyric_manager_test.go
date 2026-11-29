package island

import (
	"context"
	"testing"

	"dynamicisland/internal/lyrics"
	"github.com/egoist/mygo/ui"
)

func TestLyricManagerPreviewCommitAndCancel(t *testing.T) {
	dir := t.TempDir()
	song := lyrics.Song{Title: "周杰伦 - 晴天", Duration: 269}
	origLines := lyrics.Lines{{At: 1, Text: "原始歌词"}}
	pickedLines := lyrics.Lines{{At: 1, Text: "新選歌詞", Words: []lyrics.Word{{Text: "新選", Start: 1, End: 2}, {Text: "歌詞", Start: 2, End: 3}}}}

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

	// Single-click previews immediately in memory cache (simplified) without writing disk yet.
	a.previewLyricCandidate(cand)
	if !a.lyricMgr.hasPreview {
		t.Fatal("expected preview state after selecting candidate")
	}
	if got := a.lyrics.cache[song].lines; len(got) != 1 || got[0].Text != "新选歌词" {
		t.Fatalf("expected simplified preview in cache, got %+v", got)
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
	if !a.lyricMgr.committed {
		t.Fatal("expected committed flag after confirm")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	loaded, downloaded := a.lyrics.diskCache.Load(ctx, "", song)
	if downloaded || len(loaded) != 1 || loaded[0].Text != "新選歌詞" || !loaded.HasWords() {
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
