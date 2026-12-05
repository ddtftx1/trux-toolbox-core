// ops.go 实现文件操作原语：复制、剪切、粘贴、删除、新建、重命名。
//
// M9 起所有路径读写都走 vfs.FS（OSFS/SAFFS 共用）；vfs.FS 未暴露的 OS 专有原语
// （rename/chmod/symlink/uid）以 local* 包装实现——只用于本地路径，SAF 走能力降级。
// 本地粘贴继续保留原子提交语义：覆盖粘贴先复制到同目录临时名，提交成功后才替换
// 旧目标；失败/取消不会丢旧目标（跨方案粘贴没有 rename 原语，见 copyAndPlaceFS
// 的降级说明）。
package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/ddtftx1/trux-toolbox-core/internal/vfs"
)

const (
	// copyChunkSize 是复制文件的缓冲大小。
	copyChunkSize = 64 * 1024
	// renameAttemptsLimit 是自动重命名/临时名时尝试的最大序号。
	renameAttemptsLimit = 10000
	// tempCopyPrefix 是覆盖粘贴时「同目录临时名」的前缀（隐藏文件）。
	tempCopyPrefix = ".trux-tmp-"
	// backupPrefix 是覆盖粘贴提交前暂存旧目标的前缀（隐藏文件）。
	backupPrefix = ".trux-old-"
)

// 可替换的本地 os 包装：生产路径与 os 包默认实现完全一致，仅测试用于注入
// EXDEV / 删除失败 / 竞态。只用于本地 OS 路径（vfs.FS 没有 rename/chmod 原语）。
var (
	renamePath    = os.Rename
	removeAllPath = os.RemoveAll
	lstatPath     = os.Lstat
)

// errSourceRemoveFailed 表示剪切已把内容复制到目标，但删除源失败。
var errSourceRemoveFailed = errors.New(sourceRemoveFailedMsg)

// errRenameUnsupported 表示当前文件系统不支持重命名（SAF，FM-18）。
var errRenameUnsupported = errors.New(safReasonRename)

// ConflictChoice 是粘贴同名冲突的选择（FM-09）。
type ConflictChoice int

const (
	// ConflictOverwrite 覆盖目标。
	ConflictOverwrite ConflictChoice = iota
	// ConflictSkip 跳过该项。
	ConflictSkip
	// ConflictRename 自动重命名后复制。
	ConflictRename
)

// PasteProgress 是一次粘贴的进度快照。
type PasteProgress struct {
	DoneBytes  int64
	TotalBytes int64
	DoneItems  int64
	TotalItems int64
	Item       string
	// Measuring 表示当前处于「统计源大小」阶段（总量未知）。
	Measuring bool
}

// PasteResult 汇总一次粘贴的结果。
type PasteResult struct {
	// Copied 是成功写入的顶层条目数。
	Copied int
	// Skipped 是被跳过的顶层条目数。
	Skipped int
}

// ConflictFunc 询问调用方如何处理同名冲突；applyAll 表示后续冲突沿用同一选择。
type ConflictFunc func(name string) (choice ConflictChoice, applyAll bool, err error)

// copyProgressFunc 是复制过程中的增量进度回调。
type copyProgressFunc func(deltaBytes, deltaItems int64, item string)

// renameFS 是 vfs.FS 的可选重命名扩展（当前 vfs 接口未提供；本地路径走 os 例外）。
type renameFS interface {
	Rename(ctx context.Context, oldPath, newPath string) error
}

// renameViaFS 在同一文件系统内重命名。本地路径走 os.Rename（vfs 无此原语）；
// 其它实现若暴露 Rename 则使用，否则返回 errRenameUnsupported（SAF 灰显重命名）。
func renameViaFS(ctx context.Context, fsys vfs.FS, oldPath, newPath string) error {
	if fsys == nil {
		return errSAFUnavailable
	}
	if fsys.Scheme() == vfs.SchemeOS {
		return renamePath(oldPath, newPath)
	}
	if renamer, ok := fsys.(renameFS); ok {
		return renamer.Rename(ctx, oldPath, newPath)
	}
	return errRenameUnsupported
}

// statExistsFS 判断路径是否存在。SAF 的 Stat「找不到」不一定包装 fs.ErrNotExist，
// 因此失败时回退到列父目录按名字判断。
func statExistsFS(ctx context.Context, fsys vfs.FS, path string) (bool, error) {
	if fsys == nil {
		return false, errSAFUnavailable
	}
	_, statErr := fsys.Stat(ctx, path)
	if statErr == nil {
		return true, nil
	}
	if errors.Is(statErr, fs.ErrNotExist) || os.IsNotExist(statErr) {
		return false, nil
	}
	parent := parentFSPath(path)
	if parent == path {
		return false, nil
	}
	entries, listErr := fsys.List(ctx, parent)
	if listErr != nil {
		return false, statErr
	}
	name := baseFSPath(path)
	for _, entry := range entries {
		if entry.Name == name {
			return true, nil
		}
	}
	return false, nil
}

// cleanupPathFS 清理本次创建的半成品；本地路径复用可注入的 removeAllPath（测试用），
// SAF 走 FS 递归删除。
func cleanupPathFS(ctx context.Context, fsys vfs.FS, path string) {
	if fsys == nil || path == "" {
		return
	}
	if fsys.Scheme() == vfs.SchemeOS {
		_ = removeAllPath(path)
		return
	}
	_ = fsys.Remove(ctx, path, true)
}

// CopyPath 是本地 OSFS 上的递归复制（保留给既有调用方/测试）。
func CopyPath(ctx context.Context, src, dst string) error {
	return CopyPathFS(ctx, osFSDefault(), osFSDefault(), src, dst)
}

// CopyPathFS 递归复制 src 到 dst（dst 必须不存在）。失败或中断时只清理本次创建的
// dst，不触碰调用方已有的数据。
func CopyPathFS(ctx context.Context, srcFS, dstFS vfs.FS, src, dst string) error {
	return copyPathWithHookFS(ctx, srcFS, dstFS, src, dst, nil)
}

// copyPathWithHookFS 是 CopyPathFS 的内部实现，额外接受进度回调。
func copyPathWithHookFS(ctx context.Context, srcFS, dstFS vfs.FS, src, dst string, hook copyProgressFunc) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if srcFS == nil || dstFS == nil {
		return errSAFUnavailable
	}
	exists, err := statExistsFS(ctx, dstFS, dst)
	if err != nil {
		return err
	}
	if exists {
		return errNameConflict
	}
	created, copyErr := copyEntryFS(ctx, srcFS, dstFS, src, dst, hook)
	if copyErr != nil {
		if created {
			cleanupPathFS(ctx, dstFS, dst)
		}
		return copyErr
	}
	return nil
}

// copyEntryFS 递归复制单个条目；created 表示 dst 是否由本次调用成功创建。
func copyEntryFS(ctx context.Context, srcFS, dstFS vfs.FS, src, dst string, hook copyProgressFunc) (created bool, err error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	info, err := srcFS.Stat(ctx, src)
	if err != nil {
		return false, err
	}
	switch {
	case info.Link != "":
		// 符号链接只有本地到本地可复制；SAF 无软链概念（FM-18）。
		if srcFS.Scheme() != vfs.SchemeOS || dstFS.Scheme() != vfs.SchemeOS {
			return false, errUnsupported
		}
		if err := os.Symlink(info.Link, dst); err != nil {
			return false, err
		}
		reportItem(hook, src)
		return true, nil
	case info.Dir:
		if err := dstFS.Mkdir(ctx, dst); err != nil {
			return false, err
		}
		reportItem(hook, src)
		entries, listErr := srcFS.List(ctx, src)
		if listErr != nil {
			return true, listErr
		}
		for _, entry := range entries {
			if _, err := copyEntryFS(ctx, srcFS, dstFS,
				joinFSPath(src, entry.Name), joinFSPath(dst, entry.Name), hook); err != nil {
				return true, err
			}
		}
		// 目录权限恢复是本地专有原语（vfs.FS 不支持 chmod）。
		if srcFS.Scheme() == vfs.SchemeOS && dstFS.Scheme() == vfs.SchemeOS {
			_ = os.Chmod(dst, info.Mode.Perm())
		}
		return true, nil
	case info.Mode.IsRegular():
		created, copyErr := copyFileFS(ctx, srcFS, dstFS, src, dst, info.Mode, hook)
		if copyErr != nil {
			return created, copyErr
		}
		reportItem(hook, src)
		return true, nil
	default:
		// 设备文件、FIFO、socket 等不复制；界面会说明跳过原因（A-11）。
		return false, errUnsupported
	}
}

// copyFileFS 复制普通文件，按块检查取消信号并上报字节进度。
func copyFileFS(ctx context.Context, srcFS, dstFS vfs.FS, src, dst string, mode os.FileMode, hook copyProgressFunc) (bool, error) {
	reader, err := srcFS.OpenRead(ctx, src)
	if err != nil {
		return false, err
	}
	defer reader.Close()
	writer, err := dstFS.Create(ctx, dst)
	if err != nil {
		return false, err
	}
	buf := make([]byte, copyChunkSize)
	for {
		if ctxErr := ctx.Err(); ctxErr != nil {
			_ = writer.Close()
			return true, ctxErr
		}
		n, readErr := reader.Read(buf)
		if n > 0 {
			if _, writeErr := writer.Write(buf[:n]); writeErr != nil {
				_ = writer.Close()
				return true, writeErr
			}
			if hook != nil {
				hook(int64(n), 0, src)
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			_ = writer.Close()
			return true, readErr
		}
	}
	if err := writer.Close(); err != nil {
		return true, err
	}
	if srcFS.Scheme() == vfs.SchemeOS && dstFS.Scheme() == vfs.SchemeOS {
		_ = os.Chmod(dst, mode.Perm())
	}
	return true, nil
}

// reportItem 上报一个条目写入完成。
func reportItem(hook copyProgressFunc, item string) {
	if hook != nil {
		hook(0, 1, item)
	}
}

// MeasurePathFS 统计 path 的累计大小与条目数（用于进度总量）。
func MeasurePathFS(ctx context.Context, fsys vfs.FS, path string) (int64, int64, error) {
	return measurePathFS(ctx, fsys, path, nil)
}

// measurePathFS 统计 path 的累计大小与条目数；权限不足的条目被跳过。
func measurePathFS(ctx context.Context, fsys vfs.FS, path string, report func(bytes, items int64)) (int64, int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, 0, err
	}
	if fsys == nil {
		return 0, 0, errSAFUnavailable
	}
	info, statErr := fsys.Stat(ctx, path)
	if statErr != nil {
		return 0, 0, statErr
	}
	if !info.Dir {
		var bytes int64
		if info.Mode.IsRegular() && info.Size > 0 {
			bytes = info.Size
		}
		if report != nil {
			report(bytes, 1)
		}
		return bytes, 1, nil
	}
	bytes, items := int64(0), int64(0)
	if report != nil {
		report(0, 0)
	}
	last := time.Now()
	throttle := func() {
		if report == nil || time.Since(last) < scanReportInterval {
			return
		}
		last = time.Now()
		report(bytes, items)
	}
	var walk func(dir string) error
	walk = func(dir string) error {
		entries, err := fsys.List(ctx, dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			items++
			if !entry.Dir && entry.Size > 0 {
				bytes += entry.Size
			}
			throttle()
			if entry.Dir {
				if walkErr := walk(joinFSPath(dir, entry.Name)); walkErr != nil {
					if ctxErr := ctx.Err(); ctxErr != nil {
						return ctxErr
					}
					continue
				}
			}
		}
		return nil
	}
	walkErr := walk(path)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return bytes, items, ctxErr
	}
	if walkErr != nil {
		return bytes, items, walkErr
	}
	if report != nil {
		report(bytes, items)
	}
	return bytes, items, nil
}

// sourceSize 是单个源条目的预估大小。
type sourceSize struct {
	bytes int64
	items int64
}

// measureSources 统计全部源条目的大小与条目数，并把「统计中」进度实时上报。
func measureSources(ctx context.Context, sources []string, resolve func(string) (vfs.FS, error), report func(PasteProgress)) (int64, int64, []sourceSize, error) {
	totalBytes, totalItems := int64(0), int64(0)
	sizes := make([]sourceSize, len(sources))
	for i, src := range sources {
		baseBytes, baseItems := totalBytes, totalItems
		fsys, err := resolve(src)
		if err != nil {
			return 0, 0, nil, err
		}
		bytes, items, err := measurePathFS(ctx, fsys, src, func(scannedBytes, scannedItems int64) {
			if report == nil {
				return
			}
			report(PasteProgress{
				Measuring:  true,
				DoneBytes:  baseBytes + scannedBytes,
				DoneItems:  baseItems + scannedItems,
				TotalBytes: 0,
				TotalItems: 0,
				Item:       src,
			})
		})
		if err != nil {
			return 0, 0, nil, err
		}
		sizes[i] = sourceSize{bytes: bytes, items: items}
		totalBytes += bytes
		totalItems += items
	}
	return totalBytes, totalItems, sizes, nil
}

// uniqueTempNameFS 在 dir 下生成一个不冲突的隐藏临时名。
func uniqueTempNameFS(ctx context.Context, fsys vfs.FS, dir, prefix string) (string, error) {
	for i := 0; i < renameAttemptsLimit; i++ {
		candidate := joinFSPath(dir, prefix+itoa(i))
		exists, err := statExistsFS(ctx, fsys, candidate)
		if err != nil {
			return "", err
		}
		if !exists {
			return candidate, nil
		}
	}
	return "", errNameConflict
}

// uniqueDestForSourceFS 在 destFS 上为源条目生成不冲突的新名字。
func uniqueDestForSourceFS(ctx context.Context, destFS, srcFS vfs.FS, dir, src, base string) (string, error) {
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if info, err := srcFS.Stat(ctx, src); err == nil && info.Dir {
		ext = ""
		stem = base
	}
	for i := 1; i < renameAttemptsLimit; i++ {
		candidate := joinFSPath(dir, stem+" ("+itoa(i)+")"+ext)
		exists, err := statExistsFS(ctx, destFS, candidate)
		if err != nil {
			return "", err
		}
		if !exists {
			return candidate, nil
		}
	}
	return "", errNameConflict
}

// moveToBackup 把已存在的 dst 移到同目录隐藏备份名，返回备份路径（本地专有）。
func moveToBackup(dst string) (string, error) {
	backup, err := uniqueTempNameFS(context.Background(), osFSDefault(), filepath.Dir(dst), backupPrefix)
	if err != nil {
		return "", err
	}
	if err := renamePath(dst, backup); err != nil {
		return "", err
	}
	return backup, nil
}

// commitTemp 把临时副本 tmp 提交为 dst（本地专有：依赖 rename 原子替换）。
func commitTemp(tmp, dst string, existing bool) error {
	if !existing {
		if _, err := lstatPath(dst); err == nil {
			return errNameConflict
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return renamePath(tmp, dst)
	}
	tmpInfo, err := os.Lstat(tmp)
	if err != nil {
		return err
	}
	dstInfo, dstErr := lstatPath(dst)
	switch {
	case errors.Is(dstErr, fs.ErrNotExist):
		return renamePath(tmp, dst)
	case dstErr != nil:
		return dstErr
	}
	if !tmpInfo.IsDir() && !dstInfo.IsDir() {
		return renamePath(tmp, dst)
	}
	backup, err := moveToBackup(dst)
	if err != nil {
		return err
	}
	if err := renamePath(tmp, dst); err != nil {
		if restoreErr := renamePath(backup, dst); restoreErr != nil {
			return fmt.Errorf(restoreTargetFailedFormat, err, restoreErr)
		}
		return err
	}
	_ = removeAllPath(backup)
	return nil
}

// copyAndPlaceOS 是本地粘贴的原子提交实现（临时名 + rename）。
func copyAndPlaceOS(ctx context.Context, src, dst string, existing bool, hook copyProgressFunc) error {
	tmp, err := uniqueTempNameFS(ctx, osFSDefault(), filepath.Dir(dst), tempCopyPrefix)
	if err != nil {
		return err
	}
	if err := copyPathWithHookFS(ctx, osFSDefault(), osFSDefault(), src, tmp, hook); err != nil {
		cleanupPathFS(ctx, osFSDefault(), tmp)
		return err
	}
	if err := commitTemp(tmp, dst, existing); err != nil {
		cleanupPathFS(ctx, osFSDefault(), tmp)
		return err
	}
	return nil
}

// copyAndPlaceFS 是跨方案/SAF 粘贴实现。
//
// vfs.FS 没有 rename 原语：先复制到目标同目录临时名，再移除旧目标并复制为最终名。
// 限制（M9 报告）：覆盖粘贴时若最终提交失败，旧目标已被移除，无法恢复。
func copyAndPlaceFS(ctx context.Context, srcFS, dstFS vfs.FS, src, dst, destDir string, existing bool, hook copyProgressFunc) error {
	tmp, err := uniqueTempNameFS(ctx, dstFS, destDir, tempCopyPrefix)
	if err != nil {
		return err
	}
	if err := copyPathWithHookFS(ctx, srcFS, dstFS, src, tmp, hook); err != nil {
		cleanupPathFS(ctx, dstFS, tmp)
		return err
	}
	if existing {
		if err := dstFS.Remove(ctx, dst, true); err != nil {
			cleanupPathFS(ctx, dstFS, tmp)
			return err
		}
	}
	if err := copyPathWithHookFS(ctx, dstFS, dstFS, tmp, dst, hook); err != nil {
		cleanupPathFS(ctx, dstFS, tmp)
		return err
	}
	cleanupPathFS(ctx, dstFS, tmp)
	return nil
}

// Paste 是本地 OSFS 上的粘贴（保留给既有调用方/测试）。
func Paste(ctx context.Context, sources []string, destDir string, cut bool, report func(PasteProgress), ask ConflictFunc) (PasteResult, error) {
	return PasteFS(ctx, sources, destDir, osFSDefault(),
		func(string) (vfs.FS, error) { return osFSDefault(), nil }, cut, report, ask)
}

// PasteFS 把 sources 粘贴到 destDir（destFS 为目标目录文件系统）。
//
// resolve 返回每个源路径所属的文件系统（跨 OS/SAF 粘贴时不同）。cut=true 时
// 同方案本地路径优先 rename（EXDEV 降级）；SAF/跨方案走复制 + 删除源。
func PasteFS(ctx context.Context, sources []string, destDir string, destFS vfs.FS, resolve func(string) (vfs.FS, error), cut bool, report func(PasteProgress), ask ConflictFunc) (PasteResult, error) {
	var result PasteResult
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if destFS == nil {
		return result, errSAFUnavailable
	}
	if resolve == nil {
		resolve = func(string) (vfs.FS, error) { return osFSDefault(), nil }
	}
	totalBytes, totalItems, sizes, err := measureSources(ctx, sources, resolve, report)
	if err != nil {
		return result, err
	}
	progress := PasteProgress{TotalBytes: totalBytes, TotalItems: totalItems}
	emit := func(item string) {
		if report != nil {
			progress.Item = item
			report(progress)
		}
	}
	var policy *ConflictChoice
	for i, src := range sources {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return result, ctxErr
		}
		srcFS, err := resolve(src)
		if err != nil {
			return result, err
		}
		// 禁止把目录粘贴到它自己的子孙目录里，否则会递归复制自身。
		if isWithinFSPath(src, destDir) {
			return result, errPasteIntoSelf
		}
		base := baseFSPath(src)
		dst := joinFSPath(destDir, base)
		existing, statErr := statExistsFS(ctx, destFS, dst)
		if statErr != nil {
			return result, statErr
		}
		same := existing && sameFSPath(src, dst)
		choice := ConflictSkip
		if existing {
			needRename := same && !cut
			switch {
			case needRename:
				choice = ConflictRename
			case same:
				choice = ConflictSkip
			case policy != nil:
				choice = *policy
			case ask != nil:
				var askErr error
				var applyAll bool
				choice, applyAll, askErr = ask(base)
				if askErr != nil {
					return result, askErr
				}
				if applyAll {
					selected := choice
					policy = &selected
				}
			}
			if choice == ConflictSkip {
				result.Skipped++
				continue
			}
			if choice == ConflictRename {
				renamed, renameErr := uniqueDestForSourceFS(ctx, destFS, srcFS, destDir, src, base)
				if renameErr != nil {
					return result, renameErr
				}
				dst = renamed
				existing = false
			}
		}
		hook := func(deltaBytes, deltaItems int64, item string) {
			progress.DoneBytes += deltaBytes
			progress.DoneItems += deltaItems
			emit(item)
		}
		// 剪切快路径：仅同一方案内尝试 rename（跨类型 OS↔SAF 必须复制+删除，
		// 否则 os.Rename 会拿到 saf:/ 虚拟路径）。本地 EXDEV 由调用方降级。
		if cut && !existing && srcFS.Scheme() == destFS.Scheme() {
			renameErr := renameViaFS(ctx, srcFS, src, dst)
			if renameErr == nil {
				result.Copied++
				progress.DoneBytes += sizes[i].bytes
				progress.DoneItems += sizes[i].items
				emit(src)
				continue
			}
			if !errors.Is(renameErr, syscall.EXDEV) && !errors.Is(renameErr, errRenameUnsupported) {
				return result, renameErr
			}
		}
		bothOS := srcFS.Scheme() == vfs.SchemeOS && destFS.Scheme() == vfs.SchemeOS
		var copyErr error
		if bothOS {
			copyErr = copyAndPlaceOS(ctx, src, dst, existing, hook)
		} else {
			copyErr = copyAndPlaceFS(ctx, srcFS, destFS, src, dst, destDir, existing, hook)
		}
		if copyErr != nil {
			return result, copyErr
		}
		if cut {
			if srcFS.Scheme() == vfs.SchemeOS {
				if removeErr := removeAllPath(src); removeErr != nil {
					result.Copied++
					return result, fmt.Errorf("%w：%v", errSourceRemoveFailed, removeErr)
				}
			} else if removeErr := srcFS.Remove(ctx, src, true); removeErr != nil {
				result.Copied++
				return result, fmt.Errorf("%w：%v", errSourceRemoveFailed, removeErr)
			}
		}
		result.Copied++
	}
	return result, nil
}

// itoa 是内部使用的小整数格式化。
func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := make([]byte, 0, 8)
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

// RemovePath 是本地 OSFS 上的删除（保留给既有调用方/测试）。
func RemovePath(ctx context.Context, path string) error {
	return RemovePathFS(ctx, osFSDefault(), path, nil)
}

// RemovePathWithProgress 是本地 OSFS 上的删除（保留给既有调用方/测试）。
func RemovePathWithProgress(ctx context.Context, path string, report func(done int64, item string)) error {
	return RemovePathFS(ctx, osFSDefault(), path, report)
}

// RemovePathFS 递归删除 path；ctx 取消时返回 context.Canceled。
//
// 计数口径与 countEntriesFS 一致：目录目标不计目录自身，只计其下条目；
// 文件/符号链接目标计 1。
func RemovePathFS(ctx context.Context, fsys vfs.FS, path string, report func(done int64, item string)) error {
	if fsys == nil {
		return errSAFUnavailable
	}
	counter := &removeCounter{report: report}
	err := removePathEntriesFS(ctx, fsys, path, counter, true)
	if report != nil && counter.done > 0 {
		report(counter.done, path)
	}
	return err
}

// removeCounter 汇总删除进度并按 100ms 节流回调。
type removeCounter struct {
	done   int64
	last   time.Time
	report func(done int64, item string)
}

// add 记录删除一个条目并视情况回调。
func (c *removeCounter) add(path string) {
	c.done++
	if c.report == nil {
		return
	}
	if time.Since(c.last) < scanReportInterval {
		return
	}
	c.last = time.Now()
	c.report(c.done, path)
}

// removePathEntriesFS 是删除的递归实现；isRoot 表示当前路径是本次删除的根。
func removePathEntriesFS(ctx context.Context, fsys vfs.FS, path string, counter *removeCounter, isRoot bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := fsys.Stat(ctx, path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.Dir {
		entries, listErr := fsys.List(ctx, path)
		if listErr != nil {
			return listErr
		}
		for _, entry := range entries {
			if err := removePathEntriesFS(ctx, fsys, joinFSPath(path, entry.Name), counter, false); err != nil {
				return err
			}
		}
		if err := fsys.Remove(ctx, path, false); err != nil {
			return err
		}
		if !isRoot {
			counter.add(path)
		}
		return nil
	}
	if err := fsys.Remove(ctx, path, false); err != nil {
		return err
	}
	counter.add(path)
	return nil
}

// CreateEntry 是本地 OSFS 上的新建（保留给既有调用方/测试）。
func CreateEntry(dir, name string, isDir bool) error {
	return CreateEntryFS(context.Background(), osFSDefault(), dir, name, isDir)
}

// CreateEntryFS 在 dir 下创建文件或目录；同名已存在时返回 errNameConflict。
func CreateEntryFS(ctx context.Context, fsys vfs.FS, dir, name string, isDir bool) error {
	cleanName, err := ParseName(name)
	if err != nil {
		return err
	}
	path := joinFSPath(dir, cleanName)
	exists, statErr := statExistsFS(ctx, fsys, path)
	if statErr != nil {
		return statErr
	}
	if exists {
		return errNameConflict
	}
	if isDir {
		return fsys.Mkdir(ctx, path)
	}
	writer, err := fsys.Create(ctx, path)
	if err != nil {
		return err
	}
	return writer.Close()
}

// RenameEntry 是本地 OSFS 上的重命名（保留给既有调用方/测试）。
func RenameEntry(oldPath, newName string) (string, error) {
	return RenameEntryFS(context.Background(), osFSDefault(), oldPath, newName)
}

// RenameEntryFS 把 oldPath 重命名为同目录下的 newName，返回新路径。
//
// 仅本地文件系统支持（vfs.FS 无 rename 原语；SAF 按 FM-18 灰显）；
// 同名已存在时返回 errNameConflict，绝不覆盖（FD-05）。
func RenameEntryFS(ctx context.Context, fsys vfs.FS, oldPath, newName string) (string, error) {
	cleanName, err := ParseName(newName)
	if err != nil {
		return "", err
	}
	if fsys == nil || fsys.Scheme() != vfs.SchemeOS {
		return "", errRenameUnsupported
	}
	newPath := joinFSPath(parentFSPath(oldPath), cleanName)
	if sameFSPath(oldPath, newPath) {
		return newPath, nil
	}
	if _, err := lstatPath(newPath); err == nil {
		return "", errNameConflict
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	// 缩小 TOCTOU 窗口：rename(2) 会静默替换已存在的目标文件，因此提交前
	// 再检查一次。
	if _, err := lstatPath(newPath); err == nil {
		return "", errNameConflict
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if err := renamePath(oldPath, newPath); err != nil {
		return "", err
	}
	return newPath, nil
}
