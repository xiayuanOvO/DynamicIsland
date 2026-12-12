package island

import (
	"os"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

var perfDarwin struct {
	once        sync.Once
	task        uint32
	threadID    func(uintptr, *uint64) int32
	taskThreads func(uint32, **uint32, *uint32) int32
	threadInfo  func(uint32, int32, unsafe.Pointer, *uint32) int32
	freePort    func(uint32, uint32) int32
	freeMemory  func(uint32, *uint32, uint64) int32
	pidInfo     func(int32, int32, uint64, unsafe.Pointer, int32) int32
}

func initPerformanceDarwin() {
	d := &perfDarwin
	var self func() uint32
	purego.RegisterLibFunc(&self, purego.RTLD_DEFAULT, "mach_task_self")
	d.task = self()
	purego.RegisterLibFunc(&d.threadID, purego.RTLD_DEFAULT, "pthread_threadid_np")
	purego.RegisterLibFunc(&d.taskThreads, purego.RTLD_DEFAULT, "task_threads")
	purego.RegisterLibFunc(&d.threadInfo, purego.RTLD_DEFAULT, "thread_info")
	purego.RegisterLibFunc(&d.freePort, purego.RTLD_DEFAULT, "mach_port_deallocate")
	purego.RegisterLibFunc(&d.freeMemory, purego.RTLD_DEFAULT, "mach_vm_deallocate")
	purego.RegisterLibFunc(&d.pidInfo, purego.RTLD_DEFAULT, "proc_pidinfo")
}

func currentThreadID() uint64 {
	perfDarwin.once.Do(initPerformanceDarwin)
	var id uint64
	perfDarwin.threadID(0, &id)
	return id
}

func readProcessUsage(includeThreads bool) processUsage {
	d := &perfDarwin
	d.once.Do(initPerformanceDarwin)
	u := processUsage{cpu: -1}
	var usage syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &usage) == nil {
		u.cpu = time.Duration(usage.Utime.Nano() + usage.Stime.Nano())
	}
	// sys/proc_info.h: proc_taskinfo starts with virtual and resident bytes.
	const procPIDTaskInfo = 4
	var task struct {
		virtual, resident uint64
		times             [4]uint64
		counters          [12]int32
	}
	size := int32(unsafe.Sizeof(task))
	if d.pidInfo(int32(os.Getpid()), procPIDTaskInfo, 0, unsafe.Pointer(&task), size) == size {
		u.rss = task.resident
	}
	if !includeThreads {
		return u
	}
	var ports *uint32
	var count uint32
	if d.taskThreads(d.task, &ports, &count) != 0 {
		return u
	}
	defer d.freeMemory(d.task, ports, uint64(count)*4)
	u.threads = make(map[uint64]time.Duration, count)
	for _, port := range unsafe.Slice(ports, count) {
		// mach/thread_info.h counts 32-bit words. Each returned send right
		// belongs to the caller, including threads that exited mid-sample.
		const threadBasicInfo, threadIdentifierInfo = 3, 4
		var id [3]uint64
		var basic [10]int32
		idCount, basicCount := uint32(6), uint32(10)
		if d.threadInfo(port, threadIdentifierInfo, unsafe.Pointer(&id), &idCount) == 0 &&
			d.threadInfo(port, threadBasicInfo, unsafe.Pointer(&basic), &basicCount) == 0 {
			u.threads[id[0]] = time.Duration(basic[0]+basic[2])*time.Second + time.Duration(basic[1]+basic[3])*time.Microsecond
		}
		d.freePort(d.task, port)
	}
	return u
}
