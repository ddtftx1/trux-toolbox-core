// modulefactory.go 把主菜单的模块键映射到具体模块实现（接线层）。
package app

import (
	"bytes"
	"context"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/download"
	"github.com/ddtftx1/trux-toolbox-core/internal/executil"
	"github.com/ddtftx1/trux-toolbox-core/internal/files"
	"github.com/ddtftx1/trux-toolbox-core/internal/mirror"
	"github.com/ddtftx1/trux-toolbox-core/internal/netprobe"
	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
	"github.com/ddtftx1/trux-toolbox-core/internal/ui"
	"github.com/ddtftx1/trux-toolbox-core/internal/vf"
	"github.com/ddtftx1/trux-toolbox-core/internal/xd"
)

// lookPath 是 Termux 安全的可执行文件查找（避免 faccessat2 触发 SIGSYS）。
var lookPath = executil.LookPath

// newVFModule/newXDModule 是融合模块构造入口；测试可替换以检查注入的
// 启用包列表（HashPacks / ArchivePacks，PK-23）。
var (
	newVFModule = func(opts vf.Options) ui.Module { return vf.New(opts) }
	newXDModule = func(opts xd.Options) ui.Module { return xd.New(opts) }
)

// packDoneMsg 是附加包子进程结束后的回调消息。
type packDoneMsg struct {
	pkg    packs.Package
	err    error
	stdout string
	stderr string
	// truncated 表示附加包输出超过捕获上限，错误屏需要提示（PK-05）。
	truncated bool
	// fromFiles 表示从文件管理器「扩展…」发起：完成后保留文件管理器，
	// 不跳回主菜单（K-EXT）。
	fromFiles bool
}

// runPackRequest 是文件管理器 RunExtension 产生的调用请求；
// 根模型收到后挂起 TUI 执行附加包，完成后保留文件管理器模块。
type runPackRequest struct {
	pkg packs.Package
	ctx packs.InvokeContext
}

// newPackCommand 构造附加包命令；测试可替换以捕获 Request（含 context，PK-19）。
var newPackCommand = packs.NewCommandWithStderr

// newModule 返回模块实例与需要展示的降级提示。
// 只有下载模块需要跨菜单保留任务，其余每次重建，
// 使文件管理回到主目录、网络模块清空上次结果、设置/关于读到最新配置。
func (m Model) newModule(key string) (ui.Module, bool, string) {
	if key != moduleDownload {
		return m.createModule(key)
	}
	if cached, ok := m.modules[key]; ok {
		return cached, true, ""
	}
	module, ok, warning := m.createModule(key)
	if ok {
		m.modules[key] = module
	}
	return module, ok, warning
}

// createModule 按模块键构造新模块实例；ok=false 表示尚未接入。
// 第二个返回值是环境降级提示（如取不到 HomeDir），由调用方展示（A-11）。
func (m Model) createModule(key string) (ui.Module, bool, string) {
	home, homeErr := os.UserHomeDir()
	homeWarning := ""
	if homeErr != nil {
		homeWarning = noticeHomeDirFailed
	}
	picker := files.Options{
		StartDir:  home,
		SortStore: fileSortStore{dir: m.configDir},
		LookPath:  lookPath,
	}
	switch key {
	case moduleFiles:
		runExtension := func(pkg packs.Package, dir string, selected []string, multi bool) tea.Cmd {
			return runExtensionCmd(pkg, dir, selected, multi)
		}
		return files.New(files.Options{
			StartDir:     home,
			SortStore:    fileSortStore{dir: m.configDir},
			LookPath:     lookPath,
			Extensions:   m.extensions,
			RunExtension: runExtension,
		}), true, homeWarning
	case moduleVF:
		return newVFModule(vf.Options{
			HomeDir:       home,
			LookPath:      lookPath,
			PickerOptions: picker,
			HashPacks:     m.enabledPacks,
		}), true, homeWarning
	case moduleXD:
		return newXDModule(xd.Options{
			HomeDir:       home,
			LookPath:      lookPath,
			PickerOptions: picker,
			ArchivePacks:  m.enabledPacks,
		}), true, homeWarning
	case moduleMirror:
		return mirror.New(mirror.Options{
			Resolver: NewResolver(),
			HomeDir:  home,
			Prefix:   os.Getenv("PREFIX"),
			LookPath: lookPath,
		}), true, homeWarning
	case modulePing:
		return netprobe.NewPing(netprobe.Options{Resolver: NewResolver()}), true, ""
	case moduleDNS:
		return netprobe.NewDNS(netprobe.Options{Resolver: NewResolver()}), true, ""
	case moduleDownload:
		return download.New(download.Options{Resolver: NewResolver(), HomeDir: home}), true, homeWarning
	case moduleSettings:
		return newSettingsModel(m.configDir, m.currentIMEHint()), true, ""
	case modulePackManager:
		packsDir := m.packsDir
		if packsDir == "" {
			packsDir = packs.DefaultDir()
		}
		return newPackManager(packManagerOptions{
			PacksDir:  packsDir,
			ConfigDir: m.configDir,
			LookPath:  lookPath,
		}), true, ""
	case moduleAbout:
		return newAboutModel(m.version, m.scanErrors), true, ""
	default:
		return nil, false, ""
	}
}

// currentIMEHint 返回配置文件里的 IME 提示开关（字段缺失视为开）。
func (m Model) currentIMEHint() bool {
	if m.configDir == "" {
		return true
	}
	cfg, _ := loadConfig(m.configDir)
	enabled := cfg.UI.IMEHintEnabled
	return enabled == nil || *enabled
}

// runExtensionCmd 把文件管理器「扩展…」的选择转成 runPackRequest 消息（PK-19）。
func runExtensionCmd(pkg packs.Package, dir string, selected []string, multi bool) tea.Cmd {
	invokeCtx := packs.InvokeContext{
		Source:   packs.InvokeSourceFM,
		Dir:      dir,
		Selected: selected,
		Multi:    multi,
	}
	return func() tea.Msg {
		return runPackRequest{pkg: pkg, ctx: invokeCtx}
	}
}

// runPack 是主菜单独立入口（extra_menu）的调用：context.source=menu（PK-19）。
func (m Model) runPack(pkg packs.Package) (tea.Model, tea.Cmd) {
	return m.startPack(pkg, packs.InvokeContext{Source: packs.InvokeSourceMenu}, false)
}

// runStoragePack 是 MM-01a 的「本地存储」入口：argv 固定为 ["--op","storage"]，
// context.source=menu / action=storage，界面由包自己通过 TTY 绘制（PK-12/PK-23）。
func (m Model) runStoragePack(pkg packs.Package) (tea.Model, tea.Cmd) {
	invokeCtx := packs.InvokeContext{
		Source: packs.InvokeSourceMenu,
		Action: packActionStorage,
	}
	return m.startPackWithArgs(pkg, []string{"--op", packActionStorage}, invokeCtx, false)
}

// startPack 用 tea.ExecProcess 挂起 TUI 执行附加包（PK-02）。
// fromFiles=true 时请求带 context.source=fm，完成后保留文件管理器（K-EXT）。
func (m Model) startPack(pkg packs.Package, invokeCtx packs.InvokeContext, fromFiles bool) (tea.Model, tea.Cmd) {
	return m.startPackWithArgs(pkg, pkg.Args, invokeCtx, fromFiles)
}

// startPackWithArgs 与 startPack 相同，但允许调用方覆盖 Request.Argv
// （融合调用如 storage/hash 需要主包追加参数，PK-23）。
func (m Model) startPackWithArgs(pkg packs.Package, args []string, invokeCtx packs.InvokeContext, fromFiles bool) (tea.Model, tea.Cmd) {
	var stdout, stderr bytes.Buffer
	cwd, cwdErr := os.Getwd()
	if cwdErr != nil {
		if fromFiles {
			m.alert = noticeGetwdFailed
		} else {
			m.notice = noticeGetwdFailed
		}
	} else {
		m.notice = ""
	}
	if args == nil {
		args = []string{}
	}
	req := packs.Request{
		Schema:  1,
		Op:      "invoke",
		Argv:    args,
		Env:     map[string]string{"TERM": os.Getenv("TERM")},
		Cwd:     cwd,
		Context: &invokeCtx,
	}
	cmd, err := newPackCommand(context.Background(), pkg, req, &stdout, &stderr)
	if err != nil {
		if fromFiles {
			m.alert = noticePackRunFailedPrefix + err.Error()
		} else {
			m.notice = noticePackRunFailedPrefix + err.Error()
		}
		return m, nil
	}
	return m, tea.ExecProcess(cmd, func(runErr error) tea.Msg {
		// 命令结束后必须先 Release：停 manifest 超时定时器、释放 context，
		// 并取回限长捕获的尾部输出（旧 writer 在未截断时仍可直接读取）。
		capture := packs.Release(cmd)
		if capture.Stdout == "" {
			capture.Stdout = stdout.String()
		}
		if capture.Stderr == "" {
			capture.Stderr = stderr.String()
		}
		return packDoneMsg{
			pkg:       pkg,
			err:       runErr,
			stdout:    capture.Stdout,
			stderr:    capture.Stderr,
			truncated: capture.StdoutTruncated || capture.StderrTruncated,
			fromFiles: fromFiles,
		}
	})
}

// applyPackResult 解析附加包结果行：有结果行时以协议响应为准（即使退出码非 0），
// 只有“非 0 退出且无结果行”才按崩溃展示错误屏 + stderr 尾部（PK-14）。
func (m *Model) applyPackResult(msg packDoneMsg) {
	resp, parseErr := packs.ParseResult(msg.stdout)
	switch {
	case parseErr == nil:
		if !resp.OK {
			m.alert = packAlert(resp.Error, msg.stderr, msg.truncated)
		} else if msg.fromFiles {
			// K-EXT：成功后退回文件管理器；根模型不跳菜单（模块保持不变）。
			m.notice = packExtensionReturned
		}
	case msg.err != nil:
		m.alert = packAlert(msg.err.Error(), msg.stderr, msg.truncated)
	default:
		m.alert = packAlert(parseErr.Error(), msg.stderr, msg.truncated)
	}
}

// packAlert 拼装错误屏文案（含 stderr 尾部 20 行）。
func packAlert(reason, stderr string, truncated bool) string {
	lines := []string{packInvokeError, reason}
	if strings.TrimSpace(reason) == "" {
		lines = lines[:1]
	}
	if truncated {
		lines = append(lines, packOutputTruncated)
	}
	if tail := packs.StderrTail(stderr); strings.TrimSpace(tail) != "" {
		lines = append(lines, "", tail)
	}
	return strings.Join(lines, "\n")
}
