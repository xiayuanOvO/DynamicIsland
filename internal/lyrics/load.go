package lyrics

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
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

// Read a single artist《title》 pair, keeping the surrounding labels separate.
var videoSongTitle = regexp.MustCompile(
	`^((?:(?:【[^】]+】|\[[^\]]+\])\s*)*)` +
		`((?:[^【】《》()\[\]]|\([^()]*\))+)《([^《》]+)》([^《》]*)$`,
)
var videoCaption = regexp.MustCompile(`[“"「『].*$`)
var presentationLabel = regexp.MustCompile(`(?:歌词|字幕|画面|音质|高清|无损|纯享|动态|双语|滚动)+版`)

func videoHashtags(title string) []string {
	title = strings.TrimSuffix(title, "_哔哩哔哩_bilibili")
	parts := strings.Split(strings.ReplaceAll(title, "＃", "#"), "#")
	var tags []string
	for _, part := range parts[1:] {
		if tag := strings.TrimSpace(part); tag != "" {
			tags = append(tags, tag)
		}
	}
	return tags
}

func splitTitleArtistCandidates(song Song) []Song {
	title := strings.TrimSpace(song.Title)
	// Parse before splitting on dashes in "Hi-Res" or before a lyric excerpt.
	if parts := videoSongTitle.FindStringSubmatch(norm.NFKC.String(title)); parts != nil {
		// Ignore quoted lyrics when checking the surrounding labels for another recording.
		labels := strings.ToLower(parts[1] + videoCaption.ReplaceAllString(parts[4], ""))
		labels = presentationLabel.ReplaceAllString(labels, "")
		video := song
		video.Artist = strings.TrimSpace(strings.TrimRight(parts[2], " -—–:|"))
		video.Title = strings.TrimSpace(parts[3])
		if video.Artist != "" && video.Title != "" && !isEditionTag(labels) {
			if strings.TrimSpace(song.Artist) != "" {
				return []Song{video, song}
			}
			return []Song{video}
		}
	}
	if strings.TrimSpace(song.Artist) != "" {
		return []Song{song}
	}
	if title == "" {
		return nil
	}
	// Keep the same query as manual search. The catalog tells us which tags
	// represent the title and artist, independent of their order in the caption.
	if len(videoHashtags(title)) >= 2 {
		return []Song{song}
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
	return strings.EqualFold(comparisonText(na), comparisonText(nb))
}

const (
	providerPriorityQQ      = 0
	providerPriorityNetEase = 1
	providerPriorityKugou   = 2
	providerPriorityLRCLIB  = 3
)

type scoredLyrics struct {
	lines    Lines
	score    float64
	priority int
}

func loadOnline(ctx context.Context, client *http.Client, song Song) Lines {
	sources := []func(context.Context, *http.Client, Song) scoredLyrics{
		searchQQScored,
		searchNetEaseScored,
		searchKugouScored,
		searchLRCLIBScored,
	}
	if ctx.Err() != nil {
		return nil
	}
	results := make([]scoredLyrics, len(sources))
	var wg sync.WaitGroup
	for i, source := range sources {
		wg.Go(func() {
			attempt, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			results[i] = source(attempt, client, song)
		})
	}
	wg.Wait()

	var matched, fallback []scoredLyrics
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
	if len(matched) > 0 {
		return chooseBestOnline(matched)
	}
	return chooseBestOnline(fallback)
}

// Providers already filter recordings by song metadata. Prefer word timing
// across matching recordings, then QQ, NetEase and Kugou. LRCLIB is a fallback.
func chooseBestOnline(candidates []scoredLyrics) Lines {
	var best scoredLyrics
	for _, c := range candidates {
		if len(c.lines) == 0 {
			continue
		}
		if len(best.lines) == 0 || betterOnlineCandidate(c, best) {
			best = c
		}
	}
	// Results are collected in provider order, independent of response time.
	for _, c := range candidates {
		if c.priority != best.priority {
			best.lines = fillTranslations(best.lines, c.lines)
		}
	}
	// A second source can corroborate an audio onset, never move a line by itself.
	return withTimingReferences(best, candidates)
}

func betterOnlineCandidate(a, b scoredLyrics) bool {
	if a.priority != b.priority && (a.priority == providerPriorityLRCLIB || b.priority == providerPriorityLRCLIB) {
		return a.priority < b.priority
	}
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
	at, bt := a.lines.HasTranslation(), b.lines.HasTranslation()
	return at && !bt
}

// Only split a Latin x between spaces so names like "X Japan" stay intact.
var artistSeparator = regexp.MustCompile(`(?i)[\s　]+(?:x|feat\.?|ft\.?|featuring)[\s　]+|[×/、&＆,，;；]`)

var artistAlias = regexp.MustCompile(`^([^()]+)\(([^()]+)\)$`)
var hanSpacing = regexp.MustCompile(`\s*(\p{Han})\s*`)
var namePunctuation = regexp.MustCompile(`[.·•・'’‘“”"!?。]+`)
var bilingualArtist = regexp.MustCompile(`^(\p{Han}{2,})([\p{Latin} ]{2,})$|^([\p{Latin} ]{2,})(\p{Han}{2,})$`)

// Preserve word boundaries in Latin names and recording qualifiers in titles.
func metadataKey(value string) string {
	value = norm.NFKC.String(value)
	value = namePunctuation.ReplaceAllString(value, "")
	return hanSpacing.ReplaceAllString(value, "$1")
}

func artistNamesMatch(a, b string) bool {
	if strings.EqualFold(a, b) {
		return true
	}
	a, b = metadataKey(a), metadataKey(b)
	if a == "" || b == "" {
		return false
	}
	if sameText(a, b) {
		return true
	}
	// A bilingual credit may appear as one name, two scripts or an explicit alias.
	for _, pair := range [][2]string{{a, b}, {b, a}} {
		parts := artistAlias.FindStringSubmatch(strings.TrimSpace(pair[0]))
		if parts == nil {
			parts = bilingualArtist.FindStringSubmatch(strings.TrimSpace(pair[0]))
		}
		if parts == nil {
			continue
		}
		for _, name := range parts[1:] {
			if name != "" && sameText(name, pair[1]) {
				return true
			}
		}
	}
	return false
}

func artistCreditsMatch(credit string, artists []string) bool {
	for _, artist := range artists {
		if artistNamesMatch(credit, artist) {
			return true
		}
	}
	if !artistSeparator.MatchString(credit) {
		return false
	}
	// Each collaborator must match a separate credit, regardless of order.
	want := artistSeparator.Split(credit, -1)
	remaining := artistSeparator.Split(strings.Join(artists, "、"), -1)
	if len(want) != len(remaining) {
		return false
	}
	for _, name := range want {
		i := slices.IndexFunc(remaining, func(artist string) bool {
			return artistNamesMatch(name, artist)
		})
		if i < 0 {
			return false
		}
		remaining = slices.Delete(remaining, i, i+1)
	}
	return true
}

func matchScore(song Song, title string, artists []string, album string, duration float64) float64 {
	var difference float64
	if song.Duration > 0 && duration > 0 {
		difference = math.Abs(duration - song.Duration)
		if difference > 5 {
			return math.Inf(1)
		}
	}
	if strings.TrimSpace(song.Artist) == "" {
		if song.Duration <= 0 || duration <= 0 {
			return math.Inf(1)
		}
		titleTag, artistTag := false, false
		titleKey := metadataKey(title)
		for _, tag := range videoHashtags(song.Title) {
			switch {
			case sameText(metadataKey(tag), titleKey):
				titleTag = true
			case artistCreditsMatch(tag, artists):
				artistTag = true
			case isEditionTag(strings.ToLower(presentationLabel.ReplaceAllString(tag, ""))):
				return math.Inf(1)
			}
		}
		if titleTag && artistTag {
			return difference
		}
		return math.Inf(1)
	}
	sameAlbum := song.Album != "" && sameText(normalizeAlbumName(album), normalizeAlbumName(song.Album))
	sameRelease := sameAlbum && song.Duration > 0 && duration > 0 && difference <= 2
	artistScore := math.Inf(1)
	if artistCreditsMatch(song.Artist, artists) {
		artistScore = 0
	}
	if !sameText(title, song.Title) {
		if artistScore != 0 || !(song.Duration > 0 && duration > 0 && difference <= 2) {
			return math.Inf(1)
		}
		playing, playingLanguage := comparableTitle(song.Title)
		candidate, candidateLanguage := comparableTitle(title)
		if !sameText(metadataKey(playing), metadataKey(candidate)) || (playingLanguage != "" && candidateLanguage != "" && playingLanguage != candidateLanguage) {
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
		"粤语", "粵語", "国语", "國語", "mandarin", "cantonese",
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
