// extract_test.go 覆盖异步解压：Ctrl+C 取消、zip 超限二次确认与重试、缺工具映射、
// 普通错误映射与 Close 取消（SPEC XD-05/XD-06，复用 AR 语义）。
package xd

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ddtftx1/trux-toolbox-core/internal/archive"
)

// stubExtract 用测试替身替换解压入口，并在测试结束后还原。
func stubExtract(t *testing.T, fn func(ctx context.Context, src, dst string, opts archive.Options) error) {
	t.Helper()
	old := extractArchive
	extractArchive = fn
	t.Cleanup(func() { extractArchive = old })
}

// TestCancelDuringExtract 验证执行中 Ctrl+C：取消 ctx、进入「已中断」结果页，不退出模块。
func TestCancelDuringExtract(t *testing.T) {
	stubExtract(t, func(ctx context.Context, _, _ string, opts archive.Options) error {
		opts.Progress(0, 0)
		<-ctx.Done()
		return ctx.Err()
	})

	model := newTestModel(t, 80, 24)
	model.archivePath = "/tmp/a.zip"
	cmd := model.startExtract("/tmp/out", false)
	if model.screen != screenRunning {
		t.Fatalf("startExtract 后 screen = %v，期望执行屏", model.screen)
	}
	// Ctrl+C 只取消 ctx，不直接离开执行屏。
	model, cmdAfterKey := update(t, model, keyCtrlC())
	if cmdAfterKey != nil {
		t.Fatalf("Ctrl+C 按键不应直接产生命令，实际 %T", cmdAfterKey)
	}
	if model.screen != screenRunning {
		t.Fatalf("Ctrl+C 后 screen = %v，期望仍为执行屏（等 done 事件）", model.screen)
	}

	result := drainToResult(t, model, cmd)
	if result.result.status != resultInterrupted {
		t.Fatalf("取消结果 status = %v，期望已中断", result.result.status)
	}
	if result.result.errText != resultInterruptedText {
		t.Fatalf("取消文案 = %q，期望 %q", result.result.errText, resultInterruptedText)
	}
	if !strings.Contains(result.View(), resultInterruptedTitle) {
		t.Fatalf("结果页缺少「已中断」标题：\n%s", result.View())
	}
}

// TestZipBombConfirmRetry 验证 zip 超限首次失败 → 二次确认 → AllowOverLimit 重试成功。
func TestZipBombConfirmRetry(t *testing.T) {
	var allows []bool
	calls := 0
	stubExtract(t, func(_ context.Context, _, _ string, opts archive.Options) error {
		calls++
		allows = append(allows, opts.AllowOverLimit)
		if calls == 1 {
			return archive.ErrZipBomb
		}
		opts.Progress(1, 1)
		return nil
	})

	model := newTestModel(t, 80, 24)
	model.archivePath = "/tmp/big.zip"
	cmd := model.startExtract("/tmp/out", false)

	model, _ = drainUntil(t, model, cmd, screenConfirmZipBomb)
	if model.confirmFocus != 1 {
		t.Fatalf("zip 超限确认默认焦点 = %d，期望 1（取消）", model.confirmFocus)
	}
	if len(allows) != 1 || allows[0] {
		t.Fatalf("首次解压 AllowOverLimit = %v，期望 [false]", allows)
	}

	model, cmd = update(t, model, keyRune('y'))
	if model.screen != screenRunning {
		t.Fatalf("确认继续后 screen = %v，期望执行屏", model.screen)
	}
	result := drainToResult(t, model, cmd)
	if result.result.status != resultSuccess {
		t.Fatalf("重试结果 status = %v（err=%q），期望成功", result.result.status, result.result.errText)
	}
	if len(allows) != 2 || !allows[1] {
		t.Fatalf("重试 AllowOverLimit = %v，期望 [false true]", allows)
	}
}

// TestZipBombCanceled 验证 zip 超限确认取消：进入「已取消」结果页，不再重试。
func TestZipBombCanceled(t *testing.T) {
	calls := 0
	stubExtract(t, func(context.Context, string, string, archive.Options) error {
		calls++
		return archive.ErrZipBomb
	})

	model := newTestModel(t, 80, 24)
	model.archivePath = "/tmp/big.zip"
	cmd := model.startExtract("/tmp/out", false)
	model, _ = drainUntil(t, model, cmd, screenConfirmZipBomb)

	model, _ = update(t, model, keyRune('n'))
	if model.screen != screenResult {
		t.Fatalf("取消继续后 screen = %v，期望结果页", model.screen)
	}
	if model.result.status != resultCanceled || model.result.errText != resultCanceledText {
		t.Fatalf("取消结果 status=%v errText=%q", model.result.status, model.result.errText)
	}
	if calls != 1 {
		t.Fatalf("取消后不应重试，实际解压调用 %d 次", calls)
	}
}

// TestZipBombAfterAllowOverLimitStaysError 验证已允许超限后仍收到 ErrZipBomb 时按普通错误处理，
// 不进入死循环式的二次确认。
func TestZipBombAfterAllowOverLimitStaysError(t *testing.T) {
	stubExtract(t, func(context.Context, string, string, archive.Options) error {
		return archive.ErrZipBomb
	})

	model := newTestModel(t, 80, 24)
	model.archivePath = "/tmp/big.zip"
	cmd := model.startExtract("/tmp/out", false)
	model, _ = drainUntil(t, model, cmd, screenConfirmZipBomb)
	model, cmd = update(t, model, keyRune('y'))

	result := drainToResult(t, model, cmd)
	if result.screen != screenResult {
		t.Fatalf("应直接进结果页，实际 screen = %v", result.screen)
	}
	if result.result.status != resultError {
		t.Fatalf("已允许超限后 ErrZipBomb 应记为错误，实际 status = %v", result.result.status)
	}
	if result.result.errText != archive.ErrZipBomb.Error() {
		t.Fatalf("错误文案 = %q，期望 %q", result.result.errText, archive.ErrZipBomb.Error())
	}
}

// TestToolMissingMapped 验证缺 7zz/unrar 等工具时显示 AR-05 安装提示。
func TestToolMissingMapped(t *testing.T) {
	stubExtract(t, func(context.Context, string, string, archive.Options) error {
		return archive.ErrToolMissing{Tool: "7zz", Pkg: "7zip"}
	})

	model := newTestModel(t, 80, 24)
	model.archivePath = "/tmp/a.7z"
	result := drainToResult(t, model, model.startExtract("/tmp/out", false))
	if result.result.status != resultError {
		t.Fatalf("缺工具应记为错误，实际 %v", result.result.status)
	}
	for _, want := range []string{"7zz", "pkg install 7zip"} {
		if !strings.Contains(result.result.errText, want) {
			t.Fatalf("缺工具文案缺少 %q：%q", want, result.result.errText)
		}
	}
	if !strings.Contains(result.View(), "7zz") {
		t.Fatalf("结果页应显示缺工具提示：\n%s", result.View())
	}
}

// TestGenericErrorMapped 验证普通解压错误原样展示在结果页。
func TestGenericErrorMapped(t *testing.T) {
	stubExtract(t, func(context.Context, string, string, archive.Options) error {
		return errors.New("disk full")
	})

	model := newTestModel(t, 80, 24)
	model.archivePath = "/tmp/a.zip"
	result := drainToResult(t, model, model.startExtract("/tmp/out", false))
	if result.result.status != resultError {
		t.Fatalf("错误结果 status = %v", result.result.status)
	}
	if result.result.errText != "disk full" {
		t.Fatalf("错误文案 = %q，期望 disk full", result.result.errText)
	}
}

// TestCloseCancelsRunningExtract 验证模块 Close 会取消进行中的解压（app 退出/离开兜底）。
func TestCloseCancelsRunningExtract(t *testing.T) {
	stubExtract(t, func(ctx context.Context, _, _ string, _ archive.Options) error {
		<-ctx.Done()
		return ctx.Err()
	})

	model := newTestModel(t, 80, 24)
	model.archivePath = "/tmp/a.zip"
	cmd := model.startExtract("/tmp/out", false)
	model.Close()

	result := drainToResult(t, model, cmd)
	if result.result.status != resultInterrupted {
		t.Fatalf("Close 后结果 status = %v，期望已中断", result.result.status)
	}
}
