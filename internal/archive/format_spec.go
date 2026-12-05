// format_spec.go 提供动态归档格式表（M8/CHG-009）：主包内置格式 + 附加包提供
// 的扩展格式，用于解决「装了包才有扩展格式」而不硬编码扩展格式。
//
// 旧的 DetectFormat / Format 常量语义保持不变（AR-01 的 4 种硬基线）；本文件只
// 叠加可查询的动态视图，供 xd/vf 在运行时合并附加包能力。
package archive

import "strings"

// 格式能力操作的合法取值。
const (
	// FormatOpUnpack 表示解压能力。
	FormatOpUnpack = "unpack"
	// FormatOpPack 表示压缩能力。
	FormatOpPack = "pack"
)

// FormatSpec 描述一种归档格式（内置或附加包提供）。
type FormatSpec struct {
	// Name 是格式名，例如 "zip" / "7z" / "tar.gz" / "tar.zst"。
	Name string
	// Exts 是小写、带点的扩展名列表；匹配时最长后缀优先（".tar.zst" > ".zst"）。
	Exts []string
	// Owner 是提供该格式的附加包名；空串表示主包内置（AR-01）。
	Owner string
	// Kind 是可用性标记：FormatOpUnpack 或 FormatOpPack。
	//
	// 同一格式可同时支持两种能力时，调用方应按 op 分别取表（BuiltinFormats(op)）
	// 或为两种 op 各构造一条 FormatSpec；DetectFormatSpec 不按 Kind 过滤，只看路径。
	Kind string
}

// builtinFormats 是主包内置格式的权威表（AR-01）：解压 4 种，压缩 3 种（rar 仅解不压）。
var builtinFormats = map[string][]FormatSpec{
	FormatOpUnpack: {
		{Name: "zip", Exts: []string{".zip"}, Kind: FormatOpUnpack},
		{Name: "7z", Exts: []string{".7z"}, Kind: FormatOpUnpack},
		{Name: "tar.gz", Exts: []string{".tar.gz", ".tgz"}, Kind: FormatOpUnpack},
		{Name: "rar", Exts: []string{".rar"}, Kind: FormatOpUnpack},
	},
	FormatOpPack: {
		{Name: "zip", Exts: []string{".zip"}, Kind: FormatOpPack},
		{Name: "7z", Exts: []string{".7z"}, Kind: FormatOpPack},
		{Name: "tar.gz", Exts: []string{".tar.gz", ".tgz"}, Kind: FormatOpPack},
	},
}

// BuiltinFormats 返回主包内置格式表（op = FormatOpUnpack / FormatOpPack）。
//
// 未知 op 返回 nil。返回值是副本，调用方可安全修改。
func BuiltinFormats(op string) []FormatSpec {
	specs, ok := builtinFormats[op]
	if !ok {
		return nil
	}
	out := make([]FormatSpec, len(specs))
	for i, spec := range specs {
		out[i] = FormatSpec{
			Name:  spec.Name,
			Exts:  append([]string(nil), spec.Exts...),
			Owner: spec.Owner,
			Kind:  spec.Kind,
		}
	}
	return out
}

// DetectFormatSpec 在「主包内置格式 + extra」中按最长后缀匹配路径。
//
// 规则：后缀不区分大小写；最长后缀优先（.tar.zst 优先于 .zst）；同长度时先出现者
// 优先（内置表在 extra 之前，因此内置格式不会被附加包覆盖）。extra 由调用方从
// 附加包能力转换而来，可包含任意 Owner；本函数不校验 Owner。
func DetectFormatSpec(path string, extra []FormatSpec) (FormatSpec, bool) {
	lower := strings.ToLower(path)
	bestLen := 0
	var best FormatSpec
	found := false
	consider := func(specs []FormatSpec) {
		for _, spec := range specs {
			for _, ext := range spec.Exts {
				normalized := strings.ToLower(strings.TrimSpace(ext))
				if normalized == "" || normalized[0] != '.' {
					continue
				}
				// 只接受严格更长的后缀；同长度保留先出现者（内置优先）。
				if len(normalized) <= bestLen {
					continue
				}
				if !strings.HasSuffix(lower, normalized) {
					continue
				}
				best = FormatSpec{
					Name:  spec.Name,
					Exts:  append([]string(nil), spec.Exts...),
					Owner: spec.Owner,
					Kind:  spec.Kind,
				}
				bestLen = len(normalized)
				found = true
			}
		}
	}
	consider(BuiltinFormats(FormatOpUnpack))
	consider(extra)
	if !found {
		return FormatSpec{}, false
	}
	return best, true
}
