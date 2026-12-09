package island

func playTimerChime() bool {
	ok, _, _ := user32.NewProc("MessageBeep").Call(0)
	return ok != 0
}
