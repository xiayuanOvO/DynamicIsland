package island

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDetailPagesShareUnifiedHeaderAndControlAlignment(t *testing.T) {
	const width = panelWidth - 2

	todoIsland := island{
		expanded: true,
		todos:    todoComponent{open: true},
	}
	todoView := ui.NewTester(func(c *ui.Context) {
		todoIsland.todoView(c, islandFrame{open: 1, content: 1, todo: 1, height: 320})
	}, width, 320)

	clipIsland := island{
		expanded: true,
		clipboard: clipboardComponent{
			Recording:  true,
			open:       true,
			hasEntries: true,
			entries:    []clipboardEntry{{ID: 1, Preview: "hello"}},
		},
	}
	clipView := ui.NewTester(func(c *ui.Context) {
		clipIsland.clipboardView(c, true, nil)
	}, width, clipboardPanelHeight)

	weatherIsland := island{
		expanded: true,
		idle: idleInfo{
			weatherOpen: true,
			weather:     idleWeather{condition: "晴", temperature: 24, icon: weatherSunIcon},
		},
	}
	weatherView := ui.NewTester(func(c *ui.Context) {
		weatherIsland.weatherDetailView(c)
	}, width, weatherDetailHeight)

	todoBack, ok := todoView.Find("返回岛面板")
	if !ok {
		t.Fatal("todo detail view missing back button")
	}
	clipBack, ok := clipView.Find("返回岛面板")
	if !ok {
		t.Fatal("clipboard detail view missing back button")
	}
	weatherBack, ok := weatherView.Find("返回岛面板")
	if !ok {
		t.Fatal("weather detail view missing back button")
	}

	// All three detail pages must place their back button at the exact same position and size.
	if todoBack != clipBack || todoBack != weatherBack {
		t.Fatalf("detail back buttons mismatch: todo=%+v clipboard=%+v weather=%+v", todoBack, clipBack, weatherBack)
	}
	if todoBack.X != detailPadX || todoBack.Y != detailPadTop || todoBack.W != detailActionSize || todoBack.H != detailActionSize {
		t.Fatalf("unexpected back button geometry: %+v (want x=%d y=%d size=%d)", todoBack, detailPadX, detailPadTop, detailActionSize)
	}

	// Todo header controls share the same height and vertical alignment.
	todoAdd, ok := todoView.Find("新建待办")
	if !ok {
		t.Fatal("todo detail view missing add button")
	}
	if todoAdd.H != detailHeaderHeight || todoAdd.Y != todoBack.Y {
		t.Fatalf("todo add button not aligned with back button: add=%+v back=%+v", todoAdd, todoBack)
	}

	// Clipboard toolbar controls (back, search field, clear button) must all share the exact same height and Y.
	clipSearch, ok := clipView.Find("搜索剪贴板历史")
	if !ok {
		t.Fatal("clipboard detail view missing search field")
	}
	clipClear, ok := clipView.Find("清空历史")
	if !ok {
		t.Fatal("clipboard detail view missing clear button")
	}
	if clipSearch.H != detailHeaderHeight || clipSearch.Y != clipBack.Y {
		t.Fatalf("clipboard search field misaligned with back button: search=%+v back=%+v", clipSearch, clipBack)
	}
	if clipClear.H != detailHeaderHeight || clipClear.Y != clipBack.Y || clipClear.W != detailActionSize {
		t.Fatalf("clipboard clear button misaligned with back button: clear=%+v back=%+v", clipClear, clipBack)
	}
}

func TestTodoEditorButtonsFitWithinDetailHeight(t *testing.T) {
	for _, tc := range []struct {
		name      string
		scheduled bool
		schedule  float32
	}{
		{"basic", false, 0},
		{"scheduled", true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := island{
				expanded: true,
				todos: todoComponent{
					open:  true,
					draft: &todoDraft{scheduled: tc.scheduled},
				},
			}
			h := a.todos.detailHeight()
			view := ui.NewTester(func(c *ui.Context) {
				a.todoView(c, islandFrame{
					open:     1,
					content:  1,
					todo:     1,
					editor:   1,
					schedule: tc.schedule,
					height:   float32(panelHeaderHeight + h),
				})
			}, panelWidth-2, h)

			for _, label := range []string{"取消", "保存"} {
				rect, ok := view.Find(label)
				if !ok {
					t.Fatalf("todo editor missing %q button", label)
				}
				if rect.Y+rect.H > float32(h-detailPadBottom)+0.5 {
					t.Fatalf("todo editor %q button clipped at bottom: rect=%+v containerH=%d padBottom=%d", label, rect, h, detailPadBottom)
				}
			}
		})
	}
}
