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
	settingsBackgroundLight = "#f4f3ef"
	settingsBackgroundDark  = "#111217"
)

var (
	ink    = ui.Hex("#18191e")
	muted  = ui.Hex("#6a6d76")
	accent = ui.Hex("#df4e32")
	white  = ui.RGB(255, 255, 255)
)

func islandTheme(dark bool) *ui.Theme {
	if dark {
		t := ui.DarkTheme()
		t.Text, t.TextMuted, t.Accent = ui.Hex("#f3f4f7"), ui.Hex("#8e93a2"), ui.Hex("#ff6b4a")
		t.AccentHover, t.AccentPressed, t.AccentText = ui.Hex("#ff8569"), ui.Hex("#e55333"), white
		t.InactiveAccent = t.Accent
		t.Surface, t.SurfaceHover, t.SurfacePressed = ui.Hex("#1f212a"), ui.Hex("#282b36"), ui.Hex("#323644")
		t.Border, t.Focus, t.Selection = ui.Hex("#2f3340"), t.Accent.Alpha(0.55), t.Accent.Alpha(0.26)
		t.Background = ui.Transparent
		t.Scrollbar = white.Alpha(0.18)
		t.FontSize, t.Radius = 13, 10
		return t
	}
	t := ui.LightTheme()
	t.Text, t.TextMuted, t.Accent = ink, muted, accent
	t.AccentHover, t.AccentPressed = ui.Hex("#c94025"), ui.Hex("#b3351c")
	t.InactiveAccent = accent
	t.AccentText = white
	t.Background = ui.Transparent
	t.InverseText = white
	t.Surface = white.Alpha(0.54)
	t.SurfaceHover = white.Alpha(0.78)
	t.SurfacePressed = ink.Alpha(0.08)
	t.Border = ink.Alpha(0.085)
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
	problem:       ui.Hex("#cf3f34"),
	lowBattery:    ui.Hex("#d93244"),
	charging:      ui.Hex("#169c5e"),
	amber:         ui.Hex("#d98218"),
	sidebar:       ui.Hex("#eae8e2"),
	settingsCard:  white.Alpha(0.92),
	mediaPreview:  ui.Hex("#e7e5de"),
	popup:         ui.Hex("#f7f6f2"),
	cardTop:       white.Alpha(0.76),
	cardBottom:    white.Alpha(0.52),
	cardBorder:    white.Alpha(0.88),
	cardHighlight: white.Alpha(0.92),
	cardHover:     white.Alpha(0.32),
	pillBg:        white.Alpha(0.64),
	pillBorder:    white.Alpha(0.86),
	pillHover:     white.Alpha(0.88),
	hairline:      ink.Alpha(0.07),
}

var darkColors = appearanceColors{
	glass:         ui.Hex("#262933"),
	eyes:          ui.Hex("#f5f7fb"),
	problem:       ui.Hex("#ff6b6b"),
	lowBattery:    ui.Hex("#ff5c77"),
	charging:      ui.Hex("#34d399"),
	amber:         ui.Hex("#fbbf24"),
	sidebar:       ui.Hex("#16181f"),
	settingsCard:  ui.Hex("#1b1d25"),
	mediaPreview:  ui.Hex("#0d0e13"),
	popup:         ui.Hex("#191b22"),
	cardTop:       white.Alpha(0.072),
	cardBottom:    white.Alpha(0.032),
	cardBorder:    white.Alpha(0.10),
	cardHighlight: white.Alpha(0.11),
	cardHover:     white.Alpha(0.065),
	pillBg:        white.Alpha(0.08),
	pillBorder:    white.Alpha(0.13),
	pillHover:     white.Alpha(0.15),
	hairline:      white.Alpha(0.08),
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
	light.Surface = white.Alpha(0.88)
	light.SurfaceHover = ui.Hex("#ebe8e1")
	light.SurfacePressed = ui.Hex("#e0dcd4")
	light.Border = ink.Alpha(0.08)
	dark.Background = ui.Hex(settingsBackgroundDark)
	dark.Surface = ui.Hex("#222530")
	dark.SurfaceHover = ui.Hex("#2d3140")
	dark.SurfacePressed = ui.Hex("#474c5e")
	dark.Border = white.Alpha(0.085)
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
