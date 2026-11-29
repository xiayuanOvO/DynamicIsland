package lyrics

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"html"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const netEaseHost = "https://music.163.com"

type creditedArtist struct {
	Name string
}

func artistNames(artists []creditedArtist) []string {
	names := make([]string, len(artists))
	for i, artist := range artists {
		names[i] = artist.Name
	}
	return names
}

// NetEaseDuration looks up the catalog duration in seconds for a matching recording.
func NetEaseDuration(ctx context.Context, song Song) float64 {
	song.Title, song.Artist, song.Album = strings.TrimSpace(song.Title), strings.TrimSpace(song.Artist), strings.TrimSpace(song.Album)
	if song.Title == "" || song.Artist == "" {
		return 0
	}
	_, duration := findNetEaseTrack(ctx, http.DefaultClient, song)
	if duration == 0 {
		if simplified := simplifySong(song); simplified != song {
			_, duration = findNetEaseTrack(ctx, http.DefaultClient, simplified)
		}
	}
	return duration
}

func findNetEaseTrack(ctx context.Context, client *http.Client, song Song) (id int64, duration float64) {
	id, duration, _ = findNetEaseTrackScored(ctx, client, song)
	return id, duration
}

func findNetEaseTrackScored(ctx context.Context, client *http.Client, song Song) (id int64, duration, bestScore float64) {
	params := url.Values{"s": {song.Title + " " + song.Artist}, "type": {"1"}, "limit": {"10"}}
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
		return 0, 0, math.Inf(1)
	}

	bestScore = math.Inf(1)
	for _, candidate := range result.Result.Songs {
		seconds := candidate.Duration / 1000
		if score := matchScore(song, candidate.Name, artistNames(candidate.Artists), candidate.Album.Name, seconds); candidate.ID > 0 && score < bestScore {
			id, duration, bestScore = candidate.ID, seconds, score
		}
	}
	return id, duration, bestScore
}

func searchNetEase(ctx context.Context, client *http.Client, song Song) Lines {
	res := searchNetEaseScored(ctx, client, song)
	return res.lines
}

func searchNetEaseScored(ctx context.Context, client *http.Client, song Song) scoredLyrics {
	id, _, score := findNetEaseTrackScored(ctx, client, song)
	if id == 0 {
		return scoredLyrics{score: math.Inf(1)}
	}

	params := url.Values{"id": {strconv.FormatInt(id, 10)}, "lv": {"1"}, "kv": {"1"}, "tv": {"1"}}
	var lyrics struct {
		Code   int
		LRC    struct{ Lyric string }
		TLyric struct{ Lyric string } `json:"tlyric"`
	}
	if !fetchJSON(ctx, client, netEaseHost+"/api/song/lyric?"+params.Encode(), netEaseHost+"/", nil, &lyrics) || lyrics.Code != 200 {
		return scoredLyrics{score: math.Inf(1)}
	}
	lines := MergeTranslation(Parse(lyrics.LRC.Lyric), Parse(lyrics.TLyric.Lyric))
	if len(lines) == 0 {
		return scoredLyrics{score: math.Inf(1)}
	}
	return scoredLyrics{lines: lines, score: score, priority: providerPriorityNetEase}
}

func searchQQ(ctx context.Context, client *http.Client, song Song) Lines {
	res := searchQQScored(ctx, client, song)
	return res.lines
}

func searchQQScored(ctx context.Context, client *http.Client, song Song) scoredLyrics {
	const referer = "https://y.qq.com/"
	const module = "music.search.SearchCgiService"
	query, err := json.Marshal(map[string]any{
		"comm": map[string]any{"ct": "19", "cv": "2151", "uin": "0"},
		module: map[string]any{
			"module": module,
			"method": "DoSearchForQQMusicDesktop",
			"param": map[string]any{
				"grp": 1, "num_per_page": 10, "page_num": 1,
				"query": song.Title + " " + song.Artist, "search_type": 0,
				"remoteplace": "txt.newclient.top",
			},
		},
	})
	if err != nil {
		return scoredLyrics{score: math.Inf(1)}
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
		return scoredLyrics{score: math.Inf(1)}
	}
	section := result.Search
	if len(section.Data.Body.Song.List) == 0 && len(result.Req.Data.Body.Song.List) > 0 {
		section = result.Req
	}
	if section.Code != 0 {
		return scoredLyrics{score: math.Inf(1)}
	}

	var bestID int64
	var bestMid string
	best := math.Inf(1)
	for _, candidate := range section.Data.Body.Song.List {
		name := candidate.SongName
		if name == "" {
			name = candidate.Name
		}
		album := candidate.AlbumName
		if album == "" {
			album = candidate.Album.Name
		}
		songID := candidate.SongID
		if songID == 0 {
			songID = candidate.ID
		}
		mid := candidate.SongMid
		if mid == "" {
			mid = candidate.Mid
		}
		if songID == 0 && mid == "" {
			continue
		}
		if score := matchScore(song, name, artistNames(candidate.Singer), album, candidate.Interval); score < best {
			bestID, bestMid, best = songID, mid, score
		}
	}
	if bestID == 0 && bestMid == "" {
		return scoredLyrics{score: math.Inf(1)}
	}

	// Prefer QRC endpoint (word-level timestamps + translation).
	if bestID > 0 {
		if lines := fetchQQPlayLyrics(ctx, client, bestID); len(lines) > 0 {
			return scoredLyrics{lines: lines, score: best, priority: providerPriorityQQ}
		}
	}
	if bestMid == "" {
		return scoredLyrics{score: math.Inf(1)}
	}
	params := url.Values{"songmid": {bestMid}, "format": {"json"}, "nobase64": {"0"}}
	var legacy struct {
		Code  int
		Lyric string
		Trans string `json:"trans"`
	}
	if !fetchJSON(ctx, client, "https://c.y.qq.com/lyric/fcgi-bin/fcg_query_lyric_new.fcg?"+params.Encode(), referer, nil, &legacy) || legacy.Code != 0 {
		return scoredLyrics{score: math.Inf(1)}
	}
	text, err := base64.StdEncoding.DecodeString(legacy.Lyric)
	if err != nil {
		return scoredLyrics{score: math.Inf(1)}
	}
	base := Parse(html.UnescapeString(string(text)))
	if legacy.Trans != "" {
		if transBytes, err := base64.StdEncoding.DecodeString(legacy.Trans); err == nil {
			base = MergeTranslation(base, Parse(html.UnescapeString(string(transBytes))))
		}
	}
	if len(base) == 0 {
		return scoredLyrics{score: math.Inf(1)}
	}
	return scoredLyrics{lines: base, score: best, priority: providerPriorityQQ}
}

func fetchQQPlayLyrics(ctx context.Context, client *http.Client, songID int64) Lines {
	const referer = "https://y.qq.com/"
	payload, err := json.Marshal(map[string]any{
		"comm": map[string]any{"ct": 19, "cv": 1859, "uin": 0},
		"req": map[string]any{
			"module": "music.musichallSong.PlayLyricInfo",
			"method": "GetPlayLyricInfo",
			"param": map[string]any{
				"songID": songID, "crypt": 0, "qrc": 1, "roma": 1, "trans": 1,
				"type": -1, "ct": 19, "cv": 1873,
			},
		},
	})
	if err != nil {
		return nil
	}
	var resp struct {
		Code int
		Req  struct {
			Code int
			Data struct {
				Lyric string `json:"lyric"`
				Trans string `json:"trans"`
			}
		}
	}
	endpoint := "https://u.y.qq.com/cgi-bin/musicu.fcg?data=" + url.QueryEscape(string(payload))
	if !fetchJSON(ctx, client, endpoint, referer, nil, &resp) || resp.Code != 0 || resp.Req.Code != 0 {
		return nil
	}
	orig := decodeQQLyric(resp.Req.Data.Lyric)
	if orig == "" {
		return nil
	}
	base := Parse(orig)
	if len(base) == 0 {
		return nil
	}
	if trans := decodeQQLyric(resp.Req.Data.Trans); trans != "" {
		base = MergeTranslation(base, Parse(trans))
	}
	return base
}

func searchKugou(ctx context.Context, client *http.Client, song Song) Lines {
	res := searchKugouScored(ctx, client, song)
	return res.lines
}

func searchKugouScored(ctx context.Context, client *http.Client, song Song) scoredLyrics {
	params := url.Values{
		"keyword": {song.Title + " " + song.Artist}, "format": {"json"},
		"page": {"1"}, "pagesize": {"10"}, "showtype": {"1"},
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
		return scoredLyrics{score: math.Inf(1)}
	}

	var hash, trackAlbum string
	var albumAudioID int64
	best := math.Inf(1)
	for _, track := range result.Data.Info {
		if score := matchScore(song, track.SongName, []string{track.SingerName}, track.AlbumName, track.Duration); track.Hash != "" && score < best {
			hash, trackAlbum, albumAudioID, best = track.Hash, track.AlbumName, track.AlbumAudioID, score
		}
	}
	if hash == "" {
		return scoredLyrics{score: math.Inf(1)}
	}

	params = url.Values{"ver": {"1"}, "man": {"yes"}, "client": {"mobi"}, "hash": {hash}}
	if albumAudioID > 0 {
		params.Set("album_audio_id", strconv.FormatInt(albumAudioID, 10))
	}
	var matches struct {
		Status     int
		Candidates []struct {
			ID, AccessKey, Song, Singer string
			Duration                    float64
		}
	}
	if !fetchJSON(ctx, client, "https://krcs.kugou.com/search?"+params.Encode(), "", nil, &matches) || matches.Status != 200 {
		return scoredLyrics{score: math.Inf(1)}
	}

	var id, accessKey string
	best = math.Inf(1)
	for _, candidate := range matches.Candidates {
		if score := matchScore(song, candidate.Song, []string{candidate.Singer}, trackAlbum, candidate.Duration/1000); candidate.ID != "" && candidate.AccessKey != "" && score < best {
			id, accessKey, best = candidate.ID, candidate.AccessKey, score
		}
	}
	if id == "" {
		return scoredLyrics{score: math.Inf(1)}
	}

	params = url.Values{
		"id": {id}, "accesskey": {accessKey}, "fmt": {"lrc"},
		"charset": {"utf8"}, "client": {"pc"}, "ver": {"1"},
	}
	var lyrics struct {
		Status  int
		Content string
	}
	if !fetchJSON(ctx, client, "https://lyrics.kugou.com/download?"+params.Encode(), "", nil, &lyrics) || lyrics.Status != 200 {
		return scoredLyrics{score: math.Inf(1)}
	}
	data, err := base64.StdEncoding.DecodeString(lyrics.Content)
	if err != nil {
		return scoredLyrics{score: math.Inf(1)}
	}
	lines := Parse(string(data))
	if len(lines) == 0 {
		return scoredLyrics{score: math.Inf(1)}
	}
	return scoredLyrics{lines: lines, score: best, priority: providerPriorityKugou}
}
