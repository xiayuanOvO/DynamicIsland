package island

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	monitorWidth  = 336
	monitorHeight = 178
	monitorPoints = 30
)

// The monitor and the windows it observes all paint on the UI thread.
// Only the monitor schedules a wakeup, even when the island is idle.
type performanceMonitor struct {
	win          *mygo.Window
	nextSample   time.Time
	prev         performanceSample
	lastFrame    time.Time
	frames       int
	fullscreen   bool
	hz, cpu, rss monitorSeries
	alloc, gc    string
}

type monitorSeries []float64

func (a *island) showPerformanceMonitor(show bool) {
	if !show {
		if m := a.monitor; m != nil && m.win != nil {
			m.win.Update(m.win.Close)
		}
		a.monitor = nil
		return
	}
	m := &performanceMonitor{}
	a.monitor = m
	if a.settingsWindow == nil {
		return
	}
	// Create the panel after the settings window finishes building.
	a.settingsWindow.Update(func() {
		area := mygo.Screen.DisplayMatching(a.win.Bounds()).WorkArea
		pos := mygo.Point{X: area.X + max(0, area.Width-monitorWidth-16), Y: area.Y + 16}
		m.win = mygo.NewWindow(mygo.WindowOptions{
			Title: "性能监控", Content: ui.View(func(c *ui.Context) { m.view(c, a) }),
			Position: &pos, Width: monitorWidth, Height: monitorHeight,
			Hidden: true, Frameless: true, Transparent: true, Panel: true, AlwaysOnTop: true,
			SkipTaskbar: true, DisableResize: true, DisableMaximize: true,
			DisableMinimize: true, DisableFullScreen: true,
			CornerRadius: 16, BackgroundColor: "#00000000", Vibrancy: mygo.VibrancyHUD,
		})
		makeIslandWindowBorderless(m.win)
		configureFloatingWindow(m.win)
		m.win.SetActiveAppearance(true)
		m.win.OnClosed(func() {
			if a.monitor == m {
				a.monitor = nil
			}
			if a.settingsWindow != nil {
				a.settingsWindow.Invalidate()
			}
		})
		m.win.ShowInactive()
	})
}

// A partial repaint can run just the animated drawing. All drawings of
// the same window frame share Painter.Now(), including the root callback.
func (m *performanceMonitor) frame(at time.Time) {
	if m != nil && !m.lastFrame.Equal(at) {
		m.lastFrame = at
		m.frames++
	}
}

func (m *performanceMonitor) sample(next performanceSample, fullscreen bool) {
	prev := m.prev
	m.prev = next
	m.cpu.add(next.cpuPercent(prev))
	if next.rss > 0 {
		m.rss.add(float64(next.rss) / mib)
	} else {
		m.rss = nil
	}
	elapsed := next.at.Sub(prev.at).Seconds()
	if prev.at.IsZero() || fullscreen != m.fullscreen {
		// Don't combine paints from two different windows in one rate.
		m.hz = nil
	} else {
		m.hz.add(float64(m.frames) / elapsed)
	}
	m.frames, m.fullscreen = 0, fullscreen
	m.alloc, m.gc = "—", "—"
	if !prev.at.IsZero() {
		m.alloc = fmt.Sprintf("%.1f MiB/s", float64(next.allocated-prev.allocated)/mib/elapsed)
		m.gc = fmt.Sprintf("%.1f 次/s", float64(next.gc-prev.gc)/elapsed)
	}
}

func (s *monitorSeries) add(value float64) {
	if value < 0 {
		*s = nil
		return
	}
	if len(*s) == monitorPoints {
		copy(*s, (*s)[1:])
		(*s)[monitorPoints-1] = value
		return
	}
	*s = append(*s, value)
}

func (s monitorSeries) metric(c *ui.Context, label, unit string, color ui.Color, zeroBased bool) {
	ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(3).Children(func() {
		ui.Text(c, label).FontSize(11.5).TextColor(c.Theme().TextMuted)
		value := "—"
		if len(s) > 0 {
			value = fmt.Sprintf("%.1f", s[len(s)-1])
		}
		ui.Row(c).FillWidth().AlignItems(ui.Baseline).Gap(3).Children(func() {
			ui.Text(c, value).FontSize(18).FontWeight(650).FontFeatures("tnum").SingleLine()
			ui.Text(c, unit).FontSize(11).TextColor(c.Theme().TextMuted)
		})
		ui.Box(c).FillWidth().Height(24).Draw(func(p *ui.Painter, r ui.Rect) {
			p.Line(r.X, r.Y+r.H-2, r.X+r.W, r.Y+r.H-2, 1, color.Alpha(0.18))
			if len(s) == 0 {
				return
			}
			low, high := slices.Min(s), slices.Max(s)
			if zeroBased {
				low = 0
			}
			var points [monitorPoints][2]float32
			for i, v := range s {
				x := r.X + r.W - 2 - (r.W-4)*float32(len(s)-1-i)/(monitorPoints-1)
				y := r.Y + r.H - 2 - (r.H-4)*float32((v-low)/max(1, high-low))
				points[i] = [2]float32{x, y}
			}
			p.StrokePolyline(points[:len(s)], 1.5, color)
			last := points[len(s)-1]
			p.Fill(ui.Rect{X: last[0] - 2, Y: last[1] - 2, W: 4, H: 4}, color, 2)
		})
	})
}

func (m *performanceMonitor) view(c *ui.Context, a *island) {
	c.SetTheme(islandThemes[a.resolvedTheme()])
	c.Root().Background(ui.Transparent)
	if !c.Now().Before(m.nextSample) {
		m.sample(samplePerformance(false), a.player != nil)
		m.nextSample = c.Now().Add(time.Second)
	}
	c.After(m.nextSample.Sub(c.Now()))

	t := c.Theme()
	colors := colorsFor(t.Dark)
	bg := colors.glass.Alpha(0.95)
	if c.Vibrancy() {
		bg = colors.glass.Alpha(0.68)
	}
	ui.Column(c.Key("monitor")).Fill().Radius(16).Clip().DragWindow().
		Background(bg).Border(1, colors.hairline).Padding(6, 15, 12).Children(func() {
		ui.Row(c).FillWidth().Height(32).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, "性能监控").FontSize(13).FontWeight(650)
			ui.Text(c, "近 30 秒").Grow(1).FontSize(11).TextColor(t.TextMuted)
			if iconButton(c.Key("close"), playerCloseIcon, "关闭性能监控").Size(28, 28).Clicked() || c.Shortcut(0, ui.KeyEscape) {
				a.showPerformanceMonitor(false)
			}
		})
		ui.Row(c).FillWidth().MarginTop(5).Gap(16).Children(func() {
			window := "主窗重绘"
			if m.fullscreen {
				window = "全屏重绘"
			}
			m.hz.metric(c, window, "Hz", t.Accent, true)
			m.cpu.metric(c, "CPU", "%", colors.charging, true)
			m.rss.metric(c, "常驻内存", "MiB", colors.amber, false)
		})
		ui.Box(c).FillWidth().Height(1).Margin(9, 0).Background(colors.hairline)
		stat := func(label, value string) {
			ui.Row(c).Grow(1).Basis(0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, label).Grow(1).FontSize(11.5).TextColor(t.TextMuted)
				ui.Text(c, value).FontSize(12).FontFeatures("tnum").SingleLine()
			})
		}
		ui.Row(c).FillWidth().Gap(24).Children(func() {
			stat("Go 堆", fmt.Sprintf("%.1f MiB", float64(m.prev.heap)/mib))
			stat("分配", m.alloc)
		})
		ui.Row(c).FillWidth().MarginTop(5).Gap(24).Children(func() {
			stat("协程", fmt.Sprint(m.prev.goroutines))
			stat("GC", m.gc)
		})
	})
}
