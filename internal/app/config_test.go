// config_test.go 覆盖配置默认值、读写与未知字段保留（BUG-003）。
package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadConfigDefaults(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	cfg, warning := loadConfig(dir)
	if cfg.UI.IMEHintEnabled == nil || !*cfg.UI.IMEHintEnabled {
		t.Fatal("配置不存在时应默认开启首次提示")
	}
	if warning != "" {
		t.Fatalf("配置不存在不应产生降级提示: %q", warning)
	}
	if cfg.Files.Sort.Field != "name" || cfg.Files.Sort.Desc {
		t.Fatalf("默认排序 = %#v", cfg.Files.Sort)
	}

	if err := os.WriteFile(filepath.Join(dir, configFileName), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, warning = loadConfig(dir)
	if cfg.UI.IMEHintEnabled == nil || !*cfg.UI.IMEHintEnabled {
		t.Fatal("配置损坏时应按默认值处理")
	}
	if warning == "" {
		t.Fatal("配置损坏时应返回降级提示（A-11）")
	}
}

func TestSaveAndReloadConfig(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "nested", "trux-toolbox")
	disabled := false
	cfg := config{
		UI:    UISettings{IMEHintEnabled: &disabled},
		Files: FilesSettings{Sort: SortSettings{Field: "size", Desc: true}},
	}
	if err := saveConfig(dir, cfg); err != nil {
		t.Fatalf("保存配置失败: %v", err)
	}
	reloaded, _ := loadConfig(dir)
	if reloaded.UI.IMEHintEnabled == nil || *reloaded.UI.IMEHintEnabled {
		t.Fatal("重新加载后 ime_hint_enabled 应为 false")
	}
	if reloaded.Files.Sort.Field != "size" || !reloaded.Files.Sort.Desc {
		t.Fatalf("重新加载后排序 = %#v", reloaded.Files.Sort)
	}
}

// TestSaveConfigPreservesUnknownFields 是 BUG-003 的回归测试。
func TestSaveConfigPreservesUnknownFields(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	seed := `{"ui":{"ime_hint_enabled":true,"theme":"dark"},"mirror":{"current":"tuna"},"files":{"sort":{"field":"date"},"view":"x"}}`
	if err := os.WriteFile(filepath.Join(dir, configFileName), []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _ := loadConfig(dir)
	disabled := false
	cfg.UI.IMEHintEnabled = &disabled
	if err := saveConfig(dir, cfg); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, configFileName))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("配置不是合法 JSON: %v\n%s", err, data)
	}
	if _, ok := doc["mirror"]; !ok {
		t.Fatalf("保存 IME 开关时丢了其他段: %s", data)
	}
	var ui map[string]json.RawMessage
	if err := json.Unmarshal(doc["ui"], &ui); err != nil {
		t.Fatal(err)
	}
	if _, ok := ui["theme"]; !ok {
		t.Fatalf("保存时丢了 ui 段未知字段: %s", data)
	}
	var files map[string]json.RawMessage
	if err := json.Unmarshal(doc["files"], &files); err != nil {
		t.Fatal(err)
	}
	if _, ok := files["view"]; !ok {
		t.Fatalf("保存时丢了 files 段未知字段: %s", data)
	}
}

func TestSaveUISettingPreservesFilesSort(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	seed := `{"files":{"sort":{"field":"size","desc":true}}}`
	if err := os.WriteFile(filepath.Join(dir, configFileName), []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := saveUISetting(dir, false); err != nil {
		t.Fatal(err)
	}
	cfg, _ := loadConfig(dir)
	if cfg.Files.Sort.Field != "size" || !cfg.Files.Sort.Desc {
		t.Fatalf("关闭 IME 提示时破坏了 files.sort: %#v", cfg.Files.Sort)
	}
}

func TestFileSortStore(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	store := fileSortStore{dir: dir}
	if field, desc := store.LoadSort(); field != "name" || desc {
		t.Fatalf("默认排序 = %q/%v", field, desc)
	}
	if err := store.SaveSort("date", true); err != nil {
		t.Fatal(err)
	}
	if field, desc := store.LoadSort(); field != "date" || !desc {
		t.Fatalf("保存后排序 = %q/%v", field, desc)
	}
}

// TestSaveBacksUpBrokenConfig 锁定损坏配置在写回前先备份（可人工修复）。
func TestSaveBacksUpBrokenConfig(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	original := []byte("{not json")
	if err := os.WriteFile(filepath.Join(dir, configFileName), original, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := saveUISetting(dir, false); err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	backup, err := os.ReadFile(filepath.Join(dir, configFileName+configBrokenSuffix))
	if err != nil {
		t.Fatalf("损坏配置未备份: %v", err)
	}
	if string(backup) != string(original) {
		t.Fatalf("备份内容 = %q, 期望 %q", backup, original)
	}
	if _, warning := loadConfig(dir); warning != "" {
		t.Fatalf("保存后配置应可解析，提示 = %q", warning)
	}
}

// TestSaveConfigPreservesPermissions 锁定写配置时不放宽原文件权限。
func TestSaveConfigPreservesPermissions(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, configFileName)
	if err := os.WriteFile(path, []byte(`{"ui":{"ime_hint_enabled":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := saveUISetting(dir, false); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("配置权限 = %04o, 期望 0600", got)
	}
}

// TestSaveConfigFollowsSymlink 锁定 config.json 为符号链接时写真实目标。
func TestSaveConfigFollowsSymlink(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := filepath.Join(dir, "real-config.json")
	if err := os.WriteFile(target, []byte(`{"ui":{"ime_hint_enabled":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, configFileName)
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := saveUISetting(dir, false); err != nil {
		t.Fatalf("保存符号链接配置失败: %v", err)
	}
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("保存后 config.json 不再是指向 dotfiles 的符号链接")
	}
	cfg, warning := loadConfig(dir)
	if warning != "" {
		t.Fatalf("加载配置提示 = %q", warning)
	}
	if cfg.UI.IMEHintEnabled == nil || *cfg.UI.IMEHintEnabled {
		t.Fatal("符号链接目标未写入新配置")
	}
}

// TestConfigWarningVisibleInUI 锁定损坏配置的降级提示会进入主界面（A-11）。
func TestConfigWarningVisibleInUI(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, configFileName), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newWithConfigDir("0.1.0", dir, nil)
	if m.notice == "" {
		t.Fatal("配置损坏时应设置 notice")
	}
	if !strings.Contains(plain(m.View()), "配置") {
		t.Fatalf("配置损坏提示未显示在界面上: %q", plain(m.View()))
	}
}
