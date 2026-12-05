// algo.go 维护校验算法列表与融合调用（M8 VF 融合，PK-23）：
// 内置 SHA-256 + 附加包声明的扩展算法（MD5/SHA-1/SHA-512/自定义）。
package vf

import (
	"context"
	"errors"
	"strings"
	"unicode"

	"github.com/ddtftx1/trux-toolbox-core/internal/packrun"
	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
)

const (
	// builtinAlgoName 是主包内置算法（VF-03）。
	builtinAlgoName = "SHA-256"
	// providerHashOp 是融合调用 context.action（PK-23）。
	providerHashOp = "hash"
	// providerArgOp 等是融合调用的 argv 协议（PK-23）。
	providerArgOp   = "--op"
	providerArgAlgo = "--algo"
	providerArgSrc  = "--src"
)

// runProvider 是融合模式附加包调用入口；测试可替换（packrun.Run）。
var runProvider = packrun.Run

// algorithm 是校验算法列表中的一项。
type algorithm struct {
	// name 是对用户显示的算法名（附加包声明的算法原样显示）。
	name string
	// provider 为 true 表示用 packrun 调附加包计算。
	provider bool
	// pkg 是提供该算法的附加包（provider 时有效）。
	pkg packs.Package
	// length 是已知的十六进制摘要长度；0 表示未知（自定义算法，不做长度校验）。
	length int
}

// knownAlgoLengths 是规范算法名到十六进制摘要长度的映射（任务指定的四种）。
var knownAlgoLengths = map[string]int{
	"MD5":    32,
	"SHA1":   40,
	"SHA256": 64,
	"SHA512": 128,
}

// canonicalAlgoKey 归一化算法名：大写并去掉 "-"/"_"/空格，便于去重与长度识别。
func canonicalAlgoKey(name string) string {
	replacer := strings.NewReplacer("-", "", "_", "", " ", "")
	return replacer.Replace(strings.ToUpper(strings.TrimSpace(name)))
}

// knownAlgoLength 返回算法名的已知十六进制长度；未知返回 0。
func knownAlgoLength(name string) int {
	return knownAlgoLengths[canonicalAlgoKey(name)]
}

// buildAlgorithms 汇总内置 SHA-256 与附加包声明的算法（去重，内置算法优先）。
//
// 输入 HashPacks 应由 app 按 packs.json 过滤掉停用包（PK-20）。
func buildAlgorithms(hashPacks []packs.Package) []algorithm {
	algos := []algorithm{{
		name:   builtinAlgoName,
		length: knownAlgoLength(builtinAlgoName),
	}}
	seen := map[string]struct{}{canonicalAlgoKey(builtinAlgoName): {}}
	for _, provider := range packs.HashAlgoProviders(hashPacks) {
		name := strings.TrimSpace(provider.Algo)
		if name == "" {
			continue
		}
		key := canonicalAlgoKey(name)
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		pkg, ok := packageByName(hashPacks, provider.Pack)
		if !ok {
			continue
		}
		seen[key] = struct{}{}
		algos = append(algos, algorithm{
			name:     name,
			provider: true,
			pkg:      pkg,
			length:   knownAlgoLength(name),
		})
	}
	return algos
}

// packageByName 在 HashPacks 中按 manifest name 查找包。
func packageByName(hashPacks []packs.Package, name string) (packs.Package, bool) {
	for index := range hashPacks {
		if hashPacks[index].Name == name {
			return hashPacks[index], true
		}
	}
	return packs.Package{}, false
}

// algorithm 返回当前选中的算法；下标异常时安全回落到首个（内置 SHA-256）。
func (m *Model) algorithm() algorithm {
	if m.algoIdx >= 0 && m.algoIdx < len(m.algos) {
		return m.algos[m.algoIdx]
	}
	if len(m.algos) > 0 {
		return m.algos[0]
	}
	return algorithm{name: builtinAlgoName, length: knownAlgoLength(builtinAlgoName)}
}

// algoByLength 返回已知长度匹配的第一个可用算法下标。
func (m *Model) algoByLength(length int) (int, bool) {
	if length <= 0 {
		return 0, false
	}
	for index := range m.algos {
		if m.algos[index].length == length {
			return index, true
		}
	}
	return 0, false
}

// maybeAutoSwitchAlgo 在粘贴后期望值长度命中其它可用算法时自动切换，并提示「已按 X 计算」。
func (m *Model) maybeAutoSwitchAlgo() {
	cleaned := stripHashWhitespace(m.expectedInput.Value())
	if cleaned == "" || !isHexString(cleaned) {
		return
	}
	if m.algorithm().length == len(cleaned) {
		return
	}
	index, ok := m.algoByLength(len(cleaned))
	if !ok || index == m.algoIdx {
		return
	}
	m.algoIdx = index
	m.setNotice(autoSwitchedNotice(m.algorithm().name), false)
}

// validateExpected 校验期望值：去掉空白后要求十六进制；已知算法还要求长度匹配。
func (m *Model) validateExpected(value string) (string, string) {
	cleaned := stripHashWhitespace(value)
	algo := m.algorithm()
	if cleaned == "" {
		return "", expectedEmptyNotice(algo.name)
	}
	if !isHexString(cleaned) {
		return "", expectedInvalidNotice(algo.name, algo.length)
	}
	if algo.length == 0 {
		// 自定义算法无法按长度校验，只要求非空十六进制。
		return cleaned, ""
	}
	if len(cleaned) != algo.length {
		return "", expectedInvalidNotice(algo.name, algo.length)
	}
	return cleaned, ""
}

// stripHashWhitespace 去掉所有 Unicode 空白（粘贴带入的空格/换行/制表符/U+3000 等）。
func stripHashWhitespace(value string) string {
	var builder strings.Builder
	builder.Grow(len(value))
	for _, r := range value {
		if unicode.IsSpace(r) {
			continue
		}
		builder.WriteRune(r)
	}
	return builder.String()
}

// isHexString 报告字符串是否只含十六进制字符（大小写均可）。
func isHexString(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		switch {
		case r >= '0' && r <= '9':
		case r >= 'a' && r <= 'f':
		case r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}

// hashValuesMatch 大小写/首尾空白不敏感地比较期望值与实际值。
func hashValuesMatch(expected, actual string) bool {
	return strings.EqualFold(strings.TrimSpace(expected), strings.TrimSpace(actual))
}

// computeHash 用选中算法计算 path 的十六进制摘要。
//
// SHA-256 走 files.HashFileSHA256（VF-06）；扩展算法走 packrun.Run 融合调用，
// 实际值取结果 data.value（PK-23）。
func (m *Model) computeHash(ctx context.Context, algo algorithm, path string, report func(read, total int64)) (string, error) {
	if !algo.provider {
		return hashFile(ctx, path, report)
	}
	argv := providerHashArgv(algo.name, path)
	invokeCtx := packrun.InvokeContext{
		Source:   packs.InvokeSourceVF,
		Action:   providerHashOp,
		Selected: []string{path},
	}
	result, err := runProvider(ctx, algo.pkg, argv, invokeCtx)
	if err != nil {
		return "", err
	}
	if !result.OK {
		reason := strings.TrimSpace(result.Error)
		if reason == "" {
			reason = noticeProviderEmptyError
		}
		return "", errors.New(reason)
	}
	value := strings.TrimSpace(result.Data["value"])
	if value == "" {
		return "", errors.New(noticeProviderNoValue)
	}
	return value, nil
}

// providerHashArgv 构造融合模式 hash 调用的 argv（PK-23）。
func providerHashArgv(algo, path string) []string {
	return []string{
		providerArgOp, providerHashOp,
		providerArgAlgo, algo,
		providerArgSrc, path,
	}
}
