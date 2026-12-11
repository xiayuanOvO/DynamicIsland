package island

import (
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
)

func (a *island) stageLyrics(c *ui.Context, l playerLyricState, interactive bool) {
	const height float32 = stageMainHeight - stageMainPadTop - stageMainPadBottom
	const anchor = height * 0.48
	const lyricInset = 16
	bilingual := a.settings.ShowLyricTranslation && l.lines.HasTranslation()
	pitch, size, fade := float32(31), float32(13), float32(0.24)
	if bilingual {
		pitch, size, fade = 45, 12.5, 0.18
	}
	theme := c.Theme()
	colors := colorsFor(theme.Dark)
	reduceMotion := c.Preferences().ReduceMotion
	track := a.media.track
	canSeek := interactive && track.CanSeek()
	ui.Box(c.Key("stage-lyrics")).Width(stageRightWidth).Shrink(0).FillHeight().Children(func() {
		ui.Box(c.Key("divider")).Absolute().Left(0).Top(13).Bottom(13).Width(1).IgnoreInput(true).
			LinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
				{At: 0, Color: ui.Transparent}, {At: 0.22, Color: colors.hairline},
				{At: 0.78, Color: colors.hairline}, {At: 1, Color: ui.Transparent},
			}})

		viewport := ui.Box(c.Key(songForTrack(track))).Fill().Clip().Label("歌词").
			MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
				{At: 0, Color: ui.Transparent}, {At: fade, Color: white},
				{At: 1 - fade, Color: white}, {At: 1, Color: ui.Transparent},
			}})
		scroll := ui.Local(viewport, "scroll", func() playerLyricScroll { return playerLyricScroll{} })
		if interactive {
			scroll.update(c, viewport, l, track)
			viewport.HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind != ui.InputScroll || ev.DY == 0 {
					return false
				}
				scroll.browse(ev, pitch, float32(len(l.lines)-1))
				return true
			})
		} else {
			scroll.focus = float32(max(l.index, 0))
		}

		focus, active := scroll.focus, l.index
		if scroll.seeking {
			active = int(focus)
		}
		first := max(0, int(math.Ceil(float64(focus-anchor/pitch-0.5))))
		last := min(len(l.lines), int(math.Ceil(float64(focus+(height-anchor)/pitch+0.5))))
		viewport.Children(func() {
			for i := first; i < last; i++ {
				line := l.lines[i]
				if strings.TrimSpace(line.Text) == "" {
					continue
				}
				ctx := c.Key(i)
				var row ui.Element
				if canSeek {
					row = ui.ButtonBase(ctx).Label(line.Text).Cursor(ui.CursorPointer)
					if row.Clicked() {
						scroll.seek(c, a, l, i)
					}
				} else {
					row = ui.Box(ctx)
				}
				distance := float32(math.Abs(float64(float32(i) - focus)))
				alpha, weight := 0.68/(1+distance*(0.6+0.4*distance)), 450
				if i == active {
					alpha, weight = 1, 650
				} else if canSeek && row.Hovered() {
					alpha = max(alpha, 0.78)
				}
				row.Absolute().Top(anchor + (float32(i)-focus-0.5)*pitch).Left(lyricInset).Right(0).Height(pitch).
					Center().Opacity(alpha).Children(func() {
					content := ui.Column(c.Key("line")).FillWidth().Gap(1).AlignItems(ui.Start)
					if !reduceMotion && distance > 0 {
						scale := 0.94 + 0.06*max(0, 1-distance)
						content.TransformOrigin(0, 0.5).Scale(scale, scale)
					}
					content.Children(func() {
						ui.Text(c, line.Text).FillWidth().SingleLine().Ellipsis("…").TextAlign(ui.Start).
							FontSize(size).FontWeight(weight).TextColor(theme.Text)
						if translation := l.lines.TranslationAt(i); bilingual && translation != "" {
							ui.Text(c, translation).FillWidth().SingleLine().Ellipsis("…").TextAlign(ui.Start).
								FontSize(10.5).FontWeight(450).TextColor(theme.Text.Alpha(0.76))
						}
					})
				})
			}
		})
	})
}
