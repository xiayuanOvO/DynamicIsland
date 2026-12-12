package island

import (
	"cmp"
	"fmt"
	"log"
	"maps"
	"runtime/metrics"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	performanceInterval = 5 * time.Second
	mib                 = 1 << 20
)

// A session is shared by UI callbacks and background work. Only the UI
// thread starts or stops it. In-flight operations keep their original session.
var activePerformance atomic.Pointer[performanceSession]

type performanceSession struct {
	mu         sync.Mutex
	timings    map[string]performanceTiming
	logger     *log.Logger
	uiThread   uint64
	stop, done chan struct{}
}

type performanceTiming struct {
	count          int
	total, longest time.Duration
}

type performanceTimer struct {
	session *performanceSession
	start   time.Time
}

func measurePerformance() performanceTimer {
	if session := activePerformance.Load(); session != nil {
		return performanceTimer{session, time.Now()}
	}
	return performanceTimer{}
}

func (t performanceTimer) finish(name string) {
	s := t.session
	if s == nil {
		return
	}
	elapsed := time.Since(t.start)
	s.mu.Lock()
	stat := s.timings[name]
	stat.count++
	stat.total += elapsed
	stat.longest = max(stat.longest, elapsed)
	s.timings[name] = stat
	s.mu.Unlock()
}

func setPerformanceLogging(enabled bool) {
	if enabled == (activePerformance.Load() != nil) {
		return
	}
	if !enabled {
		session := activePerformance.Swap(nil)
		close(session.stop)
		<-session.done
		performanceLogs.flush()
		return
	}
	s := &performanceSession{
		timings:  make(map[string]performanceTiming),
		logger:   log.New(performanceLogs, "", log.LstdFlags|log.Lmicroseconds),
		uiThread: currentThreadID(),
		stop:     make(chan struct{}), done: make(chan struct{}),
	}
	activePerformance.Store(s)
	s.logger.Printf("[性能] 开始采样 周期=%s 界面线程=%d", performanceInterval, s.uiThread)
	go s.run()
}

type processUsage struct {
	cpu     time.Duration
	rss     uint64
	threads map[uint64]time.Duration
}

type performanceSample struct {
	at time.Time
	processUsage
	heap, allocated, gc, goroutines uint64
}

func samplePerformance(includeThreads bool) performanceSample {
	samples := []metrics.Sample{
		{Name: "/memory/classes/heap/objects:bytes"},
		{Name: "/gc/heap/allocs:bytes"},
		{Name: "/gc/cycles/total:gc-cycles"},
		{Name: "/sched/goroutines:goroutines"},
	}
	metrics.Read(samples)
	return performanceSample{
		at: time.Now(), processUsage: readProcessUsage(includeThreads),
		heap: samples[0].Value.Uint64(), allocated: samples[1].Value.Uint64(),
		gc: samples[2].Value.Uint64(), goroutines: samples[3].Value.Uint64(),
	}
}

func (next performanceSample) cpuPercent(prev performanceSample) float64 {
	elapsed := next.at.Sub(prev.at)
	if prev.at.IsZero() || elapsed <= 0 || prev.cpu < 0 || next.cpu < prev.cpu {
		return -1
	}
	return 100 * float64(next.cpu-prev.cpu) / float64(elapsed)
}

func (s *performanceSession) run() {
	defer close(s.done)
	prev := samplePerformance(true)
	ticker := time.NewTicker(performanceInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			next := samplePerformance(true)
			s.report(prev, next)
			prev = next
		case <-s.stop:
			s.report(prev, samplePerformance(true))
			s.logger.Print("[性能] 停止采样")
			return
		}
	}
}

func (s *performanceSession) report(prev, next performanceSample) {
	s.mu.Lock()
	timings := s.timings
	s.timings = make(map[string]performanceTiming)
	s.mu.Unlock()

	elapsed := next.at.Sub(prev.at)
	var summary strings.Builder
	fmt.Fprintf(&summary, "[性能] %.2fs 主窗构建=%d 次 歌词构建=%d 次", elapsed.Seconds(), timings["构建/主窗"].count, timings["构建/桌面歌词"].count)
	if cpu := next.cpuPercent(prev); cpu >= 0 {
		fmt.Fprintf(&summary, " CPU=%.1f%%", cpu)
	}
	if next.rss > 0 {
		fmt.Fprintf(&summary, " RSS=%.1fMiB", float64(next.rss)/mib)
	}
	fmt.Fprintf(&summary, " Go堆=%.1fMiB 分配=%.2fMiB GC=%d goroutines=%d", float64(next.heap)/mib, float64(next.allocated-prev.allocated)/mib, next.gc-prev.gc, next.goroutines)
	if len(next.threads) > 0 && elapsed > 0 {
		fmt.Fprintf(&summary, " 线程=%d", len(next.threads))
		type threadCost struct {
			id  uint64
			cpu time.Duration
		}
		var busy []threadCost
		for id, cpu := range next.threads {
			before, ok := prev.threads[id]
			if !ok || cpu < before {
				continue
			}
			if id == s.uiThread {
				fmt.Fprintf(&summary, " 界面CPU=%.1f%%", 100*float64(cpu-before)/float64(elapsed))
			} else if cpu > before {
				busy = append(busy, threadCost{id, cpu - before})
			}
		}
		slices.SortFunc(busy, func(a, b threadCost) int { return cmp.Compare(b.cpu, a.cpu) })
		for _, t := range busy[:min(3, len(busy))] {
			fmt.Fprintf(&summary, " TID[%d]=%.1f%%", t.id, 100*float64(t.cpu)/float64(elapsed))
		}
	}
	s.logger.Print(summary.String())
	for _, name := range slices.Sorted(maps.Keys(timings)) {
		stat := timings[name]
		s.logger.Printf("[性能] %s 次数=%d 总计=%s 平均=%s 最长=%s", name, stat.count, stat.total.Round(time.Microsecond), (stat.total / time.Duration(stat.count)).Round(time.Microsecond), stat.longest.Round(time.Microsecond))
	}
}
