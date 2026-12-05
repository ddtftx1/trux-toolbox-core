// ops.go 实现文件操作原语：复制、剪切、粘贴、删除、新建、重命名。
//
// 所有长操作都接受 context.Context，在取消时尽快返回 context.Canceled（C-02）。
// 复制「先测量、后复制」，可按字节百分比呈现进度；剪切优先 os.Rename，
// 跨设备（EXDEV）时降级为复制 + 删除源。覆盖粘贴先复制到同目录临时名，
// 提交成功后才替换旧目标；失败/取消时旧目标保持可用。剪切时若源删除失败，
// 保留已完成的目标副本并单独报错，绝不连带删除副本。任何失败或中断只清理
// 本次创建的临时/半成品，不删除用户原有数据。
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

// 可替换的 os 包装：生产路径与 os 包默认实现完全一致，仅测试用于注入
// EXDEV / 删除失败 / 竞态。测试必须串行使用（本包测试没有 t.Parallel）。
var (
	renamePath    = os.Rename
	removeAllPath = os.RemoveAll
	lstatPath     = os.Lstat
)

// errSourceRemoveFailed 表示剪切已把内容复制到目标，但删除源失败。
var errSourceRemoveFailed = errors.New(sourceRemoveFailedMsg)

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

// CopyPath 递归复制 src 到 dst（dst 必须不存在）。失败或中断时只清理
// 本次创建的 dst，不触碰调用方已有的数据。
func CopyPath(ctx context.Context, src, dst string) error {
	return copyPathWithHook(ctx, src, dst, nil)
}

// copyPathWithHook 是 CopyPath 的内部实现，额外接受进度回调。
func copyPathWithHook(ctx context.Context, src, dst string, hook copyProgressFunc) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// 前置条件：dst 必须不存在。预先检查只为给出明确错误；真正的防覆盖
	// 由 copyEntry 内部 O_EXCL / Mkdir / Symlink 的原子创建保证。
	if _, err := lstatPath(dst); err == nil {
		return errNameConflict
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	created, err := copyEntry(ctx, src, dst, hook)
	if err != nil {
		// 只清理本次确实创建出来的 dst；若创建阶段就失败（已存在/无权限），
		// created=false，绝不 RemoveAll 用户已有路径。
		if created {
			_ = removeAllPath(dst)
		}
		return err
	}
	return nil
}

// copyEntry 递归复制单个条目。created 表示 dst 是否由本次调用成功创建，
// 供调用方在失败时判断能否安全清理。
func copyEntry(ctx context.Context, src, dst string, hook copyProgressFunc) (created bool, err error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	info, err := os.Lstat(src)
	if err != nil {
		return false, err
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		target, linkErr := os.Readlink(src)
		if linkErr != nil {
			return false, linkErr
		}
		if err := os.Symlink(target, dst); err != nil {
			return false, err
		}
		reportItem(hook, src)
		return true, nil
	case info.IsDir():
		// 先用最小权限创建目录，等子项复制完成后再恢复源权限；否则源目录
		// 为 0555/0500 时会因为对属主不可写而立刻卡在第一个子项上。
		if err := os.Mkdir(dst, 0o700); err != nil {
			return false, err
		}
		reportItem(hook, src)
		entries, err := os.ReadDir(src)
		if err != nil {
			return true, err
		}
		for _, entry := range entries {
			if _, err := copyEntry(ctx, filepath.Join(src, entry.Name()), filepath.Join(dst, entry.Name()), hook); err != nil {
				return true, err
			}
		}
		if err := os.Chmod(dst, info.Mode().Perm()); err != nil {
			return true, err
		}
		return true, nil
	case info.Mode().IsRegular():
		created, err := copyFile(ctx, src, dst, info, hook)
		if err != nil {
			// 目标文件可能已由本次创建（部分写入后失败），交由调用方清理。
			return created, err
		}
		reportItem(hook, src)
		return true, nil
	default:
		// 设备文件、FIFO、socket 等不复制；界面会说明跳过原因（A-11）。
		return false, errUnsupported
	}
}

// copyFile 复制普通文件，按块检查取消信号并上报字节进度。
// created 表示 dst 是否由本次调用创建（失败时调用方需据此决定能否清理）。
func copyFile(ctx context.Context, src, dst string, info os.FileInfo, hook copyProgressFunc) (bool, error) {
	source, err := os.Open(src)
	if err != nil {
		return false, err
	}
	defer source.Close()
	target, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return false, err
	}
	buf := make([]byte, copyChunkSize)
	for {
		if ctxErr := ctx.Err(); ctxErr != nil {
			target.Close()
			return true, ctxErr
		}
		n, readErr := source.Read(buf)
		if n > 0 {
			if _, writeErr := target.Write(buf[:n]); writeErr != nil {
				target.Close()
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
			target.Close()
			return true, readErr
		}
	}
	if err := target.Close(); err != nil {
		return true, err
	}
	return true, os.Chmod(dst, info.Mode().Perm())
}

// reportItem 上报一个条目写入完成。
func reportItem(hook copyProgressFunc, item string) {
	if hook != nil {
		hook(0, 1, item)
	}
}

// MeasurePath 统计 path 的累计大小与条目数（用于进度总量）。
//
// 权限不足的条目被跳过，不返回错误（FD-02 只要求扫描跳过权限错误）。
func MeasurePath(ctx context.Context, path string) (bytes int64, items int64, err error) {
	return measurePathWithProgress(ctx, path, nil)
}

// measurePathWithProgress 与 MeasurePath 相同，但按 100ms 节流回调已统计量。
//
// 回调会先发一次 (0,0)，让界面立即进入「统计中」状态。
func measurePathWithProgress(ctx context.Context, path string, report func(bytes, items int64)) (int64, int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, 0, err
	}
	info, statErr := lstatPath(path)
	if statErr != nil {
		return 0, 0, statErr
	}
	if !info.IsDir() {
		var bytes int64
		if info.Mode().IsRegular() {
			bytes = info.Size()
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
	walkErr := filepath.WalkDir(path, func(current string, entry fs.DirEntry, walkErr error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if walkErr != nil {
			if entry != nil && entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		items++
		if !entry.IsDir() {
			if entryInfo, infoErr := entry.Info(); infoErr == nil {
				bytes += entryInfo.Size()
			}
		}
		if report != nil && time.Since(last) >= scanReportInterval {
			last = time.Now()
			report(bytes, items)
		}
		return nil
	})
	if ctxErr := ctx.Err(); ctxErr != nil {
		return bytes, items, ctxErr
	}
	if walkErr != nil && !errors.Is(walkErr, fs.SkipDir) {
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
func measureSources(ctx context.Context, sources []string, report func(PasteProgress)) (int64, int64, []sourceSize, error) {
	totalBytes, totalItems := int64(0), int64(0)
	sizes := make([]sourceSize, len(sources))
	for i, src := range sources {
		baseBytes, baseItems := totalBytes, totalItems
		bytes, items, err := measurePathWithProgress(ctx, src, func(scannedBytes, scannedItems int64) {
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

// uniqueTempName 在 dir 下生成一个不冲突的隐藏临时名。
func uniqueTempName(dir, prefix string) (string, error) {
	for i := 0; i < renameAttemptsLimit; i++ {
		candidate := filepath.Join(dir, prefix+itoa(i))
		if _, err := os.Lstat(candidate); errors.Is(err, fs.ErrNotExist) {
			return candidate, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", errNameConflict
}

// moveToBackup 把已存在的 dst 移到同目录隐藏备份名，返回备份路径。
func moveToBackup(dst string) (string, error) {
	backup, err := uniqueTempName(filepath.Dir(dst), backupPrefix)
	if err != nil {
		return "", err
	}
	if err := renamePath(dst, backup); err != nil {
		return "", err
	}
	return backup, nil
}

// commitTemp 把临时副本 tmp 提交为 dst。
//
// existing=false 时直接 rename（同目录内是原子操作）；existing=true 时：
//   - 普通文件之间可以直接 rename 原子替换（失败时旧文件仍在）；
//   - 目录/类型不同则先把旧目标移到同目录备份，提交失败会恢复备份，
//     成功后才删除备份，避免「先删旧目标、复制失败」造成数据丢失。
func commitTemp(tmp, dst string, existing bool) error {
	if !existing {
		// 提交前再次确认目标仍不存在（解析冲突与提交之间可能被外部创建）。
		// 两者之间的残留竞态无法用 rename(2) 完全消除，但这里能拦住绝大多数
		// 情况，避免静默覆盖用户文件（FD-05）。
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
		// 解析冲突期间目标被外部删除了：等同无冲突提交。
		return renamePath(tmp, dst)
	case dstErr != nil:
		return dstErr
	}
	if !tmpInfo.IsDir() && !dstInfo.IsDir() {
		// 文件覆盖：rename 原子替换，失败时旧目标不受影响。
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
	// 新目标已就位，旧目标备份清理失败只留下隐藏备份，不影响正确性。
	_ = removeAllPath(backup)
	return nil
}

// copyAndPlace 把 src 复制到 dst 同目录的临时名，再提交为 dst。
// 复制/提交失败或 ctx 取消时，旧 dst 保持原样（或从备份恢复）。
func copyAndPlace(ctx context.Context, src, dst string, existing bool, hook copyProgressFunc) error {
	tmp, err := uniqueTempName(filepath.Dir(dst), tempCopyPrefix)
	if err != nil {
		return err
	}
	if err := copyPathWithHook(ctx, src, tmp, hook); err != nil {
		_ = removeAllPath(tmp)
		return err
	}
	if err := commitTemp(tmp, dst, existing); err != nil {
		_ = removeAllPath(tmp)
		return err
	}
	return nil
}

// Paste 把 sources 粘贴到 destDir。
//
// cut=true 时优先 os.Rename；跨设备（EXDEV）时降级为复制 + 删除源。
// 同名冲突由 ask 决定；ask 为 nil 时一律跳过。覆盖粘贴会先复制到临时名，
// 旧目标仅在提交成功后消失；失败/取消不会丢旧目标。返回的错误可能是
// context.Canceled（用户中断）、具体 I/O 错误，或 errSourceRemoveFailed
// （已复制到目标但源删除失败，目标副本会保留）。
func Paste(ctx context.Context, sources []string, destDir string, cut bool, report func(PasteProgress), ask ConflictFunc) (PasteResult, error) {
	var result PasteResult
	if err := ctx.Err(); err != nil {
		return result, err
	}
	totalBytes, totalItems, sizes, err := measureSources(ctx, sources, report)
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
		// 禁止把目录粘贴到它自己的子孙目录里，否则会递归复制自身。
		if isWithin(src, destDir) {
			return result, errPasteIntoSelf
		}
		base := filepath.Base(src)
		dst := filepath.Join(destDir, base)
		existing := false
		if _, statErr := os.Lstat(dst); statErr == nil {
			existing = true
		} else if !errors.Is(statErr, fs.ErrNotExist) {
			return result, statErr
		}
		same := existing && samePath(src, dst)
		choice := ConflictSkip
		if existing {
			needRename := same && !cut
			switch {
			case needRename:
				// 同一目录内复制粘贴：只能改名，否则会覆盖源本身。
				choice = ConflictRename
			case same:
				// 同一目录内剪切粘贴：没有实际动作。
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
				renamed, renameErr := uniqueDestForSource(destDir, src, base)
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
		// 剪切快路径：目标不存在时优先同设备 rename。
		if cut && !existing {
			if renameErr := renamePath(src, dst); renameErr == nil {
				result.Copied++
				progress.DoneBytes += sizes[i].bytes
				progress.DoneItems += sizes[i].items
				emit(src)
				continue
			} else if !errors.Is(renameErr, syscall.EXDEV) {
				return result, renameErr
			}
			// EXDEV：继续走「临时名复制 + 提交」，源在复制成功后才删除。
		}
		if copyErr := copyAndPlace(ctx, src, dst, existing, hook); copyErr != nil {
			return result, copyErr
		}
		if cut {
			if removeErr := removeAllPath(src); removeErr != nil {
				// 目标副本已完整保留；绝不因源删除失败而删除副本。
				result.Copied++
				return result, fmt.Errorf("%w：%v", errSourceRemoveFailed, removeErr)
			}
		}
		result.Copied++
	}
	return result, nil
}

// uniqueDestForSource 在 dir 下为源条目生成不冲突的新名字。
//
// 目录名不拆扩展名（如 "v1.2" 保持整体），文件把序号插在扩展名前。
func uniqueDestForSource(dir, src, base string) (string, error) {
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if info, err := os.Lstat(src); err == nil && info.IsDir() {
		ext = ""
		stem = base
	}
	for i := 1; i < renameAttemptsLimit; i++ {
		candidate := filepath.Join(dir, stem+" ("+itoa(i)+")"+ext)
		if _, err := os.Lstat(candidate); errors.Is(err, fs.ErrNotExist) {
			return candidate, nil
		}
	}
	return "", errNameConflict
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

// isWithin 判断 child 是否等于 parent 或位于 parent 的子孙目录中。
func isWithin(parent, child string) bool {
	parentAbs, err := filepath.Abs(parent)
	if err != nil {
		return false
	}
	childAbs, err := filepath.Abs(child)
	if err != nil {
		return false
	}
	parentAbs, childAbs = filepath.Clean(parentAbs), filepath.Clean(childAbs)
	if parentAbs == childAbs {
		return true
	}
	rel, err := filepath.Rel(parentAbs, childAbs)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// samePath 判断两个路径是否指向同一个目录项（按规范化绝对路径比较）。
func samePath(left, right string) bool {
	leftAbs, leftErr := filepath.Abs(left)
	rightAbs, rightErr := filepath.Abs(right)
	if leftErr != nil || rightErr != nil {
		return left == right
	}
	return filepath.Clean(leftAbs) == filepath.Clean(rightAbs)
}

// RemovePath 递归删除 path；ctx 取消时返回 context.Canceled。
func RemovePath(ctx context.Context, path string) error {
	return RemovePathWithProgress(ctx, path, nil)
}

// RemovePathWithProgress 与 RemovePath 相同，但按 100ms 节流回调已删除条目数。
// 计数口径与 CountEntries 一致：目录目标不计目录自身，只计其下条目；
// 文件/符号链接目标计 1。
func RemovePathWithProgress(ctx context.Context, path string, report func(done int64, item string)) error {
	counter := &removeCounter{report: report}
	err := removePathEntries(ctx, path, counter, true)
	// 无论成功与否都补发一次最终计数：100ms 节流会把最后几次增量吞掉，
	// 界面上的「已删除 N/M」必须与实际一致。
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

// removePathEntries 是删除的递归实现。isRoot 表示当前路径是本次删除的根：
// 目录根不计入条目数（与 CountEntries 对齐），文件根仍计 1。
func removePathEntries(ctx context.Context, path string, counter *removeCounter, isRoot bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	if info.IsDir() {
		entries, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if err := removePathEntries(ctx, filepath.Join(path, entry.Name()), counter, false); err != nil {
				return err
			}
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		if !isRoot {
			counter.add(path)
		}
		return nil
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	counter.add(path)
	return nil
}

// CreateEntry 在 dir 下创建文件或目录；同名已存在时返回 errNameConflict。
func CreateEntry(dir, name string, isDir bool) error {
	cleanName, err := ParseName(name)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, cleanName)
	if _, err := os.Lstat(path); err == nil {
		return errNameConflict
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if isDir {
		// Mkdir 本身是原子的：并发创建同名目录会返回 EEXIST，不会覆盖。
		return os.Mkdir(path, 0o755)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	return file.Close()
}

// RenameEntry 把 oldPath 重命名为同目录下的 newName，返回新路径。
//
// 同名已存在时返回 errNameConflict，绝不覆盖（FD-05）。
func RenameEntry(oldPath, newName string) (string, error) {
	cleanName, err := ParseName(newName)
	if err != nil {
		return "", err
	}
	newPath := filepath.Join(filepath.Dir(oldPath), cleanName)
	if samePath(oldPath, newPath) {
		return newPath, nil
	}
	if _, err := lstatPath(newPath); err == nil {
		return "", errNameConflict
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	// 缩小 TOCTOU 窗口：rename(2) 会静默替换已存在的目标文件，因此提交前
	// 再检查一次。两次 Lstat 与 rename 之间仍存在极窄的残留竞态（白名单
	// 内没有 renameat2(RENAME_NOREPLACE)，无法做到完全原子）；当前实现保证
	// 普通使用下冲突会被拦下并返回 errNameConflict。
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
