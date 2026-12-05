// list.go 枚举归档条目：List 保留原有「原始名字」语义（供既有调用方兼容），
// ListEntries 提供带目录标记的规范化结构（供解压前冲突扫描/计数使用）。
package archive

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"regexp"
	"strings"
)

// sevenZPathPrefix 是 7zz l -slt 输出中条目路径行的前缀（工具协议，非用户文案）。
const sevenZPathPrefix = "Path = "

const (
	// sevenZFolderPrefix 是部分 7-Zip 版本的目录标记行前缀（Folder = +）。
	sevenZFolderPrefix = "Folder = "
	// sevenZAttributesPrefix 是 7zz l -slt 的属性行前缀（目录以 D 开头）。
	sevenZAttributesPrefix = "Attributes = "
)

// 外部工具输出上限：防止百万条目归档/错误刷屏把手机内存打爆（结构化错误上报）。
var (
	// maxToolOutputBytes 是单个工具 stdout 的字节上限。
	maxToolOutputBytes int64 = 16 << 20
	// maxToolOutputLines 是解析出的条目行数上限。
	maxToolOutputLines = 200_000
)

const (
	// maxToolStderrBytes 是保留的工具 stderr 字节上限（只用于错误首行）。
	maxToolStderrBytes int64 = 64 << 10
	// sevenZHeaderSeparator 是 7zz -slt 输出中头块与条目块的分隔（10 个连字符）。
	sevenZHeaderSeparatorMinLen = 10
)

// errToolOutputExceeded 是内部哨兵：Writer 超限时返回，用于让 os/exec 停止拷贝。
var errToolOutputExceeded = errors.New("archive: tool output exceeded limit")

// Entry 是归档内一个条目（ListEntries 的返回值）。
type Entry struct {
	// Name 是规范化后的相对路径：去掉前导 "/"、"./" 前缀与尾部 "/"，
	// 用 "/" 分隔；越界（".."）、空名与含 NUL 的条目会被丢弃（Extract 同样会跳过）。
	Name string
	// IsDir 报告该条目是否为目录。
	IsDir bool
}

// List 返回归档内的条目相对路径，供 AR-06 解压前扫描目标同名冲突。
//
// 返回值是归档中记录的原始相对路径（外部工具输出原样）：zip 的目录条目以 "/"
// 结尾；7z/rar/tar 不做目录规范化。需要结构化目录信息请用 ListEntries。
// 越界条目不会被剔除（调用方不要直接把返回值拼成写入路径）。
// 文件名解码规则与 ExtractZip 完全一致（AR-03）。
//
// 外部工具缺失时返回 ErrToolMissing（Tool/Pkg 与 Extract 一致），格式无法识别时
// 返回 ErrUnsupportedFormat；条目过多时返回 ErrOutputTooLarge。
func List(ctx context.Context, src string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch DetectFormat(src) {
	case Zip:
		return listZip(ctx, src)
	case TarGz:
		return listTarGz(ctx, src)
	case SevenZ:
		return listSevenZ(ctx, src)
	case Rar:
		return listRar(ctx, src)
	default:
		return nil, ErrUnsupportedFormat
	}
}

// ListEntries 返回规范化后的归档条目（含目录标记），按归档内顺序。
//
// 与 List 的区别：Name 去掉前导 "/"、"./" 与尾部 "/"，越界/空名/NUL 条目被丢弃；
// 各格式的目录条目都会被正确标记：zip 目录条目、7z 的 Folder/Attributes 标记、
// tar 的目录类型（-tvf 首列）、rar 无法判定时按名字尾部 "/" 近似。
// zip 的符号链接条目与 ExtractZip 一致，不会出现在结果里（Extract 会跳过它们）。
//
// 外部工具缺失时返回 ErrToolMissing；条目过多时返回 ErrOutputTooLarge；
// ctx 取消时返回 ctx.Err()。
func ListEntries(ctx context.Context, src string) ([]Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch DetectFormat(src) {
	case Zip:
		return listZipEntries(ctx, src)
	case TarGz:
		return listTarGzEntries(ctx, src)
	case SevenZ:
		return listSevenZEntries(ctx, src)
	case Rar:
		return listRarEntries(ctx, src)
	default:
		return nil, ErrUnsupportedFormat
	}
}

// listZip 用标准库读中央目录，文件名处理复用 zipEntryName（与 ExtractZip 一致）。
func listZip(ctx context.Context, src string) ([]string, error) {
	r, err := zip.OpenReader(src)
	if err != nil {
		return nil, fmt.Errorf(readZipEntriesFailedFormat, err)
	}
	defer r.Close()
	names := make([]string, 0, len(r.File))
	for _, f := range r.File {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name, _ := zipEntryName(f)
		if f.FileInfo().IsDir() && !strings.HasSuffix(name, "/") {
			name += "/"
		}
		names = append(names, name)
	}
	return names, nil
}

// listZipEntries 读取 zip 条目并规范化。
func listZipEntries(ctx context.Context, src string) ([]Entry, error) {
	r, err := zip.OpenReader(src)
	if err != nil {
		return nil, fmt.Errorf(readZipEntriesFailedFormat, err)
	}
	defer r.Close()
	entries := make([]Entry, 0, len(r.File))
	for _, f := range r.File {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// 与 ExtractZip 一致：符号链接条目会被跳过，不计入条目列表。
		if f.Mode()&os.ModeSymlink != 0 {
			continue
		}
		raw, _ := zipEntryName(f)
		isDir := f.FileInfo().IsDir() || strings.HasSuffix(raw, "/")
		name, ok := normalizeEntryName(raw)
		if !ok {
			continue
		}
		entries = append(entries, Entry{Name: name, IsDir: isDir})
	}
	return entries, nil
}

// listTarGz 用 tar -tzf 列出条目（List 的原始语义，保持兼容）。
//
// 额外加 --quoting-style=literal：GNU tar 在非 UTF-8 locale（如 LANG 未设置时的 C）
// 会把中文等非 ASCII 文件名转义成 \ooo 八进制，导致冲突扫描失配；literal 保证输出
// 原始文件名。ENV E-02 已确认 Termux 的 tar 是 GNU tar 1.35，支持该选项。
func listTarGz(ctx context.Context, src string) ([]string, error) {
	bin, err := lookupTool(specTarGz)
	if err != nil {
		return nil, err
	}
	return runToolLines(ctx, specTarGz.tool, bin, []string{"--quoting-style=literal", "-tzf", archivePathArg(src)})
}

// listTarGzEntries 用 tar -tvf 枚举条目（带类型列，可识别目录/符号链接）。
func listTarGzEntries(ctx context.Context, src string) ([]Entry, error) {
	bin, err := lookupTool(specTarGz)
	if err != nil {
		return nil, err
	}
	lines, err := runToolLines(ctx, specTarGz.tool, bin, []string{"--quoting-style=literal", "-tvf", archivePathArg(src)})
	if err != nil {
		return nil, err
	}
	return parseTarVerboseEntries(lines), nil
}

// listSevenZ 用 7zz l -slt 列出条目：解析 "Path = " 行，跳过第一块（归档文件自身）。
func listSevenZ(ctx context.Context, src string) ([]string, error) {
	bin, err := lookupTool(spec7z)
	if err != nil {
		return nil, err
	}
	lines, err := runToolLines(ctx, spec7z.tool, bin, []string{"l", "-slt", archivePathArg(src)})
	if err != nil {
		return nil, err
	}
	return parseSevenZPaths(lines), nil
}

// listSevenZEntries 用 7zz l -slt 枚举条目并解析目录标记。
func listSevenZEntries(ctx context.Context, src string) ([]Entry, error) {
	bin, err := lookupTool(spec7z)
	if err != nil {
		return nil, err
	}
	lines, err := runToolLines(ctx, spec7z.tool, bin, []string{"l", "-slt", archivePathArg(src)})
	if err != nil {
		return nil, err
	}
	return parseSevenZEntries(lines), nil
}

// listRar 用 unrar lb 列出条目（List 的原始语义，保持兼容）。
func listRar(ctx context.Context, src string) ([]string, error) {
	bin, err := lookupTool(specRar)
	if err != nil {
		return nil, err
	}
	return runToolLines(ctx, specRar.tool, bin, []string{"lb", archivePathArg(src)})
}

// listRarEntries 用 unrar lb 枚举条目；unrar 裸列表不提供类型，目录按名字尾部 "/" 判定。
func listRarEntries(ctx context.Context, src string) ([]Entry, error) {
	bin, err := lookupTool(specRar)
	if err != nil {
		return nil, err
	}
	lines, err := runToolLines(ctx, specRar.tool, bin, []string{"lb", archivePathArg(src)})
	if err != nil {
		return nil, err
	}
	return parseRarBareEntries(lines), nil
}

// parseSevenZPaths 从 7zz l -slt 输出中提取条目路径；首个 "Path = " 是归档自身，丢弃。
func parseSevenZPaths(lines []string) []string {
	paths := make([]string, 0, len(lines))
	for _, line := range lines {
		if !strings.HasPrefix(line, sevenZPathPrefix) {
			continue
		}
		paths = append(paths, strings.TrimPrefix(line, sevenZPathPrefix))
	}
	if len(paths) > 0 {
		paths = paths[1:]
	}
	return paths
}

// parseSevenZEntries 解析 7zz l -slt 输出。
//
// 健壮性：不假设「只有一个头块」。7zz 会在 "----------"（≥10 个连字符）之前输出
// 一个或多个头块（分卷归档会多出 Split/内层 7z 头），因此只解析最后一个 10 连字符
// 分隔线之后的条目块；目录由 "Folder = +" 或 Attributes 首列 D 标记。
func parseSevenZEntries(lines []string) []Entry {
	start := 0
	foundSeparator := false
	for i, raw := range lines {
		if isSevenZEntrySeparator(strings.TrimSpace(raw)) {
			start = i + 1
			foundSeparator = true
		}
	}
	if start > len(lines) {
		start = len(lines)
	}
	entries := make([]Entry, 0, len(lines)-start)
	var current Entry
	hasPath := false
	flush := func() {
		if hasPath {
			if name, ok := normalizeEntryName(current.Name); ok {
				current.Name = name
				entries = append(entries, current)
			}
		}
		current = Entry{}
		hasPath = false
	}
	for _, raw := range lines[start:] {
		line := strings.TrimSuffix(raw, "\r")
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		switch {
		case strings.HasPrefix(line, sevenZPathPrefix):
			flush()
			current.Name = line[len(sevenZPathPrefix):]
			hasPath = true
		case strings.HasPrefix(line, sevenZFolderPrefix):
			if strings.TrimSpace(line[len(sevenZFolderPrefix):]) == "+" {
				current.IsDir = true
			}
		case strings.HasPrefix(line, sevenZAttributesPrefix):
			if strings.HasPrefix(strings.TrimSpace(line[len(sevenZAttributesPrefix):]), "D") {
				current.IsDir = true
			}
		}
	}
	flush()
	if !foundSeparator && len(entries) > 0 {
		// 没有条目块分隔线（非标准输出/异常截断）：第一个 Path 是归档自身，丢弃。
		entries = entries[1:]
	}
	return entries
}

// isSevenZEntrySeparator 报告一行是否是 7zz -slt 的条目块分隔线（≥10 个 '-'）。
func isSevenZEntrySeparator(line string) bool {
	if len(line) < sevenZHeaderSeparatorMinLen {
		return false
	}
	for i := 0; i < len(line); i++ {
		if line[i] != '-' {
			return false
		}
	}
	return true
}

// tarVerboseTimeRe 匹配 GNU tar -tvf 输出里的「日期 时间 」字段，其后的内容为文件名。
var tarVerboseTimeRe = regexp.MustCompile(`[0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}:[0-9]{2}(?::[0-9]{2})? `)

// parseTarVerboseEntries 解析 GNU tar -tvf --quoting-style=literal 的输出。
//
// 行格式：<mode10> <owner/group> <size> <YYYY-MM-DD HH:MM[:SS]> <name>；
// 目录看 mode 首列 'd'；符号链接行以 " -> target" 结尾、硬链接行以 " link to target"
// 结尾（target 中若含相同分隔串的极端文件名会解析不准，属已知局限）。
func parseTarVerboseEntries(lines []string) []Entry {
	entries := make([]Entry, 0, len(lines))
	for _, line := range lines {
		if len(line) < 12 {
			continue
		}
		loc := tarVerboseTimeRe.FindStringIndex(line)
		if loc == nil {
			continue
		}
		mode := line[0]
		name := line[loc[1]:]
		isDir := mode == 'd'
		switch mode {
		case 'l':
			if idx := strings.LastIndex(name, " -> "); idx >= 0 {
				name = name[:idx]
			}
		case 'h':
			if idx := strings.LastIndex(name, " link to "); idx >= 0 {
				name = name[:idx]
			}
		}
		if name == "" {
			continue
		}
		norm, ok := normalizeEntryName(name)
		if !ok {
			continue
		}
		entries = append(entries, Entry{Name: norm, IsDir: isDir})
	}
	return entries
}

// parseRarBareEntries 解析 unrar lb 的裸列表；unrar 不给出类型，目录按尾部 "/" 判定。
func parseRarBareEntries(lines []string) []Entry {
	entries := make([]Entry, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}
		isDir := strings.HasSuffix(line, "/")
		norm, ok := normalizeEntryName(line)
		if !ok {
			continue
		}
		entries = append(entries, Entry{Name: norm, IsDir: isDir})
	}
	return entries
}

// normalizeEntryName 把归档内路径规范化为相对 dst 的 posix 路径。
//
// 规则：去掉前导 "/"（tar 解压时同样剥掉）与 "./" 前缀，path.Clean 合并重复分隔符
// 与 "."，去掉尾部 "/"；空名、"."、".." 开头（越界）、含 NUL 的条目返回 false。
// 反斜杠按字面字符保留（Linux 上 Extract 也按字面创建，与 ListEntries 一致）。
func normalizeEntryName(raw string) (string, bool) {
	if raw == "" || strings.ContainsRune(raw, 0) {
		return "", false
	}
	name := raw
	for strings.HasPrefix(name, "/") {
		name = name[1:]
	}
	for strings.HasPrefix(name, "./") {
		name = name[2:]
	}
	name = path.Clean(name)
	if name == "." || name == "" || name == "/" {
		return "", false
	}
	if name == ".." || strings.HasPrefix(name, "../") {
		return "", false
	}
	return name, true
}

// runToolLines 运行外部工具并收集 stdout 行。
//
// stderr 只保留首部用于错误信息；stdout 有字节上限（ErrOutputTooLarge），
// 行数超限同样返回结构化错误。ctx/进程组由 configureProcess 处理。
func runToolLines(ctx context.Context, tool, bin string, args []string) ([]string, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	configureProcess(cmd)
	stdout := &limitedBuffer{limit: maxToolOutputBytes}
	stderr := &cappedBuffer{limit: maxToolStderrBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	runErr := cmd.Run()
	if stdout.exceeded {
		return nil, ErrOutputTooLarge{Tool: tool}
	}
	if runErr != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		if first := firstLine(stderr.String()); first != "" {
			runErr = fmt.Errorf("%w（%s）", runErr, first)
		}
		return nil, fmt.Errorf(externalListFailedFormat, tool, runErr)
	}
	lines := splitLines(stdout.String())
	if maxToolOutputLines > 0 && len(lines) > maxToolOutputLines {
		return nil, ErrOutputTooLarge{Tool: tool}
	}
	return lines, nil
}

// limitedBuffer 是带字节上限的 bytes.Buffer；超限时记录并返回哨兵错误，
// 让 os/exec 的拷贝 goroutine 停止，避免内存无限增长。
type limitedBuffer struct {
	buf      bytes.Buffer
	limit    int64
	exceeded bool
}

// Write 实现 io.Writer。
func (w *limitedBuffer) Write(p []byte) (int, error) {
	if w.limit > 0 {
		remaining := w.limit - int64(w.buf.Len())
		if remaining <= 0 || int64(len(p)) > remaining {
			if remaining > 0 {
				w.buf.Write(p[:remaining])
			}
			w.exceeded = true
			return 0, errToolOutputExceeded
		}
	}
	return w.buf.Write(p)
}

// String 返回已缓冲内容。
func (w *limitedBuffer) String() string { return w.buf.String() }

// cappedBuffer 是静默截断的缓冲区（用于 stderr 首行）。
type cappedBuffer struct {
	buf   bytes.Buffer
	limit int64
}

// Write 实现 io.Writer：超过上限的部分直接丢弃，不返回错误。
func (w *cappedBuffer) Write(p []byte) (int, error) {
	if w.limit > 0 {
		remaining := w.limit - int64(w.buf.Len())
		if remaining <= 0 {
			return len(p), nil
		}
		if int64(len(p)) > remaining {
			w.buf.Write(p[:remaining])
			return len(p), nil
		}
	}
	w.buf.Write(p)
	return len(p), nil
}

// String 返回已缓冲内容。
func (w *cappedBuffer) String() string { return w.buf.String() }

// splitLines 把命令输出切成非空行，并去掉行尾 \r。
func splitLines(out string) []string {
	raw := strings.Split(out, "\n")
	lines := make([]string, 0, len(raw))
	for _, line := range raw {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		lines = append(lines, line)
	}
	return lines
}

// firstLine 返回 text 的第一行（已去掉首尾空白）；没有内容返回空串。
func firstLine(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		return strings.TrimSpace(text[:i])
	}
	return text
}
