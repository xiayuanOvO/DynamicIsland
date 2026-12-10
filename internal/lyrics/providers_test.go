package lyrics

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
)

type lyricTransport func(*http.Request) (*http.Response, error)

func (f lyricTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFindNetEaseTrackReturnsDurationForMatchingMix(t *testing.T) {
	song := Song{Title: "夜行列车 (舞曲版)", Artist: "林海风"}
	client := &http.Client{Transport: lyricTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/api/search/get/web" || r.URL.Query().Get("s") != song.Title+" "+song.Artist {
			t.Fatalf("unexpected search request: %s", r.URL)
		}
		body := `{"code":200,"result":{"songs":[
			{"id":1,"name":"夜行列车 (加长舞曲版)","duration":473125,"artists":[{"name":"林海风"}]},
			{"id":2,"name":"夜行列车 (舞曲版)","duration":210000,"artists":[{"name":"李沐"}]},
			{"id":3,"name":"夜行列车 (舞曲版)","duration":378461,"artists":[{"name":"林海风"},{"name":"李沐"}]}
		]}}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	if id, duration := findNetEaseTrack(t.Context(), client, song); id != 3 || duration != 378.461 {
		t.Errorf("got recording %d with duration %v, want recording 3 with duration 378.461", id, duration)
	}
}

func TestOnlinePrefersWordsDespiteArtistSpacing(t *testing.T) {
	video := Song{Title: "【Hi-Res·无损】G.E.M. 邓紫棋《倒数》歌词纯享版", Duration: 230}
	song := splitTitleArtistCandidates(video)[0]
	qrc, err := encryptQRCForTest(`<QrcInfos><LyricInfo LyricCount="1"><Lyric_1 LyricType="1" LyricContent="[1000,2000]倒(1000,500)数(1500,500)"/></LyricInfo></QrcInfos>`)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: lyricTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Path {
		case "/cgi-bin/musics.fcg":
			body = `{"code":0,"req":{"data":{"body":{"song":{"list":[{"songid":1,"songname":"倒数","interval":229,"singer":[{"name":"G.E.M.邓紫棋"}]}]}}}}}`
		case "/cgi-bin/musicu.fcg":
			body = `{"code":0,"req":{"data":{"lyric":"` + qrc + `"}}}`
		case "/api/search":
			body = `[{"trackName":"倒数","artistName":"G.E.M. 邓紫棋","duration":229,"syncedLyrics":"[00:01.00]倒数"}]`
		default:
			return &http.Response{StatusCode: http.StatusNotFound, Body: http.NoBody}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	if got := loadOnline(t.Context(), client, song); !got.HasWords() {
		t.Fatalf("expected word timing from QQ, got %+v", got)
	}
	if artistNamesMatch("A B", "AB") {
		t.Fatal("spaces within Latin names must remain significant")
	}
}

func TestAutomaticSearchReachesFourthWordTimedRecording(t *testing.T) {
	song := Song{Title: "晴天", Artist: "周杰伦", Duration: 269}
	var ids []string
	client := &http.Client{Transport: lyricTransport(func(r *http.Request) (*http.Response, error) {
		id := r.URL.Query().Get("id")
		var body string
		switch id {
		case "":
			body = `{"code":200,"result":{"songs":[
				{"id":1,"name":"晴天","duration":269000,"artists":[{"name":"周杰伦"}]},
				{"id":2,"name":"晴天","duration":269000,"artists":[{"name":"周杰伦"}]},
				{"id":3,"name":"晴天","duration":269000,"artists":[{"name":"周杰伦"}]},
				{"id":4,"name":"晴天","duration":270000,"artists":[{"name":"周杰伦"}]},
				{"id":5,"name":"晴天","duration":271000,"artists":[{"name":"周杰伦"}]}
			]}}`
		case "4":
			body = `{"code":200,"yrc":{"lyric":"[1000,1500](1000,500,0)晴(1500,1000,0)天"}}`
		default:
			body = `{"code":200,"lrc":{"lyric":"[00:01.00]晴天"}}`
		}
		if id != "" {
			ids = append(ids, id)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	got := searchNetEase(t.Context(), client, song)
	if !got.HasWords() || !slices.Equal(ids, []string{"1", "2", "3", "4"}) {
		t.Fatalf("downloads %v, got %+v", ids, got)
	}
}

func TestChooseBestOnlineProviderOrder(t *testing.T) {
	plain := func(provider int, name string, score float64) scoredLyrics {
		return scoredLyrics{lines: Lines{{Text: name}}, priority: provider, score: score}
	}
	timed := func(c scoredLyrics) scoredLyrics {
		c.lines = Lines{{Text: c.lines[0].Text, Words: []Word{{Text: c.lines[0].Text, End: 1}}}}
		return c
	}
	qq := plain(providerPriorityQQ, "QQ", 4.5)
	netease := plain(providerPriorityNetEase, "NetEase", 0.1)
	kugou := plain(providerPriorityKugou, "Kugou", 0)
	lrclib := plain(providerPriorityLRCLIB, "LRCLIB", 0)
	for _, tc := range []struct {
		name       string
		candidates []scoredLyrics
		want       scoredLyrics
	}{
		{"QQ words despite score gap", []scoredLyrics{timed(kugou), timed(netease), timed(qq)}, timed(qq)},
		{"QQ words over closer plain match", []scoredLyrics{timed(qq), netease}, timed(qq)},
		{"NetEase words", []scoredLyrics{qq, timed(kugou), timed(netease)}, timed(netease)},
		{"Kugou words", []scoredLyrics{qq, netease, timed(kugou)}, timed(kugou)},
		{"QQ plain", []scoredLyrics{lrclib, kugou, netease, qq}, qq},
		{"NetEase plain", []scoredLyrics{{}, kugou, netease}, netease},
		{"Kugou plain", []scoredLyrics{lrclib, kugou}, kugou},
		{"LRCLIB only as fallback", []scoredLyrics{timed(lrclib), qq}, qq},
		{"LRCLIB fallback", []scoredLyrics{{}, lrclib}, lrclib},
		{"no lyrics", []scoredLyrics{{}}, scoredLyrics{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := chooseBestOnline(tc.candidates); !slices.EqualFunc(got, tc.want.lines, Line.Equal) {
				t.Fatalf("got %+v, want %+v", got, tc.want.lines)
			}
		})
	}
}

func TestLoadOnlineFallsBackToKugou(t *testing.T) {
	song := Song{Title: "月光列车 (女声版)", Artist: "林海风", Duration: 226}
	for _, test := range []struct {
		name, candidates string
		want             Lines
	}{
		{
			name:       "matching recording",
			candidates: `,{"id":"42","accesskey":"test-key","song":"月光列车 (女声版)","singer":"林海风","duration":226536}`,
			want:       Lines{{At: 12.5, Text: "夜里开来一辆列车"}},
		},
		{name: "only different recordings"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var mu sync.Mutex
			var calls []string
			client := &http.Client{Transport: lyricTransport(func(r *http.Request) (*http.Response, error) {
				mu.Lock()
				calls = append(calls, r.URL.Host)
				mu.Unlock()
				params := r.URL.Query()
				var body string
				switch r.URL.Host {
				case "lrclib.net":
					body = `[]`
				case "music.163.com":
					body = `{"code":200}`
				case "u.y.qq.com":
					body = `{"code":0,"req":{"code":0}}`
				case "mobiles.kugou.com":
					if r.URL.Path != "/api/v3/search/song" || params.Get("keyword") != song.Title+" "+song.Artist {
						t.Fatalf("unexpected search request: %s", r.URL)
					}
					body = `{"status":1,"data":{"info":[
						{"hash":"wrong-title","album_audio_id":1,"songname":"月光列车","singername":"林海风","duration":226},
						{"hash":"wrong-duration","album_audio_id":2,"songname":"月光列车 (女声版)","singername":"林海风","duration":245},
						{"hash":"matching-hash","album_audio_id":3,"songname":"月光列车 (女声版)","singername":"林海风","duration":226}
					]}}`
				case "krcs.kugou.com":
					if r.URL.Path != "/search" || params.Get("hash") != "matching-hash" || params.Get("album_audio_id") != "3" {
						t.Fatalf("unexpected candidate request: %s", r.URL)
					}
					body = `{"status":200,"candidates":[
						{"id":"40","accesskey":"test-key","song":"月光列车","singer":"林海风","duration":226000},
						{"id":"41","accesskey":"test-key","song":"月光列车 (女声版)","singer":"林海风","duration":245000}` + test.candidates + `]}`
				case "lyrics.kugou.com":
					if r.URL.Path != "/download" || params.Get("id") != "42" || params.Get("accesskey") != "test-key" || params.Get("fmt") != "krc" {
						t.Fatalf("unexpected download request: %s", r.URL)
					}
					body = `{"status":200,"content":"` + base64.StdEncoding.EncodeToString([]byte("[00:12.50]夜里开来一辆列车")) + `"}`
				default:
					t.Fatalf("unexpected request: %s", r.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}

			if got := loadOnline(t.Context(), client, song); !slices.EqualFunc(got, test.want, Line.Equal) {
				t.Errorf("lyrics = %+v, want %+v", got, test.want)
			}
			wantCalls := []string{"lrclib.net", "music.163.com", "u.y.qq.com", "mobiles.kugou.com", "krcs.kugou.com"}
			if len(test.want) > 0 {
				wantCalls = append(wantCalls, "lyrics.kugou.com")
			}
			slices.Sort(calls)
			slices.Sort(wantCalls)
			if !slices.Equal(calls, wantCalls) {
				t.Errorf("called %v, want %v", calls, wantCalls)
			}
		})
	}
}

func TestProviderLooksPastPlainLyrics(t *testing.T) {
	song := Song{Title: "Song", Artist: "Artist", Duration: 180}
	krc := encryptKRCForTest(t, "[1000,1500]<0,500,0>One<500,1000,0>more\n")
	for _, provider := range []string{"NetEase", "Kugou"} {
		t.Run(provider, func(t *testing.T) {
			var ids []string
			client := &http.Client{Transport: lyricTransport(func(r *http.Request) (*http.Response, error) {
				id := r.URL.Query().Get("id")
				var body string
				switch r.URL.Path {
				case "/api/search/get/web":
					body = `{"code":200,"result":{"songs":[{"id":2,"name":"Song","duration":181000,"artists":[{"name":"Artist"}]},{"id":1,"name":"Song","duration":180000,"artists":[{"name":"Artist"}]},{"id":3,"name":"Song","duration":182000,"artists":[{"name":"Artist"}]}]}}`
				case "/api/song/lyric/v1":
					ids = append(ids, id)
					body = `{"code":200,"lrc":{"lyric":"[00:01.00]Onemore"}}`
					if id == "2" {
						body = `{"code":200,"yrc":{"lyric":"[1000,1500](1000,500,0)One(1500,1000,0)more"}}`
					}
				case "/api/v3/search/song":
					body = `{"status":1,"data":{"info":[{"hash":"first","songname":"Song","singername":"Artist","duration":180}]}}`
				case "/search":
					body = `{"status":200,"candidates":[{"id":"2","accesskey":"k","song":"Song","singer":"Artist","duration":181000},{"id":"1","accesskey":"k","song":"Song","singer":"Artist","duration":180000}]}`
				case "/download":
					ids = append(ids, id)
					data := base64.StdEncoding.EncodeToString([]byte("[00:01.00]Onemore"))
					if id == "2" {
						data = krc
					}
					body = `{"status":200,"content":"` + data + `"}`
				default:
					t.Fatalf("unexpected request: %s", r.URL)
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			search := searchNetEaseScored
			if provider == "Kugou" {
				search = searchKugouScored
			}
			got := search(t.Context(), client, song)
			if !got.lines.HasWords() || !slices.Equal(ids, []string{"1", "2"}) {
				t.Fatalf("downloads %v, got %+v", ids, got)
			}
		})
	}
}

func TestOnlineTranslationFallbackOrder(t *testing.T) {
	qq := Lines{{At: 1, Text: "First"}, {At: 2, Text: "Second"}}
	netease := Lines{{At: 1, Text: "First", Translation: "第一句"}}
	kugou := Lines{{At: 1, Text: "First", Translation: "另一个译文"}, {At: 2, Text: "Second", Translation: "第二句"}}
	got := chooseBestOnline([]scoredLyrics{
		{lines: qq, priority: providerPriorityQQ},
		{lines: netease, priority: providerPriorityNetEase},
		{lines: kugou, priority: providerPriorityKugou},
	})
	if got.TranslationAt(0) != "第一句" || got.TranslationAt(1) != "第二句" || qq.HasTranslation() {
		t.Fatalf("unexpected translation fallback: %+v", got)
	}
}

func TestNetEaseKeepsPlainLyricsAfterTimeout(t *testing.T) {
	client := &http.Client{Transport: lyricTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Query().Get("id") {
		case "":
			body = `{"code":200,"result":{"songs":[{"id":1,"name":"Song","duration":180000,"artists":[{"name":"Artist"}]},{"id":2,"name":"Song","duration":181000,"artists":[{"name":"Artist"}]}]}}`
		case "1":
			body = `{"code":200,"lrc":{"lyric":"[00:01.00]Keep me"}}`
		case "2":
			return nil, context.DeadlineExceeded
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	got := searchNetEase(t.Context(), client, Song{Title: "Song", Artist: "Artist", Duration: 180})
	if len(got) != 1 || got[0].Text != "Keep me" {
		t.Fatalf("lost plain lyrics after timeout: %+v", got)
	}
}
