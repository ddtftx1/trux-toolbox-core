// pingstats.go 计算 Ping 的 min/avg/max/mdev 与丢包率（SPEC NP-04）。
//
// mdev 按用户预期取「平均绝对偏差」，不是标准差。
// ctx 取消的探测（Ctrl+C 打断的那一次）既不算已发送也不算丢包，避免统计虚高。
package netprobe

import (
	"context"
	"errors"
	"time"
)

// PingStats 是一轮 Ping 的统计结果。
type PingStats struct {
	Sent     int
	Recv     int
	LossRate float64 // 0..1，Sent=0 时为 0
	Min      time.Duration
	Avg      time.Duration
	Max      time.Duration
	Mdev     time.Duration
}

// ComputeStats 从探测结果序列计算统计；失败的探测计入丢包，不参与 RTT 统计。
// 被 ctx 取消的探测说明本次探测没有完成，既不是「已发送」也不是「丢包」，直接跳过。
func ComputeStats(results []PingResult) PingStats {
	stats := PingStats{}
	samples := make([]time.Duration, 0, len(results))
	var sum time.Duration
	for _, result := range results {
		if result.Err != nil && errors.Is(result.Err, context.Canceled) {
			continue
		}
		stats.Sent++
		if result.Err != nil || result.RTT <= 0 {
			continue
		}
		stats.Recv++
		samples = append(samples, result.RTT)
		sum += result.RTT
	}
	if stats.Sent > 0 {
		stats.LossRate = float64(stats.Sent-stats.Recv) / float64(stats.Sent)
	}
	if len(samples) == 0 {
		return stats
	}
	stats.Min, stats.Max = samples[0], samples[0]
	for _, rtt := range samples {
		if rtt < stats.Min {
			stats.Min = rtt
		}
		if rtt > stats.Max {
			stats.Max = rtt
		}
	}
	stats.Avg = sum / time.Duration(len(samples))
	var deviation time.Duration
	for _, rtt := range samples {
		if rtt > stats.Avg {
			deviation += rtt - stats.Avg
		} else {
			deviation += stats.Avg - rtt
		}
	}
	stats.Mdev = deviation / time.Duration(len(samples))
	return stats
}
