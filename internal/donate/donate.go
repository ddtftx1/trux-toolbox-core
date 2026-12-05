// Package donate 负责「关于」页捐赠入口的配置加载、渠道过滤与二维码渲染
// （SPEC AB-04 / M10）。
//
// 配置来源优先级：~/.config/trux-toolbox/donate.json 覆盖随包安装的
// $PREFIX/share/trux-toolbox/donate/donate.json；两者都不存在时返回 (nil, nil)，
// 调用方据此不显示捐赠行。单个渠道非法只跳过该渠道，不影响其他渠道。
package donate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Config 是 donate.json 的结构（SPEC AB-04）。
type Config struct {
	// Intro 是子菜单顶部的一句话说明（可空）。
	Intro string `json:"intro"`
	// Channels 是捐赠渠道列表；空列表表示不显示捐赠行。
	Channels []Channel `json:"channels"`
}

// Channel 是一个捐赠渠道配置。
type Channel struct {
	// Name 是显示名；空时用 Type 作默认名。
	Name string `json:"name"`
	// Type 是动作类型：url / text / image / qr。
	Type string `json:"type"`
	// Value 是动作参数：url 地址、复制文本、图片路径或二维码原始内容。
	Value string `json:"value"`
	// Note 是子菜单里渠道名后的说明（可空）。
	Note string `json:"note"`
}

// Kind 是渠道动作类型。
type Kind int

const (
	// KindURL 表示用 termux-open-url 打开链接。
	KindURL Kind = iota
	// KindText 表示复制到剪贴板。
	KindText
	// KindImage 表示用系统看图器打开图片。
	KindImage
	// KindQR 表示在终端内渲染二维码。
	KindQR
)

// Resolved 是过滤并解析后的渠道。
type Resolved struct {
	// Name 是显示名（Name 为空时已替换为 Type）。
	Name string
	// Note 是说明文字（原样保留）。
	Note string
	// Kind 是动作类型。
	Kind Kind
	// Value 是动作参数；KindImage 时是解析后的绝对路径。
	Value string
}

// Load 按 AB-04 优先级读取捐赠配置。
//
// homeDir 是用户主目录（~ 展开用），shareDir 是随包安装的 donate 目录
// （app 传 $PREFIX/share/trux-toolbox/donate）。返回语义：
//   - 都不存在 → (nil, nil)，调用方不显示捐赠行；
//   - 命中文件且 JSON 合法 → (*Config, nil)（channels 为空也返回，由 Resolve 过滤）；
//   - JSON 语法错/读取失败 → (nil, err)，调用方忽略错误不显示。
//
// home 路径优先；home 文件存在但损坏时直接返回错误，不回退到 share（用户覆盖优先）。
func Load(homeDir, shareDir string) (*Config, error) {
	var candidates []string
	if homeDir != "" {
		candidates = append(candidates, filepath.Join(homeDir, ".config", "trux-toolbox", "donate.json"))
	}
	if shareDir != "" {
		candidates = append(candidates, filepath.Join(shareDir, "donate.json"))
	}
	for _, path := range candidates {
		data, err := os.ReadFile(path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf(errReadConfigFormat, path, err)
		}
		var config Config
		if err := json.Unmarshal(data, &config); err != nil {
			return nil, fmt.Errorf(errParseConfigFormat, path, err)
		}
		return &config, nil
	}
	return nil, nil
}

// Resolve 过滤非法渠道并解析 value，返回可直接展示/执行的渠道列表。
//
// 参数 homeDir / shareDir 分别用于展开 ~/ 与 builtin: 图片路径
// （最终签名：Resolve(homeDir, shareDir)——app 按此接线）。
// 非法渠道（未知 type、空 value、图片不存在）只跳过，不影响其他渠道。
func (c *Config) Resolve(homeDir, shareDir string) []Resolved {
	if c == nil || len(c.Channels) == 0 {
		return nil
	}
	resolved := make([]Resolved, 0, len(c.Channels))
	for _, channel := range c.Channels {
		typ := strings.ToLower(strings.TrimSpace(channel.Type))
		kind, ok := kindForType(typ)
		if !ok {
			continue
		}
		value := strings.TrimSpace(channel.Value)
		if value == "" {
			continue
		}
		resolvedValue := value
		if kind == KindImage {
			path, ok := resolveImagePath(value, homeDir, shareDir)
			if !ok {
				continue
			}
			resolvedValue = path
		}
		name := strings.TrimSpace(channel.Name)
		if name == "" {
			name = typ
		}
		resolved = append(resolved, Resolved{
			Name:  name,
			Note:  channel.Note,
			Kind:  kind,
			Value: resolvedValue,
		})
	}
	return resolved
}

// kindForType 把配置里的 type 映射为 Kind。
func kindForType(typ string) (Kind, bool) {
	switch typ {
	case "url":
		return KindURL, true
	case "text":
		return KindText, true
	case "image":
		return KindImage, true
	case "qr":
		return KindQR, true
	default:
		return 0, false
	}
}

// resolveImagePath 解析 image 渠道的 value 并确认文件存在。
//
//   - builtin:<文件名> → <shareDir>/<文件名>
//   - ~/...            → <homeDir>/...
//   - 绝对路径          → 原样
//   - 其他              → 按字面路径检查（存在才使用，绝对化后返回）
func resolveImagePath(value, homeDir, shareDir string) (string, bool) {
	switch {
	case strings.HasPrefix(value, "builtin:"):
		name := strings.TrimSpace(strings.TrimPrefix(value, "builtin:"))
		if name == "" || shareDir == "" {
			return "", false
		}
		return existingFile(filepath.Join(shareDir, name))
	case strings.HasPrefix(value, "~/"):
		if homeDir == "" {
			return "", false
		}
		return existingFile(filepath.Join(homeDir, value[2:]))
	case filepath.IsAbs(value):
		return existingFile(value)
	default:
		path, ok := existingFile(value)
		if !ok {
			return "", false
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return "", false
		}
		return abs, true
	}
}

// existingFile 报告 path 是否是存在的普通文件；存在时返回原路径。
func existingFile(path string) (string, bool) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", false
	}
	return path, true
}
