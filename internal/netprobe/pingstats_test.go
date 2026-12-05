// pingstats_test.go 覆盖 min/avg/max/mdev 与丢包率计算（SPEC NP-04）。
package netprobe

import (
	"math"
	"testing"
	"time"
)

// TestPingStats 用「10ms/超时/30ms/20ms」验证统计口径。
func TestPingStats(t *testing.T) {
	results := []PingResult{
		{Seq: 1, RTT: 10 * time.Millisecond},
		{Seq: 2, Err: ErrTimeout},
		{Seq: 3, RTT: 30 * time.Millisecond},
		{Seq: 4, RTT: 20 * time.Millisecond},
	}
	stats := ComputeStats(results)

	if stats.Sent != 4 {
		t.Errorf("Sent = %d, 期望 4", stats.Sent)
	}
	if stats.Recv != 3 {
		t.Errorf("Recv = %d, 期望 3", stats.Recv)
	}
	if math.Abs(stats.LossRate-0.25) > 1e-9 {
		t.Errorf("LossRate = %v, 期望 0.25", stats.LossRate)
	}
	if stats.Min != 10*time.Millisecond {
		t.Errorf("Min = %v, 期望 10ms", stats.Min)
	}
	if stats.Max != 30*time.Millisecond {
		t.Errorf("Max = %v, 期望 30ms", stats.Max)
	}
	if stats.Avg != 20*time.Millisecond {
		t.Errorf("Avg = %v, 期望 20ms", stats.Avg)
	}
	// mdev = (|10-20| + |30-20| + |20-20|) / 3 = 20/3 ≈ 6.67ms（平均绝对偏差）。
	wantMdev := 20 * time.Millisecond / 3
	if diff := stats.Mdev - wantMdev; diff > time.Microsecond || diff < -time.Microsecond {
		t.Errorf("Mdev = %v, 期望约 %v", stats.Mdev, wantMdev)
	}
	// 明确不是标准差（标准差 ≈ 8.16ms）。
	if stats.Mdev > 8*time.Millisecond {
		t.Errorf("Mdev = %v 更像标准差，用户预期是平均绝对偏差", stats.Mdev)
	}
}

// TestPingStatsAllFailed 验证全失败时的丢包率与空 RTT。
func TestPingStatsAllFailed(t *testing.T) {
	stats := ComputeStats([]PingResult{
		{Seq: 1, Err: ErrTimeout},
		{Seq: 2, Err: ErrTimeout},
	})
	if stats.Sent != 2 || stats.Recv != 0 {
		t.Errorf("Sent/Recv = %d/%d, 期望 2/0", stats.Sent, stats.Recv)
	}
	if stats.LossRate != 1 {
		t.Errorf("LossRate = %v, 期望 1", stats.LossRate)
	}
	if stats.Min != 0 || stats.Avg != 0 || stats.Max != 0 || stats.Mdev != 0 {
		t.Errorf("全部失败时 RTT 统计应为 0，得到 %+v", stats)
	}
}

// TestPingStatsEmpty 验证没有探测时不做除零。
func TestPingStatsEmpty(t *testing.T) {
	stats := ComputeStats(nil)
	if stats.Sent != 0 || stats.Recv != 0 || stats.LossRate != 0 {
		t.Errorf("空结果统计 = %+v, 期望全 0", stats)
	}
}
