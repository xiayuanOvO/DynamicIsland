package lyrics

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxLyricCandidates = 10

const (
	ProviderAll     = "all"
	ProviderQQ      = "qq"
	ProviderNetEase = "netease"
	ProviderLRCLIB  = "lrclib"
	ProviderKugou   = "kugou"
)

// SearchResult represents a single track candidate returned by a lyric provider.
type SearchResult struct {
	Provider string
	ID       string
	SubID    string
	Title    string
	Artist   string
	Album    string
	Duration float64
	Lines    Lines
}

// Key uniquely identifies a search result across providers.
func (r SearchResult) Key() string {
	return r.Provider + ":" + r.ID + ":" + r.SubID
}

// ProviderLabel returns the display name of a lyric provider.
func ProviderLabel(provider string) string {
	switch provider {
	case ProviderQQ:
		return "QQ 音乐"
	case ProviderNetEase:
		return "网易云"
	case ProviderLRCLIB:
		return "LRCLIB"
	case ProviderKugou:
		return "酷狗"
	default:
		return "全部"
	}
}

// DefaultSearchQuery starts manual search with the first automatic match candidate.
func DefaultSearchQuery(song Song) (title, artist string) {
	if candidates := splitTitleArtistCandidates(song); len(candidates) > 0 {
		return strings.TrimSpace(candidates[0].Title), strings.TrimSpace(candidates[0].Artist)
	}
	return strings.TrimSpace(song.Title), strings.TrimSpace(song.Artist)
}

// SearchCandidates searches lyric candidates across the selected provider(s).
func SearchCandidates(ctx context.Context, provider, title, artist string) []SearchResult {
	return searchCandidatesWithClient(ctx, http.DefaultClient, provider, title, artist)
}

func searchCandidatesWithClient(ctx context.Context, client *http.Client, provider, title, artist string) []SearchResult {
	title, artist = strings.TrimSpace(title), strings.TrimSpace(artist)
	if title == "" && artist == "" {
		return nil
	}
	var providers []string
	switch provider {
	case ProviderQQ, ProviderNetEase, ProviderLRCLIB, ProviderKugou:
		providers = []string{provider}
	default:
		providers = []string{ProviderQQ, ProviderNetEase, ProviderLRCLIB, ProviderKugou}
	}

	buckets := make([][]SearchResult, len(providers))
	var wg sync.WaitGroup
	for i, p := range providers {
		wg.Add(1)
		go func(idx int, name string) {
			defer wg.Done()
			attempt, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			var raw []SearchResult
			switch name {
			case ProviderQQ:
				raw = listQQCandidates(attempt, client, title, artist)
			case ProviderNetEase:
				raw = listNetEaseCandidates(attempt, client, title, artist)
			case ProviderLRCLIB:
				buckets[idx] = listLRCLIBCandidates(attempt, client, title, artist)
				return
			case ProviderKugou:
				raw = listKugouCandidates(attempt, client, title, artist)
			}
			buckets[idx] = filterCandidatesWithLyrics(attempt, client, raw)
		}(i, p)
	}
	wg.Wait()

	if len(buckets) == 1 {
		return buckets[0]
	}
	// Interleave providers so no single source crowds out the others.
	var merged []SearchResult
	for round := 0; round < maxLyricCandidates; round++ {
		added := false
		for _, bucket := range buckets {
			if round < len(bucket) {
				merged = append(merged, bucket[round])
				added = true
			}
		}
		if !added {
			break
		}
	}
	return merged
}

// FetchCandidate loads synced lyrics for a specific search result.
func FetchCandidate(ctx context.Context, result SearchResult) Lines {
	return fetchCandidateWithClient(ctx, http.DefaultClient, result)
}

func filterCandidatesWithLyrics(ctx context.Context, client *http.Client, candidates []SearchResult) []SearchResult {
	if len(candidates) == 0 {
		return nil
	}
	const maxWorkers = 5
	workers := min(maxWorkers, len(candidates))
	resolved := make([]Lines, len(candidates))
	jobs := make(chan int, len(candidates))
	for i := range candidates {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					return
				}
				cand := candidates[idx]
				if len(cand.Lines) > 0 {
					resolved[idx] = cand.Lines
					continue
				}
				attempt, cancel := context.WithTimeout(ctx, 3500*time.Millisecond)
				lines := fetchCandidateWithClient(attempt, client, cand)
				cancel()
				if len(lines) > 0 {
					resolved[idx] = lines
				}
			}
		}()
	}
	wg.Wait()

	filtered := make([]SearchResult, 0, len(candidates))
	for i, cand := range candidates {
		if len(resolved[i]) == 0 {
			continue
		}
		cand.Lines = resolved[i]
		filtered = append(filtered, cand)
	}
	return filtered
}

func fetchCandidateWithClient(ctx context.Context, client *http.Client, result SearchResult) Lines {
	if len(result.Lines) > 0 {
		return result.Lines
	}
	attempt, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	switch result.Provider {
	case ProviderQQ:
		if id, err := strconv.ParseInt(result.ID, 10, 64); err == nil && id > 0 {
			if lines := fetchQQPlayLyrics(attempt, client, id); len(lines) > 0 {
				return lines
			}
		}
		if result.SubID != "" {
			return fetchQQLegacyLyrics(attempt, client, result.SubID)
		}
	case ProviderNetEase:
		if id, err := strconv.ParseInt(result.ID, 10, 64); err == nil && id > 0 {
			return fetchNetEaseLyrics(attempt, client, id)
		}
	case ProviderKugou:
		albumAudioID, _ := strconv.ParseInt(result.SubID, 10, 64)
		return fetchKugouLyricsByHash(attempt, client, result.ID, albumAudioID)
	}
	return nil
}

func searchKeyword(title, artist string) string {
	return strings.TrimSpace(title + " " + artist)
}

func listQQCandidates(ctx context.Context, client *http.Client, title, artist string) []SearchResult {
	const referer = "https://y.qq.com/"
	const module = "music.search.SearchCgiService"
	query, err := json.Marshal(map[string]any{
		"comm": map[string]any{"ct": "19", "cv": "2151", "uin": "0"},
		module: map[string]any{
			"module": module,
			"method": "DoSearchForQQMusicDesktop",
			"param": map[string]any{
				"grp": 1, "num_per_page": maxLyricCandidates, "page_num": 1,
				"query": searchKeyword(title, artist), "search_type": 0,
				"remoteplace": "txt.newclient.top",
			},
		},
	})
	if err != nil {
		return nil
	}
	type qqSongEntry struct {
		ID        int64  `json:"id"`
		SongID    int64  `json:"songid"`
		Mid       string `json:"mid"`
		SongMid   string `json:"songmid"`
		Name      string `json:"name"`
		SongName  string `json:"songname"`
		Interval  float64
		AlbumName string `json:"albumname"`
		Album     struct{ Name string }
		Singer    []creditedArtist
	}
	type qqSearchData struct {
		Code int
		Data struct {
			Body struct {
				Song struct {
					List []qqSongEntry
				}
			}
		}
	}
	var result struct {
		Code   int
		Req    qqSearchData `json:"req"`
		Search qqSearchData `json:"music.search.SearchCgiService"`
	}
	sign := qqSearchSignature(query)
	searchURL := "https://u.y.qq.com/cgi-bin/musics.fcg?sign=" + url.QueryEscape(sign)
	if !fetchJSON(ctx, client, searchURL, referer, query, &result) || result.Code != 0 {
		return nil
	}
	section := result.Search
	if len(section.Data.Body.Song.List) == 0 && len(result.Req.Data.Body.Song.List) > 0 {
		section = result.Req
	}
	if section.Code != 0 {
		return nil
	}
	var out []SearchResult
	for _, item := range section.Data.Body.Song.List {
		name := item.SongName
		if name == "" {
			name = item.Name
		}
		album := item.AlbumName
		if album == "" {
			album = item.Album.Name
		}
		songID := item.SongID
		if songID == 0 {
			songID = item.ID
		}
		mid := item.SongMid
		if mid == "" {
			mid = item.Mid
		}
		if (songID == 0 && mid == "") || name == "" {
			continue
		}
		out = append(out, SearchResult{
			Provider: ProviderQQ,
			ID:       strconv.FormatInt(songID, 10),
			SubID:    mid,
			Title:    name,
			Artist:   strings.Join(artistNames(item.Singer), " / "),
			Album:    album,
			Duration: item.Interval,
		})
	}
	return out
}

func listNetEaseCandidates(ctx context.Context, client *http.Client, title, artist string) []SearchResult {
	params := url.Values{"s": {searchKeyword(title, artist)}, "type": {"1"}, "limit": {strconv.Itoa(maxLyricCandidates)}}
	var result struct {
		Code   int
		Result struct {
			Songs []struct {
				ID       int64
				Name     string
				Duration float64
				Album    struct{ Name string }
				Artists  []creditedArtist
			}
		}
	}
	if !fetchJSON(ctx, client, netEaseHost+"/api/search/get/web?"+params.Encode(), netEaseHost+"/", nil, &result) || result.Code != 200 {
		return nil
	}
	var out []SearchResult
	for _, s := range result.Result.Songs {
		if s.ID <= 0 || s.Name == "" {
			continue
		}
		out = append(out, SearchResult{
			Provider: ProviderNetEase,
			ID:       strconv.FormatInt(s.ID, 10),
			Title:    s.Name,
			Artist:   strings.Join(artistNames(s.Artists), " / "),
			Album:    s.Album.Name,
			Duration: s.Duration / 1000,
		})
	}
	return out
}

func listLRCLIBCandidates(ctx context.Context, client *http.Client, title, artist string) []SearchResult {
	params := url.Values{}
	if title != "" && artist != "" {
		params.Set("track_name", title)
		params.Set("artist_name", artist)
	} else {
		params.Set("q", searchKeyword(title, artist))
	}
	var matches []struct {
		ID                                             int64
		TrackName, ArtistName, AlbumName, SyncedLyrics string
		Duration                                       float64
	}
	if !fetchJSON(ctx, client, "https://lrclib.net/api/search?"+params.Encode(), "", nil, &matches) {
		return nil
	}
	var out []SearchResult
	for _, m := range matches {
		lines := Parse(m.SyncedLyrics)
		if len(lines) == 0 {
			continue
		}
		out = append(out, SearchResult{
			Provider: ProviderLRCLIB,
			ID:       strconv.FormatInt(m.ID, 10),
			Title:    m.TrackName,
			Artist:   m.ArtistName,
			Album:    m.AlbumName,
			Duration: m.Duration,
			Lines:    lines,
		})
		if len(out) >= maxLyricCandidates {
			break
		}
	}
	return out
}

func listKugouCandidates(ctx context.Context, client *http.Client, title, artist string) []SearchResult {
	params := url.Values{
		"keyword": {searchKeyword(title, artist)}, "format": {"json"},
		"page": {"1"}, "pagesize": {strconv.Itoa(maxLyricCandidates)}, "showtype": {"1"},
	}
	var result struct {
		Status int
		Data   struct {
			Info []struct {
				Hash, SongName, SingerName string
				AlbumName                  string `json:"album_name"`
				AlbumAudioID               int64  `json:"album_audio_id"`
				Duration                   float64
			}
		}
	}
	if !fetchJSON(ctx, client, "https://mobiles.kugou.com/api/v3/search/song?"+params.Encode(), "", nil, &result) || result.Status != 1 {
		return nil
	}
	var out []SearchResult
	for _, item := range result.Data.Info {
		if item.Hash == "" || item.SongName == "" {
			continue
		}
		out = append(out, SearchResult{
			Provider: ProviderKugou,
			ID:       item.Hash,
			SubID:    strconv.FormatInt(item.AlbumAudioID, 10),
			Title:    item.SongName,
			Artist:   item.SingerName,
			Album:    item.AlbumName,
			Duration: item.Duration,
		})
	}
	return out
}

func fetchNetEaseLyrics(ctx context.Context, client *http.Client, id int64) Lines {
	params := url.Values{
		"id": {strconv.FormatInt(id, 10)}, "cp": {"false"},
		"tv": {"0"}, "lv": {"0"}, "rv": {"0"}, "kv": {"0"},
		"yv": {"0"}, "ytv": {"0"}, "yrv": {"0"},
	}
	var resp struct {
		Code   int
		LRC    struct{ Lyric string } `json:"lrc"`
		TLyric struct{ Lyric string } `json:"tlyric"`
		YRC    struct{ Lyric string } `json:"yrc"`
		YTLRC  struct{ Lyric string } `json:"ytlrc"`
	}
	if !fetchJSON(ctx, client, netEaseHost+"/api/song/lyric/v1?"+params.Encode(), netEaseHost+"/", nil, &resp) || resp.Code != 200 {
		return nil
	}
	if resp.YRC.Lyric != "" {
		if yrcLines := parseYRC(resp.YRC.Lyric); len(yrcLines) > 0 {
			trans := resp.YTLRC.Lyric
			if trans == "" {
				trans = resp.TLyric.Lyric
			}
			return MergeTranslation(yrcLines, Parse(trans))
		}
	}
	return MergeTranslation(Parse(resp.LRC.Lyric), Parse(resp.TLyric.Lyric))
}

func fetchQQLegacyLyrics(ctx context.Context, client *http.Client, mid string) Lines {
	const referer = "https://y.qq.com/"
	params := url.Values{"songmid": {mid}, "format": {"json"}, "nobase64": {"0"}}
	var legacy struct {
		Code  int
		Lyric string
		Trans string `json:"trans"`
	}
	if !fetchJSON(ctx, client, "https://c.y.qq.com/lyric/fcgi-bin/fcg_query_lyric_new.fcg?"+params.Encode(), referer, nil, &legacy) || legacy.Code != 0 {
		return nil
	}
	text, err := base64.StdEncoding.DecodeString(legacy.Lyric)
	if err != nil {
		return nil
	}
	base := Parse(html.UnescapeString(string(text)))
	if legacy.Trans != "" {
		if transBytes, err := base64.StdEncoding.DecodeString(legacy.Trans); err == nil {
			base = MergeTranslation(base, Parse(html.UnescapeString(string(transBytes))))
		}
	}
	return base
}

func fetchKugouLyricsByHash(ctx context.Context, client *http.Client, hash string, albumAudioID int64) Lines {
	if hash == "" {
		return nil
	}
	params := url.Values{"ver": {"1"}, "man": {"yes"}, "client": {"mobi"}, "hash": {hash}}
	if albumAudioID > 0 {
		params.Set("album_audio_id", strconv.FormatInt(albumAudioID, 10))
	}
	var matches struct {
		Status     int
		Candidates []struct {
			ID, AccessKey string
		}
	}
	if !fetchJSON(ctx, client, "https://krcs.kugou.com/search?"+params.Encode(), "", nil, &matches) || matches.Status != 200 {
		return nil
	}
	for i := 0; i < len(matches.Candidates) && i < 3; i++ {
		c := matches.Candidates[i]
		if c.ID == "" || c.AccessKey == "" {
			continue
		}
		if lines := downloadKugouLyrics(ctx, client, c.ID, c.AccessKey); len(lines) > 0 {
			return lines
		}
	}
	return nil
}

func downloadKugouLyrics(ctx context.Context, client *http.Client, id, accessKey string) Lines {
	if lines := downloadKugouFormat(ctx, client, id, accessKey, "krc"); len(lines) > 0 {
		return lines
	}
	return downloadKugouFormat(ctx, client, id, accessKey, "lrc")
}

func downloadKugouFormat(ctx context.Context, client *http.Client, id, accessKey, format string) Lines {
	dl := url.Values{
		"id": {id}, "accesskey": {accessKey}, "fmt": {format},
		"charset": {"utf8"}, "client": {"pc"}, "ver": {"1"},
	}
	var resp struct {
		Status  int
		Content string
	}
	if !fetchJSON(ctx, client, "https://lyrics.kugou.com/download?"+dl.Encode(), "", nil, &resp) || resp.Status != 200 {
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(resp.Content)
	if err != nil {
		return nil
	}
	if format == "krc" && len(data) > 4 && string(data[:4]) == "krc1" {
		text, err := decryptKRC(data)
		if err != nil {
			return nil
		}
		return parseKRC(text)
	}
	return Parse(string(data))
}
