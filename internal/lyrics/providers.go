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
	return duration
}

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

type rankedTrack struct {
	SearchResult
	score float64
}

func rankTracks(song Song, results []SearchResult) []rankedTrack {
	var tracks []rankedTrack
	for _, result := range results {
		artists := strings.Split(result.Artist, " / ")
		score := matchScore(song, result.Title, artists, result.Album, result.Duration)
		if !math.IsInf(score, 1) {
			tracks = append(tracks, rankedTrack{result, score})
		}
	}
	slices.SortStableFunc(tracks, func(a, b rankedTrack) int { return cmp.Compare(a.score, b.score) })
	return tracks[:min(len(tracks), maxLyricCandidates)]
}

func findNetEaseTrack(ctx context.Context, client *http.Client, song Song) (id int64, duration float64) {
	tracks := rankTracks(song, listNetEaseCandidates(ctx, client, song.Title, song.Artist))
	if len(tracks) == 0 {
		return 0, 0
	}
	id, _ = strconv.ParseInt(tracks[0].ID, 10, 64)
	return id, tracks[0].Duration
}

func searchNetEase(ctx context.Context, client *http.Client, song Song) Lines {
	return searchNetEaseScored(ctx, client, song).lines
}

func searchNetEaseScored(ctx context.Context, client *http.Client, song Song) scoredLyrics {
	return bestTrackLyrics(ctx, client, song, providerPriorityNetEase, listNetEaseCandidates(ctx, client, song.Title, song.Artist))
}

func searchQQScored(ctx context.Context, client *http.Client, song Song) scoredLyrics {
	return bestTrackLyrics(ctx, client, song, providerPriorityQQ, listQQCandidates(ctx, client, song.Title, song.Artist))
}

func searchLRCLIBScored(ctx context.Context, client *http.Client, song Song) scoredLyrics {
	return bestTrackLyrics(ctx, client, song, providerPriorityLRCLIB, listLRCLIBCandidates(ctx, client, song.Title, song.Artist))
}

func bestTrackLyrics(ctx context.Context, client *http.Client, song Song, priority int, results []SearchResult) scoredLyrics {
	best := scoredLyrics{priority: priority, score: math.Inf(1)}
	for _, track := range rankTracks(song, results) {
		if ctx.Err() != nil || best.consider(song, fetchCandidateWithClient(ctx, client, track.SearchResult), track.score) {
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
	tracks := rankTracks(song, listKugouCandidates(ctx, client, song.Title, song.Artist))
	best := scoredLyrics{priority: providerPriorityKugou, score: math.Inf(1)}
	downloads := 0
	for _, track := range tracks {
		if ctx.Err() != nil || downloads >= maxLyricCandidates {
			break
		}
		params := url.Values{"ver": {"1"}, "man": {"yes"}, "client": {"mobi"}, "hash": {track.ID}}
		if track.SubID != "0" {
			params.Set("album_audio_id", track.SubID)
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
			score := matchScore(song, c.Song, []string{c.Singer}, track.Album, c.Duration/1000)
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
