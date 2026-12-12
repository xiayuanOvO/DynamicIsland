package island

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	perfKernel      = windows.NewLazySystemDLL("kernel32.dll")
	perfThreadTimes = perfKernel.NewProc("GetThreadTimes")
	perfMemory      = perfKernel.NewProc("K32GetProcessMemoryInfo")
)

func currentThreadID() uint64 { return uint64(windows.GetCurrentThreadId()) }

func readProcessUsage(includeThreads bool) processUsage {
	u := processUsage{cpu: -1}
	process := windows.CurrentProcess()
	var created, exited, kernel, user windows.Filetime
	cpuTime := func() time.Duration {
		ticks := uint64(kernel.HighDateTime)<<32 | uint64(kernel.LowDateTime)
		ticks += uint64(user.HighDateTime)<<32 | uint64(user.LowDateTime)
		return time.Duration(ticks) * 100 * time.Nanosecond
	}
	if windows.GetProcessTimes(process, &created, &exited, &kernel, &user) == nil {
		u.cpu = cpuTime()
	}
	// PROCESS_MEMORY_COUNTERS from psapi.h.
	var memory struct {
		size, faults               uint32
		peakWorkingSet, workingSet uintptr
		other                      [6]uintptr
	}
	memory.size = uint32(unsafe.Sizeof(memory))
	if ok, _, _ := perfMemory.Call(uintptr(process), uintptr(unsafe.Pointer(&memory)), uintptr(memory.size)); ok != 0 {
		u.rss = uint64(memory.workingSet)
	}
	if !includeThreads {
		return u
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return u
	}
	defer windows.CloseHandle(snapshot)
	pid := windows.GetCurrentProcessId()
	var entry windows.ThreadEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	u.threads = make(map[uint64]time.Duration)
	for err = windows.Thread32First(snapshot, &entry); err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if entry.OwnerProcessID != pid {
			continue
		}
		thread, err := windows.OpenThread(windows.THREAD_QUERY_LIMITED_INFORMATION, false, entry.ThreadID)
		if err != nil {
			continue
		}
		ok, _, _ := perfThreadTimes.Call(uintptr(thread), uintptr(unsafe.Pointer(&created)), uintptr(unsafe.Pointer(&exited)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)))
		windows.CloseHandle(thread)
		if ok != 0 {
			u.threads[uint64(entry.ThreadID)] = cpuTime()
		}
	}
	return u
}
