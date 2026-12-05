// capability.go 负责 manifest.capabilities 的校验与融合能力聚合（PACKAGING 4.4 / PK-23）。
//
// 能力包不提供独立菜单，而是把额外归档格式 / 校验算法 / 本地存储能力叠加进主包
// 已有模块。本文件只做「校验 + 聚合」；停用状态由调用方按 packs.json 过滤后传入
// （PK-20），聚合函数不再判断 enabled。
package packs

import (
	"fmt"
	"strings"
)

// Capability 是 manifest.capabilities 的一项能力声明（PK-23）。
type Capability struct {
	Kind    string   `json:"kind"`              // "archive" / "hash" / "storage"
	Ops     []string `json:"ops,omitempty"`     // archive: "unpack" / "pack"
	Formats []string `json:"formats,omitempty"` // archive: 小写带点扩展名
	Algos   []string `json:"algos,omitempty"`   // hash: 算法名
}

const (
	capabilityKindArchive = "archive"
	capabilityKindHash    = "hash"
	capabilityKindStorage = "storage"

	capabilityOpUnpack = "unpack"
	capabilityOpPack   = "pack"

	// builtinHashAlgo 是主包内置校验算法（VF-03），能力包不得重复声明。
	builtinHashAlgo = "SHA-256"
)

// builtinArchiveFormats 是主包 AR-01 已内置的归档扩展名（含同格式别名）。
// 能力包声明这些格式没有意义，按 PK-23 视为非法 capability。
var builtinArchiveFormats = map[string]struct{}{
	".zip":    {},
	".tar.gz": {},
	".tgz":    {},
	".7z":     {},
	".rar":    {},
	".r00":    {},
	".r01":    {},
}

// FormatProvider 是一条「某包能处理某扩展名」的聚合结果（PK-23）。
//
// Pack 是包的 manifest name；Entry 是 entry 的绝对路径；Ext 是小写带点扩展名。
type FormatProvider struct {
	Pack  string
	Entry string
	Ext   string
}

// AlgoProvider 是一条「某包能计算某校验算法」的聚合结果（PK-23）。
type AlgoProvider struct {
	Pack  string
	Entry string
	Algo  string
}

// sanitizeCapabilities 逐项校验 capabilities：非法项整项丢弃并返回 ScanError，
// 合法项保留；任何一项非法都不阻断包本身（PK-23 要求「跳过该项」而不是丢包）。
//
// dirName/manifestPath 只用于构造可展示的 ScanError（PK-05）。
func sanitizeCapabilities(caps []Capability, dirName, manifestPath string) ([]Capability, []ScanError) {
	if len(caps) == 0 {
		return nil, nil
	}

	kept := make([]Capability, 0, len(caps))
	var warnings []ScanError
	for _, cap := range caps {
		if reason := validateCapability(cap); reason != "" {
			warnings = append(warnings, ScanError{Name: dirName, Path: manifestPath, Reason: reason})
			continue
		}
		kept = append(kept, cap)
	}
	if len(kept) == 0 {
		return nil, warnings
	}
	return kept, warnings
}

// validateCapability 返回空串表示合法，否则返回可直接展示的中文原因。
func validateCapability(cap Capability) string {
	switch cap.Kind {
	case capabilityKindArchive:
		for _, op := range cap.Ops {
			if op != capabilityOpUnpack && op != capabilityOpPack {
				return fmt.Sprintf(scanReasonCapabilityOp, op)
			}
		}
		for _, format := range cap.Formats {
			// 小写、以 "." 开头、点后有内容（".tar.zst" 合法，"." / ".ZST" / "zst" 非法）。
			if format == "" || len(format) < 2 || !strings.HasPrefix(format, ".") ||
				format != strings.ToLower(format) {
				return fmt.Sprintf(scanReasonCapabilityFormat, format)
			}
			if _, builtin := builtinArchiveFormats[format]; builtin {
				return fmt.Sprintf(scanReasonCapabilityBuiltinFormat, format)
			}
		}
		return ""
	case capabilityKindHash:
		for _, algo := range cap.Algos {
			// 大小写不敏感地拒绝主包内置算法，避免列表里出现两个 SHA-256。
			if strings.EqualFold(algo, builtinHashAlgo) {
				return fmt.Sprintf(scanReasonCapabilityBuiltinAlgo, builtinHashAlgo, algo)
			}
		}
		return ""
	case capabilityKindStorage:
		// storage 不带其他字段；带字段视为清单错误，整项丢弃并记录（不静默）。
		if len(cap.Ops) > 0 || len(cap.Formats) > 0 || len(cap.Algos) > 0 {
			return scanReasonCapabilityStorageExtra
		}
		return ""
	default:
		return fmt.Sprintf(scanReasonCapabilityKind, cap.Kind)
	}
}

// ArchiveFormatProviders 聚合所有包的 archive 能力，返回声明支持 op 的扩展名条目。
//
// 输入应先由调用方按 packs.json 过滤掉停用包（PK-20）；本函数不判断启用状态。
// 顺序：按 pkgs 顺序 → 包内 capabilities 顺序 → formats 顺序，稳定可预期。
// op 传 "unpack" 或 "pack"；其他值不会命中任何条目（返回空）。
func ArchiveFormatProviders(pkgs []Package, op string) []FormatProvider {
	var providers []FormatProvider
	for i := range pkgs {
		pkg := &pkgs[i]
		entry := pkg.EntryPath()
		for _, cap := range pkg.Capabilities {
			if cap.Kind != capabilityKindArchive || !containsString(cap.Ops, op) {
				continue
			}
			for _, ext := range cap.Formats {
				providers = append(providers, FormatProvider{Pack: pkg.Name, Entry: entry, Ext: ext})
			}
		}
	}
	return providers
}

// HashAlgoProviders 聚合所有包的 hash 能力，返回声明支持的算法条目。
//
// 顺序：按 pkgs 顺序 → 包内 capabilities 顺序 → algos 顺序。
// SHA-256 是主包内置算法（VF-03），扫描阶段已从合法 capability 中排除（PK-23）。
func HashAlgoProviders(pkgs []Package) []AlgoProvider {
	var providers []AlgoProvider
	for i := range pkgs {
		pkg := &pkgs[i]
		entry := pkg.EntryPath()
		for _, cap := range pkg.Capabilities {
			if cap.Kind != capabilityKindHash {
				continue
			}
			for _, algo := range cap.Algos {
				providers = append(providers, AlgoProvider{Pack: pkg.Name, Entry: entry, Algo: algo})
			}
		}
	}
	return providers
}

// StorageProvider 返回 pkgs 中第一个声明 storage 能力的包（PK-23，文件菜单「本地存储」）。
//
// 输入顺序即优先级：调用方按 Scan 的 order/name 顺序传入即可。
func StorageProvider(pkgs []Package) (Package, bool) {
	for i := range pkgs {
		for _, cap := range pkgs[i].Capabilities {
			if cap.Kind == capabilityKindStorage {
				return pkgs[i], true
			}
		}
	}
	return Package{}, false
}

// containsString 判断字符串切片中是否包含 s（区分大小写）。
func containsString(values []string, s string) bool {
	for _, value := range values {
		if value == s {
			return true
		}
	}
	return false
}
