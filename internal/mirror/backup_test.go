// backup_test.go 覆盖备份、5 份轮转、回滚与回滚前再备份（SPEC MR-05 / MR-06 / MR-07）。
package mirror

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// pipTargetIn 返回一个使用临时配置文件的 pip 目标。
func pipTargetIn(home string) Target {
	return Target{
		ID:         "pip",
		Display:    "pip",
		Cmd:        "pip",
		Kind:       KindKeyValue,
		ConfigPath: filepath.Join(home, ".config", "pip", "pip.conf"),
		ConfigDir:  filepath.Join(home, ".config", "pip"),
	}
}

// increasingNow 返回每次调用都前进一秒的 Now，保证备份目录名严格递增。
func increasingNow() func() time.Time {
	counter := 0
	return func() time.Time {
		counter++
		return fixedTime.Add(time.Duration(counter) * time.Second)
	}
}

func TestBackupRotate(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	target := pipTargetIn(home)
	if err := os.MkdirAll(target.ConfigDir, 0o755); err != nil {
		t.Fatalf("创建配置目录失败: %v", err)
	}
	if err := os.WriteFile(target.ConfigPath, []byte("[global]\nindex-url = https://old/\n"), 0o644); err != nil {
		t.Fatalf("创建配置失败: %v", err)
	}
	opts := Options{
		HomeDir:  home,
		LookPath: missingLookPath,
		Now:      increasingNow(),
	}
	ctx := context.Background()

	created := make([]string, 0, 7)
	for i := 0; i < 7; i++ {
		dir, err := CreateBackup(ctx, target, opts)
		if err != nil {
			t.Fatalf("第 %d 次备份失败: %v", i+1, err)
		}
		created = append(created, dir)
	}

	backups, err := ListBackups(ctx, opts)
	if err != nil {
		t.Fatalf("读取备份列表失败: %v", err)
	}
	if len(backups) != backupKeep {
		t.Fatalf("备份数量 = %d，期望 %d", len(backups), backupKeep)
	}
	for i := 0; i < 2; i++ {
		if _, statErr := os.Stat(created[i]); !errors.Is(statErr, fs.ErrNotExist) {
			t.Fatalf("最旧的备份 %s 没有被淘汰（stat err = %v）", created[i], statErr)
		}
	}
	for i := 2; i < len(created); i++ {
		if _, statErr := os.Stat(created[i]); statErr != nil {
			t.Fatalf("较新的备份 %s 被误删: %v", created[i], statErr)
		}
	}
}

func TestRollbackRestores(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	target := pipTargetIn(home)
	if err := os.MkdirAll(target.ConfigDir, 0o755); err != nil {
		t.Fatalf("创建配置目录失败: %v", err)
	}
	original := "[global]\nindex-url = https://original.example/simple\ntrusted-host = original.example\n"
	if err := os.WriteFile(target.ConfigPath, []byte(original), 0o644); err != nil {
		t.Fatalf("写原始配置失败: %v", err)
	}
	opts := Options{
		HomeDir:  home,
		LookPath: missingLookPath,
		Now:      increasingNow(),
	}
	ctx := context.Background()

	if _, err := CreateBackup(ctx, target, opts); err != nil {
		t.Fatalf("备份失败: %v", err)
	}
	backups, err := ListBackups(ctx, opts)
	if err != nil {
		t.Fatalf("读取备份失败: %v", err)
	}
	if len(backups) != 1 {
		t.Fatalf("备份数量 = %d，期望 1", len(backups))
	}

	// 改坏配置，再回滚。
	if err := os.WriteFile(target.ConfigPath, []byte("corrupted\n"), 0o644); err != nil {
		t.Fatalf("写坏配置失败: %v", err)
	}
	report, err := Restore(ctx, backups[0], opts)
	if err != nil {
		t.Fatalf("回滚失败: %v", err)
	}
	if !report.Rollback {
		t.Fatal("report.Rollback 应为 true")
	}
	if report.BackupDir == "" {
		t.Fatal("回滚前必须再备份一次（SPEC MR-07）")
	}
	if _, statErr := os.Stat(report.BackupDir); statErr != nil {
		t.Fatalf("回滚前的备份目录不存在: %v", statErr)
	}
	restored, err := os.ReadFile(target.ConfigPath)
	if err != nil {
		t.Fatalf("读取回滚后的配置失败: %v", err)
	}
	if string(restored) != original {
		t.Fatalf("回滚内容不一致：\n got: %q\nwant: %q", string(restored), original)
	}
}

func TestApplyAptBackupAndRestore(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	prefix := filepath.Join(t.TempDir(), "prefix")
	aptDir := filepath.Join(prefix, "etc", "apt")
	sourcesDir := filepath.Join(aptDir, "sources.list.d")
	if err := os.MkdirAll(sourcesDir, 0o755); err != nil {
		t.Fatalf("创建 apt 目录失败: %v", err)
	}
	original := "deb https://packages.termux.dev/apt/termux-main stable main\n"
	for _, path := range []string{
		filepath.Join(aptDir, "sources.list"),
		filepath.Join(sourcesDir, "extra.list"),
	} {
		if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
			t.Fatalf("写 %s 失败: %v", path, err)
		}
	}
	opts := Options{
		HomeDir:  home,
		Prefix:   prefix,
		LookPath: missingLookPath,
		Now:      increasingNow(),
	}
	ctx := context.Background()
	var aptTarget Target
	for _, target := range DefaultTargets(opts) {
		if target.ID == "apt" {
			aptTarget = target
		}
	}
	if aptTarget.ID == "" {
		t.Fatal("未找到 apt 目标")
	}

	report, err := Apply(ctx, aptTarget, tunaAptMirror(), opts)
	if err != nil {
		t.Fatalf("写入 apt 源失败: %v", err)
	}
	if len(report.Files) != 2 {
		t.Fatalf("修改文件数 = %d，期望 2（sources.list + sources.list.d/*.list）", len(report.Files))
	}
	if report.BackupDir == "" {
		t.Fatal("写入前必须备份")
	}
	for _, path := range []string{
		filepath.Join(aptDir, "sources.list"),
		filepath.Join(sourcesDir, "extra.list"),
	} {
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatalf("读取 %s 失败: %v", path, readErr)
		}
		if string(data) != "deb https://mirrors.tuna.tsinghua.edu.cn/termux/apt/termux-main stable main\n" {
			t.Fatalf("%s 改写结果不符合预期:\n%s", path, string(data))
		}
	}

	backups, err := ListBackups(ctx, opts)
	if err != nil || len(backups) == 0 {
		t.Fatalf("读取备份失败: backups=%d err=%v", len(backups), err)
	}
	if _, err := Restore(ctx, backups[0], opts); err != nil {
		t.Fatalf("回滚 apt 失败: %v", err)
	}
	for _, path := range []string{
		filepath.Join(aptDir, "sources.list"),
		filepath.Join(sourcesDir, "extra.list"),
	} {
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatalf("回滚后读取 %s 失败: %v", path, readErr)
		}
		if string(data) != original {
			t.Fatalf("回滚后 %s 内容不一致:\n%s", path, string(data))
		}
	}
}

func TestApplyPipWritesIndexURL(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	target := pipTargetIn(home)
	if err := os.MkdirAll(target.ConfigDir, 0o755); err != nil {
		t.Fatalf("创建配置目录失败: %v", err)
	}
	content := "[global]\nindex-url = https://pypi.org/simple\ntrusted-host = pypi.org\n"
	if err := os.WriteFile(target.ConfigPath, []byte(content), 0o644); err != nil {
		t.Fatalf("写 pip.conf 失败: %v", err)
	}
	opts := Options{
		HomeDir:  home,
		LookPath: missingLookPath,
		Now:      increasingNow(),
	}
	pipMirror := newMirror("清华 TUNA", "https://pypi.tuna.tsinghua.edu.cn/simple")
	if _, err := Apply(context.Background(), target, pipMirror, opts); err != nil {
		t.Fatalf("写入 pip 配置失败: %v", err)
	}
	data, err := os.ReadFile(target.ConfigPath)
	if err != nil {
		t.Fatalf("读取 pip.conf 失败: %v", err)
	}
	got := string(data)
	if !strings.Contains(got, "index-url = https://pypi.tuna.tsinghua.edu.cn/simple") ||
		!strings.Contains(got, "trusted-host = pypi.org") {
		t.Fatalf("pip.conf 内容不符合预期:\n%s", got)
	}
}

func TestRestoreOldestOfFive(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	target := pipTargetIn(home)
	if err := os.MkdirAll(target.ConfigDir, 0o755); err != nil {
		t.Fatalf("创建配置目录失败: %v", err)
	}
	original := "[global]\nindex-url = https://original.example/simple\n"
	if err := os.WriteFile(target.ConfigPath, []byte(original), 0o644); err != nil {
		t.Fatalf("写原始配置失败: %v", err)
	}
	opts := Options{HomeDir: home, LookPath: missingLookPath, Now: increasingNow()}
	ctx := context.Background()
	for i := 0; i < backupKeep; i++ {
		if _, err := CreateBackup(ctx, target, opts); err != nil {
			t.Fatalf("第 %d 次备份失败: %v", i+1, err)
		}
	}
	backups, err := ListBackups(ctx, opts)
	if err != nil || len(backups) != backupKeep {
		t.Fatalf("备份列表异常: %+v err=%v", backups, err)
	}
	oldest := backups[len(backups)-1]
	// 改坏配置后回滚最旧一份：回滚前的再备份会触发轮转，不能把正在回滚的备份删掉。
	if err := os.WriteFile(target.ConfigPath, []byte("corrupted\n"), 0o644); err != nil {
		t.Fatalf("写坏配置失败: %v", err)
	}
	if _, err := Restore(ctx, oldest, opts); err != nil {
		t.Fatalf("回滚最旧备份失败: %v", err)
	}
	restored, err := os.ReadFile(target.ConfigPath)
	if err != nil {
		t.Fatalf("读取回滚结果失败: %v", err)
	}
	if string(restored) != original {
		t.Fatalf("回滚内容不一致：\n got: %q\nwant: %q", string(restored), original)
	}
}

func TestRestorePrepareFailureKeepsConfig(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	target := pipTargetIn(home)
	if err := os.MkdirAll(target.ConfigDir, 0o755); err != nil {
		t.Fatalf("创建配置目录失败: %v", err)
	}
	if err := os.WriteFile(target.ConfigPath, []byte("[global]\nindex-url = https://original/\n"), 0o644); err != nil {
		t.Fatalf("写原始配置失败: %v", err)
	}
	opts := Options{HomeDir: home, LookPath: missingLookPath, Now: increasingNow()}
	ctx := context.Background()
	if _, err := CreateBackup(ctx, target, opts); err != nil {
		t.Fatalf("备份失败: %v", err)
	}
	backups, err := ListBackups(ctx, opts)
	if err != nil || len(backups) != 1 {
		t.Fatalf("备份列表异常: %+v err=%v", backups, err)
	}
	// 篡改元数据：备份文件缺失 → 准备阶段失败，提交阶段不应动任何配置。
	meta, err := readBackupMeta(backups[0].Dir)
	if err != nil {
		t.Fatalf("读取备份元数据失败: %v", err)
	}
	meta.Entries[0].Stored = "missing_backup_file"
	if err := writeBackupMeta(backups[0].Dir, meta); err != nil {
		t.Fatalf("写备份元数据失败: %v", err)
	}
	corrupted := "corrupted\n"
	if err := os.WriteFile(target.ConfigPath, []byte(corrupted), 0o644); err != nil {
		t.Fatalf("写坏配置失败: %v", err)
	}
	if _, err := Restore(ctx, backups[0], opts); err == nil {
		t.Fatal("备份文件缺失时恢复应失败")
	}
	data, err := os.ReadFile(target.ConfigPath)
	if err != nil {
		t.Fatalf("读取配置失败: %v", err)
	}
	if string(data) != corrupted {
		t.Fatalf("恢复失败时不应留下半恢复状态：%q", string(data))
	}
}

func TestBackupRejectsMissingHomeDir(t *testing.T) {
	t.Setenv("HOME", "")
	target := pipTargetIn("/tmp/unused")
	_, err := CreateBackup(context.Background(), target, Options{LookPath: missingLookPath})
	if err == nil || !strings.Contains(err.Error(), "主目录") {
		t.Fatalf("HomeDir 为空时创建备份应明确报错，实际 err = %v", err)
	}
	if _, err := ListBackups(context.Background(), Options{}); err == nil {
		t.Fatal("HomeDir 为空时列出备份应明确报错")
	}
}
