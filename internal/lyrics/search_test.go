package lyrics

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestDefaultSearchQuerySplitsTitleWithoutArtist(t *testing.T) {
	title, artist := DefaultSearchQuery(Song{Title: "周杰伦 - 晴天"})
	if title != "晴天" || artist != "周杰伦" {
		t.Fatalf("got title=%q artist=%q, want 晴天 / 周杰伦", title, artist)
	}
	title, artist = DefaultSearchQuery(Song{Title: "爱殇 (电视剧《东宫》插曲)", Artist: "小时姑娘"})
	if title != "爱殇 (电视剧《东宫》插曲)" || artist != "小时姑娘" {
		t.Fatalf("got title=%q artist=%q", title, artist)
	}
}

func TestSearchCandidatesAndFetchByProvider(t *testing.T) {
	qrcXML := `<?xml version="1.0"?><QrcInfos><LyricInfo LyricCount="1"><Lyric_1 LyricType="1" LyricContent="[1000,2000]故(1000,500)事(1500,500)"/></LyricInfo></QrcInfos>`
	encrypted, err := encryptQRCForTest(qrcXML)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: lyricTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Host {
		case "u.y.qq.com":
			if r.URL.Path == "/cgi-bin/musics.fcg" {
				body = `{"code":0,"music.search.SearchCgiService":{"code":0,"data":{"body":{"song":{"list":[{"songid":97773,"songmid":"0039MnYb0qxYhV","songname":"晴天","interval":269,"albumname":"叶惠美","singer":[{"name":"周杰伦"}]}]}}}}}`
			} else {
				body = `{"code":0,"req":{"code":0,"data":{"lyric":"` + encrypted + `","trans":""}}}`
			}
		case "music.163.com":
			if r.URL.Path == "/api/search/get/web" {
				body = `{"code":200,"result":{"songs":[{"id":186016,"name":"晴天","duration":269000,"album":{"name":"叶惠美"},"artists":[{"name":"周杰伦"}]}]}}`
			} else {
				body = `{"code":200,"lrc":{"lyric":"[00:01.00]故事的小黄花"}}`
			}
		case "lrclib.net":
			body = `[{"id":7,"trackName":"晴天","artistName":"周杰伦","albumName":"叶惠美","duration":269,"syncedLyrics":"[00:01.00]故事"}]`
		default:
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}

	all := searchCandidatesWithClient(t.Context(), client, ProviderAll, "晴天", "周杰伦")
	if len(all) != 3 {
		t.Fatalf("expected 3 interleaved candidates, got %d: %+v", len(all), all)
	}
	if all[0].Provider != ProviderQQ || all[1].Provider != ProviderNetEase || all[2].Provider != ProviderLRCLIB {
		t.Fatalf("unexpected provider order: %+v", all)
	}

	qqLines := fetchCandidateWithClient(t.Context(), client, all[0])
	if len(qqLines) != 1 || !qqLines.HasWords() {
		t.Fatalf("expected word-timed QQ lyrics, got %+v", qqLines)
	}
	wyLines := fetchCandidateWithClient(t.Context(), client, all[1])
	if text, _ := wyLines.Current(2); text != "故事的小黄花" {
		t.Fatalf("unexpected NetEase fetched lyrics: %+v", wyLines)
	}
	lrcLines := fetchCandidateWithClient(t.Context(), client, all[2])
	if text, _ := lrcLines.Current(2); text != "故事" {
		t.Fatalf("unexpected LRCLIB fetched lyrics: %+v", lrcLines)
	}
}
