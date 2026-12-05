// compress.go 实现归档创建（压缩）：zip 用标准库原生写入，7z / tar.gz / rar
// 通过外部命令创建（与解压共用 executil.LookPath 与进程组取消策略）。
//
// 契约：SPEC AR-01 / AR-04（rar 仅解不压的授权限制 → 创建 rar 需要 rar 命令，
// unrar 不能压缩）；共享 UI 约定：Options.Progress/Log、ctx 取消、临时文件 +
// rename 的「要么完整产物、要么不留半成品」语义。
package archive

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
)

// compressItem 是一个要压缩的顶层源（文件或目录）。
type compressItem struct {
	// abs 是源的绝对路径。
	abs string
	// name 是相对 common base 的归档内路径（"/" 分隔，无前导 "./"）。
	name string
	// info 是 Lstat 得到的源信息。
	info fs.FileInfo
}

// zipCompressEntry 是 zip 压缩时的单个归档条目（文件或目录）。
type zipCompressEntry struct {
	abs   string
	name  string
	info  fs.FileInfo
	isDir bool
}

// externalCompressSpec 描述一个外部压缩命令。
type externalCompressSpec struct {
	tool string
	pkg  string
	// args 生成参数；temp 是目标临时文件绝对路径，base 是 cwd/基准目录，
	// names 是相对 base 的源名（"/" 分隔）。
	args func(temp, base string, names []string) []string
}

var (
	// spec7zCompress：7zz a -y -bd -t7z -- <temp> <names...>，cwd=base。
	spec7zCompress = externalCompressSpec{
		tool: tool7z,
		pkg:  pkg7z,
		args: func(temp, base string, names []string) []string {
			args := []string{"a", "-y", "-bd", "-t7z", "--", temp}
			return append(args, names...)
		},
	}
	// specTarGzCompress：tar -czf <temp> -C <base> -- <names...>。
	specTarGzCompress = externalCompressSpec{
		tool: toolTar,
		pkg:  pkgTar,
		args: func(temp, base string, names []string) []string {
			args := []string{"-czf", temp, "-C", base, "--"}
			return append(args, names...)
		},
	}
	// specRarCompress：rar a -y -r <temp> <names...>，cwd=base。
	specRarCompress = externalCompressSpec{
		tool: toolRar,
		pkg:  pkgRar,
		args: func(temp, base string, names []string) []string {
			args := []string{"a", "-y", "-r", temp}
			for _, name := range names {
				args = append(args, compressNameArg(name))
			}
			return args
		},
	}
)

// Compress 把 sources（文件/目录，绝对或相对路径）压缩为 dst。
//
// 格式由 dst 的扩展名经 DetectFormat 决定（zip / 7z / tar.gz / rar）。
// sources 必须非空；dst 不能位于任一 source 目录内部（防递归自压缩），也不能
// 与某个 source 文件相同。目标经临时文件 <dst>.truxpart 写入，成功后 rename；
// 失败时清理临时文件。dst 已存在且为普通文件时直接覆盖（调用方 UI 负责确认）。
//
// opts.Progress：zip 按归档条目数报告 (done,total)；外部工具无法可靠统计时
// 只报告一次 (0,0)（total=0 表示未知）。opts.Log 接收跳过警告与工具输出。
func Compress(ctx context.Context, sources []string, dst string, opts Options) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(sources) == 0 {
		return errors.New(compressNoSourcesMessage)
	}

	format := DetectFormat(dst)
	switch format {
	case Zip, SevenZ, TarGz, Rar:
	default:
		return ErrUnsupportedFormat
	}

	dstAbs, err := filepath.Abs(dst)
	if err != nil {
		return fmt.Errorf(resolvePathFailedFormat, err)
	}
	if info, statErr := os.Stat(dstAbs); statErr == nil && info.IsDir() {
		return fmt.Errorf(compressDstIsDirFormat, dstAbs)
	}

	items, base, err := collectCompressItems(sources, opts)
	if err != nil {
		return err
	}
	// 目标校验：不能与源相同、不能位于要压缩的目录内部（防递归）。
	for _, item := range items {
		if dstAbs == item.abs {
			return fmt.Errorf(compressTargetEqualsSourceFmt, dstAbs)
		}
		if item.info.IsDir() && isSubPath(item.abs, dstAbs) {
			return fmt.Errorf(compressTargetInsideSourceFmt, dstAbs)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dstAbs), 0o755); err != nil {
		return fmt.Errorf(compressTempPrepareFormat, filepath.Dir(dstAbs), err)
	}

	temp := dstAbs + compressTempSuffix
	// 清理可能残留的旧临时文件：外部工具（7zz/rar）默认会向已存在归档追加内容。
	if err := os.Remove(temp); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf(compressTempPrepareFormat, temp, err)
	}

	var compressErr error
	switch format {
	case Zip:
		compressErr = compressZip(ctx, items, temp, opts)
	case SevenZ:
		compressErr = compressExternal(ctx, spec7zCompress, base, items, temp, opts)
	case TarGz:
		compressErr = compressExternal(ctx, specTarGzCompress, base, items, temp, opts)
	case Rar:
		compressErr = compressExternal(ctx, specRarCompress, base, items, temp, opts)
	}
	if compressErr != nil {
		_ = os.Remove(temp)
		return compressErr
	}
	if err := ctx.Err(); err != nil {
		_ = os.Remove(temp)
		return err
	}
	if err := os.Rename(temp, dstAbs); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf(compressRenameFailedFormat, temp, dstAbs, err)
	}
	return nil
}

// collectCompressItems 校验源、去掉符号链接/非普通文件，计算 common base 与
// 各源的归档内相对名。
func collectCompressItems(sources []string, opts Options) ([]compressItem, string, error) {
	type sourceInfo struct {
		abs  string
		info fs.FileInfo
	}
	var valid []sourceInfo
	seen := make(map[string]bool, len(sources))
	for _, raw := range sources {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		abs, err := filepath.Abs(raw)
		if err != nil {
			return nil, "", fmt.Errorf(compressSourceFailedFormat, raw, err)
		}
		info, err := os.Lstat(abs)
		if err != nil {
			return nil, "", fmt.Errorf(compressSourceFailedFormat, raw, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			logf(opts.Log, skippedSymlinkFormat, abs)
			continue
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			logf(opts.Log, skippedNonRegularFormat, abs)
			continue
		}
		if seen[abs] {
			continue
		}
		seen[abs] = true
		valid = append(valid, sourceInfo{abs: abs, info: info})
	}
	if len(valid) == 0 {
		return nil, "", errors.New(compressNoSourcesMessage)
	}
	// 源之间不得互相包含（否则归档里会出现重复/嵌套的同一批文件）。
	for i := 0; i < len(valid); i++ {
		for j := i + 1; j < len(valid); j++ {
			if isSubPath(valid[i].abs, valid[j].abs) || isSubPath(valid[j].abs, valid[i].abs) {
				return nil, "", fmt.Errorf(compressOverlapSourcesFormat, valid[i].abs, valid[j].abs)
			}
		}
	}

	absSources := make([]string, len(valid))
	for i, source := range valid {
		absSources[i] = source.abs
	}
	base, err := compressionBase(absSources)
	if err != nil {
		return nil, "", err
	}
	items := make([]compressItem, 0, len(valid))
	for _, source := range valid {
		rel, err := filepath.Rel(base, source.abs)
		if err != nil {
			return nil, "", fmt.Errorf(compressBaseFailedFormat, err)
		}
		if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, "", errors.New(compressRootSourceMessage)
		}
		items = append(items, compressItem{
			abs:  source.abs,
			name: filepath.ToSlash(rel),
			info: source.info,
		})
	}
	return items, base, nil
}

// compressionBase 返回所有源路径的公共基准目录：单源取其父目录；多源取父目录的
// 最近公共祖先（保证相对名不逃逸出 base）。
func compressionBase(absSources []string) (string, error) {
	if len(absSources) == 0 {
		return "", errors.New(compressNoSourcesMessage)
	}
	base := filepath.Dir(absSources[0])
	for _, source := range absSources[1:] {
		dir := filepath.Dir(source)
		for !isSameOrSubPath(base, dir) {
			parent := filepath.Dir(base)
			if parent == base {
				break
			}
			base = parent
		}
	}
	return base, nil
}

// isSubPath 报告 child 是否严格位于 parent 目录内部（child==parent 返回 false）。
func isSubPath(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// isSameOrSubPath 报告 child 是否等于 parent 或位于其内部。
func isSameOrSubPath(parent, child string) bool {
	return parent == child || isSubPath(parent, child)
}

// compressNameArg 保护以 "-" 开头的相对名不被外部工具当作选项（rar 无 -- 语义时）。
func compressNameArg(name string) string {
	if strings.HasPrefix(name, "-") {
		return "." + string(filepath.Separator) + name
	}
	return name
}

// compressZip 用标准库创建 zip：目录递归、跳过符号链接、保留权限。
func compressZip(ctx context.Context, items []compressItem, dst string, opts Options) error {
	var entries []zipCompressEntry
	for _, item := range items {
		if err := collectZipEntries(ctx, item, &entries, opts); err != nil {
			return err
		}
	}
	totalFiles := 0
	for _, entry := range entries {
		if !entry.isDir {
			totalFiles++
		}
	}
	// 进度按文件条目数报告（目录条目不计入）。
	reportProgress(opts.Progress, 0, totalFiles)

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf(createFileFailedFormat, dst, err)
	}
	zw := zip.NewWriter(out)
	cleanup := func() {
		_ = zw.Close()
		_ = out.Close()
		_ = os.Remove(dst)
	}
	filesDone := 0
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			cleanup()
			return err
		}
		header := &zip.FileHeader{Name: entry.name, Method: zip.Deflate}
		if entry.isDir {
			header.Name = strings.TrimSuffix(entry.name, "/") + "/"
			header.Method = zip.Store
		}
		header.SetMode(entry.info.Mode())
		header.Modified = entry.info.ModTime()
		writer, err := zw.CreateHeader(header)
		if err != nil {
			cleanup()
			return err
		}
		if !entry.isDir {
			if err := writeFileToZip(ctx, entry.abs, writer); err != nil {
				cleanup()
				return fmt.Errorf(compressFileFailedFormat, entry.name, err)
			}
		}
		if !entry.isDir {
			filesDone++
			reportProgress(opts.Progress, filesDone, totalFiles)
		}
	}
	if err := zw.Close(); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

// collectZipEntries 递归收集一个源的 zip 条目；符号链接/非普通文件跳过并 Log。
func collectZipEntries(ctx context.Context, item compressItem, out *[]zipCompressEntry, opts Options) error {
	return filepath.WalkDir(item.abs, func(absPath string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			logf(opts.Log, skippedSymlinkFormat, absPath)
			// WalkDir 不会跟随符号链接；符号链接本身不写入归档。
			return nil
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			logf(opts.Log, skippedNonRegularFormat, absPath)
			return nil
		}
		name, err := zipEntryNameForItem(item, absPath)
		if err != nil {
			return err
		}
		*out = append(*out, zipCompressEntry{
			abs:   absPath,
			name:  name,
			info:  info,
			isDir: info.IsDir(),
		})
		return nil
	})
}

// zipEntryNameForItem 把绝对路径 path 映射为归档内相对名（"/" 分隔）。
func zipEntryNameForItem(item compressItem, absPath string) (string, error) {
	rel, err := filepath.Rel(item.abs, absPath)
	if err != nil {
		return "", err
	}
	if rel == "." {
		return item.name, nil
	}
	return path.Join(item.name, filepath.ToSlash(rel)), nil
}

// writeFileToZip 把一个源文件内容写入 zip 条目（响应 ctx 取消）。
func writeFileToZip(ctx context.Context, absPath string, writer io.Writer) error {
	file, err := os.Open(absPath)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = copyWithContext(ctx, writer, file)
	return err
}

// compressExternal 调用外部工具创建压缩包（写入 temp，成功后由调用方 rename）。
func compressExternal(ctx context.Context, spec externalCompressSpec, base string, items []compressItem, temp string, opts Options) error {
	bin, err := lookupTool(toolSpec{tool: spec.tool, pkg: spec.pkg})
	if err != nil {
		var missing ErrToolMissing
		if errors.As(err, &missing) && spec.tool == toolRar {
			// unRAR 授权限制：unrar 只能解压，不能创建 rar（SPEC AR-01/AR-04）。
			return ErrToolMissing{Tool: toolRar, Pkg: pkgRar, Detail: rarCreateHint}
		}
		return err
	}
	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, item.name)
	}
	cmd := exec.CommandContext(ctx, bin, spec.args(temp, base, names)...)
	cmd.Dir = base
	configureProcess(cmd)
	lines := newLineWriter(opts.Log)
	cmd.Stdout = lines
	cmd.Stderr = lines
	// 外部工具无法可靠统计条目数：total=0 表示未知。
	reportProgress(opts.Progress, 0, 0)
	runErr := cmd.Run()
	lines.Flush()
	if runErr != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return fmt.Errorf(compressExternalFailedFormat, spec.tool, runErr)
	}
	info, statErr := os.Stat(temp)
	if statErr != nil {
		return fmt.Errorf(compressOutputMissingFormat, temp)
	}
	if info.IsDir() {
		return fmt.Errorf(compressOutputMissingFormat, temp)
	}
	return nil
}
