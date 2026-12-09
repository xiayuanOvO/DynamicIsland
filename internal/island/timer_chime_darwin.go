package island

import "os/exec"

func playTimerChime() bool {
	return exec.Command("/usr/bin/afplay", "-v", "0.35", "/System/Library/Sounds/Tink.aiff").Run() == nil
}
