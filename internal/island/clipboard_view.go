package island

import (
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

const (
	clipboardPanelHeight           = 360
	clipboardImagePreviewWidth     = panelBodyWidth - 16
	clipboardImagePreviewMinHeight = 76
	clipboardImagePreviewMaxHeight = 168
)

func clipboardImagePreviewHeight(width, height int) float32 {
	if width <= 0 || height <= 0 {
		return clipboardImagePreviewMinHeight
	}
	scaled := float32(height) * float32(clipboardImagePreviewWidth) / float32(width)
	return min(clipboardImagePreviewMaxHeight, max(clipboardImagePreviewMinHeight, scaled))
}

var (
	clearClipboardIcon = svg(`<path d="M4 6h16M4 12h9M4 18h9m3-5 5 5m0-5-5 5"/>`)
	pinIcon            = svg(`<path d="M12 17v5M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1-1 2 2 0 0 0 0-4H8a2 2 0 0 0 0 4 1 1 0 0 1 1 1z"/>`)
	pinnedIcon         = svg(`<path d="M12 17v5"/><path d="M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1-1 2 2 0 0 0 0-4H8a2 2 0 0 0 0 4 1 1 0 0 1 1 1z" fill="currentColor"/>`)
)

func (a *island) openClipboard(fromShortcut bool) {
	if !a.clipboard.Recording {
		return
	}
	a.editingWidgets = false
	a.todos.open = false
	a.todos.draft, a.todos.leaving = nil, nil
	a.idle.weatherOpen = false
	history := &a.clipboard
	if !history.open {
		history.query = ""
		a.refreshClipboardEntries(true)
		history.confirmClear, history.pendingPaste = false, nil
		history.pasteTarget = clipboardPasteTarget{}
	}
	if a.win != nil && (!history.open || fromShortcut) {
		if target := captureClipboardPasteTarget(); target != (clipboardPasteTarget{}) {
			history.pasteTarget = target
		}
	}
	history.open, history.focusSearch = true, true
	history.openedByShortcut = fromShortcut
	a.showPanel()
}

func (a *island) clipboardSettings(c *ui.Context) {
	history := &a.clipboard
	row := settingsRow(c.Key("clipboard-recording"))
	row.Children(func() {
		if history.loadFailed {
			ui.Text(c, history.problem).Grow(1).FontSize(11).TextColor(colorsFor(c.Theme().Dark).problem)
			confirm := ui.Local(row, "confirm-reset", func() bool { return false })
			if ui.Button(c.Key("reset-history"), "清空历史…").Height(40).Clicked() {
				*confirm = true
			}
			if ui.AlertDialog(c, confirm, "清空剪贴板历史？", "", "清空历史", "取消") == 0 &&
				a.resetClipboard() {
				c.Announce("剪贴板历史已清空")
			}
			return
		}
		var label ui.Element
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			label = ui.Text(c, "记录剪贴板").FontSize(13).TextColor(c.Theme().Text)
			if history.problem != "" {
				ui.Text(c, history.problem).FontSize(11).TextColor(colorsFor(c.Theme().Dark).problem)
			}
		})
		recording := history.Recording
		if ui.Switch(c.Key("record"), &recording).LabelledBy(label).Changed() {
			next := history.clipboardState
			next.Recording = recording
			if !a.saveClipboardSettings(next) {
				return
			}
			a.syncClipboardRecording()
			if !recording {
				history.open, history.confirmClear = false, false
			}
			if a.tray != nil {
				a.tray.SetMenu(a.trayMenu())
			}
			if a.win != nil {
				a.win.Invalidate()
			}
		}
	})
	if !history.loadFailed {
		settingsDivider(c)
		a.clipboardShortcutSettings(c)
	}
}

func (a *island) clipboardCardInSlot(c *ui.Context, slot panelWidgetSlot, progress, opacity float32, interactive bool) ui.Element {
	previewHeight := slot.rect.H
	height := previewHeight + (clipboardPanelHeight-previewHeight)*progress
	surface := panelCardSurface(c.Key("clipboard-surface"), progress, slot.rect.W, height).
		Label("剪贴板卡片").Opacity(opacity).
		IgnoreInput(a.todos.open || a.idle.weatherOpen || opacity < panelCardInputStart)
	surface.Children(func() {
		if progress < panelCardPreviewEnd {
			a.clipboardPreviewCardWithSize(c, previewHeight, 1-animationPhase(progress, 0, panelCardPreviewEnd), slot.size, writeClipboardEntry)
		}
		if progress > panelCardPreviewEnd {
			interactive = interactive && a.clipboard.open && progress >= panelCardInputStart
			ui.Column(c.Key("clipboard-detail")).Absolute().Top(0).Left(0).Right(0).
				Height(clipboardPanelHeight).Opacity(animationPhase(progress, panelCardPreviewEnd, panelCardDetailEnd)).
				IgnoreInput(!interactive).Children(func() { a.clipboardView(c, interactive, writeClipboardEntry) })
		}
	})
	return surface
}

func (a *island) clipboardPreviewCard(c *ui.Context, height, opacity float32, write func(transfer.Data) error) {
	a.clipboardPreviewCardWithSize(c, height, opacity, a.effectiveWidgetSize(widgetClipboard), write)
}

func (a *island) clipboardPreviewCardWithSize(c *ui.Context, height, opacity float32, size widgetSize, write func(transfer.Data) error) {
	history := &a.clipboard
	if !history.previewLoaded && history.store != nil {
		a.refreshClipboardPreview()
	}
	dragging := a.widgetDrag.active() || a.editingWidgets
	colors := colorsFor(c.Theme().Dark)
	small := size == widgetSizeSmall
	maxRows := clipboardPreviewRows
	showTime := false
	if size == widgetSizeLarge {
		maxRows = clipboardLargePreviewRows
		showTime = true
	} else if size == widgetSizeMedium {
		showTime = true
	}
	padV, padH := float32(10), float32(12)
	headH := float32(22)
	rowH := float32(todoPreviewRowHeight)
	if small {
		rowH = 29
	}
	card := ui.Column(c.Key("clipboard-card")).Absolute().Top(0).Left(0).Right(0).
		Height(height).Padding(padV, padH).Gap(5).Radius(widgetCardRadius).
		Opacity(opacity).IgnoreInput(history.open || dragging)
	if card.Hovered() && !dragging {
		card.Background(colors.cardHover)
	}
	card.Children(func() {
		heading := ui.ButtonBase(c.Key("clipboard-preview-heading")).Row().FillWidth().Height(headH).Shrink(0).
			Gap(7).AlignItems(ui.Center).Justify(ui.Start).Radius(6).Cursor(ui.CursorPointer).Label("查看剪贴板历史")
		heading.Children(func() {
			widgetHeaderBadge(c, clipboardIcon, 12)
			ui.Text(c, "剪贴板历史").SingleLine().FontSize(11.5).FontWeight(650).TextColor(c.Theme().Text)
		})
		if heading.Clicked() && !a.widgetDrag.suppressClick && !dragging {
			a.openClipboard(false)
		}
		ui.Box(c).FillWidth().Height(1).Shrink(0).Background(colors.hairline)
		if len(history.preview) == 0 {
			empty := ui.ButtonBase(c.Key("clipboard-preview-empty")).FillWidth().Grow(1).Center().
				Cursor(ui.CursorPointer).Label("查看剪贴板历史")
			empty.Children(func() {
				ui.Text(c, "暂无记录").FontSize(11.5).TextColor(c.Theme().TextMuted)
			})
			if empty.Clicked() && !a.widgetDrag.suppressClick && !dragging {
				a.openClipboard(false)
			}
			return
		}
		renderRows := func() {
			for i, entry := range history.preview {
				if i >= maxRows {
					break
				}
				text := entry.Preview
				dimensions := ""
				if entry.Width != 0 {
					if text == "" {
						text = "图片"
					}
					dimensions = fmt.Sprintf("%d × %d", entry.Width, entry.Height)
				}
				label := text
				if dimensions != "" {
					label += " " + dimensions
				}
				item := ui.ButtonBase(c.Key(entry.ID)).Row().FillWidth().Height(rowH).Shrink(0).
					Padding(0, 6).Gap(7).AlignItems(ui.Center).Radius(8).Cursor(ui.CursorPointer).
					Label("复制 " + label)
				if item.Hovered() && !dragging {
					item.Background(colors.pillHover)
				}
				item.Children(func() {
					if entry.Width != 0 {
						thumbW, thumbH := float32(28), float32(22)
						if small {
							thumbW, thumbH = 22, 18
						}
						thumb := ui.Box(c.Key("thumb")).Size(thumbW, thumbH).Shrink(0).Radius(5).Clip().Center().
							Background(colors.glass.Alpha(0.45)).Border(0.75, colors.hairline)
						thumb.Children(func() {
							visual := a.clipboardPreview(entry.ID)
							if visual != nil && visual.source != nil {
								ui.Image(c, visual.source).Fill().Fit(ui.Contain)
								return
							}
							ui.Icon(c, imageIcon).Size(11, 11).TextColor(c.Theme().TextMuted)
						})
					}
					if small {
						ui.Text(c, text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").
							FontSize(12).FontWeight(500).TextColor(c.Theme().Text)
						if !entry.CopiedAt.IsZero() {
							ui.Text(c, entry.CopiedAt.Local().Format("15:04")).Shrink(0).
								FontSize(10).FontFeatures("tnum").TextColor(c.Theme().TextMuted)
						}
					} else {
						ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
							ui.Text(c, text).SingleLine().Ellipsis("…").FontSize(12).FontWeight(550).TextColor(c.Theme().Text)
							if dimensions != "" {
								ui.Text(c, dimensions).SingleLine().FontSize(9.5).FontFeatures("tnum").TextColor(c.Theme().TextMuted)
							}
						})
						if showTime && !entry.CopiedAt.IsZero() {
							ui.Text(c, entry.CopiedAt.Local().Format("15:04")).Shrink(0).FontSize(10).FontFeatures("tnum").TextColor(c.Theme().TextMuted)
						}
					}
				})
				if item.Clicked() && !a.widgetDrag.suppressClick && !dragging {
					a.useClipboardEntry(c, entry, false, write)
				}
			}
		}
		if small {
			ui.Column(c.Key("clipboard-preview-rows")).FillWidth().Grow(1).MinHeight(0).Gap(1).Children(func() {
				renderRows()
				if spacer := ui.Box(c.Key("clipboard-preview-spacer")).FillWidth().Grow(1).MinHeight(0).Cursor(ui.CursorPointer); spacer.Clicked() && !a.widgetDrag.suppressClick && !dragging {
					a.openClipboard(false)
				}
			})
		} else {
			ui.Scroll(c.Key("clipboard-preview-list")).FillWidth().Grow(1).MinHeight(0).Children(func() {
				renderRows()
				if size != widgetSizeLarge {
					if spacer := ui.Box(c.Key("clipboard-preview-spacer")).FillWidth().Grow(1).MinHeight(0).Cursor(ui.CursorPointer); spacer.Clicked() && !a.widgetDrag.suppressClick && !dragging {
						a.openClipboard(false)
					}
				}
			})
		}
	})
}

func (a *island) clipboardView(c *ui.Context, interactive bool, write func(transfer.Data) error) {
	history := &a.clipboard
	ui.Themed(c.Key("clipboard-history"), panelTheme(c)).FillWidth().Height(clipboardPanelHeight).
		Shrink(0).Gap(8).Background(ui.Transparent).Children(func() {
		var search ui.Element
		if !history.confirmClear {
			ui.Row(c.Key("toolbar")).FillWidth().Height(40).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
				if iconButton(c.Key("back"), backIcon, "返回岛面板").Size(40, 40).Clicked() {
					history.open, history.confirmClear = false, false
				}
				search = ui.SearchField(c.Key("search"), &history.query).Grow(1).MinWidth(0).Height(36).
					Label("搜索剪贴板历史").Placeholder("搜索记录")
				if history.hasEntries && iconButton(c.Key("clear"), clearClipboardIcon, "清空历史").Size(40, 40).Clicked() {
					history.confirmClear = true
				}
			})
		}
		if history.confirmClear {
			ui.Column(c.Key("confirm-clear")).FillWidth().Grow(1).Justify(ui.Center).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Text(c, "清空所有剪贴板历史？").FontSize(13).TextColor(c.Theme().Text)
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c.Key("cancel"), "取消").Height(40).AutoFocus().Clicked() {
						history.confirmClear = false
						history.focusSearch = true
					}
					if ui.Button(c.Key("confirm"), "清空历史").Height(40).Clicked() {
						if err := history.store.clear(); err != nil {
							log.Printf("clear clipboard history: %v", err)
							history.problem = "清空历史失败"
						} else {
							a.refreshClipboardEntries(true)
							c.Invalidate()
							history.confirmClear = false
							history.focusSearch = true
							c.Announce("剪贴板历史已清空")
						}
					}
				})
			})
		} else {
			reveal := history.focusSearch && interactive
			if reveal {
				search.Focus()
				history.focusSearch = false
			}
			if search.Changed() {
				a.refreshClipboardEntries(true)
				reveal = true
			} else if history.hoverSelection != 0 {
				history.selected = history.hoverSelection
			}
			history.hoverSelection = 0
			entries := history.entries
			selected := history.selectedIndex()
			if len(entries) == 0 {
				empty := "暂无剪贴板历史"
				if strings.TrimSpace(history.query) != "" {
					empty = "未找到匹配记录"
				}
				ui.Box(c).FillWidth().Grow(1).Center().Children(func() {
					ui.Text(c, empty).FontSize(13).TextColor(c.Theme().TextMuted)
				})
			} else {
				entry := entries[selected]
				history.selected = entry.ID
				if interactive && history.pendingPaste == nil && (search.Submitted() || c.Shortcut(0, ui.KeyEnter)) {
					history.pendingPaste = &entry
				}
				if reveal {
					history.list.ScrollIntoView(selected)
				}
				history.list.KeepOffset = true
				history.list.EndReached = nil
				if interactive && history.hasMore {
					history.list.NearEnd = 2
					history.list.EndReached = func(int) { a.loadMoreClipboardEntries() }
				}
				list := ui.List(c.Key("entries"), &history.list, len(entries)).
					ItemKey(func(index int) any { return entries[index].ID }).FillWidth().Grow(1).MinHeight(0).Gap(3).
					HandleInput(func(event ui.InputEvent) bool {
						if event.Kind == ui.InputScroll {
							// MyGo updates the pointer before dispatching scroll input.
							// Discard the hover staged by that same scroll event.
							history.hoverSelection = 0
						}
						return false
					})
				list.Rows(func(item ui.ListRow) {
					row := a.clipboardRow(item.Context, entries[item.Index], item.Index == selected, search, write)
					if item.Index == selected {
						search.ActiveDescendant(row)
					}
				})
			}
			// Release Enter while the island is still focused so a held key
			// cannot repeat into the original input after focus is restored.
			if interactive && history.pendingPaste != nil && !c.KeyDown(ui.KeyEnter) {
				entry := *history.pendingPaste
				history.pendingPaste = nil
				a.useClipboardEntry(c, entry, true, write)
			}
		}
		if history.problem != "" {
			ui.Text(c, history.problem).FontSize(11).TextColor(colorsFor(c.Theme().Dark).problem).SingleLine()
		}
	})
}

func (a *island) clipboardRow(c *ui.Context, entry clipboardEntry, selected bool, search ui.Element, write func(transfer.Data) error) ui.Element {
	text := entry.Preview
	dimensions := ""
	isImage := entry.Width != 0
	if isImage {
		if text == "" {
			text = "图片"
		}
		dimensions = fmt.Sprintf("%d × %d", entry.Width, entry.Height)
	}
	label := text
	if dimensions != "" {
		label += " " + dimensions
	}
	var copy ui.Element
	key := entry.ID
	history := &a.clipboard
	handleHover := func(event ui.InputEvent) bool {
		if event.Kind != ui.InputPointerMove || event.Button != -1 {
			return false
		}
		history.hoverSelection = key
		return history.selected != key
	}
	handleCopy := func() {
		if c.KeyDown(ui.KeyEnter) {
			if a.clipboard.pendingPaste == nil {
				a.clipboard.pendingPaste = &entry
			}
		} else {
			a.useClipboardEntry(c, entry, false, write)
		}
	}
	renderActions := func(btnSize float32) {
		pinTooltip, pinAction, icon := "置顶", "置顶记录 ", pinIcon
		if entry.Pinned {
			pinTooltip, pinAction, icon = "取消置顶", "取消置顶记录 ", pinnedIcon
		}
		pin := iconButton(c.Key("pin"), icon, pinTooltip).Size(btnSize, btnSize).Label(pinAction + label)
		if entry.Pinned {
			pin.TextColor(c.Theme().Accent).Background(c.Theme().Accent.Alpha(0.16))
		}
		if pin.Clicked() {
			index := slices.IndexFunc(history.entries, func(item clipboardEntry) bool { return item.ID == entry.ID })
			if err := history.store.setPinned(entry.ID, !entry.Pinned); err != nil {
				log.Printf("pin clipboard entry: %v", err)
				history.problem = "置顶状态保存失败"
			} else {
				a.refreshClipboardEntries(false)
				if index >= 0 && index < len(history.entries) {
					history.selected = history.entries[index].ID
				}
				search.Focus()
				c.Invalidate()
			}
		}
		if iconButton(c.Key("remove"), trashIcon, "删除此条记录").Size(btnSize, btnSize).Label("删除记录 " + label).Clicked() {
			if err := history.store.deleteEntry(entry.ID); err != nil {
				log.Printf("delete clipboard entry: %v", err)
				history.problem = "删除记录失败"
			} else {
				a.refreshClipboardEntries(false)
				c.Announce("已删除剪贴板记录")
			}
			c.Invalidate()
		}
	}

	if isImage {
		previewHeight := clipboardImagePreviewHeight(entry.Width, entry.Height)
		colors := colorsFor(c.Theme().Dark)
		row := ui.Column(c.Key(key)).FillWidth().Shrink(0).Radius(12).HandleInput(handleHover)
		if selected {
			row.Background(c.Theme().SurfaceHover).Border(1, c.Theme().Accent.Alpha(0.36))
		} else {
			row.Border(1, ui.Transparent)
		}
		row.Children(func() {
			copy = ui.ButtonBase(c.Key("copy")).Column().FillWidth().Padding(8, 8, 4, 8).
				Gap(6).Radius(10).Cursor(ui.CursorPointer).Label("复制 " + label)
			copy.Children(func() {
				preview := ui.Box(c.Key("preview")).FillWidth().Height(previewHeight).Shrink(0).Radius(9).Clip().Center().
					Background(colors.glass.Alpha(0.45)).Border(0.75, colors.hairline)
				preview.Children(func() {
					if copy.InViewMargin(previewHeight + 48) {
						visual := a.clipboardPreview(entry.ID)
						if visual != nil && visual.source != nil {
							ui.Image(c, visual.source).Fill().Fit(ui.Contain)
							return
						}
					}
					ui.Icon(c, imageIcon).Size(24, 24).TextColor(c.Theme().TextMuted)
				})
				if entry.Preview != "" {
					ui.Text(c, entry.Preview).MinWidth(0).SingleLine().Ellipsis("…").FontSize(12).TextColor(c.Theme().Text)
				}
			})
			if copy.Clicked() {
				handleCopy()
			}
			ui.Row(c.Key("meta")).FillWidth().Height(34).Padding(0, 6, 4, 10).Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Text(c, dimensions+" · "+entry.CopiedAt.Local().Format("01-02 15:04")).
					Grow(1).MinWidth(0).SingleLine().FontSize(10.5).FontFeatures("tnum").TextColor(c.Theme().TextMuted)
				renderActions(30)
			})
		})
		return copy
	}

	const rowHeight = 50
	row := ui.Row(c.Key(key)).FillWidth().Height(rowHeight).Shrink(0).Padding(0, 4, 0, 0).Gap(2).AlignItems(ui.Center).Radius(12).
		HandleInput(handleHover)
	if selected {
		row.Background(c.Theme().SurfaceHover).Border(1, c.Theme().Accent.Alpha(0.36))
	} else {
		row.Border(1, ui.Transparent)
	}
	row.Children(func() {
		copy = ui.ButtonBase(c.Key("copy")).Row().Grow(1).MinWidth(0).Height(rowHeight - 2).Padding(0, 10).
			Gap(9).AlignItems(ui.Center).Radius(10).
			TextColor(c.Theme().TextMuted).Cursor(ui.CursorPointer).Label("复制 " + label)
		copy.Children(func() {
			badgeBg := c.Theme().Text.Alpha(0.06)
			badgeIconColor := c.Theme().TextMuted
			if entry.Pinned {
				badgeBg = c.Theme().Accent.Alpha(0.14)
				badgeIconColor = c.Theme().Accent
			}
			preview := ui.Box(c.Key("preview")).Size(28, 28).Shrink(0).Radius(8).Clip().Center().
				Background(badgeBg)
			preview.Children(func() {
				ui.Icon(c, copyIcon).Size(13, 13).TextColor(badgeIconColor)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, text).MinWidth(0).SingleLine().Ellipsis("…").FontSize(13).FontWeight(500).TextColor(c.Theme().Text)
			})
			ui.Text(c, entry.CopiedAt.Local().Format("01-02 15:04")).Shrink(0).FontSize(10).FontFeatures("tnum").TextColor(c.Theme().TextMuted)
		})
		if copy.Clicked() {
			handleCopy()
		}
		renderActions(34)
	})
	return copy
}

func writeClipboardEntry(data transfer.Data) error {
	if err := mygo.Clipboard.Write(data); err != nil {
		return err
	}
	if err := mygo.Clipboard.Flush(); err != nil {
		log.Printf("flush clipboard: %v", err)
	}
	return nil
}

func (a *island) useClipboardEntry(c *ui.Context, entry clipboardEntry, paste bool, write func(transfer.Data) error) {
	history := &a.clipboard
	data, err := a.clipboardData(entry)
	if err != nil {
		history.problem = "剪贴板记录读取失败"
		return
	}
	if err := write(data); err != nil {
		history.problem = "复制失败，可重试"
		return
	}
	history.problem = ""
	if !paste {
		c.Toast("已复制")
		return
	}
	target := history.pasteTarget
	a.setExpanded(false)
	if win := a.win; win != nil {
		win.Update(func() {
			if a.expanded || a.hiddenByUser || a.hiddenForFullscreen {
				return
			}
			pasteReady := target.restore(win)
			if !win.IsVisible() {
				frame := a.targetFrame()
				a.animation = islandAnimation{from: frame, to: frame, started: time.Now()}
				a.applyWindowFrame(frame, false)
				win.ShowInactive()
			}
			if !pasteReady {
				return
			}
			// Desktop focus changes are delivered asynchronously.
			time.AfterFunc(75*time.Millisecond, func() {
				mygo.RunOnMain(func() {
					if !a.expanded && history.Recording {
						target.paste()
					}
				})
			})
		})
	}
}
