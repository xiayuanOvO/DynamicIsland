package lyrics

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
)

type Song struct {
	Title, Artist, Album string
	Duration             float64
}

// Load returns the lyrics and reports whether they came from an online source.
func (c Cache) Load(ctx context.Context, folder string, song Song) (lines Lines, downloaded bool) {
	if folder != "" {
		name := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "_", "\"", "_", "<", "_", ">", "_", "|", "_").
			Replace(song.Artist + " - " + song.Title)
		if file, err := os.Open(filepath.Join(folder, name+".lrc")); err == nil {
			data, err := io.ReadAll(io.LimitReader(file, 1<<20))
			file.Close()
			if err == nil {
				if lines := Parse(string(data)); len(lines) > 0 {
					return lines, false
				}
			}
		}
	}
	var cachedFallback Lines
	if data, err := os.ReadFile(c.path(song)); err == nil {
		var cached Lines
		if json.Unmarshal(data, &cached) == nil && len(cached) > 0 {
			if lyricsMatchSongLanguage(song, cached) {
				return cached, false
			}
			cachedFallback = cached
		}
	}
	if ctx.Err() != nil {
		return cachedFallback, false
	}
	candidates := splitTitleArtistCandidates(song)
	if len(candidates) == 0 {
		return cachedFallback, false
	}
	for _, candidate := range candidates {
		if ctx.Err() != nil {
			break
		}
		if found := loadOnline(ctx, http.DefaultClient, candidate); len(found) > 0 {
			return found, true
		}
	}
	if len(cachedFallback) > 0 {
		return cachedFallback, false
	}
	return nil, false
}

// splitTitleArtistCandidates returns search candidates for a song. When Artist
// is empty and Title contains a standard separator (e.g. "Artist - Title"), it
// splits into (Artist, Title) and (Title, Artist) candidates.
func splitTitleArtistCandidates(song Song) []Song {
	if strings.TrimSpace(song.Artist) != "" {
		return []Song{song}
	}
	title := strings.TrimSpace(song.Title)
	if title == "" {
		return nil
	}
	for _, sep := range []string{" - ", " — ", " – ", "－", "—", "–", "-"} {
		left, right, ok := strings.Cut(title, sep)
		if !ok {
			continue
		}
		left, right = strings.TrimSpace(left), strings.TrimSpace(right)
		if left == "" || right == "" {
			continue
		}
		primary := song
		primary.Artist, primary.Title = left, right
		secondary := song
		secondary.Artist, secondary.Title = right, left
		if strings.EqualFold(left, right) {
			return []Song{primary}
		}
		return []Song{primary, secondary}
	}
	return nil
}

func containsHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func songExpectsHanLyrics(song Song) bool {
	if !containsHan(song.Title) {
		return false
	}
	lower := strings.ToLower(song.Title)
	return !strings.Contains(lower, "english") && !strings.Contains(song.Title, "英文")
}

func lyricsMatchSongLanguage(song Song, lines Lines) bool {
	if !songExpectsHanLyrics(song) {
		return true
	}
	for _, line := range lines {
		if containsHan(line.Text) {
			return true
		}
	}
	return false
}

func simplifySong(song Song) Song {
	song.Title = simplifyText(song.Title)
	song.Artist = simplifyText(song.Artist)
	song.Album = simplifyText(song.Album)
	return song
}

var comparableReplacer = strings.NewReplacer(
	"（", "(",
	"）", ")",
	"【", "[",
	"】", "]",
	"　", " ",
)

func normalizeComparableText(s string) string {
	s = comparableReplacer.Replace(strings.TrimSpace(s))
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	prevSpace := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			prevSpace = true
			continue
		}
		// Ignore whitespace directly before/after opening or closing brackets so
		// "无情画(副标题)" matches "无情画 (副标题)".
		if prevSpace && b.Len() > 0 && r != '(' && r != ')' && r != '[' && r != ']' {
			last := b.String()[b.Len()-1]
			if last != '(' && last != '[' {
				b.WriteByte(' ')
			}
		}
		prevSpace = false
		b.WriteRune(r)
	}
	return b.String()
}

func normalizeAlbumName(album string) string {
	album = strings.TrimSpace(album)
	lower := strings.ToLower(album)
	for _, suffix := range []string{" - single", " - ep"} {
		if strings.HasSuffix(lower, suffix) {
			return strings.TrimSpace(album[:len(album)-len(suffix)])
		}
	}
	return album
}

func sameText(a, b string) bool {
	na, nb := normalizeComparableText(a), normalizeComparableText(b)
	if strings.EqualFold(na, nb) {
		return true
	}
	return strings.EqualFold(simplifyText(na), simplifyText(nb))
}

const (
	providerPriorityQQ      = 0
	providerPriorityNetEase = 1
	providerPriorityLRCLIB  = 2
	providerPriorityKugou   = 3
)

type scoredLyrics struct {
	lines    Lines
	score    float64
	priority int
}

func (s scoredLyrics) hasTranslation() bool {
	for _, line := range s.lines {
		if line.Translation != "" {
			return true
		}
	}
	return false
}

func loadOnline(ctx context.Context, client *http.Client, song Song) Lines {
	sources := []func(context.Context, *http.Client, Song) scoredLyrics{
		searchQQScored,
		searchNetEaseScored,
		func(ctx context.Context, client *http.Client, song Song) scoredLyrics {
			return searchLRCLIBScored(ctx, client, "https://lrclib.net/api/search", song)
		},
		searchKugouScored,
	}
	variants := []Song{song}
	if simplified := simplifySong(song); simplified != song {
		variants = append(variants, simplified)
	}
	var fallback []scoredLyrics
	for _, query := range variants {
		if ctx.Err() != nil {
			break
		}
		results := make([]scoredLyrics, len(sources))
		var wg sync.WaitGroup
		for i, source := range sources {
			wg.Add(1)
			go func(idx int, fn func(context.Context, *http.Client, Song) scoredLyrics) {
				defer wg.Done()
				attempt, cancel := context.WithTimeout(ctx, 4*time.Second)
				defer cancel()
				results[idx] = fn(attempt, client, query)
			}(i, source)
		}
		wg.Wait()

		var matched []scoredLyrics
		for _, r := range results {
			if len(r.lines) == 0 {
				continue
			}
			if lyricsMatchSongLanguage(song, r.lines) {
				matched = append(matched, r)
			} else {
				fallback = append(fallback, r)
			}
		}
		if best := chooseBestOnline(matched); len(best) > 0 {
			return best
		}
	}
	return chooseBestOnline(fallback)
}

// chooseBestOnline picks the most accurate lyrics across providers.
// Within 3 score points of the best match (e.g. <= 3s duration delta), word-timed
// lyrics are preferred, then provider priority (QQ > NetEase > LRCLIB > Kugou).
func chooseBestOnline(candidates []scoredLyrics) Lines {
	if len(candidates) == 0 {
		return nil
	}
	minScore := math.Inf(1)
	for _, c := range candidates {
		if len(c.lines) > 0 && c.score < minScore {
			minScore = c.score
		}
	}
	if math.IsInf(minScore, 1) {
		return nil
	}
	bestIdx := -1
	for i, c := range candidates {
		if len(c.lines) == 0 || c.score > minScore+3 {
			continue
		}
		if bestIdx < 0 || betterOnlineCandidate(c, candidates[bestIdx]) {
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return nil
	}
	return candidates[bestIdx].lines
}

func betterOnlineCandidate(a, b scoredLyrics) bool {
	aw, bw := a.lines.HasWords(), b.lines.HasWords()
	if aw != bw {
		return aw
	}
	if a.priority != b.priority {
		return a.priority < b.priority
	}
	if a.score != b.score {
		return a.score < b.score
	}
	at, bt := a.hasTranslation(), b.hasTranslation()
	return at && !bt
}

func search(ctx context.Context, client *http.Client, endpoint string, song Song) Lines {
	return searchLRCLIBScored(ctx, client, endpoint, song).lines
}

func searchLRCLIBScored(ctx context.Context, client *http.Client, endpoint string, song Song) scoredLyrics {
	params := url.Values{"track_name": {song.Title}, "artist_name": {song.Artist}}
	var matches []struct {
		TrackName, ArtistName, AlbumName, SyncedLyrics string
		Duration                                       float64
	}
	if !fetchJSON(ctx, client, endpoint+"?"+params.Encode(), "", nil, &matches) {
		return scoredLyrics{score: math.Inf(1)}
	}
	var best Lines
	bestScore := math.Inf(1)
	for _, match := range matches {
		score := matchScore(song, match.TrackName, []string{match.ArtistName}, match.AlbumName, match.Duration)
		if score < bestScore {
			if lines := Parse(match.SyncedLyrics); len(lines) > 0 {
				best, bestScore = lines, score
			}
		}
	}
	if len(best) == 0 {
		return scoredLyrics{score: math.Inf(1)}
	}
	return scoredLyrics{lines: best, score: bestScore, priority: providerPriorityLRCLIB}
}

func matchScore(song Song, title string, artists []string, album string, duration float64) float64 {
	var difference float64
	if song.Duration > 0 && duration > 0 {
		difference = math.Abs(duration - song.Duration)
		if difference > 5 {
			return math.Inf(1)
		}
	}
	sameAlbum := song.Album != "" && sameText(normalizeAlbumName(album), normalizeAlbumName(song.Album))
	sameRelease := sameAlbum && song.Duration > 0 && duration > 0 && difference <= 2
	artistScore := math.Inf(1)
	for _, artist := range artists {
		if sameText(artist, song.Artist) {
			artistScore = 0
			break
		}
	}
	if !sameText(title, song.Title) {
		if artistScore != 0 || !(song.Duration > 0 && duration > 0 && difference <= 2) {
			return math.Inf(1)
		}
		playing, playingLanguage := comparableTitle(song.Title)
		candidate, candidateLanguage := comparableTitle(title)
		if !sameText(playing, candidate) || (playingLanguage != "" && candidateLanguage != "" && playingLanguage != candidateLanguage) {
			return math.Inf(1)
		}
		// Language-tagged variants (e.g. "(国语)" vs untagged) require the same
		// release to avoid confusing Mandarin/Cantonese editions across albums.
		// Non-edition descriptive subtitles (e.g. "(电视剧《东宫》插曲)") can match
		// across platforms whose album titles are formatted differently.
		if playingLanguage != candidateLanguage && !sameAlbum {
			return math.Inf(1)
		}
		penalty := 12.0
		if !sameAlbum {
			penalty = 14.0
		}
		return penalty + difference // Prefer an exact title and matching album when available.
	}
	if artistScore != 0 && sameRelease {
		// Providers can credit an alternative name on the identical release.
		artistScore = 8
	}
	if song.Album != "" && !sameAlbum {
		artistScore++
	}
	return artistScore + difference
}

var titleSpelling = strings.NewReplacer("妳", "你", "（", "(", "）", ")")

func comparableTitle(title string) (base, language string) {
	title = titleSpelling.Replace(strings.TrimSpace(title))
	if end, ok := strings.CutSuffix(title, ")"); ok {
		if i := strings.LastIndexByte(end, '('); i > 0 {
			tag := strings.ToLower(strings.TrimSpace(end[i+1:]))
			switch tag {
			case "国", "國", "国语", "國語", "国语版", "國語版", "普通话", "普通話", "mandarin", "mandarin version":
				return strings.TrimSpace(end[:i]), "mandarin"
			case "粤", "粵", "粤语", "粵語", "粤语版", "粵語版", "cantonese", "cantonese version":
				return strings.TrimSpace(end[:i]), "cantonese"
			}
			if !isEditionTag(tag) {
				return strings.TrimSpace(end[:i]), ""
			}
		}
	}
	return title, ""
}

func isEditionTag(tag string) bool {
	for _, keyword := range []string{
		"live", "remix", "dj", "instrumental", "karaoke", "acoustic", "cover",
		"demo", "edit", "mix", "ver", "version", "remaster", "radio", "sped", "slowed",
		"伴奏", "纯音乐", "现场", "翻唱", "版", "变调", "加速", "降调",
	} {
		if strings.Contains(tag, keyword) {
			return true
		}
	}
	return false
}

func fetchJSON(ctx context.Context, client *http.Client, address, referer string, body []byte, out any) bool {
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", "DynamicIsland/0.1.0")
	if strings.Contains(address, "u.y.qq.com/cgi-bin/musics.fcg") {
		req.Header.Set("User-Agent", "QQMusic 14090508(android 12)")
	}
	req.Header.Set("Accept", "application/json")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	return res.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(out) == nil
}
