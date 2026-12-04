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
	settingsBackgroundLight = "#f5f6f8"
	settingsBackgroundDark  = "#111317"
)

var (
	ink    = ui.Hex("#111318")
	muted  = ui.Hex("#64748b")
	accent = ui.Hex("#0071e3")
	white  = ui.RGB(255, 255, 255)
)

func islandTheme(dark bool) *ui.Theme {
	if dark {
		t := ui.DarkTheme()
		t.Text, t.TextMuted, t.Accent = ui.Hex("#f1f5f9"), ui.Hex("#8b95a7"), ui.Hex("#3b82f6")
		t.AccentHover, t.AccentPressed, t.AccentText = ui.Hex("#60a5fa"), ui.Hex("#2563eb"), white
		t.InactiveAccent = t.Accent
		t.Surface, t.SurfaceHover, t.SurfacePressed = ui.Hex("#191c23"), ui.Hex("#232732"), ui.Hex("#2e3443")
		t.Border, t.Focus, t.Selection = ui.Hex("#262b36"), t.Accent.Alpha(0.55), t.Accent.Alpha(0.24)
		t.Background = ui.Transparent
		t.Scrollbar = white.Alpha(0.16)
		t.FontSize, t.Radius = 13, 8
		return t
	}
	t := ui.LightTheme()
	t.Text, t.TextMuted, t.Accent = ink, muted, accent
	t.AccentHover, t.AccentPressed = ui.Hex("#0062c8"), ui.Hex("#0052a8")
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
	glass, eyes, problem, lowBattery, charging, amber     ui.Color
	sidebar, settingsCard, settingsCardBorder             ui.Color
	mediaPreview, popup                                   ui.Color
	cardTop, cardBottom, cardBorder, cardHighlight        ui.Color
	cardHover, pillBg, pillBorder, pillHover              ui.Color
	hairline                                              ui.Color
}

var lightColors = appearanceColors{
	glass:              white,
	eyes:               ui.RGB(48, 48, 48),
	problem:            ui.Hex("#dc2626"),
	lowBattery:         ui.Hex("#e11d48"),
	charging:           ui.Hex("#10b981"),
	amber:              ui.Hex("#d97706"),
	sidebar:            ui.Hex("#eaedf2"),
	settingsCard:       white,
	settingsCardBorder: ui.Hex("#0f172a").Alpha(0.08),
	mediaPreview:       ui.Hex("#f1f3f7"),
	popup:              ui.Hex("#ffffff"),
	cardTop:            ui.Transparent,
	cardBottom:         ui.Transparent,
	cardBorder:         ui.Transparent,
	cardHighlight:      ui.Transparent,
	cardHover:          ink.Alpha(0.035),
	pillBg:             ink.Alpha(0.05),
	pillBorder:         ink.Alpha(0.09),
	pillHover:          ink.Alpha(0.09),
	hairline:           ui.Hex("#0f172a").Alpha(0.075),
}

var darkColors = appearanceColors{
	glass:              ui.Hex("#1c1e26"),
	eyes:               ui.Hex("#f5f7fb"),
	problem:            ui.Hex("#f87171"),
	lowBattery:         ui.Hex("#fb7185"),
	charging:           ui.Hex("#34d399"),
	amber:              ui.Hex("#fbbf24"),
	sidebar:            ui.Hex("#161920"),
	settingsCard:       ui.Hex("#191c23"),
	settingsCardBorder: white.Alpha(0.08),
	mediaPreview:       ui.Hex("#13161c"),
	popup:              ui.Hex("#191c23"),
	cardTop:            ui.Transparent,
	cardBottom:         ui.Transparent,
	cardBorder:         ui.Transparent,
	cardHighlight:      ui.Transparent,
	cardHover:          white.Alpha(0.04),
	pillBg:             white.Alpha(0.06),
	pillBorder:         white.Alpha(0.11),
	pillHover:          white.Alpha(0.11),
	hairline:           white.Alpha(0.075),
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
	light.Surface = ui.Hex("#0f172a").Alpha(0.05)
	light.SurfaceHover = ui.Hex("#0f172a").Alpha(0.085)
	light.SurfacePressed = ui.Hex("#dfe4ec")
	light.Border = ui.Hex("#0f172a").Alpha(0.09)
	dark.Background = ui.Hex(settingsBackgroundDark)
	dark.Surface = ui.Hex("#222630")
	dark.SurfaceHover = ui.Hex("#2c313e")
	dark.SurfacePressed = ui.Hex("#454c5e")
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
