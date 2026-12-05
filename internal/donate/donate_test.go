// donate_test.go 覆盖配置加载优先级与渠道过滤/路径解析（SPEC AB-04 / M10）。
package donate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFile 写测试文件（自动建目录）。
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("写文件失败: %v", err)
	}
}

// writeConfig 在 base 下写 donate.json。
func writeConfig(t *testing.T, dir, content string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, "donate.json"), content)
}

func TestLoadPriority(t *testing.T) {
	home := t.TempDir()
	share := t.TempDir()
	writeConfig(t, share, `{"intro":"share-intro","channels":[{"name":"s","type":"url","value":"https://share"}]}`)
	// 只有 share。
	cfg, err := Load(home, share)
	if err != nil || cfg == nil || cfg.Intro != "share-intro" || len(cfg.Channels) != 1 {
		t.Fatalf("Load(share) = %+v, %v", cfg, err)
	}
	// home 覆盖 share（home 路径是 ~/.config/trux-toolbox/donate.json）。
	homeConfigDir := filepath.Join(home, ".config", "trux-toolbox")
	writeConfig(t, homeConfigDir, `{"intro":"home-intro","channels":[]}`)
	cfg, err = Load(home, share)
	if err != nil || cfg == nil || cfg.Intro != "home-intro" {
		t.Fatalf("Load(home) = %+v, %v", cfg, err)
	}
	if len(cfg.Channels) != 0 {
		t.Fatalf("home 覆盖后 channels = %+v，应为空", cfg.Channels)
	}
}

func TestLoadMissing(t *testing.T) {
	home := t.TempDir()
	share := t.TempDir()
	cfg, err := Load(home, share)
	if cfg != nil || err != nil {
		t.Fatalf("都不存在应返回 (nil,nil)，得到 %+v, %v", cfg, err)
	}
	// 空 homeDir/shareDir 也不报错。
	if cfg, err := Load("", ""); cfg != nil || err != nil {
		t.Fatalf("空目录参数应返回 (nil,nil)，得到 %+v, %v", cfg, err)
	}
}

func TestLoadBadJSON(t *testing.T) {
	home := t.TempDir()
	share := t.TempDir()
	writeConfig(t, filepath.Join(home, ".config", "trux-toolbox"), `{"channels": [`)
	cfg, err := Load(home, share)
	if cfg != nil || err == nil {
		t.Fatalf("坏 JSON 应返回 (nil,err)，得到 %+v, %v", cfg, err)
	}
	// home 坏 JSON 时不回退到合法的 share（用户覆盖优先）。
	writeConfig(t, share, `{"intro":"share-intro","channels":[]}`)
	cfg, err = Load(home, share)
	if cfg != nil || err == nil {
		t.Fatalf("home 坏 JSON 不应回退 share：%+v, %v", cfg, err)
	}
}

func TestResolve(t *testing.T) {
	home := t.TempDir()
	share := t.TempDir()
	writeFile(t, filepath.Join(share, "wechat-reward.png"), "png")
	writeFile(t, filepath.Join(share, "中文 图.png"), "png")
	writeFile(t, filepath.Join(home, "pic one.png"), "png")
	absPath := filepath.Join(t.TempDir(), "abs image.png")
	writeFile(t, absPath, "png")

	config := &Config{Channels: []Channel{
		{Name: "", Type: "url", Value: "https://example.com/a?x=1"},
		{Name: "复制", Type: "text", Value: "wxp://copy-me", Note: "复制这段文字"},
		{Name: "微信赞赏码", Type: "image", Value: "builtin:wechat-reward.png", Note: "截图后用另一台设备扫码"},
		{Name: "内置缺失图片", Type: "image", Value: "builtin:missing.png"},
		{Name: "中文图片", Type: "image", Value: "builtin:中文 图.png"},
		{Name: "家目录图片", Type: "image", Value: "~/pic one.png"},
		{Name: "绝对路径图片", Type: "image", Value: absPath},
		{Name: "", Type: "qr", Value: "wxp://qr-payload"},
		{Type: "unknown", Value: "x"},
		{Type: "url", Value: "   "},
		{Type: "image", Value: ""},
	}}
	resolved := config.Resolve(home, share)
	// url、text、builtin 图片、中文/空格图片、~/ 图片、绝对路径图片、qr = 7 个；
	// 内置缺失图片 / 未知 type / 空 value 均被跳过。
	if len(resolved) != 7 {
		t.Fatalf("Resolve 后渠道数 = %d, want 7: %+v", len(resolved), resolved)
	}

	url := resolved[0]
	if url.Kind != KindURL || url.Name != "url" || url.Value != "https://example.com/a?x=1" {
		t.Fatalf("url 渠道 = %+v", url)
	}
	text := resolved[1]
	if text.Kind != KindText || text.Name != "复制" || text.Value != "wxp://copy-me" || text.Note != "复制这段文字" {
		t.Fatalf("text 渠道 = %+v", text)
	}
	image := resolved[2]
	if image.Kind != KindImage || image.Name != "微信赞赏码" || image.Value != filepath.Join(share, "wechat-reward.png") {
		t.Fatalf("builtin image = %+v", image)
	}
	if got := resolved[3]; got.Kind != KindImage || got.Value != filepath.Join(share, "中文 图.png") {
		t.Fatalf("中文/空格 builtin image = %+v", got)
	}
	if got := resolved[4]; got.Value != filepath.Join(home, "pic one.png") {
		t.Fatalf("~/ image = %+v", got)
	}
	if got := resolved[5]; got.Value != absPath {
		t.Fatalf("绝对路径 image = %+v", got)
	}
	qr := resolved[6]
	if qr.Kind != KindQR || qr.Name != "qr" || qr.Value != "wxp://qr-payload" {
		t.Fatalf("qr 渠道 = %+v", qr)
	}
}

func TestResolveSkipsEverythingInvalid(t *testing.T) {
	config := &Config{Channels: []Channel{
		{Type: "unknown", Value: "x"},
		{Type: "url", Value: ""},
		{Type: "image", Value: "builtin:missing.png"},
	}}
	if got := config.Resolve(t.TempDir(), t.TempDir()); len(got) != 0 {
		t.Fatalf("全部非法时 Resolve = %+v, want 空", got)
	}
}

func TestResolveNilAndEmpty(t *testing.T) {
	var nilConfig *Config
	if got := nilConfig.Resolve(t.TempDir(), t.TempDir()); got != nil {
		t.Fatalf("nil Config Resolve = %+v", got)
	}
	empty := &Config{Intro: "hi", Channels: []Channel{}}
	if got := empty.Resolve(t.TempDir(), t.TempDir()); got != nil {
		t.Fatalf("空 channels Resolve = %+v", got)
	}
}

func TestResolveImageRelativeLiteral(t *testing.T) {
	// 其他字面路径：存在则绝对化后使用。
	dir := t.TempDir()
	path := filepath.Join(dir, "rel.png")
	writeFile(t, path, "png")
	config := &Config{Channels: []Channel{{Name: "rel", Type: "image", Value: path}}}
	resolved := config.Resolve(t.TempDir(), t.TempDir())
	if len(resolved) != 1 || !strings.HasPrefix(resolved[0].Value, "/") {
		t.Fatalf("绝对字面路径 Resolve = %+v", resolved)
	}
}
