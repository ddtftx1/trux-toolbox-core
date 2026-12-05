// fusion.go 实现 M8 融合扩展格式：把附加包声明的归档格式叠加进 XD 的解压/压缩
// 格式表，并按扩展名把执行分派给 archive（内置）或 packrun（附加包，PK-23）。
package xd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/archive"
	"github.com/ddtftx1/trux-toolbox-core/internal/packrun"
	"github.com/ddtftx1/trux-toolbox-core/internal/packs"
)

// tickMsg 是执行屏的秒级心跳（用于外部工具/附加包的「已运行时长」）。
type tickMsg struct {
	runID int
}

// normalizeExt 归一化附加包声明的扩展名：小写、带前导点；非法返回空串。
func normalizeExt(ext string) string {
	ext = strings.ToLower(strings.TrimSpace(ext))
	if ext == "" {
		return ""
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	return ext
}

// providerFormatSpecs 把附加包归档能力转换为 archive.FormatSpec 列表。
//
// Owner 是 manifest name；Exts 为该能力的扩展名（通常单项）。不按扩展名去重：
// 同一扩展名由多个包声明时由调用方决定优先级（检测按最长后缀，同长度先出现者）。
func (m *Model) providerFormatSpecs(op string) []archive.FormatSpec {
	providers := packs.ArchiveFormatProviders(m.opts.ArchivePacks, op)
	specs := make([]archive.FormatSpec, 0, len(providers))
	for _, provider := range providers {
		ext := normalizeExt(provider.Ext)
		if ext == "" {
			continue
		}
		specs = append(specs, archive.FormatSpec{
			Name:  strings.TrimPrefix(ext, "."),
			Exts:  []string{ext},
			Owner: provider.Pack,
			Kind:  op,
		})
	}
	return specs
}

// archivePackByName 按 manifest name 查找 ArchivePacks 中的包。
func (m *Model) archivePackByName(name string) (packs.Package, bool) {
	for index := range m.opts.ArchivePacks {
		if m.opts.ArchivePacks[index].Name == name {
			return m.opts.ArchivePacks[index], true
		}
	}
	return packs.Package{}, false
}

// hasArchiveCapability 报告 ArchivePacks 中是否存在任何归档能力（解压或压缩）。
//
// 用于 M8 的灰字提示：没有任何归档能力包时，才提示「部分文件格式需安装附加包」。
func (m *Model) hasArchiveCapability() bool {
	if len(packs.ArchiveFormatProviders(m.opts.ArchivePacks, archive.FormatOpUnpack)) > 0 {
		return true
	}
	return len(packs.ArchiveFormatProviders(m.opts.ArchivePacks, archive.FormatOpPack)) > 0
}

// detectUnpackSpec 按「内置格式 + 附加包解压格式」检测归档格式（最长后缀优先）。
func (m *Model) detectUnpackSpec(path string) (archive.FormatSpec, bool) {
	return archive.DetectFormatSpec(path, m.providerFormatSpecs(archive.FormatOpUnpack))
}

// detectPackExecution 按输出扩展名决定压缩执行方式（SPEC XC-03）：
// 先在所有附加包压缩格式中按最长后缀匹配；再匹配内置压缩格式（zip/7z/tar.gz）。
func (m *Model) detectPackExecution(path string) (archive.FormatSpec, bool) {
	lower := strings.ToLower(path)
	bestLen := 0
	var best archive.FormatSpec
	found := false
	consider := func(specs []archive.FormatSpec) {
		for _, spec := range specs {
			for _, ext := range spec.Exts {
				normalized := normalizeExt(ext)
				if len(normalized) <= bestLen {
					continue
				}
				if !strings.HasSuffix(lower, normalized) {
					continue
				}
				best = spec
				bestLen = len(normalized)
				found = true
			}
		}
	}
	consider(m.providerFormatSpecs(archive.FormatOpPack))
	consider(archive.BuiltinFormats(archive.FormatOpPack))
	return best, found
}

// specPrimaryExt 返回格式的首个扩展名（用于默认输出名/提示）。
func specPrimaryExt(spec archive.FormatSpec) string {
	if len(spec.Exts) == 0 {
		return ""
	}
	return normalizeExt(spec.Exts[0])
}

// specMatchedExt 返回 path 命中的该格式最长扩展名；未命中返回空串。
func specMatchedExt(path string, spec archive.FormatSpec) string {
	lower := strings.ToLower(path)
	best := ""
	for _, ext := range spec.Exts {
		normalized := normalizeExt(ext)
		if normalized == "" || !strings.HasSuffix(lower, normalized) {
			continue
		}
		if len(normalized) > len(best) {
			best = normalized
		}
	}
	return best
}

// defaultTargetDirForSpec 返回扩展格式解压的默认目标目录：去掉命中的完整扩展名。
func defaultTargetDirForSpec(archivePath string, spec archive.FormatSpec) string {
	matched := specMatchedExt(archivePath, spec)
	if matched == "" {
		return defaultTargetDir(archivePath)
	}
	dir := filepath.Dir(archivePath)
	base := filepath.Base(archivePath)
	if len(base) <= len(matched) {
		return filepath.Join(dir, fallbackTargetName)
	}
	stem := strings.TrimSpace(base[:len(base)-len(matched)])
	if stem == "" || stem == "." || stem == ".." {
		stem = fallbackTargetName
	}
	return filepath.Join(dir, stem)
}

// formatForSpecName 把内置格式名映射为 archive.Format；未知返回 Unknown。
func formatForSpecName(name string) archive.Format {
	switch name {
	case "zip":
		return archive.Zip
	case "7z":
		return archive.SevenZ
	case "tar.gz":
		return archive.TarGz
	case "rar":
		return archive.Rar
	default:
		return archive.Unknown
	}
}

// packResultError 把附加包 ok=false 的结果转成可展示错误。
func packResultError(result packrun.Result) error {
	if result.Error != "" {
		return errors.New(result.Error)
	}
	return fmt.Errorf(packFailedFmt, result.Exit)
}

// startUnpackTask 按已检测的格式分派解压：附加包格式走 packrun，内置走 archive。
func (m *Model) startUnpackTask(target string) tea.Cmd {
	if m.pendingUnpackSpec.Owner != "" {
		return m.startPackUnpack(target)
	}
	return m.startExtract(target, false)
}

// startCompressTask 按输出扩展名命中的格式分派压缩：附加包格式走 packrun，内置走 archive。
func (m *Model) startCompressTask(dst string, spec archive.FormatSpec) tea.Cmd {
	if spec.Owner != "" {
		return m.startPackCompress(dst, spec)
	}
	return m.startCompress(dst)
}

// startPackUnpack 以融合模式调用附加包解压（进度未知，结果由 packrun 返回）。
func (m *Model) startPackUnpack(target string) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	m.runID++
	runID := m.runID
	m.cancel = cancel
	m.events = make(chan tea.Msg, eventBuffer)
	m.targetPath = target
	m.runningMode = modeExtract
	m.resultMode = modeExtract
	m.runningProvider = true
	m.runningDone = 0
	m.runningTotal = 0
	m.logs = nil
	m.phase = 0
	m.screen = screenRunning

	spec := m.pendingUnpackSpec
	source := m.archivePath
	events := m.events
	pkg, found := m.archivePackByName(spec.Owner)

	go func() {
		defer close(events)
		var err error
		if !found {
			err = fmt.Errorf(packMissingFmt, spec.Owner)
		} else {
			// 进度未知：先发一次 (0,0) 让执行屏显示不确定进度条。
			select {
			case events <- progressMsg{runID: runID, done: 0, total: 0}:
			default:
			}
			argv := []string{"--op", "unpack", "--src", source, "--dest", target}
			result, runErr := packrun.Run(ctx, pkg, argv, packrun.InvokeContext{
				Source:   packs.InvokeSourceXD,
				Action:   "unpack",
				Selected: []string{source},
			})
			switch {
			case runErr != nil:
				err = runErr
			case !result.OK:
				err = packResultError(result)
			}
		}
		events <- doneMsg{runID: runID, err: err}
	}()
	return waitEvent(events)
}

// startPackCompress 以融合模式调用附加包压缩（进度未知；秒级心跳提供已运行时长）。
func (m *Model) startPackCompress(dst string, spec archive.FormatSpec) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	m.runID++
	runID := m.runID
	m.cancel = cancel
	m.events = make(chan tea.Msg, eventBuffer)
	m.targetPath = dst
	m.runningMode = modeCompress
	m.resultMode = modeCompress
	m.runningProvider = true
	m.runningDone = 0
	m.runningTotal = 0
	m.runningElapsed = 0
	m.runStarted = time.Now()
	m.logs = nil
	m.phase = 0
	m.screen = screenRunning

	source := m.compressSource
	events := m.events
	pkg, found := m.archivePackByName(spec.Owner)

	go func() {
		defer close(events)
		start := time.Now()
		var (
			err  error
			size int64
		)
		if !found {
			err = fmt.Errorf(packMissingFmt, spec.Owner)
		} else {
			// 进度未知：先发一次 (0,0) 让执行屏显示不确定进度条。
			select {
			case events <- progressMsg{runID: runID, done: 0, total: 0}:
			default:
			}
			stopTicker := make(chan struct{})
			tickerDone := make(chan struct{})
			go func() {
				defer close(tickerDone)
				ticker := time.NewTicker(time.Second)
				defer ticker.Stop()
				for {
					select {
					case <-stopTicker:
						return
					case <-ticker.C:
						select {
						case events <- tickMsg{runID: runID}:
						default:
						}
					}
				}
			}()

			argv := []string{"--op", "pack", "--src", source, "--dest", dst}
			result, runErr := packrun.Run(ctx, pkg, argv, packrun.InvokeContext{
				Source:   packs.InvokeSourceXD,
				Action:   "pack",
				Selected: []string{source},
			})
			close(stopTicker)
			<-tickerDone
			switch {
			case runErr != nil:
				err = runErr
			case !result.OK:
				err = packResultError(result)
			default:
				if info, statErr := osStat(dst); statErr == nil {
					size = info
				}
			}
		}
		events <- compressDoneMsg{runID: runID, err: err, dst: dst, size: size, elapsed: time.Since(start)}
	}()
	return waitEvent(events)
}

// osStat 返回文件大小（对 os.Stat 的包内薄封装，便于保持 fusion.go 依赖集中）。
func osStat(path string) (int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}
