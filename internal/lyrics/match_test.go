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

func TestLoadOnlinePreservesTraditionalQueryAndMatchesSimplifiedCredits(t *testing.T) {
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
				if q == "再見太難 利得彙" {
					body := `{"code":200,"result":{"songs":[{"id":42,"name":"再见太难","duration":288480,"album":{"name":"再见太难"},"artists":[{"name":"利得汇"}]}]}}`
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"code":200,"result":{"songs":[]}}`))}, nil
			}
			if r.URL.Path == "/api/song/lyric/v1" {
				body := `{"code":200,"lrc":{"lyric":"[00:10.00]再見太難"}}`
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
			}
		}
		return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}

	lines := loadOnline(t.Context(), client, song)
	if text, _ := lines.Current(12); text != "再見太難" || len(queries) != 1 {
		t.Fatalf("expected original query and lyrics, got %q (queries=%v)", text, queries)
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

func TestVideoHashtagsMatchRecording(t *testing.T) {
	for _, title := range []string{
		"人生像一场无本的戏 没有人可以知道结局.#谢谢一辈子 #成龙 #戴上耳机 #音乐分享_哔哩哔哩_bilibili",
		"音乐分享 - ＃成龍 ＃无损 ＃谢谢一辈子",
		"#音乐分享#谢谢一辈子#成龙_哔哩哔哩_bilibili",
	} {
		song := Song{Title: title, Duration: 289}
		queries := splitTitleArtistCandidates(song)
		if len(queries) != 1 || queries[0] != song {
			t.Fatalf("expected a single search with the original title, got %+v", queries)
		}
		results := []SearchResult{
			{Title: "谢谢一辈子", Artist: "高高在这呢", Duration: 292},
			{Title: "谢谢一辈子", Artist: "成龙", Duration: 44},
			{Title: "谢谢一辈子", Artist: "成龙", Duration: 0},
			{Title: "谢谢一辈子 (Live)", Artist: "成龙", Duration: 289},
			{Title: "一辈子", Artist: "成龙", Duration: 289},
			{Title: "谢谢一辈子", Artist: "成龙", Duration: 292},
		}
		got := rankTracks(queries[0], results)
		if len(got) != 1 || got[0].Artist != "成龙" || got[0].Title != "谢谢一辈子" || got[0].Duration != 292 {
			t.Fatalf("%q: matched %+v", title, got)
		}
	}
	for _, title := range []string{"#谢谢一辈子 #音乐分享", "#成龙 #音乐分享", "#谢谢一辈子 #成龙 #翻唱"} {
		score := matchScore(Song{Title: title, Duration: 289}, "谢谢一辈子", []string{"成龙"}, "", 292)
		if !math.IsInf(score, 1) {
			t.Errorf("%q: unexpected original recording match", title)
		}
	}
}

func TestVideoTitleLyricMatch(t *testing.T) {
	for _, song := range []Song{
		{Title: "【Hi-Res·无损】成龙《谢谢一辈子》 - “人生像一场无本的戏”", Duration: 292},
		{Title: "【Hi-Res·无损】 成龙 《谢谢一辈子》“人生像一场无本的戏”", Artist: "音乐频道", Duration: 292},
		{Title: "成龙《谢谢一辈子》", Duration: 292},
		{Title: "[4K]【无损】成龙 - 《谢谢一辈子》｜动态字幕 • 高清音质", Duration: 292},
	} {
		candidates := splitTitleArtistCandidates(song)
		if len(candidates) == 0 || candidates[0] != (Song{Title: "谢谢一辈子", Artist: "成龙", Duration: 292}) {
			t.Fatalf("%q: unexpected candidates %+v", song.Title, candidates)
		}
		if score := matchScore(candidates[0], "谢谢一辈子", []string{"成龙"}, "谢谢一辈子", 292); score != 0 {
			t.Errorf("%q: match score = %v", song.Title, score)
		}
		if title, artist := DefaultSearchQuery(song); title != "谢谢一辈子" || artist != "成龙" {
			t.Errorf("%q: search query = %q / %q", song.Title, title, artist)
		}
	}
}

func TestMatchMixedScriptMetadata(t *testing.T) {
	song := Song{Artist: "Ｇ.Ｅ.Ｍ. 邓紫棋 feat. 周杰倫", Title: "倒 数！", Duration: 230}
	for _, tt := range []struct {
		title, artist string
		match         bool
	}{
		{"倒数", "周杰伦 / GEM邓紫棋", true},
		{"倒数", "鄧紫棋、周杰伦", true},
		{"倒数", "周杰伦", false},
		{"倒数", "邓紫棋、周杰伦乐队", false},
		{"倒数 (Remix)", "周杰伦 / GEM邓紫棋", false},
	} {
		score := matchScore(song, tt.title, []string{tt.artist}, "", 229)
		if matched := !math.IsInf(score, 1); matched != tt.match {
			t.Errorf("%+v: score %v", tt, score)
		}
	}
}

func TestMatchArtistAliases(t *testing.T) {
	video := Song{Title: "【𝐇𝐢-𝐑𝐞𝐬·无损】Dizzy Dizzo《雨过后的风景》歌词纯享版 - “歌词摘录”", Duration: 244}
	song := splitTitleArtistCandidates(video)[0]
	for _, tt := range []struct {
		title, artist string
		duration      float64
		match         bool
	}{
		{"雨过后的风景", "Dizzy Dizzo (蔡诗芸)", 243, true},
		{"雨过后的风景", "蔡詩芸（Dizzy Dizzo）", 243.133, true},
		{"雨过后的风景", "Dizzy Dizzo (蔡诗芸)", 188, false},
		{"雨过后的风景", "Dizzy Dizzo Band (乐队)", 243, false},
		{"雨过后的风景", "乐乐仔", 243, false},
		{"雨过后的风景 (DJ Celes版)", "Dizzy Dizzo (蔡诗芸)", 243, false},
	} {
		score := matchScore(song, tt.title, []string{tt.artist}, "黑色彩虹", tt.duration)
		if matched := !math.IsInf(score, 1); matched != tt.match {
			t.Errorf("%+v: score %v", tt, score)
		}
	}
	song.Artist = "蔡诗芸"
	if math.IsInf(matchScore(song, song.Title, []string{"Dizzy Dizzo (蔡詩芸)"}, "", 243), 1) {
		t.Error("expected the Chinese alias to match")
	}
}

func TestMatchVideoDuetCredits(t *testing.T) {
	video := Song{Title: "【𝐇𝐢-𝐑𝐞𝐬·无损】邓福如 AFÜ x 费聿锋《一点点喜欢》歌词纯享版 - “歌词摘录”", Duration: 193}
	song := splitTitleArtistCandidates(video)[0]
	for _, tt := range []struct {
		artists []string
		match   bool
	}{
		{[]string{"邓福如 AFÜ", "费聿锋"}, true},
		{[]string{"费聿锋 / 邓福如 AFÜ"}, true},
		{[]string{"邓福如 AFÜ、费聿锋"}, true},
		{[]string{"费聿锋（Suffa）", "邓福如 AFÜ"}, true},
		{[]string{"邓福如 AFÜ"}, false},
		{[]string{"邓福如 AFÜ", "其他歌手"}, false},
	} {
		score := matchScore(song, "一点点喜欢", tt.artists, "原来如此", 192)
		if matched := !math.IsInf(score, 1); matched != tt.match {
			t.Errorf("artists %v: score %v, want match %v", tt.artists, score, tt.match)
		}
	}
}

func TestLyricsOnlyVideoTitle(t *testing.T) {
	song := Song{Title: "【𝐇𝐢-𝐑𝐞𝐬·无损】孙燕姿《我不难过》歌词纯享版 - “歌词摘录”", Duration: 322}
	want := Song{Title: "我不难过", Artist: "孙燕姿", Duration: 322}
	if got := splitTitleArtistCandidates(song); len(got) != 1 || got[0] != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestVideoTitleKeepsAmbiguousMetadata(t *testing.T) {
	for _, title := range []string{"成龙《谢谢一辈子》 (Live)", "【现场】成龙《谢谢一辈子》", "成龙《甲》《乙》", "成龙《  》", "爱殇 (电视剧《东宫》插曲)"} {
		song := Song{Title: title, Artist: "原歌手"}
		if got := splitTitleArtistCandidates(song); len(got) != 1 || got[0] != song {
			t.Errorf("%q: unexpected candidates %+v", title, got)
		}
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

	lines := searchNetEase(t.Context(), client, song)
	rows, idx, _ := lines.Surrounding(6)
	if rows[1] != "夢ならばどれほどよかったでしょう" {
		t.Fatalf("Japanese original line should be preserved, got %q", rows[1])
	}
	if tr := lines.TranslationAt(idx); tr != "如果這是一場夢該有多好" {
		t.Fatalf("translation should retain its original script, got %q", tr)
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
