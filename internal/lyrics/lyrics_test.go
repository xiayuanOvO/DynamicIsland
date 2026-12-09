package lyrics

import (
	"slices"
	"testing"
)

func TestTranslationPlaceholder(t *testing.T) {
	cached := Lines{{Text: "编曲：Kei Lim", Translation: " // "}}
	if cached.HasTranslation() || cached.TranslationAt(0) != "" {
		t.Fatal("cached placeholder counted as a translation")
	}
	base := Lines{{Text: "A/B"}, {At: 1, Text: "Song"}}
	merged := MergeTranslation(base, Lines{{Text: "//"}, {At: 1, Text: "甲 // 乙"}})
	if merged[0].Translation != "" || merged[0].Text != "A/B" || merged[1].Translation != "甲 // 乙" {
		t.Fatalf("unexpected translations: %+v", merged)
	}
}

func TestSimplifiedLyrics(t *testing.T) {
	original := Lines{
		{At: 1.5, Text: "風把頭髮吹亂了，Hello! 🎵"},
		{At: 3, Text: "乾隆年間的乾燥花"},
		{At: 4, Text: "窗外亮起一盏灯"},
		{At: 5, Text: "約束を忘れない"},
		{At: 6},
	}
	source := slices.Clone(original)
	want := slices.Clone(original)
	want[0].Text = "风把头发吹乱了，Hello! 🎵"
	want[1].Text = "乾隆年间的干燥花"
	if got := source.Simplified(); !slices.EqualFunc(got, want, Line.Equal) {
		t.Fatalf("Simplified() = %v, want %v", got, want)
	}
	if !slices.EqualFunc(source, original, Line.Equal) {
		t.Fatalf("Simplified() changed the source lyrics: %v", source)
	}
}

func TestLyricsMatchSongLanguage(t *testing.T) {
	englishOnly := Lines{{At: 19.62, Text: "There are always some words too late to say"}}
	chinese := Lines{{At: 19.62, Text: "总有些话来不及说"}}

	song := Song{Title: "如果爱忘了", Artist: "汪苏泷"}
	if lyricsMatchSongLanguage(song, englishOnly) {
		t.Fatal("Chinese-titled song should not accept pure-English translated lyrics when Chinese sources exist")
	}
	if !lyricsMatchSongLanguage(song, chinese) {
		t.Fatal("Chinese-titled song should accept Chinese lyrics")
	}
	englishVer := Song{Title: "如果爱忘了 (English Version)", Artist: "汪苏泷"}
	if !lyricsMatchSongLanguage(englishVer, englishOnly) {
		t.Fatal("explicit English version should allow English lyrics")
	}
	foreign := Song{Title: "Shape of You", Artist: "Ed Sheeran"}
	if !lyricsMatchSongLanguage(foreign, englishOnly) {
		t.Fatal("non-Chinese song should accept English lyrics")
	}
}

func TestFillTranslationsRequiresMatchingOriginalAndTime(t *testing.T) {
	base := Lines{
		{At: 1, End: 2, Text: "Hello, world!", Words: []Word{{Text: "Hello", Start: 1, End: 1.5}}},
		{At: 3, Text: "風起", Translation: "原有译文"},
		{At: 4, Text: "Different"},
		{At: 5, Text: "Too late"},
		{At: 6, Text: "Again"},
		{At: 6.3, Text: "Again"},
		{At: 7, Text: "Echo"},
		{At: 8, Text: "Echo"},
		{At: 9, Text: "Missing"},
		{At: 10, Text: "風過", Translation: "//"},
		{At: 11, Text: "No translation"},
	}
	source := Lines{
		{At: 0.2, Text: "Credits"},
		{At: 1.2, Text: "HELLO world", Translation: "你好世界"},
		{At: 3, Text: "风起", Translation: "不能覆盖"},
		{At: 4, Text: "Different line", Translation: "原文不同"},
		{At: 5.36, Text: "Too late", Translation: "时间偏差过大"},
		{At: 6.29, Text: "Again", Translation: "再来"},
		{At: 6.9, Text: "Echo", Translation: "有歧义一"},
		{At: 7.1, Text: "Echo", Translation: "有歧义二"},
		{At: 8.1, Text: "Echo", Translation: "回声"},
		{At: 9, Text: "Missing", Translation: "//"},
		{At: 10, Text: "风过", Translation: "Wind passes"},
		{At: 11, Text: "No translation", Translation: "NO TRANSLATION!"},
	}
	want := slices.Clone(base)
	want[0].Translation = "你好世界"
	want[5].Translation = "再来"
	want[7].Translation = "回声"
	want[9].Translation = "Wind passes"
	got := fillTranslations(base, source)
	if !slices.EqualFunc(got, want, Line.Equal) || base[0].Translation != "" {
		t.Fatalf("unexpected aligned lyrics: %+v", got)
	}
}
