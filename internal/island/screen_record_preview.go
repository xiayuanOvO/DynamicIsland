package island

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"dynamicisland/internal/screenrec"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

const (
	recordPreviewMaxWidth  = 220
	recordPreviewMaxHeight = 140
	recordPreviewBorder    = 4
	recordPreviewRadius    = 10
	recordPreviewMargin    = 20
	recordPreviewHold      = 5 * time.Second
	recordPreviewResume    = 2 * time.Second
	recordPreviewSlide     = 220 * time.Millisecond
)

type recordPreviewToast struct {
	display mygo.Display
	cancel  context.CancelFunc
	win     *mygo.Window
	slide   *time.Timer

	status     string
	converting bool
	dismissAt  time.Time
	menuOpen   bool
	exiting    bool
}

func recordPreviewSize(width, height int) (int, int) {
	if width <= 0 || height <= 0 {
		width, height = 16, 9
	}
	const border = 2 * recordPreviewBorder
	scale := min(float64(recordPreviewMaxWidth-border)/float64(width), float64(recordPreviewMaxHeight-border)/float64(height))
	return max(120, int(math.Round(float64(width)*scale))+border),
		max(64, int(math.Round(float64(height)*scale))+border)
}

func recordPreviewBounds(display mygo.Display, width, height int) mygo.Rectangle {
	area := display.WorkArea
	if area.Width <= 0 || area.Height <= 0 {
		area = display.Bounds
	}
	return mygo.Rectangle{
		X:     max(area.X, area.X+area.Width-width-recordPreviewMargin),
		Y:     max(area.Y, area.Y+area.Height-height-recordPreviewMargin),
		Width: width, Height: height,
	}
}

func (p *recordPreviewToast) countdown(now time.Time, paused bool) (remaining time.Duration, expired bool) {
	if paused {
		p.dismissAt = time.Time{}
		return 0, false
	}
	if p.dismissAt.IsZero() {
		p.dismissAt = now.Add(recordPreviewResume)
	}
	remaining = p.dismissAt.Sub(now)
	return remaining, remaining <= 0
}

func (a *island) recordSaved(p *recordPreviewToast, path string) {
	if path == "" {
		return
	}
	r := &a.recording
	r.lastSaved = path
	if p == nil || r.preview != p {
		return
	}
	if a.settings.RecordAutoCopy {
		a.copyRecording(p, path, "视频")
	}
	if r.previewFn != nil {
		r.previewFn(path, p.display)
		return
	}
	if a.win == nil {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	p.cancel = cancel
	go func() {
		defer cancel()
		data, err := screenrec.GenerateThumbnail(ctx, path, recordPreviewMaxWidth*2)
		var frame image.Image
		if err == nil {
			frame, _ = png.Decode(bytes.NewReader(data))
		}
		mygo.RunOnMain(func() { a.showRecordPreview(p, path, frame) })
	}()
}

func (a *island) showRecordPreview(p *recordPreviewToast, path string, frame image.Image) {
	if a.recording.preview != p {
		return
	}
	p.cancel = nil
	var bitmap *ui.Bitmap
	var width, height int
	if frame != nil {
		bitmap = ui.NewBitmap(frame)
		width, height = frame.Bounds().Dx(), frame.Bounds().Dy()
	}
	width, height = recordPreviewSize(width, height)
	bounds := recordPreviewBounds(p.display, width, height)
	pos := mygo.Point{X: bounds.X, Y: bounds.Y}
	animate := !mygo.Theme.Preferences().ReduceMotion
	opacity := 1.0
	if animate {
		pos.X += recordPreviewMargin
		opacity = 0.02
	}
	p.dismissAt = time.Now().Add(recordPreviewHold)
	white := ui.RGB(255, 255, 255)

	win := mygo.NewWindow(mygo.WindowOptions{
		Title: "录屏预览", Hidden: true, Position: &pos, Width: width, Height: height,
		Frameless: true, Transparent: true, Panel: true, AlwaysOnTop: true,
		SkipTaskbar: true, DisableResize: true, DisableMove: true,
		DisableMaximize: true, DisableMinimize: true, DisableFullScreen: true,
		CornerRadius: recordPreviewRadius, BackgroundColor: "#00000000", Opacity: opacity,
		Content: ui.View(func(c *ui.Context) {
			c.Root().Background(ui.Transparent)
			label := "预览"
			if p.converting {
				label = "取消 GIF 转换"
			}
			button := ui.ButtonBase(c.Key("record-preview")).Fill().Label(label).
				Cursor(ui.CursorPointer).Radius(recordPreviewRadius).Clip().
				Background(white).Padding(recordPreviewBorder)
			button.Children(func() {
				ui.Column(c).Fill().Radius(recordPreviewRadius - recordPreviewBorder).Clip().
					Background(ui.RGB(25, 27, 32)).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					if bitmap != nil {
						ui.Image(c, bitmap).Fill().Fit(ui.Contain)
					} else {
						ui.Icon(c, playIcon).Size(24, 24).TextColor(white)
					}
					if p.status != "" {
						ui.Box(c).Absolute().Bottom(0).Left(0).Right(0).Height(24).Center().
							Background(ui.RGB(0, 0, 0).Alpha(0.76)).Children(func() {
							ui.Text(c, p.status).FontSize(11).TextColor(white)
						})
					}
				})
			})
			if p.exiting || a.recording.preview != p {
				return
			}
			if open := button.Clicked(); open || c.Shortcut(0, ui.KeyEscape) {
				p.win.Update(func() {
					if a.recording.preview == p {
						a.closeRecordPreview()
						if open && !p.converting {
							a.openRecordPreviewFile(path)
						}
					}
				})
				return
			}
			if p.converting {
				return
			}
			if button.RightClicked() || button.Shortcut(ui.Shift, ui.KeyF10) {
				p.menuOpen = true
				p.dismissAt = time.Time{}
				p.win.Update(func() { a.popupRecordPreviewMenu(p, path) })
				return
			}
			hovered := pointerOverWindow(p.win, button.Hovered())
			remaining, expired := p.countdown(c.Now(), hovered || p.menuOpen || button.Focused())
			if expired {
				p.exiting = true
				reduceMotion := c.Preferences().ReduceMotion
				p.win.Update(func() {
					if a.recording.preview != p {
						return
					}
					if reduceMotion {
						a.closeRecordPreview()
					} else {
						a.slideRecordPreview(p, bounds, false)
					}
				})
			} else if remaining > 0 {
				c.After(remaining)
			}
		}),
	})
	p.win = win
	makeIslandWindowBorderless(win)
	excludeWindowFromCapture(win)
	win.OnClosed(func() {
		if a.recording.preview == p {
			p.win = nil
			a.closeRecordPreview()
		}
	})
	win.ShowInactive()
	if animate {
		a.slideRecordPreview(p, bounds, true)
	}
}

func (a *island) slideRecordPreview(p *recordPreviewToast, bounds mygo.Rectangle, entering bool) {
	started := time.Now()
	var tick func()
	tick = func() {
		if a.recording.preview != p {
			return
		}
		t := min(1, float32(time.Since(started))/float32(recordPreviewSlide))
		if !entering && t >= 1 {
			a.closeRecordPreview()
			return
		}
		offset := ui.EaseIn(t)
		if entering {
			offset = 1 - ui.EaseOut(t)
		}
		// Fade within the right margin so the slide stays on the recording display.
		p.win.SetPosition(bounds.X+int(math.Round(float64(offset*recordPreviewMargin))), bounds.Y)
		p.win.SetOpacity(max(0.02, 1-float64(offset)))
		if t < 1 {
			p.slide = time.AfterFunc(windowFrameInterval, func() { mygo.RunOnMain(tick) })
		} else {
			p.slide = nil
			p.win.Invalidate()
		}
	}
	tick()
}

func (a *island) closeRecordPreview() {
	p := a.recording.preview
	if p == nil {
		return
	}
	a.recording.preview = nil
	if p.cancel != nil {
		p.cancel()
	}
	if p.slide != nil {
		p.slide.Stop()
	}
	if p.win != nil {
		p.win.Close()
	}
}

func (a *island) openRecordPreviewFile(path string) {
	if err := mygo.Shell.PreviewItem(path); err != nil {
		if err := mygo.Shell.OpenPath(path); err != nil {
			a.notifyScreenRecord("无法打开录屏", err.Error())
		}
	}
}

func (a *island) popupRecordPreviewMenu(p *recordPreviewToast, path string) {
	if a.recording.preview != p {
		return
	}
	reveal, trash := "在文件夹中显示", "移到回收站"
	if runtime.GOOS == "darwin" {
		reveal, trash = "在访达中显示", "移到废纸篓"
	}
	var chosen func()
	keepOpen := false
	item := func(label string, action func()) *mygo.MenuItem {
		return &mygo.MenuItem{
			Label: label,
			Click: func(*mygo.MenuItem, *mygo.Window) { chosen = action },
		}
	}
	mygo.NewMenu([]*mygo.MenuItem{
		item("复制视频", func() {
			keepOpen = true
			a.copyRecording(p, path, "视频")
		}),
		item("转为 GIF 并复制", func() {
			keepOpen = true
			a.convertRecordPreview(p, path)
		}),
		{Type: mygo.MenuItemSeparator},
		item("预览", func() { a.openRecordPreviewFile(path) }),
		item(reveal, func() { mygo.Shell.ShowItemInFolder(path) }),
		{Type: mygo.MenuItemSeparator},
		item(trash, func() {
			if err := mygo.Shell.TrashItem(path); err != nil {
				a.notifyScreenRecord("录屏移除失败", err.Error())
			} else if a.recording.lastSaved == path {
				a.recording.lastSaved = ""
			}
		}),
		item("关闭", func() {}),
	}).Popup(p.win)
	if a.recording.preview != p {
		return
	}
	p.menuOpen = false
	if chosen == nil {
		p.win.Invalidate()
		return
	}
	chosen()
	if keepOpen {
		p.win.Invalidate()
	} else if a.recording.preview == p {
		a.closeRecordPreview()
	}
}

func (a *island) copyRecording(p *recordPreviewToast, path, kind string) {
	write := a.recording.writeClipboardFn
	if write == nil {
		write = writeClipboardEntry
	}
	if _, err := os.Stat(path); err != nil {
		p.status = "无法读取" + kind
		a.notifyScreenRecord(p.status, "请检查文件是否已移动或删除")
		return
	}
	abs, err := filepath.Abs(path)
	var data transfer.Data
	if err == nil {
		data, err = transfer.FileData(abs)
	}
	if err == nil {
		err = write(data)
	}
	if err != nil {
		p.status = kind + "复制失败"
		a.notifyScreenRecord(p.status, "请在录屏保存目录中复制文件")
		return
	}
	p.status = "已复制" + kind
}

func (a *island) convertRecordPreview(p *recordPreviewToast, path string) {
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.converting = true
	p.status = "转换中，点击取消"
	a.runRecordAsync(func() func() {
		defer cancel()
		gif, err := screenrec.ConvertGIF(ctx, path)
		return func() {
			if a.recording.preview != p {
				return
			}
			p.cancel = nil
			p.converting = false
			p.dismissAt = time.Now().Add(recordPreviewHold)
			if err != nil {
				p.status = "GIF 转换失败"
				a.notifyScreenRecord(p.status, err.Error())
			} else {
				a.copyRecording(p, gif, "GIF")
			}
			p.win.Invalidate()
		}
	})
}
