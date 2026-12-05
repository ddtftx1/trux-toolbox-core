// sorter.go 定义列表排序规则：可用 → 延迟升序 → 超时 → 不可用（不可用最后）
// （docs/SPEC.md MR-04，M3 提示词第 3 节）。
package mirror

import "sort"

// 排序分组，数值越小越靠前。
const (
	rankMeasured    = iota // 已测到延迟（按延迟升序）
	rankUnmeasured         // 可用但尚未测速（保持原顺序）
	rankTimedOut           // 可用但全部探测失败
	rankUnavailable        // 命令/配置不可用（最后）
)

// ranked 是参与排序的一项。
type ranked struct {
	rank      int
	latencyMS float64
}

// sortRanked 返回按 rank/延迟排序后的原始下标序列（稳定排序，同组内保持原顺序）。
func sortRanked(items []ranked) []int {
	order := make([]int, len(items))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		left, right := items[order[a]], items[order[b]]
		if left.rank != right.rank {
			return left.rank < right.rank
		}
		if left.rank == rankMeasured && left.latencyMS != right.latencyMS {
			return left.latencyMS < right.latencyMS
		}
		return false
	})
	return order
}

// targetRanking 把目标状态映射为排序键。
func targetRanking(state targetState) ranked {
	if state.availability != Available {
		return ranked{rank: rankUnavailable}
	}
	best := -1
	var bestLatency float64
	timedOut := false
	for _, result := range state.results {
		switch {
		case result.Measured:
			if best < 0 || result.LatencyMS < bestLatency {
				best = 1
				bestLatency = result.LatencyMS
			}
		case result.TimedOut:
			timedOut = true
		}
	}
	if best >= 0 {
		return ranked{rank: rankMeasured, latencyMS: bestLatency}
	}
	if timedOut {
		return ranked{rank: rankTimedOut}
	}
	return ranked{rank: rankUnmeasured}
}

// sortTargetOrder 返回主屏目标的显示顺序（targetState 下标）。
func sortTargetOrder(states []targetState) []int {
	items := make([]ranked, len(states))
	for i, state := range states {
		items[i] = targetRanking(state)
	}
	return sortRanked(items)
}

// mirrorRanking 把镜像测速结果映射为排序键。
func mirrorRanking(result ProbeResult) ranked {
	switch {
	case result.Measured:
		return ranked{rank: rankMeasured, latencyMS: result.LatencyMS}
	case result.TimedOut:
		return ranked{rank: rankTimedOut}
	default:
		return ranked{rank: rankUnmeasured}
	}
}

// sortMirrorOrder 返回镜像页的显示顺序（结果下标）。
func sortMirrorOrder(results []ProbeResult) []int {
	items := make([]ranked, len(results))
	for i, result := range results {
		items[i] = mirrorRanking(result)
	}
	return sortRanked(items)
}
