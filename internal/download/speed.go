// speed.go 用约 2 秒滑动窗口计算下载速度（B/s，SPEC DL-02）。
package download

import (
	"sync"
	"time"
)

// speedWindow 是滑动窗口长度。
const speedWindow = 2 * time.Second

// speedSample 是一次字节增量记录。
type speedSample struct {
	at    time.Time
	bytes int64
}

// SpeedMeter 是线程安全的滑动窗口测速器；now 可注入以便测试。
type SpeedMeter struct {
	mu      sync.Mutex
	now     func() time.Time
	window  time.Duration
	started time.Time
	samples []speedSample
}

// NewSpeedMeter 创建使用真实时钟的测速器。
func NewSpeedMeter() *SpeedMeter { return newSpeedMeter(time.Now) }

// newSpeedMeter 创建使用注入时钟的测速器（测试用）。
func newSpeedMeter(now func() time.Time) *SpeedMeter {
	return &SpeedMeter{now: now, window: speedWindow}
}

// Add 记录新增 n 字节。
func (s *SpeedMeter) Add(n int64) {
	if n <= 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if s.started.IsZero() {
		s.started = now
	}
	if len(s.samples) > 0 {
		last := &s.samples[len(s.samples)-1]
		if now.Sub(last.at) < 10*time.Millisecond {
			last.bytes += n
			return
		}
	}
	s.samples = append(s.samples, speedSample{at: now, bytes: n})
	s.dropLocked(now)
}

// Speed 返回窗口内的平均速度（B/s）；窗口不足 2 秒时按实际经过时间折算。
func (s *SpeedMeter) Speed() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.dropLocked(now)
	var total int64
	for _, sample := range s.samples {
		total += sample.bytes
	}
	elapsed := now.Sub(s.started)
	if elapsed > s.window {
		elapsed = s.window
	}
	if elapsed <= 0 {
		return 0
	}
	return int64(float64(total) / elapsed.Seconds())
}

// Reset 清空窗口（单段下载重试重新计时用）。
func (s *SpeedMeter) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.started = time.Time{}
	s.samples = nil
}

// dropLocked 丢弃窗口外的样本，调用方需持有锁。
func (s *SpeedMeter) dropLocked(now time.Time) {
	cutoff := now.Add(-s.window)
	keep := 0
	for keep < len(s.samples) && !s.samples[keep].at.After(cutoff) {
		keep++
	}
	if keep > 0 {
		s.samples = append([]speedSample(nil), s.samples[keep:]...)
	}
}
