// model_test.go 覆盖换源三屏 UI：尺寸约束、导航、不可用提示、二次确认与写入流程。
package mirror

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
)

func TestModelViewFit(t *testing.T) {
	t.Parallel()
	m := New(testOptions(t))
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 20})
	if m.Context() != contextTargets {
		t.Fatalf("主屏 Context = %q，期望 %q", m.Context(), contextTargets)
	}
	lines := assertViewFits(t, m, 80, 20)
	joined := strings.Join(lines, "\n")
	for _, want := range []string{autoItemLabel, eofLabel, buttonProbe} {
		if !strings.Contains(plainText(joined), want) {
			t.Fatalf("主屏缺少 %q：\n%s", want, plainText(joined))
		}
	}
	if len(m.Hints()) < 3 {
		t.Fatalf("底栏提示不足 3 条: %v", m.Hints())
	}

	// 窄屏也要满足行宽/行数约束（真机竖屏常见 45–52 列）。
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 45, Height: 24})
	assertViewFits(t, m, 45, 24)
}

func TestModelEscReturnsToMenu(t *testing.T) {
	t.Parallel()
	m := New(testOptions(t))
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 20})
	probeCanceled := false
	m.cancel = func() { probeCanceled = true }
	_, cmd := updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if cmd == nil {
		t.Fatal("主屏 Esc 应返回主菜单命令")
	}
	if !probeCanceled {
		t.Fatal("主屏 Esc 离开模块时应取消在途测速/同步请求")
	}
	if _, ok := cmd().(ui.BackToMenuMsg); !ok {
		t.Fatalf("Esc 返回的消息类型不对: %T", cmd())
	}
}

func TestModelUnavailableShowsReason(t *testing.T) {
	t.Parallel()
	m := New(testOptions(t))
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 20})
	m, _ = updateModel(t, m, tea.KeyMsg{Type: tea.KeyDown})
	if m.targetCursor != 1 {
		t.Fatalf("光标 = %d，期望 1", m.targetCursor)
	}
	m, _ = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.notice == "" || !m.noticeError {
		t.Fatalf("不可用项 Enter 应弹出错误提示，notice=%q error=%v", m.notice, m.noticeError)
	}
	if !strings.Contains(m.notice, reasonNotInstalled) {
		t.Fatalf("提示未说明原因：%q", m.notice)
	}
}

func TestModelProbeWithoutTargets(t *testing.T) {
	t.Parallel()
	m := New(testOptions(t))
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 20})
	// 走到按钮栏：自动项 + 8 个目标 = 9 项，按 9 次 ↓。
	for i := 0; i <= len(m.order); i++ {
		m, _ = updateModel(t, m, tea.KeyMsg{Type: tea.KeyDown})
	}
	if !m.targetBarFocused {
		t.Fatal("按 ↓ 到最后一项后应聚焦按钮栏")
	}
	m, _ = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.notice != noticeNoAvailableTargets {
		t.Fatalf("没有可用目标时的提示 = %q，期望 %q", m.notice, noticeNoAvailableTargets)
	}
}

func TestModelProbeProgress(t *testing.T) {
	t.Parallel()
	m := New(testOptions(t))
	m.width, m.height = 80, 20
	// 强制第一个目标可用，便于验证结果累积。
	m.targets[0].availability = Available
	events := make(chan probeEvent, 2)
	m.probeEvents = events
	m.running = true
	m.probeTotal = 2

	event := probeEvent{
		task:      probeTask{targetIndex: 0, mirrorIndex: 0},
		latencyMS: 42,
		done:      1,
		total:     2,
	}
	m, _ = updateModel(t, m, probeEventMsg{event: event, ok: true, ch: events})
	if !m.targets[0].results[0].Measured || m.targets[0].results[0].LatencyMS != 42 {
		t.Fatalf("测速结果未累积: %+v", m.targets[0].results[0])
	}
	if m.probeDone != 1 {
		t.Fatalf("进度 = %d，期望 1", m.probeDone)
	}
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 20})
	view := plainText(m.View())
	if !strings.Contains(view, "已测 1/2") {
		t.Fatalf("界面没有显示测速进度：\n%s", view)
	}

	close(events)
	m, _ = updateModel(t, m, probeEventMsg{ok: false, ch: events})
	if m.running {
		t.Fatal("测速结束后 running 应为 false")
	}
}

func TestModelMirrorConfirmAndWrite(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	prefix := filepath.Join(t.TempDir(), "prefix")
	if err := os.MkdirAll(filepath.Join(home, ".config", "pip"), 0o755); err != nil {
		t.Fatalf("创建 pip 配置目录失败: %v", err)
	}
	opts := Options{
		HomeDir: home,
		Prefix:  prefix,
		LookPath: func(name string) (string, error) {
			if name == "pip" {
				return "/usr/bin/pip", nil
			}
			return "", os.ErrNotExist
		},
		Now: func() time.Time { return fixedTime },
	}
	m := New(opts)
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 20})

	position := -1
	for i, targetIndex := range m.order {
		if m.targets[targetIndex].target.ID == "pip" {
			position = i + 1
			break
		}
	}
	if position < 0 {
		t.Fatal("列表里没有可用的 pip 目标")
	}
	m.targetCursor = position

	// 进入镜像页。
	m, _ = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.screen != screenMirrors {
		t.Fatalf("screen = %v，期望镜像页", m.screen)
	}
	if m.Context() != "换源 / pip" {
		t.Fatalf("镜像页 Context = %q", m.Context())
	}
	assertViewFits(t, m, 80, 20)

	// 镜像页 Esc 返回主屏，而不是主菜单。
	m, cmd := updateModel(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.screen != screenTargets || cmd != nil {
		t.Fatalf("镜像页 Esc 应回主屏：screen=%v cmd=%v", m.screen, cmd)
	}
	m.targetCursor = position
	m, _ = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})

	// Enter 弹二次确认。
	m, _ = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.confirm == nil || m.confirm.kind != confirmSwitch {
		t.Fatalf("没有弹出切换确认框: %+v", m.confirm)
	}
	assertViewFits(t, m, 80, 20)

	// y 确认 → 执行写入命令。
	m, writeCmd := updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if writeCmd == nil {
		t.Fatal("确认后应返回写入命令")
	}
	result, ok := writeCmd().(writeResultMsg)
	if !ok {
		t.Fatal("写入命令返回的消息类型不对")
	}
	if result.err != nil {
		t.Fatalf("写入失败: %v", result.err)
	}
	if result.successes != 1 {
		t.Fatalf("成功数 = %d，期望 1", result.successes)
	}
	m, _ = updateModel(t, m, result)
	if !strings.Contains(m.notice, "已切换为") || !strings.Contains(m.notice, "pkg update") {
		t.Fatalf("写入后提示不符合 SPEC MR-10：%q", m.notice)
	}
	assertViewFits(t, m, 80, 20)

	data, err := os.ReadFile(filepath.Join(home, ".config", "pip", "pip.conf"))
	if err != nil {
		t.Fatalf("读取 pip.conf 失败: %v", err)
	}
	if !strings.Contains(string(data), "index-url = https://pypi.tuna.tsinghua.edu.cn/simple") {
		t.Fatalf("pip.conf 未写入镜像地址:\n%s", string(data))
	}
	backups, err := ListBackups(context.Background(), opts)
	if err != nil {
		t.Fatalf("读取备份失败: %v", err)
	}
	if len(backups) != 1 || backups[0].TargetID != "pip" {
		t.Fatalf("写入前没有正确备份: %+v", backups)
	}
}

func TestModelBackupsScreen(t *testing.T) {
	t.Parallel()
	m := New(testOptions(t))
	m, _ = updateModel(t, m, tea.WindowSizeMsg{Width: 80, Height: 20})
	// 直接切到备份屏（无备份时应显示「暂无备份」）。
	m.screen = screenBackups
	m.backups = nil
	m.setNotice(noticeNoBackups, false)
	assertViewFits(t, m, 80, 20)
	if m.Context() != contextBackups {
		t.Fatalf("备份屏 Context = %q，期望 %q", m.Context(), contextBackups)
	}
	_, cmd := updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		t.Fatal("无备份时 Enter 不应产生动作")
	}
}

func TestModelAutoWriteShowsMirrorName(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	pipDir := filepath.Join(home, ".config", "pip")
	if err := os.MkdirAll(pipDir, 0o755); err != nil {
		t.Fatalf("创建 pip 目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pipDir, "pip.conf"), []byte("[global]\nindex-url = https://old/\n"), 0o644); err != nil {
		t.Fatalf("写 pip.conf 失败: %v", err)
	}
	opts := Options{
		HomeDir: home,
		LookPath: func(name string) (string, error) {
			if name == "pip" {
				return "/usr/bin/pip", nil
			}
			return "", os.ErrNotExist
		},
		Now: func() time.Time { return fixedTime },
	}
	m := New(opts)
	m.width, m.height = 80, 20

	var pipState targetState
	for _, state := range m.targets {
		if state.target.ID == "pip" {
			pipState = state
		}
	}
	pipState.availability = Available
	pipState.results = make([]ProbeResult, len(pipState.target.Mirrors))
	pipState.results[0] = ProbeResult{Measured: true, LatencyMS: 12}
	m.targets = []targetState{pipState}
	m.order = []int{0}
	m.targetCursor = 0

	events := make(chan probeEvent, 2)
	m.probeEvents = events
	m.running = true
	m.pendingAuto = true
	m.probeTotal = 1
	close(events)
	m, _ = updateModel(t, m, probeEventMsg{ok: false, ch: events})
	if m.confirm == nil || m.confirm.kind != confirmAuto {
		t.Fatalf("测速结束后应弹出自动确认，实际 %+v", m.confirm)
	}
	if lines := m.overlayConfirm(nil, 80, 20); strings.Count(strings.Join(lines, "\n"), "执行前会自动备份") != 1 {
		t.Fatalf("自动切换确认框的备份提示应只出现一次：%q", strings.Join(lines, "\n"))
	}
	m, cmd := updateModel(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if !m.writing {
		t.Fatal("确认后应进入写入中状态")
	}
	if cmd == nil {
		t.Fatal("确认后应返回写入命令")
	}
	result, ok := cmd().(writeResultMsg)
	if !ok {
		t.Fatal("写入命令返回的消息类型不对")
	}
	if result.mirrorName == "" {
		t.Fatal("自动切换结果缺少镜像名（单目标时提示会出现空白）")
	}
	m, _ = updateModel(t, m, result)
	if m.writing {
		t.Fatal("写入结果到达后应清除写入中状态")
	}
	if strings.Contains(m.notice, "已切换为 ，") || !strings.Contains(m.notice, "清华 TUNA") {
		t.Fatalf("自动切换成功提示不正确：%q", m.notice)
	}
}

func TestModelWritingBusyAndCancel(t *testing.T) {
	t.Parallel()
	m := New(testOptions(t))
	m.width, m.height = 80, 20
	ctx, cancel := m.beginWrite(time.Second)
	defer cancel()
	if !m.writing {
		t.Fatal("beginWrite 后应进入写入中状态")
	}
	m, _ = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if !m.writing || m.confirm != nil {
		t.Fatalf("写入中 Enter 不应触发新操作：writing=%v confirm=%+v", m.writing, m.confirm)
	}
	if m.notice != noticeWritingBusy {
		t.Fatalf("写入中提示 = %q，期望 %q", m.notice, noticeWritingBusy)
	}
	if m.Hints()[0].Keys != "Ctrl+C" {
		t.Fatalf("写入中底栏应提示可取消: %+v", m.Hints())
	}
	m, _ = updateModel(t, m, tea.KeyMsg{Type: tea.KeyCtrlC})
	select {
	case <-ctx.Done():
	default:
		t.Fatal("Ctrl+C 应取消写入 ctx")
	}
	if m.notice != noticeWriteCanceling {
		t.Fatalf("取消中提示 = %q", m.notice)
	}
	m, _ = updateModel(t, m, writeResultMsg{err: context.Canceled})
	if m.writing {
		t.Fatal("取消结果到达后应清除写入中状态")
	}
}

func TestModelCloseCancels(t *testing.T) {
	t.Parallel()
	m := New(testOptions(t))
	root := m.rootContext()
	probeCanceled := false
	m.cancel = func() { probeCanceled = true }
	m.Close()
	if !probeCanceled {
		t.Fatal("Close 应取消在途测速")
	}
	select {
	case <-root.Done():
	default:
		t.Fatal("Close 应取消模块级 ctx（同步时间在途请求）")
	}
	m.Close() // 幂等
}

func TestModelSyncRetryBackoff(t *testing.T) {
	t.Parallel()
	now := fixedTime
	opts := testOptions(t)
	opts.Now = func() time.Time { return now }
	m := New(opts)
	m.width, m.height = 80, 20
	m.mirrorTarget = 0
	for _, mirror := range m.targets[0].target.Mirrors {
		m.syncCache[mirror.BaseURL] = syncEntry{fetchedAt: now, failed: true}
	}
	if cmd := m.ensureSyncTimes(); cmd != nil {
		t.Fatal("同步时间失败后 30s 内不应重试（避免一次抖动缓存 5 分钟）")
	}
	now = fixedTime.Add(syncRetryBackoff + time.Second)
	if cmd := m.ensureSyncTimes(); cmd == nil {
		t.Fatal("短退避到期后应重试同步时间")
	}
}

func TestModelBackupsAsyncLoad(t *testing.T) {
	t.Parallel()
	m := New(testOptions(t))
	m.width, m.height = 80, 20
	cmd := m.openBackups()
	if cmd == nil {
		t.Fatal("打开备份屏应返回异步读取命令")
	}
	if m.screen != screenBackups || !m.backupsLoading {
		t.Fatalf("未进入备份加载状态：screen=%v loading=%v", m.screen, m.backupsLoading)
	}
	m, _ = updateModel(t, m, cmd())
	if m.backupsLoading {
		t.Fatal("读取完成后应清除 loading")
	}
	if m.notice != noticeNoBackups {
		t.Fatalf("无备份时提示 = %q，期望 %q", m.notice, noticeNoBackups)
	}
}

func TestModelWidthTiers(t *testing.T) {
	t.Parallel()
	m := New(testOptions(t)) // 所有命令不存在 → 全部为不可用行
	m.width, m.height = 80, 20
	wide := plainText(m.View())
	if !strings.Contains(wide, reasonNotInstalled) {
		t.Fatalf("≥60 列应同行显示不可用原因：\n%s", wide)
	}
	m.width = 45
	narrow := plainText(m.View())
	if strings.Contains(narrow, reasonNotInstalled) {
		t.Fatalf("<60 列应只留必要列，不应显示原因列：\n%s", narrow)
	}
	assertViewFits(t, m, 45, 20)
}

func TestModelResortKeepsCursor(t *testing.T) {
	t.Parallel()
	m := New(testOptions(t))
	m.targets = []targetState{
		{target: Target{ID: "a"}, availability: Available, results: []ProbeResult{{Measured: true, LatencyMS: 50}}},
		{target: Target{ID: "b"}, availability: Available, results: []ProbeResult{{Measured: true, LatencyMS: 10}}},
	}
	m.order = []int{0, 1}
	m.targetCursor = 1 // 选中 a
	m.resortTargets()
	id, ok := m.selectedTargetID()
	if !ok || id != "a" {
		t.Fatalf("排序后选中的目标变了：id=%q ok=%v cursor=%d order=%v", id, ok, m.targetCursor, m.order)
	}
}

func TestModelColumnTiers(t *testing.T) {
	t.Parallel()
	m := New(testOptions(t))
	m.width, m.height = 80, 20
	m.targets[0].availability = Available
	m.targets[0].results[0] = ProbeResult{Measured: true, LatencyMS: 12}
	m.order = []int{0}
	m.targetCursor = 0
	wide := plainText(m.View())
	if !strings.Contains(wide, "清华 TUNA") {
		t.Fatalf("≥80 列应显示镜像名：\n%s", wide)
	}
	m.width = 70
	mid := plainText(m.View())
	if strings.Contains(mid, "清华 TUNA") {
		t.Fatalf("60–79 列应收起镜像名：\n%s", mid)
	}
	if !strings.Contains(mid, "12ms") {
		t.Fatalf("60–79 列仍应显示延迟：\n%s", mid)
	}

	// 镜像页的「最后同步时间」列同样按宽度分档。
	m.screen = screenMirrors
	m.mirrorTarget = 0
	m.mirrorOrder = []int{0}
	m.mirrorCursor = 0
	m.syncCache[m.targets[0].target.Mirrors[0].BaseURL] = syncEntry{
		fetchedAt: fixedTime,
		ok:        true,
		value:     time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
	}
	m.width = 80
	if !strings.Contains(plainText(m.View()), "2026-12-01") {
		t.Fatalf("≥80 列镜像页应显示同步时间：\n%s", plainText(m.View()))
	}
	m.width = 70
	if strings.Contains(plainText(m.View()), "2026-12-01") {
		t.Fatalf("60–79 列镜像页应收起同步时间：\n%s", plainText(m.View()))
	}
}

// colorModeHelperEnv 标记彩色模式子进程（父测试用 CLICOLOR_FORCE=1 启动子进程）。
const colorModeHelperEnv = "TRUX_MIRROR_COLOR_HELPER"

// TestMirrorColorModeKeepsNoticeAndProgress 在真实彩色模式（CLICOLOR_FORCE=1）下
// 运行子进程断言：notice/进度尾部字符不被截断、无被切断的 ANSI 残留。
func TestMirrorColorModeKeepsNoticeAndProgress(t *testing.T) {
	t.Parallel()
	if os.Getenv(colorModeHelperEnv) == "1" {
		t.Skip("彩色模式断言在子进程 TestMirrorColorModeChild 中执行")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestMirrorColorModeChild$", "-test.v")
	cmd.Env = append(envWithout(os.Environ(), "NO_COLOR", "CLICOLOR", "CLICOLOR_FORCE", "TERM", colorModeHelperEnv),
		"CLICOLOR_FORCE=1", "TERM=xterm-256color", colorModeHelperEnv+"=1")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("彩色模式子进程失败: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "--- PASS: TestMirrorColorModeChild") {
		t.Fatalf("彩色模式子进程没有真正执行断言（可能被跳过）：\n%s", output)
	}
}

// TestMirrorColorModeChild 只在彩色模式子进程中运行（父测试负责启动）。
func TestMirrorColorModeChild(t *testing.T) {
	if os.Getenv(colorModeHelperEnv) != "1" {
		t.Skip("仅由 TestMirrorColorModeKeepsNoticeAndProgress 在 CLICOLOR_FORCE=1 下启动")
	}
	m := New(testOptions(t))
	m.width, m.height = 40, 14
	m.targets[0].availability = Available
	m.targets[0].results[0] = ProbeResult{Measured: true, LatencyMS: 12}
	m.running = true
	m.probeDone = 2
	m.probeTotal = 4
	m.notice = "尾部字符ABC"
	view := m.View()
	if !strings.Contains(view, "\x1b[") {
		t.Fatalf("子进程未进入彩色模式，view=%q", view)
	}
	plain := plainText(view)
	for _, want := range []string{"尾部字符ABC", "已测 2/4"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("彩色模式丢失尾部字符 %q：\n%s", want, plain)
		}
	}
	// plainText 会剥掉完整 ANSI 序列；仍残留 ESC 说明序列被截断（丢 reset）。
	if strings.Contains(plain, "\x1b") {
		t.Fatalf("存在被切断的 ANSI 残留：%q", plain)
	}
	for index, line := range strings.Split(plain, "\n") {
		if got := ui.Width(line); got > m.width {
			t.Fatalf("第 %d 行可见宽度 %d 超过 %d：%q", index, got, m.width, line)
		}
	}

	// 不可用项视觉（U-04）：红色 `* `（不参与灰显）+ 灰显名称/原因，40/60/80 列不越界。
	for _, width := range []int{40, 60, 80} {
		m.width, m.height = width, 20
		raw, ok := rawLineContaining(m.View(), "pip")
		if !ok {
			t.Fatalf("%d 列找不到不可用项 pip 行：\n%s", width, plainText(m.View()))
		}
		if !strings.HasPrefix(raw, ui.UnavailableMark()) {
			t.Fatalf("%d 列不可用项应以红色 `* ` 开头：%q", width, raw)
		}
		if strings.HasPrefix(raw, "\x1b[2m* ") {
			t.Fatalf("%d 列星号不应参与灰显：%q", width, raw)
		}
		rest := strings.TrimPrefix(raw, ui.UnavailableMark())
		if !strings.HasPrefix(rest, "\x1b[2m") {
			t.Fatalf("%d 列星号后的文字/原因应灰显：%q", width, raw)
		}
		plainLine := plainText(raw)
		if !strings.HasPrefix(plainLine, "* pip") {
			t.Fatalf("%d 列不可用项纯文本前缀不对：%q", width, plainLine)
		}
		hasReason := strings.Contains(plainLine, reasonNotInstalled)
		if width >= 60 && !hasReason {
			t.Fatalf("%d 列不可用原因应在同行：%q", width, plainLine)
		}
		if width < 60 && hasReason {
			t.Fatalf("%d 列不应同行显示原因（走 Enter 提示）：%q", width, plainLine)
		}
		if got := ui.Width(plainLine); got > width {
			t.Fatalf("%d 列不可用项行宽 %d 越界：%q", width, got, plainLine)
		}
	}
}

func TestModelSanitizesExternalText(t *testing.T) {
	t.Parallel()
	m := New(testOptions(t))
	m.width, m.height = 80, 20
	m.notice = "错误\x1b[31m红\x07\n第二行"
	view := plainText(m.View())
	if strings.Contains(view, "\x1b") {
		t.Fatalf("notice 中的 ESC 未净化：%q", view)
	}
	if strings.ContainsRune(view, 0x07) {
		t.Fatalf("notice 中的控制字符未净化：%q", view)
	}
	if !strings.Contains(view, "第二行") {
		t.Fatalf("notice 第二行丢失：\n%s", view)
	}

	// 备份 TargetID 来自 meta.json（外部数据），同样必须净化。
	m.screen = screenBackups
	m.backups = []Backup{{Dir: "/tmp/x", Time: fixedTime, TargetID: "apt\x1b[31mBAD\nEVIL"}}
	backupView := plainText(m.View())
	if strings.Contains(backupView, "\x1b") {
		t.Fatalf("备份 TargetID 中的 ESC 未净化：%q", backupView)
	}
	if !strings.Contains(backupView, "EVIL") {
		t.Fatalf("备份 TargetID 内容丢失：\n%s", backupView)
	}

	// 二次确认框里的备份信息同样净化（路径/目标名来自外部数据）。
	m.screen = screenTargets
	m.confirm = &confirmState{kind: confirmRollback, backup: m.backups[0]}
	confirmView := plainText(m.View())
	if strings.Contains(confirmView, "\x1b") || strings.ContainsRune(confirmView, 0x07) {
		t.Fatalf("确认框中的外部文本未净化：%q", confirmView)
	}
}

// envWithout 返回去掉指定键后的环境变量列表（用于子进程测试的 env -u 语义）。
func envWithout(env []string, keys ...string) []string {
	out := make([]string, 0, len(env))
	for _, item := range env {
		drop := false
		for _, key := range keys {
			if strings.HasPrefix(item, key+"=") {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, item)
		}
	}
	return out
}

// TestModelUnavailableVisuals 验证不可用项 `* ` 前缀 + 灰显文字/原因在 40/60/80 列下的布局（U-04）。
func TestModelUnavailableVisuals(t *testing.T) {
	t.Parallel()
	m := New(testOptions(t)) // 所有命令不存在 → 全部不可用
	m.height = 20
	for _, width := range []int{40, 60, 80} {
		m.width = width
		assertViewFits(t, m, width, 20)
		raw, ok := rawLineContaining(m.View(), "apt (pkg)")
		if !ok {
			t.Fatalf("%d 列找不到 apt (pkg) 行：\n%s", width, plainText(m.View()))
		}
		plain := plainText(raw)
		if !strings.HasPrefix(plain, "* apt (pkg)") {
			t.Fatalf("%d 列不可用项前缀不对：%q", width, plain)
		}
		reasonIndex := strings.Index(plain, reasonNotInstalled)
		if width >= 60 {
			if reasonIndex < 0 {
				t.Fatalf("%d 列原因应在同行：%q", width, plain)
			}
			// 原因与文字之间至少两个空格（U-04）。
			if spaces := countTrailingSpaces(plain[:reasonIndex]); spaces < 2 {
				t.Fatalf("%d 列原因与文字之间空格 %d < 2：%q", width, spaces, plain)
			}
		} else if reasonIndex >= 0 {
			t.Fatalf("%d 列不应同行显示原因：%q", width, plain)
		}
	}
	// <60 列时原因改为 Enter 提示。
	m.width = 40
	m.targetCursor = 1 // apt（order 稳定，第一项即 apt）
	m, _ = updateModel(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if !strings.Contains(m.notice, reasonNotInstalled) {
		t.Fatalf("窄屏 Enter 应提示不可用原因，实际 %q", m.notice)
	}
}

// TestModelBug011BackupHintOnce 确认「执行前会自动备份」在切换/自动确认框中各只出现一次，
// 且单目标切换文案保持不变。
func TestModelBug011BackupHintOnce(t *testing.T) {
	t.Parallel()
	m := New(testOptions(t))
	m.width, m.height = 80, 20

	m.confirm = &confirmState{kind: confirmSwitch, targetIndex: 0, mirrorIndex: 0}
	switchText := strings.Join(m.overlayConfirm(nil, 80, 20), "\n")
	if got := strings.Count(switchText, "执行前会自动备份"); got != 1 {
		t.Fatalf("单目标切换确认框备份提示出现 %d 次，期望 1 次：\n%s", got, switchText)
	}
	if !strings.Contains(switchText, confirmBackupLabel) {
		t.Fatalf("单目标切换文案缺少原备份提示：\n%s", switchText)
	}

	m.confirm = &confirmState{kind: confirmAuto, plan: []autoItem{
		{targetIndex: 0, mirrorIndex: 0, latencyMS: 12},
		{targetIndex: 1, mirrorIndex: 0, latencyMS: 20},
	}}
	autoText := strings.Join(m.overlayConfirm(nil, 80, 20), "\n")
	if got := strings.Count(autoText, "执行前会自动备份"); got != 1 {
		t.Fatalf("自动切换确认框备份提示出现 %d 次，期望 1 次：\n%s", got, autoText)
	}
	if !strings.Contains(autoText, "将修改") {
		t.Fatalf("自动切换确认框缺少文件数说明：\n%s", autoText)
	}
}

// rawLineContaining 返回第一条纯文本包含 substr 的原始（可能着色的）行。
func rawLineContaining(view, substr string) (string, bool) {
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(plainText(line), substr) {
			return line, true
		}
	}
	return "", false
}

// countTrailingSpaces 返回 s 末尾连续空格数。
func countTrailingSpaces(s string) int {
	return len(s) - len(strings.TrimRight(s, " "))
}
