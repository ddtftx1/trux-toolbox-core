// sort.go 实现排序字段、比较器与排序屏取值（FM-10, K-SORT）。
//
// 规则：目录恒排在文件之前（不受方向影响），同组内按所选字段比较；
// 字段相同时以名称升序作为稳定次序。
package files

import (
	"sort"
	"strings"
)

// SortField 是排序字段（FM-10）。
type SortField string

const (
	// SortByName 按名称排序。
	SortByName SortField = "name"
	// SortByDate 按修改时间排序。
	SortByDate SortField = "date"
	// SortBySize 按大小排序。
	SortBySize SortField = "size"
	// SortByKind 按类型排序。
	SortByKind SortField = "kind"
)

// DefaultSortField 是默认排序字段。
const DefaultSortField = SortByName

// ParseSortField 校验并归一化排序字段，未知值回落到默认字段。
func ParseSortField(value string) SortField {
	switch SortField(value) {
	case SortByName, SortByDate, SortBySize, SortByKind:
		return SortField(value)
	default:
		return DefaultSortField
	}
}

// SortFieldLabel 返回排序字段的中文标签。
func SortFieldLabel(field SortField) string {
	switch field {
	case SortByDate:
		return sortDateLabel
	case SortBySize:
		return sortSizeLabel
	case SortByKind:
		return sortKindLabel
	default:
		return sortNameLabel
	}
}

// sortEntries 返回排好序的目录项副本；目录始终在前。
func sortEntries(entries []DirEntry, field SortField, desc bool) []DirEntry {
	sorted := append([]DirEntry(nil), entries...)
	sort.SliceStable(sorted, func(i, j int) bool {
		left, right := sorted[i], sorted[j]
		if left.IsDir != right.IsDir {
			return left.IsDir
		}
		result := compareEntries(left, right, field)
		if result == 0 {
			return strings.ToLower(left.Name) < strings.ToLower(right.Name)
		}
		if desc {
			return result > 0
		}
		return result < 0
	})
	return sorted
}

// compareEntries 按字段比较两项，返回 -1/0/1。
func compareEntries(left, right DirEntry, field SortField) int {
	switch field {
	case SortByDate:
		switch {
		case left.ModTime.Before(right.ModTime):
			return -1
		case left.ModTime.After(right.ModTime):
			return 1
		}
		return 0
	case SortBySize:
		switch {
		case left.Size < right.Size:
			return -1
		case left.Size > right.Size:
			return 1
		}
		return 0
	case SortByKind:
		leftRank, rightRank := kindRank(left.Kind), kindRank(right.Kind)
		if leftRank < rightRank {
			return -1
		}
		if leftRank > rightRank {
			return 1
		}
		return 0
	default:
		return strings.Compare(strings.ToLower(left.Name), strings.ToLower(right.Name))
	}
}

// kindRank 给出类型排序的固定次序。
func kindRank(kind Kind) int {
	switch kind {
	case KindDir:
		return 0
	case KindFile:
		return 1
	case KindText:
		return 2
	case KindWeb:
		return 3
	case KindArchive:
		return 4
	case KindExecutable:
		return 5
	case KindSymlink:
		return 6
	default:
		return 7
	}
}
