// Command trux 是 TruxToolbox 的入口：注入版本号后启动 TUI（SPEC DEB-06）。
package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/ddtftx1/trux-toolbox-core/internal/app"
)

// version 是编译期注入的版本号（PACKAGING PK-16），默认 dev。
var version = "dev"

// usage 是本命令唯一的用法说明。
const usage = "用法: TruxToolbox [--version|-v]"

func main() {
	for _, arg := range os.Args[1:] {
		switch arg {
		case "--version", "-v":
			fmt.Printf("TruxToolbox v%s\n", version)
			return
		case "--help", "-h":
			fmt.Println(usage)
			return
		default:
			fmt.Fprintf(os.Stderr, "未知参数: %s\n%s\n", arg, usage)
			os.Exit(2)
		}
	}

	program := tea.NewProgram(app.New(version), tea.WithAltScreen())
	if _, err := program.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "TruxToolbox 启动失败: %v\n", err)
		os.Exit(1)
	}
}
