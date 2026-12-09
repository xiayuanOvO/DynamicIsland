//go:build !darwin && !windows

package island

// 其他平台沿用系统通知音。
func playTimerChime() bool { return false }
