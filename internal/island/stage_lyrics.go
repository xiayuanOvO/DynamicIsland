package island

import (
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
)

func (a *island) stageLyrics(c *ui.Context, l playerLyricState) {
	const height = stageMainHeight - stageMainPadTop - stageMainPadBottom
	const pitch, anchor float32 = 46, height / 2
	const visibleSpan = anchor/pitch + 0.5
	theme := c.Theme()
	colors := colorsFor(theme.Dark)
	track := a.media.track
	canSeek := track.CanSeek()
	ui.Box(c.Key("stage-lyrics")).Width(stageRightWidth).Shrink(0).FillHeight().Children(func() {
		ui.Box(c.Key("divider")).Absolute().Left(-stageSplitGap / 2).Top(8).Bottom(8).Width(1).
			Background(colors.hairline).IgnoreInput(true)

		viewport := ui.Box(c.Key(songForTrack(track))).Fill().Clip().Label("歌词").
			MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
				{At: 0, Color: ui.Transparent}, {At: 0.12, Color: white},
				{At: 0.88, Color: white}, {At: 1, Color: ui.Transparent},
			}})
		scroll := ui.Local(viewport, "scroll", func() playerLyricScroll { return playerLyricScroll{} })
		scroll.update(c, viewport, l, track)
		viewport.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind != ui.InputScroll || ev.DY == 0 {
				return false
			}
			scroll.browse(ev, pitch, float32(len(l.lines)-1))
			return true
		})

		focus, active := scroll.focus, l.index
		if scroll.seeking {
			active = int(focus)
		}
		first := max(0, int(math.Ceil(float64(focus-visibleSpan))))
		last := min(len(l.lines), int(math.Ceil(float64(focus+visibleSpan))))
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
				alpha, weight := 0.8/(1+distance*0.65), 550
				if i == active {
					alpha, weight = 1, 650
				} else if canSeek && row.Hovered() {
					alpha = max(alpha, 0.85)
				}
				row.Absolute().Top(anchor + (float32(i)-focus-0.5)*pitch).Left(0).Right(0).Height(pitch).
					Column().AlignItems(ui.Start).Justify(ui.Center).Gap(1).Opacity(alpha).Children(func() {
					ui.Text(c, line.Text).FillWidth().SingleLine().Ellipsis("…").TextAlign(ui.Start).
						FontSize(14).FontWeight(weight).TextColor(theme.Text)
					if translation := l.lines.TranslationAt(i); a.settings.ShowLyricTranslation && translation != "" {
						ui.Text(c, translation).FillWidth().SingleLine().Ellipsis("…").TextAlign(ui.Start).
							FontSize(10.5).FontWeight(500).TextColor(theme.Text.Alpha(0.76))
					}
				})
			}
		})
	})
}
