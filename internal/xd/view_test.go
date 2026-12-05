// view_test.go 覆盖各屏渲染契约：恰好 height 行、每行不超过 width（含 40 列窄屏）、
// 外部字符串（路径/日志/错误）净化、日志环形与底栏提示。
package xd

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ddtftx1/trux-toolbox-core/internal/archive"
	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

// assertViewFits 断言 View 恰好 height 行、每行显示宽度不超过 width、且不含控制字符。
func assertViewFits(t *testing.T, m *Model, width, height int) {
	t.Helper()
	view := m.View()
	lines := strings.Split(view, "\n")
	if len(lines) != height {
		t.Fatalf("View 行数 = %d，期望 %d\n%s", len(lines), height, view)
	}
	for index, line := range lines {
		if strings.ContainsRune(line, 0x1b) {
			t.Fatalf("第 %d 行残留 ESC 控制字符: %q", index, line)
		}
		if got := ui.Width(line); got > width {
			t.Fatalf("第 %d 行显示宽度 %d 超过 %d: %q", index, got, width, line)
		}
	}
}

// screenStates 返回一组合法的各屏状态，用于宽度/高度契约测试。
func screenStates(t *testing.T) map[string]*Model {
	t.Helper()
	states := map[string]*Model{}

	states["action"] = newTestModel(t, 40, 12)

	method := newTestModel(t, 40, 12)
	method.screen = screenMethod
	states["method"] = method

	input := newTestModel(t, 40, 12)
	input.screen = screenInput
	input.inputErr = errPathNotExist
	input.input.SetValue("/tmp/一个很长的压缩包名称-aaaaaaaaaaaaaaaa.zip")
	states["input"] = input

	unsupported := newTestModel(t, 40, 12)
	unsupported.screen = screenUnsupported
	states["unsupported"] = unsupported

	target := newTestModel(t, 40, 12)
	target.screen = screenTarget
	target.archivePath = "/tmp/一个很长的压缩包名称-aaaaaaaaaaaaaaaa.tar.gz"
	target.targetInput.SetValue("/tmp/一个很长的解压目标名称-bbbbbbbbbbbbbb")
	target.targetErr = errTargetNotDir
	states["target"] = target

	merge := newTestModel(t, 40, 12)
	merge.screen = screenConfirmMerge
	states["merge"] = merge

	runningUnknown := newTestModel(t, 40, 12)
	runningUnknown.screen = screenRunning
	runningUnknown.archivePath = "/tmp/evil\x1b[2Jname.zip"
	runningUnknown.targetPath = "/tmp/out\x1b[2Jtarget"
	runningUnknown.logs = []string{
		"普通日志",
		strings.Repeat("x", 100),
		"注入日志\x1b[2Jevil",
	}
	runningUnknown.runningDone = 3
	states["running-unknown"] = runningUnknown

	runningKnown := newTestModel(t, 40, 12)
	runningKnown.screen = screenRunning
	runningKnown.targetPath = "/tmp/out"
	runningKnown.runningDone = 2
	runningKnown.runningTotal = 4
	runningKnown.logs = []string{"解压 a.txt", "解压 b.txt"}
	states["running-known"] = runningKnown

	zipBomb := newTestModel(t, 40, 12)
	zipBomb.screen = screenConfirmZipBomb
	states["zipbomb"] = zipBomb

	successModel := newTestModel(t, 40, 12)
	successModel.screen = screenResult
	successModel.result = resultState{
		status:  resultSuccess,
		target:  "/tmp/一个很长很长的解压目标目录名称-cccccccccccccccccc/目标",
		entries: 12,
		total:   12,
	}
	states["result-success"] = successModel

	errorModel := newTestModel(t, 40, 12)
	errorModel.screen = screenResult
	errorModel.result = resultState{
		status:  resultError,
		target:  "/tmp/out",
		errText: "解压失败：磁盘空间不足（这是一段很长的错误说明，用来验证 40 列下按宽度折行而不是溢出）\x1b[2J",
	}
	states["result-error"] = errorModel

	interruptedModel := newTestModel(t, 40, 12)
	interruptedModel.screen = screenResult
	interruptedModel.result = resultState{
		status:  resultInterrupted,
		target:  "/tmp/out",
		entries: 3,
		errText: resultInterruptedText,
	}
	states["result-interrupted"] = interruptedModel

	canceledModel := newTestModel(t, 40, 12)
	canceledModel.screen = screenResult
	canceledModel.result = resultState{
		status:  resultCanceled,
		target:  "/tmp/out",
		errText: resultCanceledText,
	}
	states["result-canceled"] = canceledModel

	// 压缩流程各屏。
	compressSource := newTestModel(t, 40, 12)
	compressSource.screen = screenCompressSource
	states["compress-source"] = compressSource

	compressInput := newTestModel(t, 40, 12)
	compressInput.screen = screenCompressInput
	compressInput.compressSourceInput.SetValue("/tmp/一个很长的文件或目录名称-dddddddddddddd")
	compressInput.compressSourceErr = errSourceSymlink
	states["compress-input"] = compressInput

	formatModel := newTestModel(t, 40, 12)
	formatModel.opts.LookPath = func(string) (string, error) { return "", os.ErrNotExist }
	formatModel.compressSource = "/tmp/src"
	formatModel.enterCompressFormat()
	formatModel.compressNotice = compressUnavailableText(toolTarName, pkgTarName)
	states["compress-format"] = formatModel

	compressOutput := newTestModel(t, 40, 12)
	compressOutput.screen = screenCompressOutput
	compressOutput.compressSource = "/tmp/一个很长的源名称-eeeeeeeeeeeeeeee"
	compressOutput.compressFormats = []compressFormat{{format: archive.Zip, label: formatZipLabel, ext: formatZipExt, available: true}}
	compressOutput.compressOutput = ui.NewInput()
	compressOutput.compressOutput.SetValue("/tmp/一个很长的输出名称-ffffffffffffffff")
	compressOutput.compressOutputErr = errOutputExtUnknown
	states["compress-output"] = compressOutput

	confirmInstall := newTestModel(t, 40, 12)
	confirmInstall.screen = screenConfirmInstall
	confirmInstall.installCommand = "pkg install -y 7zip"
	states["confirm-install"] = confirmInstall

	installing := newTestModel(t, 40, 12)
	installing.screen = screenInstalling
	installing.installCommand = "pkg install -y 7zip"
	installing.installOutput = []string{"正在读取软件包列表...", "安装输出\x1b[2J注入", strings.Repeat("x", 90)}
	states["installing"] = installing

	extended := newTestModel(t, 40, 12)
	extended.screen = screenExtendedFormat
	extended.archivePath = "/tmp/demo.tar.zst"
	extended.extendedSuffix = ".tar.zst"
	extended.extendedFocus = 1
	states["extended-format"] = extended

	overwrite := newTestModel(t, 40, 12)
	overwrite.screen = screenConfirmOverwrite
	overwrite.compressPendingPath = "/tmp/一个很长的输出名称-gggggggggggggggg.zip"
	states["compress-overwrite"] = overwrite

	runningCompress := newTestModel(t, 40, 12)
	runningCompress.screen = screenRunning
	runningCompress.runningMode = modeCompress
	runningCompress.targetPath = "/tmp/out\x1b[2Jtarget.zip"
	runningCompress.runningDone = 3
	runningCompress.runningTotal = 7
	runningCompress.logs = []string{"压缩 a.txt", "注入\x1b[2J日志"}
	states["compress-running"] = runningCompress

	compressSuccess := newTestModel(t, 40, 12)
	compressSuccess.screen = screenResult
	compressSuccess.resultMode = modeCompress
	compressSuccess.result = resultState{
		status:  resultSuccess,
		target:  "/tmp/一个很长的输出名称-hhhhhhhhhhhhhhhh.zip",
		size:    12 * 1024 * 1024,
		elapsed: 3 * time.Second,
	}
	states["compress-success"] = compressSuccess

	compressError := newTestModel(t, 40, 12)
	compressError.screen = screenResult
	compressError.resultMode = modeCompress
	compressError.result = resultState{
		status:  resultError,
		target:  "/tmp/out.zip",
		errText: toolMissingText(tool7zName, pkg7zName) + "；安装失败示例",
	}
	states["compress-error"] = compressError

	return states
}

// TestViewsFitAt40Columns 验证 40 列窄屏下所有屏幕不折行/不注入控制字符。
func TestViewsFitAt40Columns(t *testing.T) {
	for name, model := range screenStates(t) {
		model := model
		t.Run(name, func(t *testing.T) {
			assertViewFits(t, model, 40, 12)
		})
	}
}

// TestViewHeightBoundaries 验证极小内容区高度下仍返回恰好 height 行、不 panic。
func TestViewHeightBoundaries(t *testing.T) {
	for name, base := range screenStates(t) {
		for height := 1; height <= 6; height++ {
			model := *base
			model.height = height
			model.width = 40
			assertViewFits(t, &model, 40, height)
		}
		_ = name
	}
}

// TestResultScreenKeepsPathAndError 验证结果页完整显示目标路径与错误（按宽度折行，不截断语义）。
func TestResultScreenKeepsPathAndError(t *testing.T) {
	model := newTestModel(t, 40, 16)
	model.screen = screenResult
	model.result = resultState{
		status:  resultSuccess,
		target:  "/data/data/com.termux/files/home/storage/downloads/解压出的目录",
		entries: 3,
		total:   3,
	}
	view := model.View()
	if !strings.Contains(view, "目标:") {
		t.Fatalf("结果页缺少目标路径：\n%s", view)
	}
	if !strings.Contains(view, resultSuccessTitle) {
		t.Fatalf("结果页缺少成功标题：\n%s", view)
	}
	// 折行后路径内容应完整（去掉空白与换行再比对）。
	flat := strings.ReplaceAll(strings.ReplaceAll(view, "\n", ""), " ", "")
	if !strings.Contains(flat, "解压出的目录") {
		t.Fatalf("结果页路径内容丢失：\n%s", view)
	}
}

// TestLogRingAndRunningTail 验证日志环形只保留最近 logCapacity 行，执行屏显示尾部。
func TestLogRingAndRunningTail(t *testing.T) {
	model := newTestModel(t, 40, 20)
	for index := 0; index < logCapacity+50; index++ {
		model.appendLog(fmt.Sprintf("log-%03d", index))
	}
	if len(model.logs) != logCapacity {
		t.Fatalf("日志行数 = %d，期望 %d", len(model.logs), logCapacity)
	}
	if model.logs[0] != fmt.Sprintf("log-%03d", 50) {
		t.Fatalf("最旧日志 = %q，期望 log-050", model.logs[0])
	}
	if model.logs[logCapacity-1] != fmt.Sprintf("log-%03d", logCapacity+49) {
		t.Fatalf("最新日志 = %q", model.logs[logCapacity-1])
	}

	model.screen = screenRunning
	model.runningDone = 7
	view := model.View()
	if !strings.Contains(view, "已处理 7 项") {
		t.Fatalf("执行屏缺少实时计数：\n%s", view)
	}
	if !strings.Contains(view, fmt.Sprintf("log-%03d", logCapacity+49)) {
		t.Fatalf("执行屏缺少最新日志：\n%s", view)
	}
	assertViewFits(t, model, 40, 20)
}

// TestHintsForEveryScreen 验证每屏都有底栏提示（U-02）。
func TestHintsForEveryScreen(t *testing.T) {
	for name, model := range screenStates(t) {
		if hints := model.Hints(); len(hints) == 0 {
			t.Errorf("%s 屏缺少底栏提示", name)
		}
	}
	// 选择模式复用文件管理器提示。
	pickerModel := newTestModel(t, 80, 24)
	pickerModel = enterExtractMethod(t, pickerModel)
	pickerModel, _ = update(t, pickerModel, keyDown())
	pickerModel, _ = update(t, pickerModel, keyEnter())
	if len(pickerModel.Hints()) == 0 {
		t.Error("选择模式屏缺少底栏提示")
	}
	if got := pickerModel.Context(); got != contextPicker {
		t.Errorf("选择模式顶栏上下文 = %q，期望 %q", got, contextPicker)
	}
}

// TestMethodScreenShowsInputHint 验证输入屏显示占位/提示文案。
func TestMethodScreenShowsInputHint(t *testing.T) {
	model := newTestModel(t, 40, 12)
	model = enterExtractMethod(t, model)
	model, _ = update(t, model, keyEnter())
	view := model.View()
	if !strings.Contains(view, inputHint) {
		t.Fatalf("输入屏缺少提示文案：\n%s", view)
	}
}
