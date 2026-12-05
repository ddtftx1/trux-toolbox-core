// data.go 提供「关于」页与第三方组件清单的静态数据（SPEC AB-01/AB-02）。
package about

// Component 描述一个第三方组件（AB-02）。
type Component struct {
	Name    string
	Version string
	License string
	Note    string
}

// Components 是 AB-02 要求至少列出的第三方组件。
var Components = []Component{
	{Name: "charmbracelet/bubbletea", Version: "v1.1.0", License: "MIT"},
	{Name: "charmbracelet/lipgloss", Version: "v0.13.0", License: "MIT"},
	{Name: "charmbracelet/bubbles", Version: "v0.x（预留）", License: "MIT"},
	{Name: "golang.org/x/text", Version: "v0.3.8", License: "BSD-3-Clause"},
	{Name: "Go runtime", Version: "1.22.x", License: "BSD-3-Clause"},
	{Name: "7-Zip (7zz)", Version: "外部命令", License: "LGPL-2.1 + unRAR restriction", Note: "仅通过命令行调用，未链接"},
	{Name: "UnRAR", Version: "外部命令", License: "unRAR restriction", Note: "仅解压，不可用于压缩"},
	{Name: "mpv", Version: "外部命令", License: "GPL-2.0+", Note: "附加包使用，非主包依赖"},
	{Name: "FFmpeg", Version: "外部命令", License: "LGPL/GPL", Note: "附加包使用，非主包依赖"},
	{Name: "mdp/qrterminal", Version: "v3.2.1", License: "MIT", Note: "AB-04 终端内二维码渲染（半块字符）"},
	{Name: "rsc.io/qr", Version: "v0.2.0", License: "BSD-3-Clause", Note: "qrterminal 依赖的二维码编码库"},
	{Name: "golang.org/x/term", Version: "v0.13.0", License: "BSD-3-Clause", Note: "qrterminal 依赖的终端库"},
}
