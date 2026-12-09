package island

import (
	"testing"
	"time"
)

func TestFullscreenCheckStopsWhenUnneeded(t *testing.T) {
	a := island{hiddenByUser: true, hiddenForFullscreen: true, player: &fullscreenPlayer{}}
	a.settings.HideInFullscreen = true
	a.fullscreenCheck.timer = time.NewTimer(time.Hour)
	a.syncFullscreenVisibility()
	if a.fullscreenCheck.timer != nil || !a.hiddenForFullscreen {
		t.Fatal("the player should keep the island hidden without polling")
	}
	a.player = nil
	a.settings.HideInFullscreen = false
	a.fullscreenCheck.timer = time.NewTimer(time.Hour)
	a.syncFullscreenVisibility()
	if a.fullscreenCheck.timer != nil || a.hiddenForFullscreen {
		t.Fatal("disabled fullscreen hiding should release the timer and hidden state")
	}
}
