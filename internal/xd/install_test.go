// install_test.go 覆盖 SPEC AR-05 的压缩格式代装流程：确认后真实调用 pkgmgr、
// 成功刷新格式屏、失败展示输出末 5 行 + 完整命令、Esc 中断。
package xd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/archive"
	"github.com/ddtftx1/trux-toolbox-core/internal/pkgmgr"
)

// installModelOptions 构造「7z 缺失、pkg 可用、安装行为可注入」的模型。
func installModelOptions(t *testing.T, installed *bool, run func(ctx context.Context, name string, args ...string) ([]byte, error)) (*Model, string) {
	t.Helper()
	dir := t.TempDir()
	source := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(source, []byte("x"), 0o644); err != nil {
		t.Fatalf("写源文件失败: %v", err)
	}
	m := newTestModel(t, 80, 24)
	m.opts.LookPath = func(name string) (string, error) {
		if name == tool7zName && installed != nil && *installed {
			return "/bin/7zz", nil
		}
		return "", os.ErrNotExist
	}
	m.opts.PkgOptions = pkgmgr.Options{LookPath: func(string) (string, error) { return "/usr/bin/pkg", nil }, Run: run}
	m = enterCompressSource(t, m)
	m = submitCompressSourcePath(t, m, source)
	if m.screen != screenCompressFormat {
		t.Fatalf("进入格式屏失败，screen=%v", m.screen)
	}
	return m, source
}

// driveInstall 驱动安装事件直到离开安装屏。
func driveInstall(t *testing.T, m *Model, cmd tea.Cmd) *Model {
	t.Helper()
	const maxSteps = 200
	for step := 0; step < maxSteps; step++ {
		if m.screen != screenInstalling {
			return m
		}
		if cmd == nil {
			t.Fatalf("安装事件中断，screen=%v", m.screen)
		}
		msg := cmd()
		if msg == nil {
			t.Fatalf("安装事件通道提前关闭，screen=%v", m.screen)
		}
		var nextCmd tea.Cmd
		m, nextCmd = update(t, m, msg)
		cmd = nextCmd
	}
	t.Fatalf("步数耗尽仍停在安装屏")
	return nil
}

// TestCompressFormatsExcludeRar 主包压缩格式只有 zip/7z/tar.gz（rar 只能解压）。
func TestCompressFormatsExcludeRar(t *testing.T) {
	m := newTestModel(t, 80, 24)
	formats := m.buildCompressFormats()
	if len(formats) != 3 {
		t.Fatalf("压缩格式数 = %d，期望 3（zip/7z/tar.gz）: %+v", len(formats), formats)
	}
	labels := []string{formats[0].label, formats[1].label, formats[2].label}
	if strings.Join(labels, ",") != formatZipLabel+","+format7zLabel+","+formatTarGzLabel {
		t.Fatalf("格式顺序 = %v", labels)
	}
	for _, format := range formats {
		if format.format == archive.Rar {
			t.Fatal("压缩格式屏不得出现 rar（AR-07：rar 只能解压）")
		}
	}
	// 输出扩展名 .rar 直接拒绝，而不是回退 zip。
	m.compressFormats = formats
	if _, _, errText := m.resolveCompressOutput("/tmp/out.rar", formats[0]); errText != errOutputRarUnsupported {
		t.Fatalf(".rar 输出错误 = %q, want %q", errText, errOutputRarUnsupported)
	}
}

// TestInstallFlowSuccess 灰项 Enter → 确认 → y → 安装 → 刷新格式屏留在原屏。
func TestInstallFlowSuccess(t *testing.T) {
	var installed bool
	var calls int
	var gotName string
	var gotArgs []string
	m, _ := installModelOptions(t, &installed, func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls++
		gotName = name
		gotArgs = append([]string(nil), args...)
		installed = true
		return []byte("Reading package lists...\nInstalling 7zip...\nDone.\n"), nil
	})
	if got := m.compressFormats[1]; got.available {
		t.Fatalf("前置条件失败：7z 应不可用")
	}
	// 光标可停在灰项（AR-05 优先于 K-XC-01）。
	m.compressFormatIdx = 1
	confirm, _ := update(t, m, keyEnter())
	if confirm.screen != screenConfirmInstall {
		t.Fatalf("灰项 Enter 后 screen=%v，期望安装确认屏", confirm.screen)
	}
	if calls != 0 {
		t.Fatalf("未确认前不得执行安装（calls=%d）", calls)
	}
	if view := confirm.View(); !strings.Contains(view, "pkg install -y 7zip") || !strings.Contains(view, "继续") {
		t.Fatalf("确认屏缺少命令/询问：\n%s", view)
	}

	model, cmd := update(t, confirm, keyRune('y'))
	if model.screen != screenInstalling {
		t.Fatalf("y 后 screen=%v，期望安装屏", model.screen)
	}
	model = driveInstall(t, model, cmd)
	if calls != 1 {
		t.Fatalf("安装调用次数 = %d，期望 1", calls)
	}
	if gotName != "/usr/bin/pkg" {
		t.Fatalf("执行命令 = %q，期望 LookPath 绝对路径 /usr/bin/pkg", gotName)
	}
	if strings.Join(gotArgs, " ") != "install -y 7zip" {
		t.Fatalf("参数 = %v", gotArgs)
	}
	if model.screen != screenCompressFormat {
		t.Fatalf("安装成功后 screen=%v，期望留在格式屏", model.screen)
	}
	if model.compressFormatIdx != 1 {
		t.Fatalf("安装成功后光标 = %d，期望留在原项 1", model.compressFormatIdx)
	}
	if !model.compressFormats[1].available {
		t.Fatalf("安装成功后重新 LookPath 应标记 7z 可用")
	}
	if !strings.Contains(model.compressNotice, "已安装 7zip") {
		t.Fatalf("成功提示 = %q", model.compressNotice)
	}
	if !strings.Contains(strings.Join(model.installOutput, "\n"), "Done.") {
		t.Fatalf("安装输出未记录：%v", model.installOutput)
	}
}

// TestInstallFlowCancelNoExecute 确认屏按 n 不执行任何安装。
func TestInstallFlowCancelNoExecute(t *testing.T) {
	var calls int
	m, _ := installModelOptions(t, nil, func(context.Context, string, ...string) ([]byte, error) {
		calls++
		return nil, nil
	})
	m.compressFormatIdx = 1
	confirm, _ := update(t, m, keyEnter())
	back, _ := update(t, confirm, keyRune('n'))
	if back.screen != screenCompressFormat {
		t.Fatalf("n 后 screen=%v，期望格式屏", back.screen)
	}
	if calls != 0 {
		t.Fatalf("n 取消后不得执行安装（calls=%d）", calls)
	}
	if back.compressNotice != "" {
		t.Fatalf("取消后提示应为空，得到 %q", back.compressNotice)
	}
}

// TestInstallFlowFailureShowsTailAndCommand 失败显示输出末 5 行 + 完整命令。
func TestInstallFlowFailureShowsTailAndCommand(t *testing.T) {
	var out []byte
	for i := 1; i <= 8; i++ {
		out = append(out, []byte("install-line-"+string(rune('0'+i))+"\n")...)
	}
	m, _ := installModelOptions(t, nil, func(context.Context, string, ...string) ([]byte, error) {
		return out, errors.New("pkg: network unavailable")
	})
	m.compressFormatIdx = 1
	confirm, _ := update(t, m, keyEnter())
	model, cmd := update(t, confirm, keyRune('y'))
	model = driveInstall(t, model, cmd)
	if model.screen != screenCompressFormat {
		t.Fatalf("安装失败后 screen=%v，期望回格式屏", model.screen)
	}
	notice := model.compressNotice
	// 末 5 行：line-4..line-8；line-1..line-3 不应出现。
	for _, want := range []string{"install-line-4", "install-line-5", "install-line-6", "install-line-7", "install-line-8"} {
		if !strings.Contains(notice, want) {
			t.Fatalf("失败提示缺少末 5 行中的 %q：\n%s", want, notice)
		}
	}
	if strings.Contains(notice, "install-line-1") || strings.Contains(notice, "install-line-2") || strings.Contains(notice, "install-line-3") {
		t.Fatalf("失败提示不应包含第 1..3 行：\n%s", notice)
	}
	if !strings.Contains(notice, sprintf(installCommandLabel, "pkg install -y 7zip")) {
		t.Fatalf("失败提示缺少完整命令：\n%s", notice)
	}
	if !strings.Contains(notice, "network unavailable") {
		t.Fatalf("失败提示缺少错误原因：\n%s", notice)
	}
	// 仍留在格式屏、7z 仍不可用。
	if model.compressFormats[1].available {
		t.Fatalf("安装失败后 7z 不应变为可用")
	}
}

// TestInstallFlowEscInterrupt Esc 中断安装回原屏，且迟到的完成事件被忽略。
func TestInstallFlowEscInterrupt(t *testing.T) {
	started := make(chan struct{})
	m, _ := installModelOptions(t, nil, func(ctx context.Context, _ string, _ ...string) ([]byte, error) {
		close(started)
		<-ctx.Done()
		return []byte("interrupted\n"), ctx.Err()
	})
	m.compressFormatIdx = 1
	confirm, _ := update(t, m, keyEnter())
	model, _ := update(t, confirm, keyRune('y'))
	if model.screen != screenInstalling {
		t.Fatalf("安装未开始，screen=%v", model.screen)
	}
	<-started
	model, _ = update(t, model, keyEsc())
	if model.screen != screenCompressFormat {
		t.Fatalf("Esc 后 screen=%v，期望回格式屏", model.screen)
	}
	if model.compressNotice != installInterrupted {
		t.Fatalf("中断提示 = %q，期望 %q", model.compressNotice, installInterrupted)
	}
	// 迟到的 installDoneMsg（旧 runID）不得覆盖状态。
	stale := model.installRunID
	model, _ = update(t, model, installDoneMsg{runID: stale, err: errors.New("late")})
	if model.screen != screenCompressFormat || model.compressNotice != installInterrupted {
		t.Fatalf("迟到事件改变了状态：screen=%v notice=%q", model.screen, model.compressNotice)
	}
}

// TestInstallPkgMissingNotice pkg 缺失（非 Termux）时灰项 Enter 只提示、不弹确认。
func TestInstallPkgMissingNotice(t *testing.T) {
	m, _ := installModelOptions(t, nil, func(context.Context, string, ...string) ([]byte, error) {
		t.Fatal("pkg 缺失时不得执行安装")
		return nil, nil
	})
	m.opts.PkgOptions = pkgmgr.Options{LookPath: func(string) (string, error) { return "", os.ErrNotExist }}
	m.compressFormatIdx = 1
	next, _ := update(t, m, keyEnter())
	if next.screen != screenCompressFormat {
		t.Fatalf("pkg 缺失时 screen=%v，期望停留格式屏", next.screen)
	}
	if !strings.Contains(next.compressNotice, "非 Termux 环境，无法自动安装") {
		t.Fatalf("pkg 缺失提示 = %q", next.compressNotice)
	}
}
