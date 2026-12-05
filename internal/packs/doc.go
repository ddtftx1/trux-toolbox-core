// Package packs 实现附加包（packs）的发现、校验与 JSON-over-stdio 调用。
//
// 附加包是安装在 $PREFIX/share/trux-toolbox/packs/<name>/ 下的独立可执行程序
// （SPEC PK-01）。主包只负责：
//   - 扫描并校验每个包的 manifest.json（PK-04，校验规则见 docs/PACKAGING.md 第 4 节），
//     含 accepts / accepts_kind / extra_menu / summary 扩展字段，并用 MatchesEntry
//     按扩展名判断包是否参与「扩展…」菜单（PK-08/PK-09）；
//   - 解析 manifest.capabilities（archive/hash/storage）并按 PK-23 聚合为
//     ArchiveFormatProviders / HashAlgoProviders / StorageProvider，供主包模块融合接入；
//   - 按 order 升序、同 order 按 name 升序提供给主菜单（PK-03）；
//   - fork 子进程，通过 stdin/stdout 各一行 JSON 完成调用（PK-02），请求可携带
//     界面上下文 InvokeContext（PK-19，schema 仍为 1，向后兼容）；
//   - 超时先 SIGTERM、5s 后 SIGKILL；崩溃时保留 stderr 尾部供错误屏展示（PK-13/PK-14）。
//   - ScanInstalled 额外返回无效/重复包，供「附加包管理」列表展示与删除（PN/PACKAGING 4.3）。
//
// 交互式调用（附加包需要真实 TTY）用 NewCommand 构造 *exec.Cmd，再交给
// bubbletea 的 tea.ExecProcess，并在命令结束后调用 Release 释放超时定时器/取回
// 限长捕获结果；非交互或测试场景用 Invoke 的同步版本。
//
// stdout/stderr 只保留尾部（单路上限 4 MiB），被截断时会带「输出已截断」提示，
// 避免附加包刷屏把主包内存拖到 OOM（PK-05）。
package packs
