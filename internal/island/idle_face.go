package island

import (
	"math"
	"math/rand/v2"
	"time"

	"dynamicisland/internal/battery"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type idleMood uint8

const (
	idleEyeHeight          float32 = 13
	idleProximityRadius    float64 = 200
	idleBlinkCloseTime             = 72 * time.Millisecond
	idleBlinkOpenTime              = 128 * time.Millisecond
	idleDoubleBlinkGap             = 110 * time.Millisecond
	idleHoverSmileDuration         = 180 * time.Millisecond
)

const (
	moodNeutral idleMood = iota
	moodSleepy
	moodBored
	moodHappy
	moodLooking
	moodWink
	moodCurious
	moodGlance
	moodRain
	moodPleading
	moodEnergized
	idleMoodCount
)

type idleFaceState struct {
	mood           idleMood
	moodAt         time.Time
	moodDuration   time.Duration
	blinkAt        time.Time
	blinkRemaining int
	gaze           ui.Point
	gazeAt         time.Time
	glanceTarget   ui.Point
	proximity      float32
	hoverAmount    float32
	hoverAt        time.Time
	lastHover      bool
	cursorWatch    refreshTimer
}

func (f *idleFaceState) lookAt(now time.Time, delta ui.Point) bool {
	distance := max(72, math.Hypot(float64(delta.X), float64(delta.Y)))
	return f.steerGaze(now, ui.Point{
		X: delta.X / float32(distance),
		Y: delta.Y / float32(distance),
	}, 0.085)
}

func (f *idleFaceState) steerGaze(now time.Time, target ui.Point, tau float64) bool {
	elapsed := now.Sub(f.gazeAt)
	if f.gazeAt.IsZero() {
		elapsed = time.Second / 30
	}
	f.gazeAt = now
	blend := float32(1 - math.Exp(-max(0, elapsed.Seconds())/tau))
	f.gaze.X += (target.X - f.gaze.X) * blend
	f.gaze.Y += (target.Y - f.gaze.Y) * blend
	if math.Hypot(float64(target.X-f.gaze.X), float64(target.Y-f.gaze.Y)) < 0.001 {
		f.gaze = target
		return false
	}
	return true
}

// Once the eyes settle, check the pointer outside the window without painting.
func (a *island) watchIdleCursor(cursor mygo.Point) {
	const interval = time.Second / 10
	a.face.cursorWatch.schedule(interval, func() {
		if mygo.Screen.CursorScreenPoint() == cursor {
			a.watchIdleCursor(cursor)
			return
		}
		a.win.Invalidate()
	})
}

func (a *island) idleMoodWeights(now time.Time) [idleMoodCount]int {
	weights := [idleMoodCount]int{
		moodGlance: 4, moodCurious: 3, moodHappy: 3, moodWink: 3,
		moodLooking: 2, moodBored: 2, moodSleepy: 2,
	}
	if hour := now.Local().Hour(); hour >= 23 || hour < 6 {
		weights[moodSleepy] += 10
	}
	switch a.idle.weather.icon {
	case weatherRainIcon, weatherThunderIcon:
		weights[moodRain] = 10
	}
	for _, r := range a.battery.readings {
		if r.Kind != battery.Computer {
			continue
		}
		switch {
		case r.Charging:
			weights[moodEnergized] = 12
		case r.Percent != battery.UnknownPercent && r.Percent <= 20:
			weights[moodPleading] = 14
		}
		break
	}
	weights[a.face.mood] = 0
	return weights
}

func (a *island) pickNextIdleMood(now time.Time) (idleMood, ui.Point) {
	weights := a.idleMoodWeights(now)
	total := 0
	for _, weight := range weights {
		total += weight
	}
	pick := rand.IntN(total)
	var chosen idleMood
	for mood, weight := range weights {
		if pick < weight {
			chosen = idleMood(mood)
			break
		}
		pick -= weight
	}

	var glance ui.Point
	if chosen == moodGlance {
		targets := [...]ui.Point{
			{X: -1.0, Y: -0.15},
			{X: 1.0, Y: -0.15},
			{X: -0.85, Y: -0.55},
			{X: 0.85, Y: -0.55},
			{X: 0, Y: -0.7},
		}
		glance = targets[rand.IntN(len(targets))]
	}
	return chosen, glance
}

func (a *island) drawIdleFace(c *ui.Context, slot ui.Element, opacity, offset float32) {
	face := &a.face
	const closedEyeHeight = 2
	eyeHeight, amount := idleEyeHeight, float32(0)
	var blinkSquash, hoverSmile, proximity float32
	reduceMotion := c.Preferences().ReduceMotion
	if opacity == 1 && !a.expanded && !a.moving {
		now := c.Now()
		// Blinking with occasional natural double-blink and squash-and-stretch.
		if face.blinkAt.IsZero() || !now.Before(face.blinkAt.Add(idleBlinkCloseTime+idleBlinkOpenTime)) {
			if face.blinkRemaining > 0 {
				face.blinkRemaining--
				face.blinkAt = now.Add(idleDoubleBlinkGap)
			} else {
				face.blinkAt = now.Add(3200*time.Millisecond + time.Duration(rand.IntN(3600))*time.Millisecond)
				if !reduceMotion && rand.IntN(4) == 0 {
					face.blinkRemaining = 1
				}
			}
		}
		elapsed := now.Sub(face.blinkAt)
		switch {
		case elapsed < 0:
			c.After(-elapsed)
		case elapsed < idleBlinkCloseTime:
			t := ui.EaseInOut(float32(elapsed) / float32(idleBlinkCloseTime))
			eyeHeight -= (idleEyeHeight - closedEyeHeight) * t
			blinkSquash = t
			c.AnimationFrame()
		default:
			p := float32(elapsed-idleBlinkCloseTime) / float32(idleBlinkOpenTime)
			t := ui.EaseInOut(min(1, p))
			eyeHeight = closedEyeHeight + (idleEyeHeight-closedEyeHeight)*t
			blinkSquash = 1 - t
			if !reduceMotion && p > 0.65 && p < 1 {
				// Subtle soft bounce as the eye finishes opening.
				eyeHeight += 0.45 * float32(math.Sin(float64((p-0.65)/0.35)*math.Pi))
			}
			c.AnimationFrame()
		}

		// Lively contextual moods and spontaneous glances.
		const rise, fall = 240 * time.Millisecond, 360 * time.Millisecond
		if face.moodAt.IsZero() || (face.moodDuration > 0 && !now.Before(face.moodAt.Add(face.moodDuration))) {
			face.moodAt = now.Add(4500*time.Millisecond + time.Duration(rand.IntN(5000))*time.Millisecond)
			face.moodDuration = 0
		}
		elapsed = now.Sub(face.moodAt)
		if elapsed < 0 {
			c.After(-elapsed)
		} else {
			// 等到表情出现时再读取环境，避免等待期间天气或充电状态已经变化。
			if face.moodDuration == 0 {
				face.mood, face.glanceTarget = a.pickNextIdleMood(now)
				if face.mood == moodGlance || face.mood == moodWink {
					face.moodDuration = 1900*time.Millisecond + time.Duration(rand.IntN(700))*time.Millisecond
				} else {
					face.moodDuration = 2600*time.Millisecond + time.Duration(rand.IntN(1000))*time.Millisecond
				}
				face.moodAt, elapsed = now, 0
				if face.proximity == 0 {
					face.gaze, face.gazeAt = ui.Point{}, time.Time{}
				}
			}
			duration := face.moodDuration
			amount = ui.EaseInOut(min(1, float32(elapsed)/float32(rise), float32(duration-elapsed)/float32(fall)))
			if elapsed < rise || elapsed >= duration-fall {
				c.AnimationFrame()
			} else {
				c.After(duration - fall - elapsed)
			}
			if face.mood == moodGlance && face.proximity == 0 && face.steerGaze(now, face.glanceTarget, 0.065) && elapsed < duration-fall {
				c.After(time.Second / 30)
			}
		}

		// Real-time proximity gaze and warm hover smile when cursor approaches.
		if a.win != nil && !reduceMotion {
			cursor := mygo.Screen.CursorScreenPoint()
			ball := a.windowBounds(int(a.shownFrame.width), int(a.shownFrame.height))
			dx := float32(cursor.X-ball.X-ball.Width/2) - offset
			dy := float32(cursor.Y - ball.Y - ball.Height/2)
			hovered := cursor.X >= ball.X && cursor.X < ball.X+ball.Width &&
				cursor.Y >= ball.Y && cursor.Y < ball.Y+ball.Height
			dist := math.Hypot(float64(dx), float64(dy))

			if hovered != face.lastHover {
				face.lastHover = hovered
				face.hoverAt = now
			}
			if !face.hoverAt.IsZero() {
				hp := min(1, float32(now.Sub(face.hoverAt))/float32(idleHoverSmileDuration))
				if hovered {
					face.hoverAmount = ui.EaseOut(hp)
				} else {
					face.hoverAmount = 1 - ui.EaseOut(hp)
				}
				if hp < 1 {
					c.AnimationFrame()
				}
			}
			hoverSmile = face.hoverAmount

			inRange := dist <= idleProximityRadius && !hovered
			tracking := inRange || (face.mood == moodLooking && elapsed >= 0)
			if tracking {
				moving := face.lookAt(now, ui.Point{X: dx, Y: dy})
				if inRange {
					targetProx := float32(1 - dist/idleProximityRadius)
					targetProx = min(1, max(0.35, targetProx*1.35))
					face.proximity += (targetProx - face.proximity) * 0.25
					if math.Abs(float64(targetProx-face.proximity)) < 0.001 {
						face.proximity = targetProx
					} else {
						moving = true
					}
				}
				if moving {
					face.cursorWatch.stop()
					c.After(time.Second / 30)
				} else if face.cursorWatch.timer == nil {
					a.watchIdleCursor(cursor)
				}
			} else if face.proximity > 0.01 {
				face.proximity *= 0.8
				if face.proximity <= 0.01 {
					face.proximity = 0
					if face.mood != moodGlance {
						face.gaze = ui.Point{}
					}
				} else {
					face.steerGaze(now, ui.Point{}, 0.09)
					c.After(time.Second / 30)
				}
			}
			if !tracking {
				face.cursorWatch.stop()
			}
			proximity = face.proximity
		} else {
			face.cursorWatch.stop()
		}
	} else {
		*face = idleFaceState{}
	}
	mood, gaze := face.mood, face.gaze
	if face.moodDuration == 0 {
		mood = moodNeutral
	}
	slot.IgnoreInput(true).Label("空闲表情").
		Draw(func(p *ui.Painter, r ui.Rect) {
			paintIdleFaceWithEffects(p, r, mood, amount, eyeHeight, gaze, blinkSquash, hoverSmile, proximity)
		})
}

func paintIdleFaceWithEffects(p *ui.Painter, r ui.Rect, mood idleMood, amount, eyeHeight float32, gaze ui.Point, blinkSquash, hoverSmile, proximity float32) {
	defer measurePerformance().finish("绘制/表情")
	const ellipseKappa = 0.55228475
	centerX, centerY := r.X+r.W/2, r.Y+r.H/2
	eyeColor := colorsFor(p.Theme().Dark).eyes
	for index, offset := range [...]float32{-6, 6} {
		x, y := centerX+offset, centerY
		radiusX := float32(3) + 0.5*blinkSquash
		upper, lower := eyeHeight/2, eyeHeight/2
		var lowerCurve, tilt float32

		if hoverSmile > 0.01 {
			upper -= eyeHeight * 0.14 * hoverSmile
			lower -= eyeHeight * 0.62 * hoverSmile
			lowerCurve += eyeHeight * 0.19 * hoverSmile
		} else {
			switch mood {
			case moodNeutral, idleMoodCount:
			case moodSleepy:
				upper -= eyeHeight * 0.445 * amount
				lower -= eyeHeight * 0.27 * amount
				y += 2 * amount
			case moodRain:
				// 微微眯眼，抬头看雨。
				upper -= eyeHeight * 0.12 * amount
				lower -= eyeHeight * 0.32 * amount
				y -= 2 * amount
				x += 1.2 * amount
			case moodPleading:
				// 内眼角抬高，外眼角下垂。
				tilt = (2*float32(index) - 1) * 1.6 * amount * (1 - blinkSquash)
				upper -= eyeHeight * 0.22 * amount
				lower -= eyeHeight * 0.1 * amount
				y += 1.2 * amount
			case moodEnergized:
				radiusX += 0.65 * amount
				upper += eyeHeight * 0.09 * amount
				lower -= eyeHeight * 0.08 * amount
				y -= 1.2 * amount
			case moodBored:
				upper -= eyeHeight * (0.23 + 0.16*float32(index)) * amount
				x -= 0.8 * amount
			case moodHappy:
				upper -= eyeHeight * 0.14 * amount
				lower -= eyeHeight * 0.62 * amount
				// Lift the bottom through the center while keeping the tips rounded.
				lowerCurve = eyeHeight * 0.19 * amount
			case moodLooking:
				x += gaze.X * 2.5 * amount
				y += gaze.Y * 2.0 * amount
				radiusX += 0.4 * amount
			case moodWink:
				if index == 1 {
					upper -= eyeHeight * 0.16 * amount
					lower -= eyeHeight * 0.66 * amount
					lowerCurve = eyeHeight * 0.20 * amount
				} else {
					y -= 0.4 * amount
					radiusX += 0.25 * amount
				}
			case moodCurious:
				if index == 0 {
					upper += 0.9 * amount
					lower += 0.6 * amount
					radiusX += 0.35 * amount
					y -= 0.7 * amount
				} else {
					upper -= 1.2 * amount
					y += 0.6 * amount
				}
				x += gaze.X * 1.4 * amount
				y += gaze.Y * 1.1 * amount
			case moodGlance:
				x += gaze.X * 2.4 * amount
				y += gaze.Y * 1.8 * amount
				radiusX += 0.2 * amount
			}

			if proximity > 0.01 && mood != moodLooking {
				x += gaze.X * 2.2 * proximity
				y += gaze.Y * 1.7 * proximity
				radiusX += 0.3 * proximity
			}
		}

		left, right := x-radiusX, x+radiusX
		top, bottom := y-upper, y+lower
		upperCap, lowerCap := min(radiusX, upper), min(radiusX, lower)
		upperY, lowerY := top+upperCap, bottom-lowerCap
		handleX, upperSide := radiusX*ellipseKappa, upperCap*ellipseKappa
		lowerSide := lowerCap*ellipseKappa + lowerCurve
		var eye ui.Path
		eye.MoveTo(left, upperY-tilt).
			CubeTo(left, upperY-upperSide-tilt, x-handleX, top-tilt*ellipseKappa, x, top).
			CubeTo(x+handleX, top+tilt*ellipseKappa, right, upperY-upperSide+tilt, right, upperY+tilt).
			LineTo(right, lowerY).
			CubeTo(right, lowerY+lowerSide, x+handleX, bottom, x, bottom).
			CubeTo(x-handleX, bottom, left, lowerY+lowerSide, left, lowerY).
			Close()
		p.FillPath(&eye, eyeColor)
	}
}
