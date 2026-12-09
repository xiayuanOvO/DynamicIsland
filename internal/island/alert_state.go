package island

import (
	"encoding/json"
	"log"
	"os"
	"time"
)

type alertState struct {
	RainAlertDate string                     `json:"rainAlertDate,omitempty"`
	RainCityKey   string                     `json:"rainCityKey,omitempty"`
	LowBattery    map[string]lowBatteryAlert `json:"lowBattery,omitempty"`
}

type lowBatteryAlert struct {
	Percent    int       `json:"percent"`
	NotifiedAt time.Time `json:"notifiedAt"`
}

func (a *island) alertStatePath() string {
	if a.statePath == "" {
		return ""
	}
	return a.dataPath("alerts.json")
}

func (a *island) loadAlertState() {
	path := a.alertStatePath()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		log.Printf("load alert state: %v", err)
		return
	}
	var state alertState
	if err := json.Unmarshal(data, &state); err != nil {
		log.Printf("parse alert state: %v", err)
		return
	}
	a.alertState = state
}

func (a *island) saveAlertState() {
	path := a.alertStatePath()
	if path == "" {
		return
	}
	if err := saveJSON(path, a.alertState); err != nil {
		log.Printf("save alert state: %v", err)
	}
}

func (a *island) resetAlertState() {
	a.alertState = alertState{}
	path := a.alertStatePath()
	if path == "" {
		return
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		log.Printf("reset alert state: %v", err)
	}
}
