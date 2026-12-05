// strings.go 集中 internal/pkgmgr 的文案（AGENTS C-04）。
package pkgmgr

const (
	// errPkgUnavailableMessage 是非 Termux 环境的提示（SPEC AR-05）。
	errPkgUnavailableMessage = "非 Termux 环境，无法自动安装"
	// errInvalidPackageMessage 是包名非法时的文案。
	errInvalidPackageMessage = "无效的软件包名"
	// installStartFailedFormat 是启动 pkg 失败时的内部错误前缀。
	installStartFailedFormat = "启动 pkg 失败: %w"
)
