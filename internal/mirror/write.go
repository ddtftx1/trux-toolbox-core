// write.go 实现「备份 → 改写 → 汇报」的写入流程（docs/SPEC.md MR-05 / MR-09 / MR-10）。
//
// 写入分两阶段：先读取并计算全部目标文件的新内容（准备阶段，失败不改动任何文件），
// 再统一写临时文件并 rename 落地（提交阶段）。这样大多失败都发生在准备阶段，
// 不会留下半新半旧的配置文件；提交阶段失败时把已落地文件写入报告，便于用户回滚。
package mirror

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// WriteReport 是一次写入/回滚的结果。
type WriteReport struct {
	BackupDir string
	Files     []string
	Warnings  []string
	Rollback  bool
}

// Apply 把 target 切换到 mirror：先备份，再按 Kind 改写配置。
// 成功后只报告「需执行 pkg update 生效」，不自动执行（SPEC MR-10）。
func Apply(ctx context.Context, target Target, mirror Mirror, opts Options) (WriteReport, error) {
	o := opts.withDefaults()
	report := WriteReport{}
	backupDir, warnings, err := createBackup(ctx, target, o)
	report.Warnings = append(report.Warnings, warnings...)
	if err != nil {
		return report, err
	}
	report.BackupDir = backupDir
	switch target.Kind {
	case KindAptSources:
		return applyApt(ctx, target, mirror, report)
	case KindKeyValue:
		return applyKeyValue(ctx, target, mirror, report)
	case KindGoEnv:
		if err := writeGoProxy(ctx, o, mirror.BaseURL+",direct"); err != nil {
			return report, err
		}
		report.Files = append(report.Files, "GOPROXY")
		return report, nil
	default:
		return report, errors.New(errMsgNoConfigPath)
	}
}

// collectAptFiles 收集 sources.list 与 sources.list.d/*.list；.sources 只提示不处理（A-11）。
func collectAptFiles(target Target, report *WriteReport) ([]string, error) {
	files := make([]string, 0, 2)
	if pathExists(target.ConfigPath) {
		files = append(files, target.ConfigPath)
	}
	if target.ConfigDir == "" {
		return files, nil
	}
	entries, err := os.ReadDir(target.ConfigDir)
	switch {
	case err == nil:
		listFiles := make([]string, 0, len(entries))
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			path := filepath.Join(target.ConfigDir, entry.Name())
			switch {
			case strings.HasSuffix(entry.Name(), ".list"):
				listFiles = append(listFiles, path)
			case strings.HasSuffix(entry.Name(), ".sources"):
				report.Warnings = append(report.Warnings, fmt.Sprintf(warningSourcesFormat, path))
			}
		}
		sort.Strings(listFiles)
		files = append(files, listFiles...)
		return files, nil
	case errors.Is(err, fs.ErrNotExist):
		// sources.list.d 不存在属正常情况。
		return files, nil
	default:
		return nil, fmt.Errorf(errMsgReadFormat, target.ConfigDir, err)
	}
}

// applyApt 改写 sources.list 与 sources.list.d/*.list；.sources 只提示不处理（A-11）。
// 只改写能识别为 Termux 仓库的行；其余源行原样保留并逐文件 warning，避免写坏第三方源。
func applyApt(ctx context.Context, target Target, mirror Mirror, report WriteReport) (WriteReport, error) {
	files, err := collectAptFiles(target, &report)
	if err != nil {
		return report, err
	}
	if len(files) == 0 {
		message := errMsgNoAptRewritten
		if len(report.Warnings) > 0 {
			message += colonSeparator + strings.Join(report.Warnings, listSeparator)
		}
		return report, errors.New(message)
	}

	pending := make([]stagedWrite, 0, len(files))
	changedTotal, matchedTotal := 0, 0
	for _, path := range files {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return report, fmt.Errorf(errMsgReadFormat, path, readErr)
		}
		rewritten := rewriteAptContent(string(data), mirror)
		if rewritten.Skipped > 0 {
			report.Warnings = append(report.Warnings,
				fmt.Sprintf(warningSkippedAptFormat, path, rewritten.Skipped))
		}
		matchedTotal += rewritten.Matched
		if rewritten.Changed == 0 {
			switch {
			case rewritten.Matched > 0:
				report.Warnings = append(report.Warnings,
					fmt.Sprintf(warningAlreadyMirrorFormat, path))
			case rewritten.Skipped == 0:
				report.Warnings = append(report.Warnings,
					fmt.Sprintf(warningNoAptEntryFormat, path))
			}
			continue
		}
		pending = append(pending, stagedWrite{Path: path, Data: []byte(rewritten.Content)})
		changedTotal += rewritten.Changed
	}
	if changedTotal == 0 {
		if matchedTotal > 0 {
			return report, nil
		}
		message := errMsgNoAptRewritten
		if len(report.Warnings) > 0 {
			message += colonSeparator + strings.Join(report.Warnings, listSeparator)
		}
		return report, errors.New(message)
	}

	written, writeErr := writeFilesAtomic(ctx, pending)
	report.Files = append(report.Files, written...)
	if writeErr != nil {
		return report, writeErr
	}
	return report, nil
}

// applyKeyValue 改写键值型配置；配置文件不存在时新建，并在报告里说明（A-11）。
func applyKeyValue(ctx context.Context, target Target, mirror Mirror, report WriteReport) (WriteReport, error) {
	path := target.ConfigPath
	if path == "" {
		return report, errors.New(errMsgNoConfigPath)
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}
	content := ""
	if data, err := os.ReadFile(path); err == nil {
		content = string(data)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return report, fmt.Errorf(errMsgReadFormat, path, err)
	} else {
		report.Warnings = append(report.Warnings,
			fmt.Sprintf(warningNoConfigFileFormat, path))
	}
	updated, ok := rewriteForTarget(target, mirror, content)
	if !ok {
		return report, fmt.Errorf(errMsgUnknownTargetFormat, target.ID)
	}
	if err := writeFileAtomic(path, []byte(updated)); err != nil {
		return report, err
	}
	report.Files = append(report.Files, path)
	return report, nil
}

// rewriteForTarget 按目标 ID 选择对应的配置改写器。
func rewriteForTarget(target Target, mirror Mirror, content string) (string, bool) {
	switch target.ID {
	case "pip":
		return RewritePipConf(content, mirror.BaseURL), true
	case "npm", "pnpm":
		return RewriteKeyValue(content, "registry", mirror.BaseURL), true
	case "cargo":
		return RewriteCargoConfig(content, mirror.ref, rewriteCargoRegistryValue(mirror)), true
	case "gem":
		return RewriteGemrc(content, mirror.BaseURL), true
	case "yarn":
		return RewriteYarnrc(content, mirror.BaseURL), true
	default:
		return content, false
	}
}

// stagedWrite 是一个待落地的文件内容。
type stagedWrite struct {
	Path string
	Data []byte
}

// stagedFile 是一个已经写在目标同目录、等待 rename 的临时文件。
type stagedFile struct {
	Path   string // 调用方传入的原始路径（用于报告）
	Target string // 解析符号链接后的真实写入路径
	Temp   string // 同目录临时文件
}

// writeFilesAtomic 先为全部目标写临时文件（准备阶段，失败则全部清理、原文件不动），
// 再逐个 rename 落地（提交阶段）。返回已成功落地的文件路径，供调用方写进报告。
func writeFilesAtomic(ctx context.Context, writes []stagedWrite) ([]string, error) {
	staged := make([]stagedFile, 0, len(writes))
	cleanup := func() {
		for _, file := range staged {
			_ = os.Remove(file.Temp)
		}
	}
	for _, write := range writes {
		if err := ctx.Err(); err != nil {
			cleanup()
			return nil, err
		}
		file, err := stageFile(write.Path, write.Data)
		if err != nil {
			cleanup()
			return nil, err
		}
		staged = append(staged, file)
	}

	written := make([]string, 0, len(staged))
	for index, file := range staged {
		if err := ctx.Err(); err != nil {
			for _, remaining := range staged[index:] {
				_ = os.Remove(remaining.Temp)
			}
			return written, err
		}
		if err := os.Rename(file.Temp, file.Target); err != nil {
			for _, remaining := range staged[index:] {
				_ = os.Remove(remaining.Temp)
			}
			return written, fmt.Errorf(errMsgWriteFormat, file.Path, err)
		}
		written = append(written, file.Path)
	}
	return written, nil
}

// writeFileAtomic 通过同目录临时文件 + rename 原子替换配置，保留原权限位。
// 配置是符号链接时写入其真实目标，不替换链接本身（dotfiles 场景）。
func writeFileAtomic(path string, data []byte) error {
	file, err := stageFile(path, data)
	if err != nil {
		return err
	}
	if err := os.Rename(file.Temp, file.Target); err != nil {
		_ = os.Remove(file.Temp)
		return fmt.Errorf(errMsgWriteFormat, path, err)
	}
	return nil
}

// stageFile 在目标真实路径的同目录写一个临时文件，返回待 rename 的信息。
// 已存在文件保留原权限位；新建文件用 0600（配置可能含 token）。
func stageFile(path string, data []byte) (stagedFile, error) {
	target, err := resolveWriteTarget(path)
	if err != nil {
		return stagedFile{}, fmt.Errorf(errMsgWriteFormat, path, err)
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return stagedFile{}, fmt.Errorf(errMsgWriteFormat, path, err)
	}
	mode := fs.FileMode(0o600)
	if info, statErr := os.Stat(target); statErr == nil {
		mode = info.Mode().Perm()
	}
	temp, err := os.CreateTemp(dir, ".trux-mirror-*")
	if err != nil {
		return stagedFile{}, fmt.Errorf(errMsgWriteFormat, path, err)
	}
	tempName := temp.Name()
	remove := func() { _ = os.Remove(tempName) }
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		remove()
		return stagedFile{}, fmt.Errorf(errMsgWriteFormat, path, err)
	}
	if err := temp.Chmod(mode); err != nil {
		_ = temp.Close()
		remove()
		return stagedFile{}, fmt.Errorf(errMsgWriteFormat, path, err)
	}
	if err := temp.Close(); err != nil {
		remove()
		return stagedFile{}, fmt.Errorf(errMsgWriteFormat, path, err)
	}
	return stagedFile{Path: path, Target: target, Temp: tempName}, nil
}

// resolveWriteTarget 解析符号链接：配置是链接时返回其真实目标路径，避免 rename 替换链接。
// 悬空链接无法安全解析，返回错误而不是覆盖链接。
func resolveWriteTarget(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return path, nil
		}
		return "", err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return path, nil
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	return target, nil
}
