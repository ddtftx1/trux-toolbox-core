// rewrite.go 实现各包管理器配置的改写：只动目标键，保留其余内容与 path/suite/component
// （docs/SPEC.md MR-09）。
//
// apt 的特殊说明：真实国内镜像的 Termux 仓库路径并不一致——
// 清华/北外/南大是 <站点根>/termux/apt/termux-main，中科大/阿里云是 <站点根>/termux/termux-main，
// 而默认源是 https://packages.termux.dev/apt/termux-main。若真的只替换 scheme+host，
// 结果会是 <镜像>/apt/termux-main（实测 404），pkg update 必然失败。
// 因此这里保留 channel（termux-main/root/x11/science/games/unstable/glibc/main-21…）、
// suite 与 component，只替换 scheme+host+镜像站点前缀；当镜像 BaseURL 不含 Termux
// channel 路径时回退为严格的「只替换 scheme+host、保留原 path」（MR-09 的字面规则）。
//
// 安全约束（P1）：只有能确认属于 Termux 仓库的行才会被改写。Debian、tur-repo、
// 私有源等非 Termux 行一律原样保留并上报 warning，绝不把它们的 host 换成镜像 host。
package mirror

import (
	"net/url"
	"regexp"
	"strings"
)

// termuxChannelPrefix 是 Termux 仓库 channel 路径段的统一前缀
// （termux-main / termux-root / termux-x11 / termux-science / termux-games /
// termux-unstable / termux-glibc / termux-main-21…，见 Termux Mirrors wiki）。
const termuxChannelPrefix = "termux-"

// termuxOfficialHosts 是 Termux 官方源的 host，用于识别没有 channel 路径段的旧式地址。
var termuxOfficialHosts = []string{"packages.termux.dev", "termux.dev"}

// aptLinePattern 是 M3 提示词要求的 apt 源行正则（只处理无 options 的常见形式）。
var aptLinePattern = regexp.MustCompile(`^(deb|deb-src)\s+(\S+)\s+(.*)$`)

// pipIndexURLPattern 匹配 [global] 段里的 index-url 行，保留原有缩进与等号间距。
var pipIndexURLPattern = regexp.MustCompile(`(?i)^(\s*)index-url(\s*=\s*)(.*)$`)

// iniSectionPattern 匹配 INI 段头。
var iniSectionPattern = regexp.MustCompile(`^\s*\[([^\]]+)\]\s*$`)

// tomlSectionPattern 匹配 TOML 段头。
var tomlSectionPattern = regexp.MustCompile(`^\s*\[([^\]]+)\]\s*$`)

// aptLineRewrite 是一条 apt 源行的改写结果。
type aptLineRewrite struct {
	Line string
	// Changed 表示 URL 是否真的被改写。
	Changed bool
	// Termux 表示该行被识别为 Termux 仓库（无论是否改写成功）。
	Termux bool
}

// RewriteAptLine 改写一条 apt 源行，返回新行与是否发生修改。
// 只有能确认是 Termux 仓库的行才会改写；非 Termux 行（Debian / tur / 私有仓库）
// 原样返回，避免把用户的其他源改到镜像 host（P1 写入安全）。
func RewriteAptLine(line string, mirror Mirror) (string, bool) {
	rewritten := rewriteAptLine(line, mirror)
	return rewritten.Line, rewritten.Changed
}

// rewriteAptLine 是 RewriteAptLine 的带分类版本，供逐行 warning 使用。
func rewriteAptLine(line string, mirror Mirror) aptLineRewrite {
	indices := aptLinePattern.FindStringSubmatchIndex(line)
	if indices == nil {
		// 注释、空行、带 options 的行等：不是可识别的源行，原样返回。
		return aptLineRewrite{Line: line}
	}
	urlStart, urlEnd := indices[4], indices[5]
	oldURL := line[urlStart:urlEnd]
	if _, ok := aptChannel(oldURL); !ok && !aptTermuxHost(oldURL) {
		// 非 Termux 仓库：保持原样（绝不替换 host）。
		return aptLineRewrite{Line: line}
	}
	result := aptLineRewrite{Line: line, Termux: true}
	newURL, ok := aptRewriteURL(oldURL, mirror)
	if !ok || newURL == oldURL {
		return result
	}
	result.Line = line[:urlStart] + newURL + line[urlEnd:]
	result.Changed = true
	return result
}

// aptRewriteURL 计算替换后的仓库 URL。
func aptRewriteURL(oldURL string, mirror Mirror) (string, bool) {
	old, err := url.Parse(oldURL)
	if err != nil || old.Host == "" {
		return "", false
	}
	base, err := url.Parse(mirror.BaseURL)
	if err != nil || base.Host == "" {
		return "", false
	}
	if channel, ok := aptChannel(oldURL); ok {
		if siteRoot, ok := aptSiteRoot(mirror.BaseURL); ok {
			return siteRoot + "/" + channel, true
		}
	}
	// 镜像没有 Termux 站点前缀时，退回 MR-09 的字面规则：只换 scheme+host。
	old.Scheme = base.Scheme
	old.Host = base.Host
	return old.String(), true
}

// aptChannel 取 URL path 末段的 Termux channel（如 termux-main、termux-science）。
// channel 判定泛化为「path 最后一段以 termux- 开头」，覆盖官方全部仓库。
func aptChannel(rawURL string) (string, bool) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", false
	}
	path := strings.TrimRight(parsed.Path, "/")
	if path == "" {
		return "", false
	}
	segment := path[strings.LastIndex(path, "/")+1:]
	if !strings.HasPrefix(segment, termuxChannelPrefix) || len(segment) == len(termuxChannelPrefix) {
		return "", false
	}
	return segment, true
}

// aptTermuxHost 判断 URL 的 host 是否属于 Termux 官方源（没有 channel 的旧式地址兜底）。
func aptTermuxHost(rawURL string) bool {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	for _, known := range termuxOfficialHosts {
		if host == known || strings.HasSuffix(host, "."+known) {
			return true
		}
	}
	return false
}

// aptSiteRoot 从镜像的仓库 URL（以 /<termux-channel> 结尾）反推站点根。
func aptSiteRoot(baseURL string) (string, bool) {
	trimmed := strings.TrimRight(baseURL, "/")
	channel, ok := aptChannel(trimmed)
	if !ok {
		return "", false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return "", false
	}
	path := strings.TrimRight(parsed.Path, "/")
	if !strings.HasSuffix(path, "/"+channel) {
		return "", false
	}
	parsed.Path = strings.TrimSuffix(path, "/"+channel)
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return strings.TrimRight(parsed.String(), "/"), true
}

// aptContentRewrite 是一份 apt 配置文件改写后的统计结果。
type aptContentRewrite struct {
	Content string
	// Changed 是实际改写的行数。
	Changed int
	// Matched 是识别为 Termux 仓库的行数。
	Matched int
	// Skipped 是未识别为 Termux、保持原样的源行数（用于警告，不静默）。
	Skipped int
}

// rewriteAptContent 逐行改写一份 sources.list 内容，并统计改写/识别/跳过行数。
func rewriteAptContent(content string, mirror Mirror) aptContentRewrite {
	lines := strings.Split(content, "\n")
	result := aptContentRewrite{}
	for i, line := range lines {
		rewritten := rewriteAptLine(line, mirror)
		switch {
		case rewritten.Termux:
			result.Matched++
		case aptLinePattern.MatchString(line):
			// 形如 deb 行但无法识别为 Termux 源：保持原样并计入警告。
			result.Skipped++
		}
		if rewritten.Changed {
			lines[i] = rewritten.Line
			result.Changed++
		}
	}
	result.Content = strings.Join(lines, "\n")
	return result
}

// RewritePipConf 改写 pip.conf：只替换 [global] 段的 index-url，其余键与段原样保留。
// 没有 [global] 或 index-url 时插入。
func RewritePipConf(content, newIndexURL string) string {
	lines, trailing := splitLines(content)
	section := ""
	for i, line := range lines {
		if name, ok := iniSectionName(line); ok {
			section = name
			continue
		}
		if section != "global" {
			continue
		}
		if match := pipIndexURLPattern.FindStringSubmatch(line); match != nil {
			lines[i] = match[1] + "index-url" + match[2] + newIndexURL
			return joinLines(lines, trailing)
		}
	}
	for i, line := range lines {
		if name, ok := iniSectionName(line); ok && name == "global" {
			lines = insertAfter(lines, i, "index-url = "+newIndexURL)
			return joinLines(lines, trailing)
		}
	}
	if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
		lines = append(lines, "")
	}
	lines = append(lines, "[global]", "index-url = "+newIndexURL)
	return joinLines(lines, true)
}

// RewriteKeyValue 改写 key=value 形式的配置（npmrc / pnpm rc）。
// 只匹配行首（允许缩进）的 key，不会误改 @scope:registry 之类的带前缀键。
func RewriteKeyValue(content, key, value string) string {
	pattern := regexp.MustCompile(`(?i)^(\s*)` + regexp.QuoteMeta(key) + `(\s*=\s*)(.*)$`)
	lines, trailing := splitLines(content)
	for i, line := range lines {
		if match := pattern.FindStringSubmatch(line); match != nil {
			lines[i] = match[1] + key + match[2] + value
			return joinLines(lines, trailing)
		}
	}
	lines = append(lines, key+"="+value)
	return joinLines(lines, true)
}

// RewriteYarnrc 改写 .yarnrc.yml 的 npmRegistryServer（YAML 单键）。
func RewriteYarnrc(content, value string) string {
	pattern := regexp.MustCompile(`(?i)^(\s*)npmRegistryServer(\s*:\s*).*$`)
	lines, trailing := splitLines(content)
	quoted := `"` + value + `"`
	for i, line := range lines {
		if match := pattern.FindStringSubmatch(line); match != nil {
			lines[i] = match[1] + "npmRegistryServer" + match[2] + quoted
			return joinLines(lines, trailing)
		}
	}
	lines = append(lines, "npmRegistryServer: "+quoted)
	return joinLines(lines, true)
}

// RewriteGemrc 改写 ~/.gemrc 的 :sources: 列表，保留其他键。
func RewriteGemrc(content, newSource string) string {
	lines, trailing := splitLines(content)
	header := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == ":sources:" {
			header = i
			break
		}
	}
	if header < 0 {
		lines = append(lines, ":sources:", "- "+newSource)
		return joinLines(lines, true)
	}
	items := make([]int, 0, 2)
	for i := header + 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if strings.HasPrefix(trimmed, "- ") {
			items = append(items, i)
			continue
		}
		if trimmed == "" {
			continue
		}
		break
	}
	if len(items) == 0 {
		lines = insertAfter(lines, header, "  - "+newSource)
		return joinLines(lines, trailing)
	}
	indent := leadingWhitespace(lines[items[0]])
	lines[items[0]] = indent + "- " + newSource
	for i := len(items) - 1; i >= 1; i-- {
		lines = append(lines[:items[i]], lines[items[i]+1:]...)
	}
	return joinLines(lines, trailing)
}

// RewriteCargoConfig 改写 cargo 的 config.toml：设置 [source.crates-io].replace-with
// 与 [source.<ref>].registry（sparse 源），保留其他段与键。
func RewriteCargoConfig(content, ref, registry string) string {
	lines, _ := splitLines(content)
	lines = setTOMLKey(lines, "source.crates-io", "replace-with", `replace-with = "`+ref+`"`)
	lines = setTOMLKey(lines, "source."+ref, "registry", `registry = "`+registry+`"`)
	return joinLines(lines, true)
}

// setTOMLKey 在指定段内设置一个键；段不存在则追加段；键不存在则插到段头之后。
func setTOMLKey(lines []string, section, key, newLine string) []string {
	headerIndex := -1
	sectionEnd := len(lines)
	for i, line := range lines {
		name, ok := tomlSectionName(line)
		if !ok {
			continue
		}
		if headerIndex >= 0 && i > headerIndex {
			sectionEnd = i
			break
		}
		if name == section {
			headerIndex = i
		}
	}
	if headerIndex < 0 {
		if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
			lines = append(lines, "")
		}
		return append(lines, "["+section+"]", newLine)
	}
	keyPattern := regexp.MustCompile(`(?i)^\s*` + regexp.QuoteMeta(key) + `\s*=`)
	for i := headerIndex + 1; i < sectionEnd && i < len(lines); i++ {
		if keyPattern.MatchString(lines[i]) {
			lines[i] = newLine
			return lines
		}
	}
	return insertAfter(lines, headerIndex, newLine)
}

// rewriteCargoRegistryValue 给镜像 BaseURL 加上 cargo sparse 前缀。
func rewriteCargoRegistryValue(mirror Mirror) string {
	return "sparse+" + mirror.BaseURL
}

// iniSectionName 解析 INI 段名（小写）。
func iniSectionName(line string) (string, bool) {
	match := iniSectionPattern.FindStringSubmatch(line)
	if match == nil {
		return "", false
	}
	return strings.ToLower(strings.TrimSpace(match[1])), true
}

// tomlSectionName 解析 TOML 段名。
func tomlSectionName(line string) (string, bool) {
	match := tomlSectionPattern.FindStringSubmatch(line)
	if match == nil {
		return "", false
	}
	return strings.TrimSpace(match[1]), true
}

// splitLines 把内容拆成行，并报告原文是否以换行结尾。
func splitLines(content string) ([]string, bool) {
	if content == "" {
		return nil, false
	}
	trailing := strings.HasSuffix(content, "\n")
	body := strings.TrimSuffix(content, "\n")
	return strings.Split(body, "\n"), trailing
}

// joinLines 还原内容，保持原有结尾换行习惯。
func joinLines(lines []string, trailing bool) string {
	joined := strings.Join(lines, "\n")
	if trailing {
		joined += "\n"
	}
	return joined
}

// insertAfter 在 lines[index] 之后插入一行。
func insertAfter(lines []string, index int, line string) []string {
	result := make([]string, 0, len(lines)+1)
	result = append(result, lines[:index+1]...)
	result = append(result, line)
	result = append(result, lines[index+1:]...)
	return result
}

// leadingWhitespace 返回行首空白。
func leadingWhitespace(line string) string {
	return line[:len(line)-len(strings.TrimLeft(line, " \t"))]
}
