package lyrics

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"slices"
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

const maxLyricCandidates = 3

// Keep the best plain lyrics while looking for word timing. Providers that
// download in match order can stop once we have words in the right language.
func (best *scoredLyrics) consider(song Song, lines Lines, score float64) bool {
	if len(lines) == 0 {
		return false
	}
	matches := lyricsMatchSongLanguage(song, lines)
	if len(best.lines) > 0 && matches != lyricsMatchSongLanguage(song, best.lines) {
		if !matches {
			return false
		}
		best.lines = nil
	}
	candidate := scoredLyrics{lines: lines, score: score, priority: best.priority}
	if len(best.lines) == 0 || betterOnlineCandidate(candidate, *best) {
		candidate.lines = fillTranslations(lines, best.lines)
		*best = candidate
	} else {
		best.lines = fillTranslations(best.lines, lines)
	}
	return matches && best.lines.HasWords()
}

type netEaseCandidate struct {
	id       int64
	duration float64
	score    float64
}

func findNetEaseCandidates(ctx context.Context, client *http.Client, song Song) []netEaseCandidate {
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
		return nil
	}

	var matched []netEaseCandidate
	for _, candidate := range result.Result.Songs {
		seconds := candidate.Duration / 1000
		if score := matchScore(song, candidate.Name, artistNames(candidate.Artists), candidate.Album.Name, seconds); candidate.ID > 0 && !math.IsInf(score, 1) {
			matched = append(matched, netEaseCandidate{id: candidate.ID, duration: seconds, score: score})
		}
	}
	slices.SortStableFunc(matched, func(a, b netEaseCandidate) int { return cmp.Compare(a.score, b.score) })
	return matched
}

func findNetEaseTrack(ctx context.Context, client *http.Client, song Song) (id int64, duration float64) {
	matched := findNetEaseCandidates(ctx, client, song)
	if len(matched) == 0 {
		return 0, 0
	}
	return matched[0].id, matched[0].duration
}

func searchNetEase(ctx context.Context, client *http.Client, song Song) Lines {
	res := searchNetEaseScored(ctx, client, song)
	return res.lines
}

func searchNetEaseScored(ctx context.Context, client *http.Client, song Song) scoredLyrics {
	matched := findNetEaseCandidates(ctx, client, song)
	best := scoredLyrics{priority: providerPriorityNetEase, score: math.Inf(1)}
	for _, c := range matched[:min(len(matched), maxLyricCandidates)] {
		if ctx.Err() != nil || best.consider(song, fetchNetEaseLyrics(ctx, client, c.id), c.score) {
			break
		}
	}
	return best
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

	type qqCandidate struct {
		id    int64
		mid   string
		score float64
	}
	var matched []qqCandidate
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
		if score := matchScore(song, name, artistNames(candidate.Singer), album, candidate.Interval); !math.IsInf(score, 1) {
			matched = append(matched, qqCandidate{id: songID, mid: mid, score: score})
		}
	}
	slices.SortStableFunc(matched, func(a, b qqCandidate) int { return cmp.Compare(a.score, b.score) })
	best := scoredLyrics{priority: providerPriorityQQ, score: math.Inf(1)}
	for _, c := range matched[:min(len(matched), maxLyricCandidates)] {
		if ctx.Err() != nil {
			break
		}
		var lines Lines
		if c.id > 0 {
			lines = fetchQQPlayLyrics(ctx, client, c.id)
		}
		if len(lines) == 0 && c.mid != "" {
			lines = fetchQQLegacyLyrics(ctx, client, c.mid)
		}
		if best.consider(song, lines, c.score) {
			break
		}
	}
	return best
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

	type recording struct {
		hash, album  string
		albumAudioID int64
		score        float64
	}
	var tracks []recording
	for _, track := range result.Data.Info {
		score := matchScore(song, track.SongName, []string{track.SingerName}, track.AlbumName, track.Duration)
		if track.Hash != "" && !math.IsInf(score, 1) {
			tracks = append(tracks, recording{track.Hash, track.AlbumName, track.AlbumAudioID, score})
		}
	}
	slices.SortStableFunc(tracks, func(a, b recording) int { return cmp.Compare(a.score, b.score) })
	best := scoredLyrics{priority: providerPriorityKugou, score: math.Inf(1)}
	downloads := 0
	for _, track := range tracks[:min(len(tracks), maxLyricCandidates)] {
		if ctx.Err() != nil || downloads >= maxLyricCandidates {
			break
		}
		params = url.Values{"ver": {"1"}, "man": {"yes"}, "client": {"mobi"}, "hash": {track.hash}}
		if track.albumAudioID > 0 {
			params.Set("album_audio_id", strconv.FormatInt(track.albumAudioID, 10))
		}
		var matches struct {
			Status     int
			Candidates []struct {
				ID, AccessKey, Song, Singer string
				Duration                    float64
			}
		}
		if !fetchJSON(ctx, client, "https://krcs.kugou.com/search?"+params.Encode(), "", nil, &matches) || matches.Status != 200 {
			continue
		}
		type candidate struct {
			id, key string
			score   float64
		}
		var matched []candidate
		for _, c := range matches.Candidates {
			score := matchScore(song, c.Song, []string{c.Singer}, track.album, c.Duration/1000)
			if c.ID != "" && c.AccessKey != "" && !math.IsInf(score, 1) {
				matched = append(matched, candidate{c.ID, c.AccessKey, score})
			}
		}
		slices.SortStableFunc(matched, func(a, b candidate) int { return cmp.Compare(a.score, b.score) })
		for _, c := range matched {
			if ctx.Err() != nil || downloads >= maxLyricCandidates {
				return best
			}
			downloads++
			if best.consider(song, downloadKugouLyrics(ctx, client, c.id, c.key), c.score) {
				return best
			}
		}
	}
	return best
}
