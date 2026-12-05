package island

import "strings"

type islandMode uint8

const (
	islandModeIdle islandMode = iota
	islandModePlayback
	islandModeTimer
	islandModeTodo
)

// mode describes the current activity. Docking, expansion, and visual styles
// change how the activity is presented.
func (a *island) mode() islandMode {
	if track := a.media.track; track.Playing && strings.TrimSpace(track.Title) != "" {
		return islandModePlayback
	}
	if a.timer.active() {
		return islandModeTimer
	}
	if a.todos.next() != nil {
		return islandModeTodo
	}
	return islandModeIdle
}
