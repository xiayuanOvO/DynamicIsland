//go:build !darwin && !windows

package island

func currentThreadID() uint64            { return 0 }
func readProcessUsage(bool) processUsage { return processUsage{cpu: -1} }
