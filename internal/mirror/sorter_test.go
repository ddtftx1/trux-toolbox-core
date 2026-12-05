// sorter_test.go 覆盖排序规则：可用 → 延迟升序 → 超时 → 不可用（不可用最后）。
package mirror

import (
	"reflect"
	"testing"
)

func TestSorterOrder(t *testing.T) {
	t.Parallel()
	states := []targetState{
		// 0：不可用（未安装）
		{target: Target{ID: "unavailable-a"}, availability: NotInstalled},
		// 1：可用，延迟 80ms
		{
			target:       Target{ID: "measured-80"},
			availability: Available,
			results:      []ProbeResult{{Measured: true, LatencyMS: 80}},
		},
		// 2：可用，延迟 20ms
		{
			target:       Target{ID: "measured-20"},
			availability: Available,
			results:      []ProbeResult{{Measured: true, LatencyMS: 20}},
		},
		// 3：可用但全部超时
		{
			target:       Target{ID: "timeout"},
			availability: Available,
			results:      []ProbeResult{{TimedOut: true}},
		},
		// 4：可用但未测速
		{
			target:       Target{ID: "unmeasured"},
			availability: Available,
			results:      make([]ProbeResult, 1),
		},
		// 5：不可用（无配置文件）
		{target: Target{ID: "unavailable-b"}, availability: NoConfigFile},
	}

	got := sortTargetOrder(states)
	want := []int{2, 1, 4, 3, 0, 5}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("排序结果 = %v，期望 %v", got, want)
	}

	// 不可用项一定在所有可用项之后。
	firstUnavailable := -1
	lastAvailable := -1
	for position, index := range got {
		if states[index].availability != Available {
			if firstUnavailable < 0 {
				firstUnavailable = position
			}
		} else {
			lastAvailable = position
		}
	}
	if firstUnavailable >= 0 && lastAvailable > firstUnavailable {
		t.Fatalf("可用项 %d 排在了不可用项 %d 之后", lastAvailable, firstUnavailable)
	}
}

func TestSortMirrorOrder(t *testing.T) {
	t.Parallel()
	results := []ProbeResult{
		{TimedOut: true},
		{Measured: true, LatencyMS: 50},
		{},
		{Measured: true, LatencyMS: 10},
	}
	got := sortMirrorOrder(results)
	want := []int{3, 1, 2, 0}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("镜像排序 = %v，期望 %v", got, want)
	}
}
