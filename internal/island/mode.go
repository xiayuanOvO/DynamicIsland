package island

import "strings"

type islandMode uint8

const (
	islandModeIdle islandMode = iota
	islandModePlayback
	islandModeTodo
)

// mode describes the current activity. Docking, expansion, and visual styles
// change how the activity is presented.
func (a *island) mode() islandMode {
	if track := a.media.track; track.Playing && strings.TrimSpace(track.Title) != "" {
		return islandModePlayback
	}
	if a.todos.next() != nil {
		return islandModeTodo
	}
	return islandModeIdle
}
