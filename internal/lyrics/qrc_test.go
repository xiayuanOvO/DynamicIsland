package lyrics

import (
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
)

func TestQRCDecryptAndParseWordTimings(t *testing.T) {
	xmlPayload := `<?xml version="1.0" encoding="utf-8"?><QrcInfos><LyricInfo LyricCount="1"><Lyric_1 LyricType="1" LyricContent="[1000,2000]窗(1000,500)外(1500,500)风(2000,1000)&#10;[4000,1500]夜(4000,750)色(4750,750)"/></LyricInfo></QrcInfos>`
	encrypted, err := encryptQRCForTest(xmlPayload)
	if err != nil {
		t.Fatalf("encryptQRCForTest: %v", err)
	}
	decrypted, err := decryptQRC(encrypted)
	if err != nil {
		t.Fatalf("decryptQRC: %v", err)
	}
	if decrypted != xmlPayload {
		t.Fatalf("decrypted mismatch:\ngot:  %q\nwant: %q", decrypted, xmlPayload)
	}

	lrc := decodeQQLyric(encrypted)
	lines := Parse(lrc)
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2: %+v", len(lines), lines)
	}
	if !lines.HasWords() {
		t.Fatal("expected word-level timestamps from QRC")
	}
	if lines[0].Text != "窗外风" || len(lines[0].Words) != 3 {
		t.Fatalf("line 0 = %+v", lines[0])
	}
	if lines[0].Words[0] != (Word{Text: "窗", Start: 1.0, End: 1.5}) ||
		lines[0].Words[1] != (Word{Text: "外", Start: 1.5, End: 2.0}) ||
		lines[0].Words[2] != (Word{Text: "风", Start: 2.0, End: 3.0}) {
		t.Fatalf("unexpected words on line 0: %+v", lines[0].Words)
	}
	if lines[0].End != 3.0 {
		t.Fatalf("line 0 End = %v, want 3.0", lines[0].End)
	}
}

func TestQRCRejectsMalformedCiphertext(t *testing.T) {
	for _, bad := range []string{"", "abc", "zz", "0000000000000000", strings.Repeat("0", maxQRCInputBytes+2)} {
		if _, err := decryptQRC(bad); err == nil {
			t.Errorf("decryptQRC(%q...) unexpectedly succeeded", bad[:min(len(bad), 16)])
		}
	}
}

func TestQRCUnescapedQuotesRecovery(t *testing.T) {
	content := "[1000,1000]first \"word\"(1000,1000)\n[2000,1000]final(2000,1000)"
	xmlPayload := `<?xml version="1.0"?><QrcInfos><LyricInfo LyricCount="1"><Lyric_1 LyricType="1" LyricContent="` + content + `"/></LyricInfo></QrcInfos>`
	lrc := decodeQQLyric(xmlPayload)
	lines := Parse(lrc)
	if len(lines) != 2 || lines[0].Text != `first "word"` || lines[1].Text != "final" {
		t.Fatalf("recovered lines = %+v", lines)
	}
}

func TestParseEnhancedLRCAndSimplifiedWords(t *testing.T) {
	raw := "[offset:500]\n[00:01.000]<00:01.000>風<00:01.400>吹<00:01.800>過<00:02.200>"
	lines := Parse(raw).Simplified()
	if len(lines) != 1 || lines[0].Text != "风吹过" {
		t.Fatalf("parsed lines = %+v", lines)
	}
	if len(lines[0].Words) != 3 {
		t.Fatalf("expected 3 words, got %+v", lines[0].Words)
	}
	if lines[0].Words[0].Text != "风" || lines[0].Words[2].Text != "过" {
		t.Fatalf("words were not simplified: %+v", lines[0].Words)
	}
	if math.Abs(lines[0].At-1.5) > 1e-6 || math.Abs(lines[0].Words[0].Start-1.5) > 1e-6 || math.Abs(lines[0].Words[2].End-2.7) > 1e-6 {
		t.Fatalf("offset not applied to words: %+v", lines[0])
	}
}

func TestLoadOnlinePrefersQQWordTimedLyricsOverLineSynced(t *testing.T) {
	song := Song{Title: "晴天", Artist: "周杰伦", Album: "叶惠美", Duration: 269}
	qrcXML := `<?xml version="1.0"?><QrcInfos><LyricInfo LyricCount="1"><Lyric_1 LyricType="1" LyricContent="[1000,2000]故(1000,500)事(1500,500)的(2000,500)小(2500,500)"/></LyricInfo></QrcInfos>`
	encrypted, err := encryptQRCForTest(qrcXML)
	if err != nil {
		t.Fatal(err)
	}

	client := &http.Client{Transport: lyricTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Host {
		case "lrclib.net":
			body = `[{"trackName":"晴天","artistName":"周杰伦","albumName":"叶惠美","duration":269,"syncedLyrics":"[00:01.00]故事的小"}]`
		case "music.163.com":
			if r.URL.Path == "/api/search/get/web" {
				body = `{"code":200,"result":{"songs":[{"id":186016,"name":"晴天","duration":269000,"album":{"name":"叶惠美"},"artists":[{"name":"周杰伦"}]}]}}`
			} else {
				body = `{"code":200,"lrc":{"lyric":"[00:01.00]故事的小"}}`
			}
		case "u.y.qq.com":
			if r.URL.Path == "/cgi-bin/musics.fcg" {
				if r.URL.Query().Get("sign") == "" {
					t.Fatal("expected zzc sign on QQ search request")
				}
				body = `{"code":0,"music.search.SearchCgiService":{"code":0,"data":{"body":{"song":{"list":[{"songid":97773,"songmid":"0039MnYb0qxYhV","songname":"晴天","interval":269,"albumname":"叶惠美","singer":[{"name":"周杰伦"}]}]}}}}}`
			} else {
				body = `{"code":0,"req":{"code":0,"data":{"lyric":"` + encrypted + `","trans":""}}}`
			}
		default:
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}

	got := loadOnline(t.Context(), client, song)
	if len(got) != 1 || !got.HasWords() || len(got[0].Words) != 4 {
		t.Fatalf("expected QQ word-timed lyrics to win, got %+v", got)
	}
}

func TestChooseBestOnlineRespectsAccuracyOverWords(t *testing.T) {
	accurateLine := scoredLyrics{
		lines:    Lines{{At: 1, Text: "正确版本"}},
		score:    0.1,
		priority: providerPriorityNetEase,
	}
	driftedWord := scoredLyrics{
		lines:    Lines{{At: 1, Text: "偏差版本", Words: []Word{{Text: "偏差版本", Start: 1, End: 2}}}},
		score:    4.5,
		priority: providerPriorityQQ,
	}
	got := chooseBestOnline([]scoredLyrics{driftedWord, accurateLine})
	if len(got) != 1 || got[0].Text != "正确版本" {
		t.Fatalf("expected more accurate match to win when score gap > 3, got %+v", got)
	}
}
