package lyrics

import (
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
)

func TestMatchScoreAllowsTitleVariantsOnSameRelease(t *testing.T) {
	song := Song{Title: "妳看见那盏灯吗 (国语)", Artist: "林海风", Album: "远方", Duration: 254}
	for _, tt := range []struct {
		name, title, artist, album string
		duration                   float64
		matches                    bool
	}{
		{"alternate spelling", "你看见那盏灯吗", song.Artist, song.Album, 254.248, true},
		{"translated language tag", "你看见那盏灯吗（Mandarin）", song.Artist, song.Album, 254.248, true},
		{"different language", "你看见那盏灯吗（粤语）", song.Artist, song.Album, 254.248, false},
		{"live recording", "你看见那盏灯吗 (Live)", song.Artist, song.Album, 254.248, false},
		{"different artist", "你看见那盏灯吗", "江雁", song.Album, 254.248, false},
		{"different album", "你看见那盏灯吗", song.Artist, "远方现场", 254.248, false},
		{"unknown album", "你看见那盏灯吗", song.Artist, "", 254.248, false},
		{"different duration", "你看见那盏灯吗", song.Artist, song.Album, 251, false},
		{"unknown duration", "你看见那盏灯吗", song.Artist, song.Album, 0, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			score := matchScore(song, tt.title, []string{tt.artist}, tt.album, tt.duration)
			if matched := !math.IsInf(score, 1); matched != tt.matches {
				t.Errorf("score = %v, want match = %v", score, tt.matches)
			}
		})
	}
	if exact, variant := matchScore(song, song.Title, []string{song.Artist}, song.Album, 255),
		matchScore(song, "你看见那盏灯吗", []string{song.Artist}, song.Album, 254); exact >= variant {
		t.Errorf("exact title scored %v, variant scored %v", exact, variant)
	}
}

func TestNetEaseLoadsLyricsForTitleVariant(t *testing.T) {
	song := Song{Title: "妳看见那盏灯吗 (国语)", Artist: "林海风", Album: "远方", Duration: 254}
	client := &http.Client{Transport: lyricTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Path {
		case "/api/search/get/web":
			body = `{"code":200,"result":{"songs":[
				{"id":1,"name":"你看见那盏灯吗","duration":236802,"album":{"name":"远方"},"artists":[{"name":"林海风"}]},
				{"id":2,"name":"你看见那盏灯吗","duration":254000,"album":{"name":"远方现场"},"artists":[{"name":"林海风"}]},
				{"id":3,"name":"你看见那盏灯吗","duration":254248,"album":{"name":"远方"},"artists":[{"name":"林海风"}]}
			]}}`
		case "/api/song/lyric/v1":
			if id := r.URL.Query().Get("id"); id != "3" {
				t.Fatalf("downloaded lyrics for track %s, want 3", id)
			}
			body = `{"code":200,"lrc":{"lyric":"[01:52.00]远处那盏灯亮着"}}`
		default:
			t.Fatalf("unexpected query: %s", r.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	lines := searchNetEase(t.Context(), client, song)
	if text, _ := lines.Current(112); text != "远处那盏灯亮着" {
		t.Errorf("lyrics at 1:52 = %q", text)
	}
}

func TestMatchScoreAndLoadOnlineTraditionalChineseToSimplified(t *testing.T) {
	song := Song{Title: "再見太難", Artist: "利得彙", Album: "再見太難", Duration: 288}
	if score := matchScore(song, "再见太难", []string{"利得汇"}, "再见太难", 288.48); math.IsInf(score, 1) || score > 1 {
		t.Fatalf("expected Traditional song to match Simplified candidate, got score %v", score)
	}

	var queries []string
	client := &http.Client{Transport: lyricTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Host {
		case "music.163.com":
			if r.URL.Path == "/api/search/get/web" {
				q := r.URL.Query().Get("s")
				queries = append(queries, q)
				if q == "再见太难 利得汇" {
					body := `{"code":200,"result":{"songs":[{"id":42,"name":"再见太难","duration":288480,"album":{"name":"再见太难"},"artists":[{"name":"利得汇"}]}]}}`
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"code":200,"result":{"songs":[]}}`))}, nil
			}
			if r.URL.Path == "/api/song/lyric/v1" {
				body := `{"code":200,"lrc":{"lyric":"[00:10.00]再见太难"}}`
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
			}
		}
		return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}

	lines := loadOnline(t.Context(), client, song)
	if text, _ := lines.Current(12); text != "再见太难" {
		t.Fatalf("expected Simplified fallback query to load lyrics, got %q (queries=%v)", text, queries)
	}
}

func TestSplitTitleArtistCandidates(t *testing.T) {
	candidates := splitTitleArtistCandidates(Song{Title: "周杰伦 - 晴天", Artist: "", Duration: 269})
	if len(candidates) != 2 {
		t.Fatalf("expected 2 candidates, got %+v", candidates)
	}
	if candidates[0].Artist != "周杰伦" || candidates[0].Title != "晴天" {
		t.Fatalf("primary candidate = %+v, want Artist=周杰伦 Title=晴天", candidates[0])
	}
	if candidates[1].Artist != "晴天" || candidates[1].Title != "周杰伦" {
		t.Fatalf("secondary candidate = %+v, want Artist=晴天 Title=周杰伦", candidates[1])
	}
	emDash := splitTitleArtistCandidates(Song{Title: "Aimer — Ref:rain"})
	if len(emDash) != 2 || emDash[0].Artist != "Aimer" || emDash[0].Title != "Ref:rain" {
		t.Fatalf("em-dash split = %+v", emDash)
	}
	if got := splitTitleArtistCandidates(Song{Title: "纯歌名无分隔符"}); len(got) != 0 {
		t.Fatalf("expected no candidates without separator, got %+v", got)
	}
}

func TestNetEaseMergesBilingualTranslationAndCacheDelete(t *testing.T) {
	song := Song{Title: "Lemon", Artist: "米津玄师", Duration: 255}
	client := &http.Client{Transport: lyricTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Path {
		case "/api/search/get/web":
			body = `{"code":200,"result":{"songs":[{"id":99,"name":"Lemon","duration":255000,"album":{"name":"Lemon"},"artists":[{"name":"米津玄师"}]}]}}`
		case "/api/song/lyric/v1":
			if r.URL.Query().Get("tv") == "" || r.URL.Query().Get("ytv") == "" {
				t.Fatalf("expected tv and ytv params to request translation lyrics, got %s", r.URL.RawQuery)
			}
			body = `{"code":200,"lrc":{"lyric":"[00:05.00]夢ならばどれほどよかったでしょう"},"tlyric":{"lyric":"[00:05.05]如果這是一場夢該有多好"}}`
		default:
			t.Fatalf("unexpected query: %s", r.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}

	lines := searchNetEase(t.Context(), client, song).Simplified()
	rows, idx, _ := lines.Surrounding(6)
	if rows[1] != "夢ならばどれほどよかったでしょう" {
		t.Fatalf("Japanese original line should be preserved, got %q", rows[1])
	}
	if tr := lines.TranslationAt(idx); tr != "如果这是一场梦该有多好" {
		t.Fatalf("translation should be merged and simplified, got %q", tr)
	}

	cache := NewCache(t.TempDir())
	if err := cache.Save(song, lines); err != nil {
		t.Fatal(err)
	}
	if size, err := cache.Size(); err != nil || size == 0 {
		t.Fatalf("expected non-empty cache, got size=%d err=%v", size, err)
	}
	if err := cache.Delete(song); err != nil {
		t.Fatal(err)
	}
	if size, err := cache.Size(); err != nil || size != 0 {
		t.Fatalf("expected cache to be empty after Delete, got size=%d err=%v", size, err)
	}
}

func TestMatchScoreNormalizesBracketSpacingAndSingleAlbumSuffix(t *testing.T) {
	song := Song{
		Title:    "无情画(愿为你放下万千的荣华)",
		Artist:   "王唯旖",
		Album:    "无情画(愿为你放下万千的荣华) - Single",
		Duration: 221,
	}
	// QQ Music returns a space before '(' and omits Apple Music's " - Single" suffix.
	if score := matchScore(song, "无情画 (愿为你放下万千的荣华)", []string{"王唯旖"}, "无情画 (愿为你放下万千的荣华)", 221); score != 0 {
		t.Fatalf("expected exact normalized match score 0, got %v", score)
	}
	// Kugou returns the base title on the identical release.
	if score := matchScore(song, "无情画", []string{"王唯旖"}, "无情画 (愿为你放下万千的荣华)", 221); math.IsInf(score, 1) {
		t.Fatalf("expected subtitle-stripped base title on same release to match, got +Inf")
	}
	// Edition tags like Live / Instrumental must still be rejected.
	if score := matchScore(song, "无情画 (Live)", []string{"王唯旖"}, "无情画 (愿为你放下万千的荣华)", 221); !math.IsInf(score, 1) {
		t.Fatalf("expected Live edition to be rejected, got %v", score)
	}
	if score := matchScore(song, "无情画 (伴奏)", []string{"王唯旖"}, "无情画 (愿为你放下万千的荣华)", 221); !math.IsInf(score, 1) {
		t.Fatalf("expected instrumental edition to be rejected, got %v", score)
	}
}

func TestMatchScoreAllowsDescriptiveSubtitleAcrossDifferentAlbumFormatting(t *testing.T) {
	song := Song{
		Title:    "爱殇 (电视剧《东宫》插曲)",
		Artist:   "小时姑娘",
		Album:    "爱殇 (电视剧《东宫》插曲) - Single",
		Duration: 304,
	}
	if score := matchScore(song, "爱殇", []string{"小时姑娘"}, "爱殇《东宫》电视剧插曲", 304); math.IsInf(score, 1) {
		t.Fatalf("expected descriptive OST subtitle to match base title with same artist and duration, got +Inf")
	}
	if score := matchScore(song, "爱殇", []string{"小时姑娘"}, "小时姑娘-爱殇", 197); !math.IsInf(score, 1) {
		t.Fatalf("expected different duration cut to be rejected, got %v", score)
	}
}

func TestNetEaseFallsBackToSecondMatchingCandidateWhenFirstHasEmptyLyrics(t *testing.T) {
	song := Song{
		Title:    "爱殇 (电视剧《东宫》插曲)",
		Artist:   "小时姑娘",
		Album:    "爱殇 (电视剧《东宫》插曲) - Single",
		Duration: 304,
	}
	client := &http.Client{Transport: lyricTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Path {
		case "/api/search/get/web":
			body = `{"code":200,"result":{"songs":[
				{"id":1332153723,"name":"爱殇 (电视剧《东宫》插曲)","duration":304175,"album":{"name":"爱殇"},"artists":[{"name":"小时姑娘"}]},
				{"id":28315295,"name":"爱殇","duration":303000,"album":{"name":"爱殇"},"artists":[{"name":"小时姑娘"}]}
			]}}`
		case "/api/song/lyric/v1":
			if r.URL.Query().Get("id") == "1332153723" {
				body = `{"code":200,"lrc":{"lyric":""}}`
			} else {
				body = `{"code":200,"lrc":{"lyric":"[00:15.00]暮色起看天边斜阳"}}`
			}
		default:
			t.Fatalf("unexpected query: %s", r.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}

	lines := searchNetEase(t.Context(), client, song)
	if text, _ := lines.Current(16); text != "暮色起看天边斜阳" {
		t.Fatalf("expected fallback to second candidate lyrics, got %q", text)
	}
}
