package island

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestNotchPixelBandsFollowOutlineAcrossDPIAndMorph(t *testing.T) {
	for _, scale := range []float32{1, 1.25, 1.5, 2} {
		width, height := int32(200*scale), int32(idleCapsuleHeight*scale)
		for _, progress := range []float32{0.1, notchFlattenPhase, 0.65, 1} {
			bands := notchPixelBands(width, height, scale, progress)
			path := notchOutlinePath(ui.Rect{W: 200, H: idleCapsuleHeight}, 0, progress, true)
			var nextY int32
			for _, band := range bands {
				left, top, right, bottom := band[0], band[1], band[2], band[3]
				if top != nextY || bottom <= top || right != width-left || left < 0 || right <= left {
					t.Fatalf("scale=%g progress=%g: invalid band %v after row %d", scale, progress, band, nextY)
				}
				for y := top; y < bottom; y++ {
					py := (float32(y) + 0.5) / scale
					if !path.Contains((float32(left)+0.5)/scale, py) ||
						(left > 0 && path.Contains((float32(left)-0.5)/scale, py)) {
						t.Fatalf("scale=%g progress=%g: band %v diverges from the outline at row %d", scale, progress, band, y)
					}
				}
				nextY = bottom
			}
			if nextY != height {
				t.Fatalf("scale=%g progress=%g: last row %d, want %d", scale, progress, nextY, height)
			}
			if progress == 1 && (bands[0][0] >= int32(notchEar*scale) || bands[len(bands)-1][0] <= int32(notchEar*scale)) {
				t.Fatalf("scale=%g: expected ears to reach the top with rounded bottom corners, bands %v", scale, bands)
			}
		}
	}
}

func TestTopEdgeDockDetectionAndPlacement(t *testing.T) {
	display := mygo.Display{
		ID:       1,
		Primary:  true,
		Bounds:   mygo.Rectangle{X: 0, Y: 0, Width: 1440, Height: 900},
		WorkArea: mygo.Rectangle{X: 0, Y: 38, Width: 1440, Height: 862},
	}

	if got := dockFor(mygo.Rectangle{X: 600, Y: 44, Width: 220, Height: 40}, display); got != dockTop {
		t.Fatalf("near top work area: dockFor = %v, want dockTop", got)
	}
	if got := dockFor(mygo.Rectangle{X: 600, Y: 90, Width: 220, Height: 40}, display); got != dockNone {
		t.Fatalf("floating below top edge: dockFor = %v, want dockNone", got)
	}
	if got := dockFor(mygo.Rectangle{X: 10, Y: 44, Width: 220, Height: 40}, display); got != dockLeft {
		t.Fatalf("top-left corner should prefer dockLeft, got %v", got)
	}

	settings := appSettings{
		Position: islandPosition{
			DisplayID: 1,
			CenterX:   0.5,
			Top:       12,
			DockSide:  int(dockTop),
			Saved:     true,
		},
	}
	cx, top, dock := resolvePlacement(settings, []mygo.Display{display}, display)
	if !dock.side.isTop() || top != display.WorkArea.Y || cx != 720 {
		t.Fatalf("resolvePlacement(dockTop) = cx=%d top=%d dock=%+v, want cx=720 top=%d dockTop", cx, top, dock, display.WorkArea.Y)
	}
}

func TestTopEdgeNotchMorphAnimation(t *testing.T) {
	display := mygo.Display{
		ID:       1,
		Primary:  true,
		Bounds:   mygo.Rectangle{X: 0, Y: 0, Width: 1440, Height: 900},
		WorkArea: mygo.Rectangle{X: 0, Y: 38, Width: 1440, Height: 862},
	}
	a := island{
		centerX: 720,
		top:     56,
	}
	a.idle.weather = idleWeather{condition: "多云", temperature: 24, icon: weatherPartlyCloudyIcon}
	startFrame := a.targetFrame()
	if startFrame.notch != 0 {
		t.Fatalf("floating capsule notch = %v, want 0", startFrame.notch)
	}
	t0 := time.Now()
	a.shownFrame = startFrame
	a.animation = islandAnimation{from: startFrame, to: startFrame, started: t0}

	// Simulate releasing near the top edge to trigger smooth dock transition.
	a.dock = edgeDock{side: dockTop, display: display, topFrom: 56, hasTopFrom: true}
	a.top = display.WorkArea.Y
	target := a.targetFrame()
	wantW := float32(a.idleCapsuleWidth() + 2*notchEar)
	if target.width != wantW || target.height != idleCapsuleHeight || target.notch != 1 {
		t.Fatalf("top-docked target = %+v, want width=%.0f height=%d notch=1", target, wantW, idleCapsuleHeight)
	}
	a.animation.retarget(target, t0)

	mid, _ := a.animation.sample(t0.Add(110 * time.Millisecond))
	if mid.notch <= 0.1 || mid.notch >= 0.98 {
		t.Fatalf("mid-transition notch = %v, want smooth intermediate value", mid.notch)
	}
	a.shownFrame = mid
	midBounds := a.windowBounds(int(mid.width), int(mid.height))
	if midBounds.Y <= display.WorkArea.Y || midBounds.Y >= 56 {
		t.Fatalf("mid-transition Y = %d, want between %d and 56", midBounds.Y, display.WorkArea.Y)
	}

	end, _ := a.animation.sample(t0.Add(islandResizeDuration))
	a.shownFrame = end
	endBounds := a.windowBounds(int(end.width), int(end.height))
	if end.notch != 1 || endBounds.Y != display.WorkArea.Y {
		t.Fatalf("settled top-dock = notch:%v Y:%d, want notch:1 Y:%d", end.notch, endBounds.Y, display.WorkArea.Y)
	}
}

func TestTopEdgeNotchShapePixels(t *testing.T) {
	display := mygo.Display{
		ID:       1,
		Primary:  true,
		Bounds:   mygo.Rectangle{X: 0, Y: 0, Width: 1440, Height: 900},
		WorkArea: mygo.Rectangle{X: 0, Y: 38, Width: 1440, Height: 862},
	}
	a := island{
		centerX: 720,
		top:     display.WorkArea.Y,
		dock:    edgeDock{side: dockTop, display: display},
	}
	a.idle.weather = idleWeather{condition: "多云", temperature: 24, icon: weatherPartlyCloudyIcon}
	frame := a.targetFrame()
	a.shownFrame = frame

	w, h := int(frame.width), int(frame.height)
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(islandThemes[themeDark])
		c.Root().Background(ui.Transparent)
		ear, _, _ := notchMorphMetrics(frame.width, frame.height, frame.notch)
		root := ui.Column(c.Key("island")).Fill().Padding(0, ear)
		glassNotchSurface(c, root, false, frame.notch)
		root.Children(func() {
			a.header(c, frame.open)
		})
	}, w, h)
	img := view.Image()

	// Concave top-left ear near (5, 1) should be filled, while (2, 2) sits outside the cutout.
	if c := img.RGBAAt(5, 1); c.A < 100 {
		t.Errorf("top-left concave ear (5,1) should be filled, got %v", c)
	}
	if c := img.RGBAAt(2, 2); c.A != 0 {
		t.Errorf("exterior below top-left ear (2,2) should be transparent, got %v", c)
	}
	// Lower-left exterior outside the concave cutout & bottom corner should be transparent.
	if c := img.RGBAAt(2, h-4); c.A != 0 {
		t.Errorf("lower-left exterior (2,%d) should be transparent, got %v", h-4, c)
	}
	// Lower-right exterior should also be transparent.
	if c := img.RGBAAt(w-3, h-4); c.A != 0 {
		t.Errorf("lower-right exterior (%d,%d) should be transparent, got %v", w-3, h-4, c)
	}
	// Center of the notch body should be opaque.
	if c := img.RGBAAt(w/2, h/2); c.A < 200 {
		t.Errorf("center of notch body should be opaque, got %v", c)
	}
	// Idle weather should remain visible inside the padded notch body.
	if !view.HasText("24°C") {
		t.Errorf("expected weather temperature inside top-docked notch, texts=%v", view.Texts())
	}
}
