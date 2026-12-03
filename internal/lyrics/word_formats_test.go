package lyrics

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"
)

func encryptKRCForTest(t *testing.T, text string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	if _, err := zw.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	compressed := buf.Bytes()
	out := make([]byte, 4+len(compressed))
	copy(out[:4], "krc1")
	for i, b := range compressed {
		out[4+i] = b ^ krcKey[i%len(krcKey)]
	}
	return base64.StdEncoding.EncodeToString(out)
}

func TestParseYRCWordTimingAndTrimming(t *testing.T) {
	raw := `{"t":0,"c":[{"tx":"作词: "},{"tx":"方文山"}]}
[59610,1950](59610,450,0)In (60060,420,0)my (60480,900,0)dreams(61380,180,0) 
[61560,1890](61560,240,0)故(61800,570,0)事`
	lines := parseYRC(raw)
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d: %+v", len(lines), lines)
	}
	if lines[0].Text != "In my dreams" || !lines.HasWords() {
		t.Fatalf("unexpected first YRC line: %+v", lines[0])
	}
	if len(lines[0].Words) != 3 || lines[0].Words[0].Text != "In " || lines[0].Words[2].Text != "dreams" {
		t.Fatalf("unexpected words in first YRC line: %+v", lines[0].Words)
	}
	if lines[1].Text != "故事" || len(lines[1].Words) != 2 {
		t.Fatalf("unexpected second YRC line: %+v", lines[1])
	}
}

func TestDecryptAndParseKRCWithTranslation(t *testing.T) {
	langJSON := `{"content":[{"type":1,"lyricContent":[["故事的小黄花译文"]]}]}`
	krcText := "[ti:晴天]\n[offset:0]\n[language:" + base64.StdEncoding.EncodeToString([]byte(langJSON)) + "]\n" +
		"[1000,2000]<0,500,0>故<500,500,0>事<1000,1000,0>里\n"
	encoded := encryptKRCForTest(t, krcText)
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	decrypted, err := decryptKRC(raw)
	if err != nil {
		t.Fatalf("decryptKRC failed: %v", err)
	}
	lines := parseKRC(decrypted)
	if len(lines) != 1 || !lines.HasWords() {
		t.Fatalf("expected 1 word-timed KRC line, got %+v", lines)
	}
	if lines[0].Text != "故事里" || lines[0].Translation != "故事的小黄花译文" {
		t.Fatalf("unexpected KRC line text/translation: %+v", lines[0])
	}
	if len(lines[0].Words) != 3 || lines[0].Words[0].Start != 1.0 || lines[0].Words[2].End != 3.0 {
		t.Fatalf("unexpected KRC word timings: %+v", lines[0].Words)
	}
}

func TestFetchNetEaseYRCAndKugouKRC(t *testing.T) {
	krcB64 := encryptKRCForTest(t, "[1000,1500]<0,500,0>晴<500,1000,0>天\n")
	client := &http.Client{Transport: lyricTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Host {
		case "music.163.com":
			if r.URL.Query().Get("id") == "1" {
				body = `{"code":200,"yrc":{"lyric":"[1000,1500](1000,500,0)In (1500,1000,0)dreams"},"ytlrc":{"lyric":"[00:01.000]在梦里"}}`
			} else {
				body = `{"code":200,"lrc":{"lyric":"[00:01.00]普通歌词"}}`
			}
		case "lyrics.kugou.com":
			if r.URL.Query().Get("id") == "k1" && r.URL.Query().Get("fmt") == "krc" {
				body = `{"status":200,"content":"` + krcB64 + `"}`
			} else if r.URL.Query().Get("id") == "k2" && r.URL.Query().Get("fmt") == "lrc" {
				body = `{"status":200,"content":"` + base64.StdEncoding.EncodeToString([]byte("[00:01.00]回退歌词")) + `"}`
			} else {
				body = `{"status":200,"content":""}`
			}
		default:
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}

	yrcLines := fetchNetEaseLyrics(t.Context(), client, 1)
	if len(yrcLines) != 1 || !yrcLines.HasWords() || yrcLines[0].Translation != "在梦里" {
		t.Fatalf("expected NetEase YRC with translation, got %+v", yrcLines)
	}
	lrcLines := fetchNetEaseLyrics(t.Context(), client, 2)
	if len(lrcLines) != 1 || lrcLines.HasWords() || lrcLines[0].Text != "普通歌词" {
		t.Fatalf("expected NetEase LRC fallback, got %+v", lrcLines)
	}

	krcLines := downloadKugouLyrics(t.Context(), client, "k1", "key")
	if len(krcLines) != 1 || !krcLines.HasWords() || krcLines[0].Text != "晴天" {
		t.Fatalf("expected Kugou KRC word-timed lyrics, got %+v", krcLines)
	}
	kugouFallback := downloadKugouLyrics(t.Context(), client, "k2", "key")
	if len(kugouFallback) != 1 || kugouFallback.HasWords() || kugouFallback[0].Text != "回退歌词" {
		t.Fatalf("expected Kugou LRC fallback, got %+v", kugouFallback)
	}
}
