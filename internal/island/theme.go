package island

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	themeLight = iota
	themeDark
	themeSystem
)

const (
	settingsBackgroundLight = "#f2f4f8"
	settingsBackgroundDark  = "#16181e"
)

var (
	ink    = ui.Hex("#1c2028")
	muted  = ui.Hex("#646c7a")
	accent = ui.Hex("#3b6ef5")
	white  = ui.RGB(255, 255, 255)
)

func islandTheme(dark bool) *ui.Theme {
	if dark {
		t := ui.DarkTheme()
		t.Text, t.TextMuted, t.Accent = ui.Hex("#f0f3f8"), ui.Hex("#939baa"), ui.Hex("#6ea0ff")
		t.AccentHover, t.AccentPressed, t.AccentText = ui.Hex("#86b1ff"), ui.Hex("#588cf5"), ui.Hex("#0e1117")
		t.InactiveAccent = t.Accent
		t.Surface, t.SurfaceHover, t.SurfacePressed = ui.Hex("#23262f"), ui.Hex("#2c303b"), ui.Hex("#353a47")
		t.Border, t.Focus, t.Selection = ui.Hex("#343946"), t.Accent.Alpha(0.55), t.Accent.Alpha(0.28)
		t.Background = ui.Transparent
		t.Scrollbar = white.Alpha(0.18)
		t.FontSize, t.Radius = 13, 10
		return t
	}
	t := ui.LightTheme()
	t.Text, t.TextMuted, t.Accent = ink, muted, accent
	t.AccentHover, t.AccentPressed = ui.Hex("#2b5ee4"), ui.Hex("#204ecc")
	t.InactiveAccent = accent
	t.AccentText = white
	t.Background = ui.Transparent
	t.InverseText = white
	t.Surface = white.Alpha(0.46)
	t.SurfaceHover = white.Alpha(0.70)
	t.SurfacePressed = ink.Alpha(0.08)
	t.Border = ink.Alpha(0.09)
	t.Focus = accent.Alpha(0.42)
	t.Scrollbar = ink.Alpha(0.18)
	t.FontSize, t.Radius = 13, 10
	return t
}

type appearanceColors struct {
	glass, eyes, problem, lowBattery, charging, amber ui.Color
	sidebar, settingsCard, mediaPreview, popup        ui.Color
	cardTop, cardBottom, cardBorder, cardHighlight    ui.Color
	cardHover, pillBg, pillBorder, pillHover          ui.Color
	hairline                                          ui.Color
}

var lightColors = appearanceColors{
	glass:         white,
	eyes:          ui.RGB(48, 48, 48),
	problem:       ui.Hex("#cf4a3e"),
	lowBattery:    ui.Hex("#d93848"),
	charging:      ui.Hex("#189a5c"),
	amber:         ui.Hex("#d98218"),
	sidebar:       ui.Hex("#e9edf3"),
	settingsCard:  white.Alpha(0.90),
	mediaPreview:  ui.Hex("#e4e8f0"),
	popup:         ui.Hex("#f5f7fa"),
	cardTop:       white.Alpha(0.62),
	cardBottom:    white.Alpha(0.40),
	cardBorder:    white.Alpha(0.76),
	cardHighlight: white.Alpha(0.84),
	cardHover:     white.Alpha(0.28),
	pillBg:        white.Alpha(0.56),
	pillBorder:    white.Alpha(0.78),
	pillHover:     white.Alpha(0.82),
	hairline:      ink.Alpha(0.075),
}

var darkColors = appearanceColors{
	glass:         ui.Hex("#2d313c"),
	eyes:          ui.Hex("#f4f7fc"),
	problem:       ui.Hex("#f87171"),
	lowBattery:    ui.Hex("#fb7185"),
	charging:      ui.Hex("#4ade80"),
	amber:         ui.Hex("#fbbf24"),
	sidebar:       ui.Hex("#1c1f26"),
	settingsCard:  ui.Hex("#21242d"),
	mediaPreview:  ui.Hex("#13151b"),
	popup:         ui.Hex("#1f222b"),
	cardTop:       white.Alpha(0.085),
	cardBottom:    white.Alpha(0.042),
	cardBorder:    white.Alpha(0.11),
	cardHighlight: white.Alpha(0.10),
	cardHover:     white.Alpha(0.065),
	pillBg:        white.Alpha(0.09),
	pillBorder:    white.Alpha(0.14),
	pillHover:     white.Alpha(0.16),
	hairline:      white.Alpha(0.085),
}

func colorsFor(dark bool) *appearanceColors {
	if dark {
		return &darkColors
	}
	return &lightColors
}

var islandThemes = [2]*ui.Theme{islandTheme(false), islandTheme(true)}

var settingsThemes = func() [2]*ui.Theme {
	light, dark := *islandThemes[themeLight], *islandThemes[themeDark]
	light.Background = ui.Hex(settingsBackgroundLight)
	light.Surface = white.Alpha(0.85)
	light.SurfaceHover = ui.Hex("#e6ebf4")
	light.SurfacePressed = ui.Hex("#d8e1f0")
	light.Border = ink.Alpha(0.085)
	dark.Background = ui.Hex(settingsBackgroundDark)
	dark.Surface = ui.Hex("#252832")
	dark.SurfaceHover = ui.Hex("#323747")
	dark.SurfacePressed = ui.Hex("#495062")
	dark.Border = white.Alpha(0.09)
	return [2]*ui.Theme{&light, &dark}
}()

var panelThemes = func() [2]*ui.Theme {
	light, dark := *islandThemes[themeLight], *islandThemes[themeDark]
	light.Background, dark.Background = lightColors.popup, darkColors.popup
	return [2]*ui.Theme{&light, &dark}
}()

func panelTheme(c *ui.Context) *ui.Theme {
	if c.Theme().Dark {
		return panelThemes[themeDark]
	}
	return panelThemes[themeLight]
}

func (a *island) resolvedTheme() int {
	if a.settings.Theme == themeDark {
		return themeDark
	}
	if a.settings.Theme == themeSystem {
		isDark := a.isSystemDark
		if isDark == nil {
			isDark = mygo.Theme.IsDark
		}
		if isDark() {
			return themeDark
		}
	}
	return themeLight
}

func (a *island) applyTheme() {
	switch a.settings.Theme {
	case themeDark:
		mygo.Theme.SetSource(mygo.ThemeDark)
	case themeSystem:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	default:
		mygo.Theme.SetSource(mygo.ThemeLight)
	}
}
