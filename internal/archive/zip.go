// zip.go 用标准库 archive/zip 原生解压 zip，处理 GBK 文件名、zip slip、
// zip bomb、预置符号链接与目录权限（SPEC AR-02 / AR-03；M2 第 2 节）。
package archive

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// maxZipUncompressedBytes 是允许的解压后总字节数上限（默认 4GB，M2 第 2 节防 zip bomb）。
// 变量形式仅为测试可注入较小阈值；生产代码不应修改。
var maxZipUncompressedBytes uint64 = 4 << 30

const (
	// zipUTF8Flag 是 zip 通用标志位第 11 位：文件名与注释为 UTF-8（AR-03）。
	zipUTF8Flag uint16 = 0x800
	// 归档内权限为 0 时使用的默认权限（M2 第 2 节）。
	defaultFileMode os.FileMode = 0o644
	defaultDirMode  os.FileMode = 0o755
)

// dirModeReplay 记录目录条目声明的权限，全部条目处理完后统一回放。
//
// 目录可能先由文件条目隐式创建（MkdirAll 0755），后出现的目录条目才是权威权限；
// 已存在的目录 MkdirAll 不会改权限，因此必须延迟 chmod。
type dirModeReplay struct {
	path string
	mode os.FileMode
}

// zip 通用标志高位记录的创建者操作系统（zip.FileHeader.CreatorVersion>>8）。
const (
	zipCreatorFAT    = 0
	zipCreatorUnix   = 3
	zipCreatorNTFS   = 10
	zipCreatorVFAT   = 14
	zipCreatorMacOSX = 19
)

// zipFileMode 返回普通文件条目落盘时应使用的权限位。
//
// 只有创建者为 Unix/macOS/VFAT 时，ExternalAttrs 才携带真实 Unix 权限；FAT/NTFS
// 没有 Unix 权限位，Go 的 FileHeader.Mode() 会合成 0666（目录合成 0777），直接
// chmod 会把 Windows 默认权限原样落盘（并绕过 umask）。M2 约定「f.Mode() 为 0
// 时用 0644」，因此对无 Unix 权限位的文件统一用 0644；FAT 只读属性保留为 0444。
func zipFileMode(f *zip.File) os.FileMode {
	creator := byte(f.CreatorVersion >> 8)
	switch creator {
	case zipCreatorUnix, zipCreatorMacOSX, zipCreatorVFAT:
		if mode := f.Mode().Perm(); mode != 0 {
			return mode
		}
	}
	if f.Mode().Perm()&0o222 == 0 && f.ExternalAttrs != 0 {
		// FAT 只读属性（msdosReadOnly）：保留只读语义。
		return 0o444
	}
	return defaultFileMode
}

// ExtractZip 用标准库解压 zip 到 dst；progress 可为 nil。
func ExtractZip(ctx context.Context, src, dst string, progress func(done, total int)) error {
	return ExtractZipWithOptions(ctx, src, dst, Options{Progress: progress})
}

// ExtractZipWithOptions 与 ExtractZip 相同，可接收日志回调与行为选项。
//
// 返回 ErrZipBomb 时：解压前的前置检查阶段尚未创建任何目标文件；若条目头部伪造大小，
// 运行期预算可能在中途判定（已解压文件保留）。Options.AllowOverLimit 为 true 时
// 跳过这两道 4GB 预算（用户确认后重试），ctx 取消仍然生效。
// 返回 context.Canceled 时已解压文件保留。
func ExtractZipWithOptions(ctx context.Context, src, dst string, opts Options) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r, err := zip.OpenReader(src)
	if err != nil {
		return fmt.Errorf(openZipFailedFormat, err)
	}
	defer r.Close()

	if !opts.AllowOverLimit {
		if err := checkZipBomb(r.File); err != nil {
			return err
		}
	}
	dstAbs, err := filepath.Abs(dst)
	if err != nil {
		return fmt.Errorf(resolvePathFailedFormat, err)
	}
	if err := os.MkdirAll(dstAbs, defaultDirMode); err != nil {
		return fmt.Errorf(createDirFailedFormat, dstAbs, err)
	}

	total := len(r.File)
	// 纵深防御：解压前的前置检查依赖条目头部声明的大小，而头部可以被伪造；
	// 这里再按实际写出的字节数卡同一阈值，避免「声明 1KB、解压 10GB」的 zip bomb。
	var budget *byteBudget
	if !opts.AllowOverLimit {
		budget = &byteBudget{remaining: maxZipUncompressedBytes}
	}
	var dirModes []dirModeReplay
	reportProgress(opts.Progress, 0, total)
	for i, f := range r.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := extractZipFile(ctx, f, dstAbs, budget, opts, &dirModes); err != nil {
			return err
		}
		reportProgress(opts.Progress, i+1, total)
	}
	for _, dir := range dirModes {
		if err := os.Chmod(dir.path, dir.mode); err != nil {
			return fmt.Errorf(chmodDirFailedFormat, dir.path, err)
		}
	}
	return nil
}

// checkZipBomb 在解压前累计所有条目的解压后大小，超过阈值返回 ErrZipBomb（M2 第 2 节）。
func checkZipBomb(files []*zip.File) error {
	var total uint64
	for _, f := range files {
		size := f.UncompressedSize64
		// 先判断 size 本身，避免 maxZipUncompressedBytes-size 下溢。
		if size > maxZipUncompressedBytes || total > maxZipUncompressedBytes-size {
			return ErrZipBomb
		}
		total += size
	}
	return nil
}

// extractZipFile 解压单个条目到 dst（dst 为绝对路径）。
func extractZipFile(ctx context.Context, f *zip.File, dst string, budget *byteBudget, opts Options, dirModes *[]dirModeReplay) error {
	name, gbkFallback := zipEntryName(f)
	if gbkFallback {
		logf(opts.Log, gbkFallbackFormat, name)
	}
	target, ok := safeZipTarget(dst, name)
	if !ok {
		logf(opts.Log, skippedUnsafeEntryFormat, name)
		return nil
	}
	// 符号链接条目可能指向目标目录之外，一律跳过并记录（A-11 不静默降级）。
	if f.Mode()&os.ModeSymlink != 0 {
		logf(opts.Log, skippedSymlinkFormat, name)
		return nil
	}
	// 防御目标目录里**已存在**的符号链接（用户/其它工具创建）：不在其后面写文件，
	// 否则写操作会跟随链接逃逸出 dst。
	unsafe, err := hasSymlinkComponent(dst, target)
	if err != nil {
		return fmt.Errorf(checkPathFailedFormat, target, err)
	}
	if unsafe {
		logf(opts.Log, skippedSymlinkPathFormat, name)
		return nil
	}
	if f.FileInfo().IsDir() || strings.HasSuffix(name, "/") {
		mode := f.Mode().Perm()
		if mode == 0 {
			mode = defaultDirMode
		}
		if err := os.MkdirAll(target, mode); err != nil {
			return fmt.Errorf(createDirFailedFormat, target, err)
		}
		*dirModes = append(*dirModes, dirModeReplay{path: target, mode: mode})
		return nil
	}
	mode := zipFileMode(f)
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, defaultDirMode); err != nil {
		return fmt.Errorf(createDirFailedFormat, parent, err)
	}
	if err := writeZipFile(ctx, f, target, mode, budget); err != nil {
		return fmt.Errorf(extractEntryFailedFormat, name, err)
	}
	return nil
}

// hasSymlinkComponent 报告 target 相对 dst 的路径中是否有已存在的符号链接
// （含 target 自己）；遇到尚不存在的组件即返回 false（后续由解压创建）。
func hasSymlinkComponent(dst, target string) (bool, error) {
	rel, err := filepath.Rel(dst, target)
	if err != nil {
		return false, err
	}
	if rel == "." {
		return false, nil
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		// 越界路径已由 safeZipTarget 拦截；这里保守返回 false，不误报。
		return false, nil
	}
	current := dst
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		current = filepath.Join(current, part)
		info, statErr := os.Lstat(current)
		if statErr != nil {
			if os.IsNotExist(statErr) {
				return false, nil
			}
			return false, statErr
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return true, nil
		}
	}
	return false, nil
}

// writeZipFile 把条目内容写到 target，写入量计入本次解压的总预算（budget 为 nil 表示不限）。
func writeZipFile(ctx context.Context, f *zip.File, target string, mode os.FileMode, budget *byteBudget) error {
	src, err := f.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return fmt.Errorf(createFileFailedFormat, target, err)
	}
	var writer io.Writer = out
	if budget != nil {
		writer = budget.wrap(out)
	}
	if _, err := copyWithContext(ctx, writer, src); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	// os.OpenFile 创建文件时的权限会被进程 umask 削减（BUG-017）；关闭成功后
	// 显式 chmod 到归档声明的权限（mode 已在上层补过 0644 默认值），
	// 保证与 M2「权限：f.Mode() 为 0 时用 0644」一致。
	return os.Chmod(target, mode)
}

// byteBudget 是整次 zip 解压共享的解压字节预算；超出即视为 zip bomb（M2 第 2 节纵深防御）。
type byteBudget struct {
	remaining uint64
}

// wrap 返回一个在写出前扣减预算的 writer；预算不足时返回 ErrZipBomb。
func (b *byteBudget) wrap(w io.Writer) io.Writer {
	return &budgetWriter{budget: b, w: w}
}

// budgetWriter 在每次写入前检查剩余预算。
type budgetWriter struct {
	budget *byteBudget
	w      io.Writer
}

// Write 写入 p，超出剩余预算时返回 ErrZipBomb 且不写入。
func (w *budgetWriter) Write(p []byte) (int, error) {
	if uint64(len(p)) > w.budget.remaining {
		return 0, ErrZipBomb
	}
	n, err := w.w.Write(p)
	w.budget.remaining -= uint64(n)
	return n, err
}

// contextReader 在每次 Read 前检查 ctx，保证 Ctrl+C 能及时中断（SPEC U-05）。
type contextReader struct {
	ctx context.Context
	r   io.Reader
}

// Read 在取消后立即返回 ctx.Err()。
func (r *contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

// copyWithContext 复制数据并在每块读取前检查 ctx。
func copyWithContext(ctx context.Context, dst io.Writer, src io.Reader) (int64, error) {
	return io.Copy(dst, &contextReader{ctx: ctx, r: src})
}

// zipEntryName 按 AR-03 取文件名：未置 UTF-8 标志且不是合法 UTF-8 时按 GBK 解码。
//
// 第二个返回值表示「GBK 解码产生非法字符，已回退原始名」；调用方应记录警告（A-11）。
// 解码器对非法字节不返回 error（只替换成 U+FFFD），因此必须检查替换字符。
func zipEntryName(f *zip.File) (string, bool) {
	name := f.Name
	if f.Flags&zipUTF8Flag != 0 || utf8.ValidString(name) {
		return name, false
	}
	decoded, err := simplifiedchinese.GBK.NewDecoder().Bytes([]byte(name))
	if err != nil {
		return name, true
	}
	result := string(decoded)
	if strings.ContainsRune(result, utf8.RuneError) {
		// 非法/无法映射的 GBK 字节：保留原始字节名，避免写出替换字符文件名。
		return name, true
	}
	return result, false
}

// safeZipTarget 把条目名解析到 dst 内；越界（zip slip）返回 false。
//
// 规则：拒绝空名、含 NUL 的名、绝对路径与 .. 越界；用 filepath.Rel 做最终前缀校验。
func safeZipTarget(dst, name string) (string, bool) {
	if name == "" || strings.ContainsRune(name, 0) {
		return "", false
	}
	// zip 规范用 "/" 分隔，Linux 上 filepath.Clean 可直接处理。
	cleaned := filepath.Clean(name)
	if cleaned == "." || filepath.IsAbs(cleaned) {
		return "", false
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", false
	}
	target := filepath.Join(dst, cleaned)
	rel, err := filepath.Rel(dst, target)
	if err != nil || filepath.IsAbs(rel) {
		return "", false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return target, true
}
