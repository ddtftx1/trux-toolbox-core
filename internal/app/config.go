// config.go 负责 ~/.config/trux-toolbox/config.json 的读取与写入（PACKAGING PK-09）。
//
// 配置损坏或缺失时按默认值处理、不阻止程序启动（M0 第 3 节），但损坏/不可读
// 会通过 warning 上报给 UI（A-11）；写回时以磁盘上的最新文档为基准做
// 「读-改-写」以保留未知字段（BUG-003），并保留原文件权限、处理符号链接。
package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	// configDirName 是配置目录名，位于用户配置根目录下。
	configDirName = "trux-toolbox"
	// configFileName 是配置文件名。
	configFileName = "config.json"
	// configBrokenSuffix 是损坏配置的备份后缀。
	configBrokenSuffix = ".broken"
)

// UISettings 是 config.json 的 ui 段。
//
// 字段名固定为 ime_hint_enabled，M5 也会读写它，不得改名（M0 第 3 节）。
type UISettings struct {
	IMEHintEnabled *bool `json:"ime_hint_enabled"`
}

// SortSettings 是 config.json 的 files.sort 段（FM-10 持久化）。
type SortSettings struct {
	Field string `json:"field"`
	Desc  bool   `json:"desc"`
}

// FilesSettings 是 config.json 的 files 段。
type FilesSettings struct {
	Sort SortSettings `json:"sort"`
}

// config 是内存中的配置视图。
type config struct {
	UI    UISettings
	Files FilesSettings
}

// configDir 返回配置目录 ~/.config/trux-toolbox。
func configDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		home, homeErr := os.UserHomeDir()
		if homeErr != nil {
			return "", homeErr
		}
		base = filepath.Join(home, ".config")
	}
	return configDirWith(base), nil
}

// configDirWith 是 configDir 的可测试版本：base 由调用方给定（BUG-009）。
func configDirWith(base string) string {
	return filepath.Join(base, configDirName)
}

// defaultConfig 返回默认配置：首次提示开启，文件按名称升序。
func defaultConfig() config {
	enabled := true
	return config{
		UI:    UISettings{IMEHintEnabled: &enabled},
		Files: FilesSettings{Sort: SortSettings{Field: "name"}},
	}
}

// loadConfig 读取 dir 下的配置；任何错误都返回默认值（不阻止启动），
// 第二个返回值是给 UI 的降级提示（空串表示无需提示）。
func loadConfig(dir string) (config, string) {
	cfg := defaultConfig()
	if dir == "" {
		return cfg, ""
	}
	data, err := os.ReadFile(filepath.Join(dir, configFileName))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			// 首次启动没有配置文件是正常状态，不提示。
			return cfg, ""
		}
		return cfg, noticeConfigReadFailedPrefix + err.Error()
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil || doc == nil {
		return cfg, noticeConfigCorrupt
	}
	if raw, ok := doc["ui"]; ok {
		var ui UISettings
		if json.Unmarshal(raw, &ui) == nil && ui.IMEHintEnabled != nil {
			cfg.UI.IMEHintEnabled = ui.IMEHintEnabled
		}
	}
	if raw, ok := doc["files"]; ok {
		var files filesSettingsJSON
		if json.Unmarshal(raw, &files) == nil && files.Sort.Field != "" {
			cfg.Files.Sort.Field = files.Sort.Field
			cfg.Files.Sort.Desc = files.Sort.Desc
		}
	}
	return cfg, ""
}

// filesSettingsJSON 用于解析 files 段（与 FilesSettings 同构，但只在内部使用）。
type filesSettingsJSON struct {
	Sort SortSettings `json:"sort"`
}

// saveConfig 原子保存配置。写前重新读取磁盘文档，只覆盖 ui 与 files 段，
// 其他段（如将来 M3/M4 的配置）原样保留（BUG-003）。
func saveConfig(dir string, cfg config) error {
	if dir == "" {
		return errNoConfigDir
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	backupBrokenConfig(dir)
	doc := readConfigDoc(dir)
	if err := mergeSection(doc, "ui", cfg.UI); err != nil {
		return err
	}
	if err := mergeSection(doc, "files", cfg.Files); err != nil {
		return err
	}
	return writeConfigDoc(dir, doc)
}

// saveUISetting 只更新 ui.ime_hint_enabled，保留其他所有字段。
func saveUISetting(dir string, enabled bool) error {
	if dir == "" {
		return errNoConfigDir
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	backupBrokenConfig(dir)
	doc := readConfigDoc(dir)
	value := UISettings{IMEHintEnabled: &enabled}
	if err := mergeSection(doc, "ui", value); err != nil {
		return err
	}
	return writeConfigDoc(dir, doc)
}

// saveFilesSort 只更新 files.sort，保留其他所有字段。
func saveFilesSort(dir, field string, desc bool) error {
	if dir == "" {
		return errNoConfigDir
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	backupBrokenConfig(dir)
	doc := readConfigDoc(dir)
	value := FilesSettings{Sort: SortSettings{Field: field, Desc: desc}}
	if err := mergeSection(doc, "files", value); err != nil {
		return err
	}
	return writeConfigDoc(dir, doc)
}

// backupBrokenConfig 在配置文件存在但无法解析时，把原文件复制为
// config.json.broken，避免下一次保存覆盖掉可人工修复的内容。
func backupBrokenConfig(dir string) {
	path := filepath.Join(dir, configFileName)
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var parsed map[string]json.RawMessage
	if err := json.Unmarshal(data, &parsed); err == nil && parsed != nil {
		return
	}
	mode := os.FileMode(0o600)
	if info, statErr := os.Stat(path); statErr == nil {
		mode = info.Mode().Perm()
	}
	_ = os.WriteFile(filepath.Join(dir, configFileName+configBrokenSuffix), data, mode)
}

// readConfigDoc 读取 config.json 的原始文档；文件不存在或损坏时返回空文档。
func readConfigDoc(dir string) map[string]json.RawMessage {
	return readJSONDoc(dir, configFileName)
}

// readJSONDoc 读取 dir 下指定 JSON 文件的原始文档；不存在或损坏时返回空文档。
func readJSONDoc(dir, fileName string) map[string]json.RawMessage {
	doc := map[string]json.RawMessage{}
	data, err := os.ReadFile(filepath.Join(dir, fileName))
	if err != nil {
		return doc
	}
	var parsed map[string]json.RawMessage
	if err := json.Unmarshal(data, &parsed); err != nil || parsed == nil {
		return doc
	}
	return parsed
}

// mergeSection 把 value 合并进 doc[key]，保留该段已有的未知子字段。
func mergeSection(doc map[string]json.RawMessage, key string, value any) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var incoming map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &incoming); err != nil {
		return err
	}
	if oldRaw, ok := doc[key]; ok {
		var old map[string]json.RawMessage
		if err := json.Unmarshal(oldRaw, &old); err == nil {
			for k, v := range old {
				if _, exists := incoming[k]; !exists {
					incoming[k] = v
				}
			}
		}
	}
	merged, err := json.Marshal(incoming)
	if err != nil {
		return err
	}
	doc[key] = merged
	return nil
}

// writeConfigDoc 原子写入 config.json（实现见 writeJSONDoc）。
func writeConfigDoc(dir string, doc map[string]json.RawMessage) error {
	return writeJSONDoc(dir, configFileName, doc)
}

// writeJSONDoc 原子写入 dir 下的 JSON 文档：保留原文件权限、跟随符号链接写真实目标、
// 文件与目录都 fsync。
func writeJSONDoc(dir, fileName string, doc map[string]json.RawMessage) error {
	data, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	target := filepath.Join(dir, fileName)
	writePath := target
	mode := os.FileMode(0o600)
	if info, statErr := os.Lstat(target); statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			resolved, err := filepath.EvalSymlinks(target)
			if err != nil {
				return fmt.Errorf("%w: %v", errConfigSymlink, err)
			}
			writePath = resolved
			if targetInfo, statTargetErr := os.Stat(writePath); statTargetErr == nil {
				mode = targetInfo.Mode().Perm()
			}
		} else {
			mode = info.Mode().Perm()
		}
	}
	writeDir := filepath.Dir(writePath)
	tmp, err := os.CreateTemp(writeDir, ".tmp-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		return err
	}
	if err := os.Rename(tmpName, writePath); err != nil {
		return err
	}
	// 目录 fsync 是尽力而为：部分 Android 文件系统不支持对目录 fsync。
	if dirFile, err := os.Open(writeDir); err == nil {
		_ = dirFile.Sync()
		dirFile.Close()
	}
	return nil
}

// fileSortStore 实现 files.SortStore：按需读写配置文件，
// 避免持有一份可能过期的内存副本。
type fileSortStore struct {
	dir string
}

// LoadSort 读取排序设置。
func (s fileSortStore) LoadSort() (string, bool) {
	cfg, _ := loadConfig(s.dir)
	return cfg.Files.Sort.Field, cfg.Files.Sort.Desc
}

// SaveSort 持久化排序设置。
func (s fileSortStore) SaveSort(field string, desc bool) error {
	return saveFilesSort(s.dir, field, desc)
}

// errNoConfigDir 表示配置目录不可用（不静默降级，UI 会提示）。
var errNoConfigDir = errors.New("配置目录不可用")

// errConfigSymlink 表示配置文件是符号链接但无法解析（UI 会提示）。
var errConfigSymlink = errors.New("配置文件是符号链接且无法解析")
