// backup.go 实现换源备份、全局保留 5 份轮转与回滚
// （docs/SPEC.md MR-05 / MR-06 / MR-07，M3 提示词第 4 节）。
//
// 回滚安全（P2）：
//   - 回滚前先把「选中的那份备份」整体快照到临时目录：回滚前的再备份会触发轮转，
//     5 份时轮转可能把正在回滚的最旧一份删掉，快照后不再依赖原目录；
//   - 恢复内容先全部落到临时文件/临时目录，再统一 rename 落地；失败时按撤销栈
//     把已替换/删除的路径还原，不留下半恢复状态。
package mirror

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	// backupKeep 是备份保留份数（SPEC MR-06）。
	backupKeep = 5
	// backupMetaFile 是每份备份内的元数据文件名。
	backupMetaFile = "meta.json"
	// backupDirPerm 是备份目录权限（仅当前用户可读）。
	backupDirPerm = 0o700
	// backupStagingPrefix 是回滚时临时暂存/隔离文件的前缀。
	backupStagingPrefix = ".trux-restore-"
)

// backupMode 记录备份的恢复方式。
type backupMode string

const (
	backupModeApt   backupMode = "apt"
	backupModeFile  backupMode = "file"
	backupModeGoEnv backupMode = "goenv"
)

// backupEntry 记录单个被备份路径的存储位置。
type backupEntry struct {
	Path    string `json:"path"`
	Stored  string `json:"stored,omitempty"`
	Existed bool   `json:"existed"`
	IsDir   bool   `json:"isDir"`
}

// backupMeta 是备份目录里的元数据（恢复依据）。
type backupMeta struct {
	TargetID     string        `json:"target"`
	Mode         backupMode    `json:"mode"`
	Created      time.Time     `json:"created"`
	Entries      []backupEntry `json:"entries,omitempty"`
	GoProxy      string        `json:"goproxy,omitempty"`
	GoProxyKnown bool          `json:"goproxyKnown,omitempty"`
}

// Backup 是备份列表里的一项。
type Backup struct {
	Dir      string
	Time     time.Time
	TargetID string
}

// mirrorStateDir 返回备份根目录 ~/.local/state/trux-toolbox/backup/mirror（SPEC MR-05）。
// 无法定位主目录时明确报错：回退 /tmp 会让备份不在 MR-05 规定的位置。
func mirrorStateDir(opts Options) (string, error) {
	o := opts.withDefaults()
	if o.HomeDir == "" {
		return "", errors.New(errMsgNoHomeDir)
	}
	return filepath.Join(o.HomeDir, ".local", "state", "trux-toolbox", "backup", "mirror"), nil
}

// validateTargetPaths 拒绝带未展开 $PREFIX / ~ 的路径，避免写到字面量目录。
func validateTargetPaths(target Target) error {
	if target.Kind == KindGoEnv {
		return nil
	}
	for _, path := range target.configPaths() {
		if path == "" {
			continue
		}
		if strings.Contains(path, "$PREFIX") || strings.Contains(path, "${PREFIX}") {
			return fmt.Errorf(errMsgPrefixUnset, path)
		}
		if path == "~" || strings.HasPrefix(path, "~/") {
			return fmt.Errorf(errMsgHomeUnset, path)
		}
	}
	return nil
}

// CreateBackup 备份目标的整份配置（整文件/整目录，不存 diff），然后轮转到最近 5 份。
// 轮转失败的 warning 由内部 createBackup 提供给 Apply/Restore；此对外封装仅供兼容。
func CreateBackup(ctx context.Context, target Target, opts Options) (string, error) {
	dir, _, err := createBackup(ctx, target, opts)
	return dir, err
}

// createBackup 是 CreateBackup 的实现，额外返回轮转等非致命 warning。
func createBackup(ctx context.Context, target Target, opts Options) (string, []string, error) {
	o := opts.withDefaults()
	if err := validateTargetPaths(target); err != nil {
		return "", nil, err
	}
	root, err := mirrorStateDir(o)
	if err != nil {
		return "", nil, err
	}
	if err := os.MkdirAll(root, backupDirPerm); err != nil {
		return "", nil, fmt.Errorf(errMsgBackupDirFormat, err)
	}
	now := o.Now()
	dir := uniqueBackupDir(root, now.Format("20060102-150405")+"_"+target.ID)
	if err := os.MkdirAll(dir, backupDirPerm); err != nil {
		return "", nil, fmt.Errorf(errMsgBackupDirFormat, err)
	}
	meta, err := buildBackupMeta(ctx, dir, target, o)
	if err != nil {
		_ = os.RemoveAll(dir)
		return "", nil, err
	}
	meta.Created = now
	if err := writeBackupMeta(dir, meta); err != nil {
		_ = os.RemoveAll(dir)
		return "", nil, err
	}
	// 轮转失败不阻断写入：最坏只是多留几份备份（不影响数据安全），但必须上报。
	warnings := make([]string, 0, 1)
	if err := RotateBackups(ctx, o); err != nil {
		warnings = append(warnings, fmt.Sprintf(warningRotateFormat, err))
	}
	return dir, warnings, nil
}

// buildBackupMeta 按目标类型复制配置并生成元数据。
func buildBackupMeta(ctx context.Context, dir string, target Target, opts Options) (backupMeta, error) {
	meta := backupMeta{TargetID: target.ID}
	switch target.Kind {
	case KindGoEnv:
		meta.Mode = backupModeGoEnv
		value, err := readGoProxy(ctx, opts)
		if err != nil {
			return meta, err
		}
		meta.GoProxy = value
		meta.GoProxyKnown = true
	case KindAptSources:
		meta.Mode = backupModeApt
		entries, err := copyBackupPaths(ctx, dir, target.configPaths())
		if err != nil {
			return meta, err
		}
		meta.Entries = entries
	default:
		meta.Mode = backupModeFile
		entries, err := copyBackupPaths(ctx, dir, target.configPaths())
		if err != nil {
			return meta, err
		}
		meta.Entries = entries
	}
	return meta, nil
}

// copyBackupPaths 复制路径到备份目录；不存在的路径也记录一条 Existed=false，供回滚删除。
func copyBackupPaths(ctx context.Context, dir string, paths []string) ([]backupEntry, error) {
	entries := make([]backupEntry, 0, len(paths))
	for i, path := range paths {
		if path == "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		info, err := os.Stat(path)
		entry := backupEntry{Path: path}
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				entries = append(entries, entry)
				continue
			}
			return nil, fmt.Errorf(errMsgBackupCopyFormat, path, err)
		}
		entry.Existed = true
		entry.IsDir = info.IsDir()
		entry.Stored = fmt.Sprintf("%d_%s", i, filepath.Base(path))
		destination := filepath.Join(dir, entry.Stored)
		if entry.IsDir {
			if err := copyTree(ctx, path, destination); err != nil {
				return nil, fmt.Errorf(errMsgBackupCopyFormat, path, err)
			}
		} else if err := copyFile(ctx, path, destination); err != nil {
			return nil, fmt.Errorf(errMsgBackupCopyFormat, path, err)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// writeBackupMeta 原子写入 meta.json（临时文件 + rename），避免崩溃留下半截元数据。
func writeBackupMeta(dir string, meta backupMeta) error {
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf(errMsgBackupMetaFormat, err)
	}
	data = append(data, '\n')
	path := filepath.Join(dir, backupMetaFile)
	if err := writeFileAtomic(path, data); err != nil {
		return fmt.Errorf(errMsgBackupMetaFormat, err)
	}
	return nil
}

// readBackupMeta 读取备份元数据。
func readBackupMeta(dir string) (backupMeta, error) {
	data, err := os.ReadFile(filepath.Join(dir, backupMetaFile))
	if err != nil {
		return backupMeta{}, err
	}
	var meta backupMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return backupMeta{}, err
	}
	return meta, nil
}

// uniqueBackupDir 在同一秒内多次备份时追加序号，避免覆盖。
func uniqueBackupDir(root, name string) string {
	candidate := filepath.Join(root, name)
	for i := 2; ; i++ {
		if _, err := os.Stat(candidate); errors.Is(err, fs.ErrNotExist) {
			return candidate
		}
		candidate = filepath.Join(root, fmt.Sprintf("%s_%d", name, i))
	}
}

// RotateBackups 只保留最近 5 份备份，按目录名（时间戳前缀）淘汰最旧（SPEC MR-06）。
func RotateBackups(ctx context.Context, opts Options) error {
	root, err := mirrorStateDir(opts)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	if len(names) <= backupKeep {
		return nil
	}
	for _, name := range names[:len(names)-backupKeep] {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := os.RemoveAll(filepath.Join(root, name)); err != nil {
			return err
		}
	}
	return nil
}

// ListBackups 按时间倒序列出全部备份（最新在前，SPEC MR-07 界面）。
func ListBackups(ctx context.Context, opts Options) ([]Backup, error) {
	root, err := mirrorStateDir(opts)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	backups := make([]Backup, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dir := filepath.Join(root, entry.Name())
		meta, metaErr := readBackupMeta(dir)
		if metaErr != nil {
			continue // 不完整的备份目录不展示
		}
		backups = append(backups, Backup{Dir: dir, Time: meta.Created, TargetID: meta.TargetID})
	}
	sort.Slice(backups, func(i, j int) bool {
		if backups[i].Time.Equal(backups[j].Time) {
			return backups[i].Dir > backups[j].Dir
		}
		return backups[i].Time.After(backups[j].Time)
	})
	return backups, nil
}

// restoreAction 是单个备份项在恢复时的动作。
type restoreAction int

const (
	// restoreDelete 表示备份时该路径不存在，恢复时应删除当前路径。
	restoreDelete restoreAction = iota
	// restoreReplaceFile 表示用备份文件替换当前文件。
	restoreReplaceFile
	// restoreReplaceDir 表示用备份目录替换当前目录。
	restoreReplaceDir
)

// restorePlanEntry 是准备阶段生成的一个恢复动作。
type restorePlanEntry struct {
	entry  backupEntry
	action restoreAction
	staged string // 已落盘的临时文件/临时目录（提交阶段 rename 到目标）
	target string // 实际提交路径（符号链接配置解析到真实目标，保留链接）
}

// Restore 回滚一份备份；回滚前先对当前状态再备份一次（SPEC MR-07）。
func Restore(ctx context.Context, backup Backup, opts Options) (WriteReport, error) {
	o := opts.withDefaults()
	report := WriteReport{Rollback: true}
	meta, err := readBackupMeta(backup.Dir)
	if err != nil {
		return report, fmt.Errorf(errMsgRestoreFormat, backup.Dir, err)
	}

	// 1) 快照选中的备份：回滚前的再备份会触发轮转，5 份时可能删掉正在回滚的最旧一份。
	snapshot, err := os.MkdirTemp("", "trux-mirror-restore-")
	if err != nil {
		return report, fmt.Errorf(errMsgRestoreFormat, backup.Dir, err)
	}
	defer os.RemoveAll(snapshot)
	if err := copyTree(ctx, backup.Dir, snapshot); err != nil {
		return report, fmt.Errorf(errMsgRestoreFormat, backup.Dir, err)
	}

	// 2) 回滚前再备份一次当前状态；轮转失败以 warning 上报，不阻断回滚。
	target := targetFromMeta(meta)
	newDir, warnings, backupErr := createBackup(ctx, target, o)
	report.Warnings = append(report.Warnings, warnings...)
	if backupErr != nil {
		return report, fmt.Errorf(errMsgRollbackBackup, backupErr)
	}
	report.BackupDir = newDir

	if meta.Mode == backupModeGoEnv {
		if !meta.GoProxyKnown {
			return report, errors.New(errMsgNoGoProxyBackup)
		}
		if err := writeGoProxy(ctx, o, meta.GoProxy); err != nil {
			return report, err
		}
		report.Files = append(report.Files, "GOPROXY")
		return report, nil
	}

	plans, err := prepareRestore(ctx, snapshot, meta.Entries)
	if err != nil {
		return report, err
	}
	written, commitErr := commitRestore(ctx, plans)
	report.Files = append(report.Files, written...)
	if commitErr != nil {
		return report, commitErr
	}
	return report, nil
}

// prepareRestore 把所有恢复内容先落到目标同目录的临时文件/临时目录（不改动原文件）。
func prepareRestore(ctx context.Context, snapshot string, entries []backupEntry) ([]restorePlanEntry, error) {
	plans := make([]restorePlanEntry, 0, len(entries))
	cleanup := func() {
		for _, plan := range plans {
			if plan.staged != "" {
				_ = os.RemoveAll(plan.staged)
			}
		}
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			cleanup()
			return nil, err
		}
		if entry.Path == "" {
			continue
		}
		plan := restorePlanEntry{entry: entry}
		if !entry.Existed {
			plan.action = restoreDelete
			plans = append(plans, plan)
			continue
		}
		stored := filepath.Join(snapshot, entry.Stored)
		// 当前配置若是符号链接，恢复内容写到其真实目标，保留链接本身（dotfiles 场景）。
		target, resolveErr := resolveWriteTarget(entry.Path)
		if resolveErr != nil {
			cleanup()
			return nil, fmt.Errorf(errMsgRestoreFormat, entry.Path, resolveErr)
		}
		plan.target = target
		parent := filepath.Dir(target)
		if err := os.MkdirAll(parent, 0o755); err != nil {
			cleanup()
			return nil, fmt.Errorf(errMsgRestoreFormat, entry.Path, err)
		}
		if entry.IsDir {
			temp, tempErr := os.MkdirTemp(parent, backupStagingPrefix+"*")
			if tempErr != nil {
				cleanup()
				return nil, fmt.Errorf(errMsgRestoreFormat, entry.Path, tempErr)
			}
			if err := copyTree(ctx, stored, temp); err != nil {
				_ = os.RemoveAll(temp)
				cleanup()
				return nil, fmt.Errorf(errMsgRestoreFormat, entry.Path, err)
			}
			plan.action = restoreReplaceDir
			plan.staged = temp
		} else {
			temp, tempErr := stageRestoreFile(ctx, stored, parent)
			if tempErr != nil {
				cleanup()
				return nil, fmt.Errorf(errMsgRestoreFormat, entry.Path, tempErr)
			}
			plan.action = restoreReplaceFile
			plan.staged = temp
		}
		plans = append(plans, plan)
	}
	return plans, nil
}

// stageRestoreFile 把备份文件复制到目标同目录的临时文件，返回临时文件路径。
func stageRestoreFile(ctx context.Context, source, parent string) (string, error) {
	info, err := os.Stat(source)
	if err != nil {
		return "", err
	}
	input, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer input.Close()
	temp, err := os.CreateTemp(parent, backupStagingPrefix+"*")
	if err != nil {
		return "", err
	}
	tempName := temp.Name()
	remove := func() {
		_ = temp.Close()
		_ = os.Remove(tempName)
	}
	if _, err := io.Copy(temp, input); err != nil {
		remove()
		return "", err
	}
	if err := temp.Chmod(info.Mode().Perm()); err != nil {
		remove()
		return "", err
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempName)
		return "", err
	}
	if err := ctx.Err(); err != nil {
		_ = os.Remove(tempName)
		return "", err
	}
	return tempName, nil
}

// quarantinedPath 为即将被替换/删除的原路径生成一个同目录唯一隔离名。
func quarantinedPath(path string) string {
	base := path + ".trux-old"
	candidate := base
	for i := 2; ; i++ {
		if _, err := os.Lstat(candidate); errors.Is(err, fs.ErrNotExist) {
			return candidate
		}
		candidate = fmt.Sprintf("%s-%d", base, i)
	}
}

// commitRestore 提交恢复：逐个把暂存内容 rename 到位；失败按撤销栈还原，不留半恢复。
func commitRestore(ctx context.Context, plans []restorePlanEntry) ([]string, error) {
	written := make([]string, 0, len(plans))
	quarantines := make([]string, 0, len(plans))
	undos := make([]func(), 0, len(plans))
	rollback := func() {
		for i := len(undos) - 1; i >= 0; i-- {
			undos[i]()
		}
		for _, plan := range plans {
			if plan.staged != "" {
				_ = os.RemoveAll(plan.staged)
			}
		}
		for _, quarantine := range quarantines {
			_ = os.RemoveAll(quarantine)
		}
	}

	for _, plan := range plans {
		if err := ctx.Err(); err != nil {
			rollback()
			return written, err
		}
		commitPath := plan.target
		if plan.action == restoreDelete {
			commitPath = plan.entry.Path
		}
		quarantine := ""
		if _, err := os.Lstat(commitPath); err == nil {
			quarantine = quarantinedPath(commitPath)
			if err := os.Rename(commitPath, quarantine); err != nil {
				rollback()
				return written, fmt.Errorf(errMsgRestoreFormat, plan.entry.Path, err)
			}
			q, p := quarantine, commitPath
			undos = append(undos, func() { _ = os.Rename(q, p) })
			quarantines = append(quarantines, quarantine)
		} else if !errors.Is(err, fs.ErrNotExist) {
			rollback()
			return written, fmt.Errorf(errMsgRestoreFormat, plan.entry.Path, err)
		}

		switch plan.action {
		case restoreDelete:
			if quarantine == "" {
				continue // 当前本就不存在，无需删除
			}
			written = append(written, plan.entry.Path)
		case restoreReplaceFile, restoreReplaceDir:
			if err := os.Rename(plan.staged, commitPath); err != nil {
				if quarantine != "" {
					_ = os.Rename(quarantine, commitPath)
					undos = undos[:len(undos)-1]
					quarantines = quarantines[:len(quarantines)-1]
				}
				rollback()
				return written, fmt.Errorf(errMsgRestoreFormat, plan.entry.Path, err)
			}
			q, p := quarantine, commitPath
			undos = append(undos, func() {
				_ = os.RemoveAll(p)
				if q != "" {
					_ = os.Rename(q, p)
				}
			})
			written = append(written, plan.entry.Path)
		}
	}

	for _, quarantine := range quarantines {
		_ = os.RemoveAll(quarantine)
	}
	return written, nil
}

// targetFromMeta 从备份元数据重建目标，供「回滚前再备份」使用。
func targetFromMeta(meta backupMeta) Target {
	target := Target{ID: meta.TargetID}
	switch meta.Mode {
	case backupModeApt:
		target.Kind = KindAptSources
		if len(meta.Entries) > 0 {
			target.ConfigPath = meta.Entries[0].Path
		}
		if len(meta.Entries) > 1 {
			target.ConfigDir = meta.Entries[1].Path
		}
	case backupModeGoEnv:
		target.Kind = KindGoEnv
	default:
		target.Kind = KindKeyValue
		if len(meta.Entries) > 0 {
			target.ConfigPath = meta.Entries[0].Path
		}
	}
	return target
}

// copyFile 复制单个文件，保留权限位，并在复制过程中响应 ctx 取消。
func copyFile(ctx context.Context, source, destination string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(output, input); err != nil {
		_ = output.Close()
		return err
	}
	if err := output.Close(); err != nil {
		return err
	}
	return ctx.Err()
}

// copyTree 递归复制目录，保留目录结构；符号链接按目标内容复制为普通文件。
func copyTree(ctx context.Context, source, destination string) error {
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(destination, relative)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(ctx, path, target)
	})
}
