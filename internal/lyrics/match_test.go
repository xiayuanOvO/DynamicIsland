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
		case "/api/song/lyric":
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
			if r.URL.Path == "/api/song/lyric" {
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
