package island

import "github.com/egoist/mygo/ui"

// Shared layout tokens for all expanded detail pages (todo, clipboard, weather, etc.).
// Keeping these centralized guarantees identical back-button position, header height,
// and control alignment across every detail view.
// Note: stageBody renders detail views below the 12px panelHeaderHeight drag bar,
// so detailPadTop (6px) + panelHeaderHeight (12px) = 18px, matching detailPadX (18px).
const (
	detailPadTop        = 6
	detailPadBottom     = 14
	detailPadX          = 18
	detailHeaderHeight  = 32
	detailHeaderGap     = 8
	detailActionSize    = detailHeaderHeight
	detailActionRadius  = 8
	detailTitleFontSize = 15
	detailHeaderBodyGap = 10
)

func detailHeaderRow(c *ui.Context, key string, children func()) {
	ui.Row(c.Key(key)).FillWidth().Height(detailHeaderHeight).Shrink(0).
		Gap(detailHeaderGap).AlignItems(ui.Center).Children(children)
}

func detailHeaderIconButton(c *ui.Context, key string, icon *ui.SVG, label string) ui.Element {
	return iconButton(c.Key(key), icon, label).
		Size(detailActionSize, detailActionSize).Radius(detailActionRadius)
}

func detailBackButton(c *ui.Context, onBack func()) {
	if detailHeaderIconButton(c, "back", backIcon, "返回岛面板").Clicked() {
		onBack()
	}
}
