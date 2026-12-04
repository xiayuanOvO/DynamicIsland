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
	settingsBackgroundLight = "#f6f5f1"
	settingsBackgroundDark  = "#0d0e11"
)

var (
	ink    = ui.Hex("#141518")
	muted  = ui.Hex("#71747d")
	accent = ui.Hex("#e04a2b")
	white  = ui.RGB(255, 255, 255)
)

func islandTheme(dark bool) *ui.Theme {
	if dark {
		t := ui.DarkTheme()
		t.Text, t.TextMuted, t.Accent = ui.Hex("#f3f4f6"), ui.Hex("#7d8290"), ui.Hex("#ff5c39")
		t.AccentHover, t.AccentPressed, t.AccentText = ui.Hex("#ff7456"), ui.Hex("#e54624"), white
		t.InactiveAccent = t.Accent
		t.Surface, t.SurfaceHover, t.SurfacePressed = ui.Hex("#17191f"), ui.Hex("#20232b"), ui.Hex("#2a2e39")
		t.Border, t.Focus, t.Selection = ui.Hex("#252831"), t.Accent.Alpha(0.55), t.Accent.Alpha(0.24)
		t.Background = ui.Transparent
		t.Scrollbar = white.Alpha(0.16)
		t.FontSize, t.Radius = 13, 8
		return t
	}
	t := ui.LightTheme()
	t.Text, t.TextMuted, t.Accent = ink, muted, accent
	t.AccentHover, t.AccentPressed = ui.Hex("#c93d20"), ui.Hex("#b23318")
	t.InactiveAccent = accent
	t.AccentText = white
	t.Background = ui.Transparent
	t.InverseText = white
	t.Surface = ink.Alpha(0.04)
	t.SurfaceHover = ink.Alpha(0.075)
	t.SurfacePressed = ink.Alpha(0.11)
	t.Border = ink.Alpha(0.09)
	t.Focus = accent.Alpha(0.42)
	t.Scrollbar = ink.Alpha(0.16)
	t.FontSize, t.Radius = 13, 8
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
	problem:       ui.Hex("#cf3a2f"),
	lowBattery:    ui.Hex("#d92d3f"),
	charging:      ui.Hex("#128f55"),
	amber:         ui.Hex("#c97610"),
	sidebar:       ui.Hex("#eeede8"),
	settingsCard:  ui.Transparent,
	mediaPreview:  ui.Hex("#efeee9"),
	popup:         ui.Hex("#f6f5f1"),
	cardTop:       ui.Transparent,
	cardBottom:    ui.Transparent,
	cardBorder:    ui.Transparent,
	cardHighlight: ui.Transparent,
	cardHover:     ink.Alpha(0.035),
	pillBg:        ink.Alpha(0.05),
	pillBorder:    ink.Alpha(0.09),
	pillHover:     ink.Alpha(0.09),
	hairline:      ink.Alpha(0.095),
}

var darkColors = appearanceColors{
	glass:         ui.Hex("#1c1e26"),
	eyes:          ui.Hex("#f5f7fb"),
	problem:       ui.Hex("#ff6464"),
	lowBattery:    ui.Hex("#ff5470"),
	charging:      ui.Hex("#34d399"),
	amber:         ui.Hex("#f5b82e"),
	sidebar:       ui.Hex("#111217"),
	settingsCard:  ui.Transparent,
	mediaPreview:  ui.Hex("#13151b"),
	popup:         ui.Hex("#111318"),
	cardTop:       ui.Transparent,
	cardBottom:    ui.Transparent,
	cardBorder:    ui.Transparent,
	cardHighlight: ui.Transparent,
	cardHover:     white.Alpha(0.04),
	pillBg:        white.Alpha(0.06),
	pillBorder:    white.Alpha(0.11),
	pillHover:     white.Alpha(0.11),
	hairline:      white.Alpha(0.095),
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
	light.Surface = ink.Alpha(0.045)
	light.SurfaceHover = ink.Alpha(0.08)
	light.SurfacePressed = ui.Hex("#e2e0d9")
	light.Border = ink.Alpha(0.09)
	dark.Background = ui.Hex(settingsBackgroundDark)
	dark.Surface = ui.Hex("#1a1c24")
	dark.SurfaceHover = ui.Hex("#262936")
	dark.SurfacePressed = ui.Hex("#434859")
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
