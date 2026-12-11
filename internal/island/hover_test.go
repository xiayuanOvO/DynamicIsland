package island

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestWeatherStageShrinkHoverGrace(t *testing.T) {
	for _, tc := range []struct {
		name               string
		startInTarget      bool
		enterBeforeLeaving bool
	}{
		{name: "enters the new window before leaving", enterBeforeLeaving: true},
		{name: "leaves the old window directly"},
		{name: "starts inside the new window", startInTarget: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := island{expanded: true, activeStage: widgetWeather, centerX: 600, top: 40}
			a.shownFrame = a.targetFrame()
			a.animation = islandAnimation{from: a.shownFrame, to: a.shownFrame, started: time.Unix(0, 0)}
			oldBounds := a.windowBounds(panelWidth, weatherPanelHeight)
			cursor := mygo.Point{X: a.centerX, Y: a.top + 10}
			reads := 0
			a.cursorPoint = func() mygo.Point {
				reads++
				return cursor
			}

			view := ui.NewTester(func(c *ui.Context) {
				shown := a.windowBounds(int(a.shownFrame.width), int(a.shownFrame.height))
				a.hover(c, screenPointInBounds(cursor, shown))
				a.retargetWindow(c.Now())
				ui.Column(c).Fill().Children(func() {
					ui.Box(c).Height(panelHeaderHeight).Shrink(0)
					a.stageBody(c, a.shownFrame)
				})
			}, panelWidth, weatherPanelHeight)

			button, ok := view.Find("待办")
			if !ok {
				t.Fatal("weather is missing the todo navigation button")
			}
			railPoint := mygo.Point{X: oldBounds.X + int(button.X+button.W/2), Y: oldBounds.Y + int(button.Y+button.H/2)}
			if !tc.startInTarget {
				cursor = railPoint
			}
			if err := view.Click("待办"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			target := a.animation.to
			targetBounds := a.windowBounds(int(target.width), int(target.height))
			if a.resolvedStage() != widgetTodo || target.height != float32(a.stageOverviewHeight()) ||
				!screenPointInBounds(railPoint, oldBounds) || screenPointInBounds(railPoint, targetBounds) {
				t.Fatalf("expected todo to shrink past the weather rail at %v, from %+v to %+v", railPoint, oldBounds, targetBounds)
			}

			if tc.startInTarget {
				if a.hoverGraceBounds != (mygo.Rectangle{}) {
					t.Fatalf("cursor inside the target started a grace area: %+v", a.hoverGraceBounds)
				}
				a.shownFrame = target
				view.Frame()
				before := reads
				view.Advance(time.Second)
				if reads != before || !a.expanded {
					t.Fatalf("cursor inside the target should stay expanded without polling, reads=%d", reads-before)
				}
				return
			}

			// The first animated frame still contains the old button.
			view.Frame()
			if a.hoverGraceBounds != oldBounds || !a.expanded || !a.leaveSince.IsZero() {
				t.Fatalf("hover over the old frame lost protection: bounds=%+v leaveSince=%v", a.hoverGraceBounds, a.leaveSince)
			}
			view.Advance(250 * time.Millisecond)
			frame, _ := a.animation.sample(view.Now())
			a.shownFrame = frame.aligned()
			if a.shownFrame == target || screenPointInBounds(cursor, a.windowBounds(int(frame.width), int(frame.height))) {
				t.Fatalf("expected an intermediate frame already above the cursor: %+v", frame)
			}
			view.Frame()
			if a.hoverGraceBounds != oldBounds || !a.expanded {
				t.Fatal("crossing the pointer during the animation should preserve protection")
			}

			view.Advance(islandResizeDuration)
			a.shownFrame = target
			view.Frame()
			before := reads
			view.Advance(time.Second)
			if !a.expanded || a.hoverGraceBounds != oldBounds || !a.leaveSince.IsZero() || reads <= before {
				t.Fatalf("stationary cursor should stay expanded and be polled: bounds=%+v polls=%d", a.hoverGraceBounds, reads-before)
			}

			if tc.enterBeforeLeaving {
				cursor.Y = targetBounds.Y + 10
				view.Advance(80 * time.Millisecond)
				if !a.expanded || a.hoverGraceBounds != (mygo.Rectangle{}) || !a.leaveSince.IsZero() {
					t.Fatal("entering the new window should immediately release protection and keep the panel open")
				}
				cursor = railPoint
				view.Frame()
			} else {
				cursor.Y = oldBounds.Y + oldBounds.Height + 10
				// No native move event reaches the window here.
				view.Advance(80 * time.Millisecond)
			}
			if a.hoverGraceBounds != (mygo.Rectangle{}) || a.leaveSince.IsZero() || !a.expanded {
				t.Fatal("leaving should release protection and start the normal collapse timer")
			}
			remaining := 200*time.Millisecond - view.Now().Sub(a.leaveSince)
			view.Advance(remaining - time.Millisecond)
			if !a.expanded {
				t.Fatal("the normal collapse delay should last 200ms")
			}
			view.Advance(time.Millisecond)
			if a.expanded || a.hoverGraceBounds != (mygo.Rectangle{}) {
				t.Fatal("the island should collapse after the normal delay")
			}
		})
	}
}

func TestShrinkHoverGraceRetainsBoundsAcrossSuccessiveShrinks(t *testing.T) {
	a := island{expanded: true, activeStage: widgetWeather, centerX: 600, top: 40}
	a.clipboard.open = true
	a.clipboard.Recording = true
	a.shownFrame = a.targetFrame()
	now := time.Unix(0, 0)
	a.animation = islandAnimation{from: a.shownFrame, to: a.shownFrame, started: now}
	oldBounds := a.windowBounds(int(a.shownFrame.width), int(a.shownFrame.height))
	a.cursorPoint = func() mygo.Point {
		return mygo.Point{X: a.centerX, Y: oldBounds.Y + oldBounds.Height - 1}
	}
	a.clipboard.open = false
	a.retargetWindow(now)
	if a.hoverGraceBounds != oldBounds {
		t.Fatalf("leaving clipboard detail should protect its old bounds: %+v", a.hoverGraceBounds)
	}
	a.shownFrame = a.animation.to
	a.activeStage = widgetTodo
	a.retargetWindow(now.Add(islandResizeDuration))
	if a.hoverGraceBounds != oldBounds {
		t.Fatalf("the next shrink should include the earlier protected area: %+v", a.hoverGraceBounds)
	}
	a.setExpanded(false)
	if a.hoverGraceBounds != (mygo.Rectangle{}) {
		t.Fatal("explicit collapse should clear the protected area")
	}
}
