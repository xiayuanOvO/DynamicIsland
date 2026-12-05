package lyrics

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestCachePersistsLyricsWithoutNetwork(t *testing.T) {
	dataDir := t.TempDir()
	song := Song{Title: "夜行列车", Artist: "林海风", Album: "远方", Duration: 226}
	want := Lines{{At: 12.5, Text: "窗外亮起一盏灯"}, {At: 19}}
	cache := NewCache(dataDir)
	if err := cache.Save(song, want); err != nil {
		t.Fatal(err)
	}
	file, err := os.Stat(cache.path(song))
	if err != nil {
		t.Fatal(err)
	}
	cache = NewCache(dataDir)
	if size, err := cache.Size(); err != nil || size != file.Size() || size == 0 {
		t.Fatalf("cache size = %d, %v; want %d bytes", size, err, file.Size())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, downloaded := cache.Load(ctx, "", song); downloaded || !slices.EqualFunc(got, want, Line.Equal) {
		t.Fatalf("offline cache returned %v, downloaded = %v", got, downloaded)
	}
	other := song
	other.Duration += 20
	if got, _ := cache.Load(ctx, "", other); len(got) != 0 {
		t.Fatalf("different recording found cached lyrics: %v", got)
	}

	folder := filepath.Join(dataDir, "lyrics")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, song.Artist+" - "+song.Title+".lrc"), []byte("[00:14.00]云散了"), 0600); err != nil {
		t.Fatal(err)
	}
	local := Lines{{At: 14, Text: "云散了"}}
	if got, downloaded := cache.Load(ctx, folder, song); downloaded || !slices.EqualFunc(got, local, Line.Equal) {
		t.Fatalf("lookup with manual lyrics returned %v, downloaded = %v", got, downloaded)
	}
	if err := cache.Clear(); err != nil {
		t.Fatal(err)
	}
	if size, err := cache.Size(); err != nil || size != 0 {
		t.Fatalf("cache size after clearing = %d, %v; want 0 bytes", size, err)
	}
	if got, _ := cache.Load(ctx, "", song); len(got) != 0 {
		t.Fatalf("cleared cache still has lyrics: %v", got)
	}
	if got, _ := cache.Load(ctx, folder, song); !slices.EqualFunc(got, local, Line.Equal) {
		t.Fatalf("clearing affected manually added lyrics: %v", got)
	}
}

func TestCacheCleanupExpiredRespectsRetentionAndDailyInterval(t *testing.T) {
	dataDir := t.TempDir()
	cache := NewCache(dataDir)
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

	// Missing cache directory is a no-op and should not create the directory.
	if removed, err := cache.CleanupExpired(now); err != nil || removed != 0 {
		t.Fatalf("cleanup missing dir = %d, %v; want 0, nil", removed, err)
	}
	if _, err := os.Stat(cache.dir); !os.IsNotExist(err) {
		t.Fatalf("cleanup created missing cache dir: err=%v", err)
	}

	expired := Song{Title: "旧歌", Artist: "甲", Duration: 200}
	recent := Song{Title: "新歌", Artist: "乙", Duration: 210}
	laterExpired := Song{Title: "待过期", Artist: "丙", Duration: 220}
	lines := Lines{{At: 1, Text: "歌词"}}
	for _, s := range []Song{expired, recent, laterExpired} {
		if err := cache.Save(s, lines); err != nil {
			t.Fatal(err)
		}
	}
	// Non-json files in the cache directory should be left untouched.
	extraPath := filepath.Join(cache.dir, "note.txt")
	if err := os.WriteFile(extraPath, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}

	oldTime := now.AddDate(0, -1, -1)
	recentTime := now.AddDate(0, 0, -10)
	borderlineTime := now.AddDate(0, -1, 0).Add(12 * time.Hour)
	for path, modTime := range map[string]time.Time{
		cache.path(expired):      oldTime,
		cache.path(recent):       recentTime,
		cache.path(laterExpired): borderlineTime,
		extraPath:                oldTime,
	} {
		if err := os.Chtimes(path, modTime, modTime); err != nil {
			t.Fatal(err)
		}
	}

	// First startup cleanup removes only files older than one month.
	removed, err := cache.CleanupExpired(now)
	if err != nil || removed != 1 {
		t.Fatalf("first cleanup = %d, %v; want 1, nil", removed, err)
	}
	if _, err := os.Stat(cache.path(expired)); !os.IsNotExist(err) {
		t.Fatalf("expired lyric cache was not removed: err=%v", err)
	}
	if _, err := os.Stat(cache.path(recent)); err != nil {
		t.Fatalf("recent lyric cache should be kept: %v", err)
	}
	if _, err := os.Stat(extraPath); err != nil {
		t.Fatalf("non-json file should be kept: %v", err)
	}

	// Size should only count .json cache files and ignore the cleanup marker.
	recentInfo, err := os.Stat(cache.path(recent))
	if err != nil {
		t.Fatal(err)
	}
	laterInfo, err := os.Stat(cache.path(laterExpired))
	if err != nil {
		t.Fatal(err)
	}
	wantSize := recentInfo.Size() + laterInfo.Size()
	if gotSize, err := cache.Size(); err != nil || gotSize != wantSize {
		t.Fatalf("cache size = %d, %v; want %d", gotSize, err, wantSize)
	}

	// Startup less than 1 day later should skip cleanup even if a file is now expired.
	withinDay := now.Add(23 * time.Hour)
	removed, err = cache.CleanupExpired(withinDay)
	if err != nil || removed != 0 {
		t.Fatalf("cleanup within 1 day = %d, %v; want 0, nil", removed, err)
	}
	if _, err := os.Stat(cache.path(laterExpired)); err != nil {
		t.Fatalf("cleanup should have been skipped within 1 day: %v", err)
	}

	// Startup at least 1 day after the last cleanup runs again and removes newly expired files.
	nextDay := now.Add(24 * time.Hour)
	removed, err = cache.CleanupExpired(nextDay)
	if err != nil || removed != 1 {
		t.Fatalf("cleanup after 1 day = %d, %v; want 1, nil", removed, err)
	}
	if _, err := os.Stat(cache.path(laterExpired)); !os.IsNotExist(err) {
		t.Fatalf("newly expired lyric cache was not removed: err=%v", err)
	}
	if _, err := os.Stat(cache.path(recent)); err != nil {
		t.Fatalf("recent lyric cache should still be kept: %v", err)
	}
}
