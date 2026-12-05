# 实现状态

> 每轮交付必须更新本文件。`[x]` 表示已完成并有测试覆盖；`[ ]` 表示待用户在真机确认。
> 最后更新：2026-12-05（含审查修复轮、终审与终审收尾、M10 捐赠入口）。

## M0 骨架与打包
- [x] Go 模块与 main 入口（2026-12-05）
- [x] 三段式布局（顶栏/内容/底栏）（2026-12-05）
- [x] ui.Width 宽字符宽度（2026-12-05）
- [x] ui.FitHints 窄屏丢弃（2026-12-05）
- [x] 主菜单导航 + 占位屏（2026-12-05）
- [x] 退出确认弹窗（2026-12-05）
- [x] 首次启动 IME 提示（2026-12-05）
- [x] internal/app/netresolver.go + 测试（2026-12-05；真机 DNS 查询成功）
- [x] scripts/build-deb.sh（2026-12-05）
- [x] GitHub Actions workflow（2026-12-05；尚未在 GitHub 实跑）
- [x] deb 真机安装验证（2026-12-05：`apt install` 成功，`TruxToolbox`/`trux --version` 均为 v0.1.0）

## M1 文件管理器
- [x] 数据层：DirEntry/ReadDir/图标/大小/时间/权限/数字 uid:gid（2026-12-05）
- [x] 列表：`../`、EOF 灰显不可选、三档宽度、中文按显示宽度对齐（2026-12-05）
- [x] 导航：目录进入定位 `../`、`Esc` 逐级/根目录回主菜单（2026-12-05）
- [x] Enter 分流：文本编辑 / 归档解压 / 网页预览 / 其他 `termux-open`（2026-12-05）
- [x] 多选 + 行内标记（2026-12-05）
- [x] 双击空格详情（250ms tea.Tick，多选模式立即标记）（2026-12-05）
- [x] 复制/剪切/粘贴（EXDEV 降级、冲突三选+全部应用、进度、可中断）（2026-12-05）
- [x] 删除二次确认含条目数；新建文件/目录；非法名拒绝（2026-12-05）
- [x] 详情页：目录扫描进度/中断、SHA-256 校验、重命名（2026-12-05）
- [x] 排序屏（4 字段×2 方向，持久化到 `files.sort`）（2026-12-05）
- [x] 位置屏（未授权存储分支、`~` 展开、非法路径）（2026-12-05）
- [ ] 真机 14 条手测：列表/中文/详情/zip/7z/预览已实测，其余（跨挂载点剪切、删除计数、排序重启持久化等）待用户逐条确认

## M2 归档与预览
- [x] `internal/archive`：DetectFormat / zip 原生（GBK、zip slip、zip bomb）/ 7zz / unrar / tar.gz（2026-12-05）
- [x] `archive.List` 条目枚举（解压前冲突扫描）（2026-12-05）
- [x] 解压弹窗、覆盖确认、进度/日志、Ctrl+C 中断、缺工具提示（2026-12-05）
- [x] 预览服务器：127.0.0.1、端口重试 10 次、日志环形 100 行、关闭/继续、termux-open、Shutdown（2026-12-05）
- [x] `$EDITOR`/nano 调用与缺失提示、返回后刷新列表（2026-12-05）
- [ ] 真机 10 条手测：zip/7z 解压、冲突覆盖、预览与端口释放已实测；rar/tar.gz、编辑 nano、中断保留待确认

## M3 换源
- [x] 8 个目标与可用性原因（未安装 / 无配置文件）（2026-12-05）
- [x] TCP 并发测速（4 次均值、并发上限 8、进度、可中断）（2026-12-05）
- [x] 自动排序（可用→延迟升序→超时→不可用）（2026-12-05）
- [x] 写入前备份、全局保留 5 份、回滚前再备份（2026-12-05）
- [x] apt 行改写（保留 suite/component）、其他包管理器键改写、go env（2026-12-05）
- [x] 最后同步时间（Release Date / Last-Modified，5 分钟缓存）（2026-12-05）
- [x] 三屏 UI + 二次确认 + 不自动执行 pkg update（2026-12-05）
- [ ] 真机 11 条手测（会修改用户 apt 源，未擅自执行）
- 备注：MR-09 字面「只换 scheme+host」会让真实镜像 404；实现为保留 suite/component 并映射到镜像实际 Termux 路径（详见交付报告）

## M4 网络与下载
- [x] Ping：手写 ICMP + TCP 自动回退并显示原因、选项区、min/avg/max/mdev、丢包、Ctrl+C（2026-12-05）
- [x] DNS：A/AAAA/MX/TXT/NS/CNAME/SRV/SOA、UDP/TCP/DoH、TC→TCP、TTL（2026-12-05）
- [x] 下载引擎：HEAD、Range 续传、4 段并发、ETag 校验、重试退避、`.truxpart`→rename、暂停/恢复（2026-12-05）
- [x] 下载 UI：任务列表、默认展开日志、按钮栏、日志全屏、未授权存储回退提示（2026-12-05）
- [x] 真机冒烟：Ping 223.5.5.5 走 TCP 并显示 `Operation not permitted`；DNS A 查询成功
- [ ] 真机 12 条手测（下载 50MB/暂停续传/Ctrl+C 保留等）待用户确认

## M5 附加包与关于/设置
- [x] manifest 扫描校验（schema/name/entry 逃逸/可执行/requires）与 ScanError 可见（2026-12-05）
- [x] 附加包调用协议（JSON over stdio、超时 SIGTERM/SIGKILL、结果行、stderr 尾部）（2026-12-05）
- [x] 示例包 `examples/pack-hello`（2026-12-05）
- [x] 主菜单追加（设置在之前、order/name 排序、不可用 `*` + 原因）（2026-12-05）
- [x] 关于页 8 字段顺序、组件子菜单、打开主页/复制邮箱、缺失 termux-api 降级（2026-12-05）
- [x] 设置屏 IME 提示开关（持久化，字段名不变）（2026-12-05）
- [x] 真机冒烟：示例附加包出现在「设置」前，调用成功并正常返回 TUI；复制邮箱显示「已复制到剪贴板」
- [ ] 关于页打开浏览器、9 条 M5 手测的剩余项待用户确认

## 缺陷修复（bugs/）
- [x] BUG-001 新增 `.gitignore`，`build/` 不再进 git（2026-12-05）
- [x] BUG-002 workflow_dispatch 版本号回退 `0.0.0-dev.<run>`；build-deb.sh 早期校验数字开头（2026-12-05）
- [x] BUG-003 配置读-改-写并保留未知字段（含回归测试）（2026-12-05）
- [x] BUG-004 `ui.Wrap` 在 width<2 时不再溢出（含测试）（2026-12-05）
- [x] BUG-005 根模型按键处理改为指针接收者（含 Close 生命周期测试）（2026-12-05）
- [x] BUG-006 首次提示拆成两行，`Enter` 不再被拆成 `En/ter`（2026-12-05）
- [ ] BUG-007 主菜单 EOF 口径待用户在 `docs/SPEC.md` 裁决；当前行为：菜单无 EOF、文件列表有 EOF（2026-12-05）
- [x] BUG-008 顶栏极窄屏物理硬截断行为不变，新增锁定测试（2026-12-05）
- [x] BUG-009 `configDirWith`/`newWithConfigDir` 注入路径，app 测试不再用 `t.Setenv`，可并行/乱序（2026-12-05）

## 工程备注
- Termux/Android seccomp 会因 `faccessat2` 对 Go `exec.LookPath` 直接 `SIGSYS` 杀进程；
  已新增 `internal/executil.LookPath` 并全局替换，所有 `exec.Command*` 只传解析后的绝对路径（2026-12-05）。
- `go test -race` 在本机内核报 `ThreadSanitizer: unsupported VMA range`（环境限制，非代码失败）；
  CI 应保留 race 检查。2026-12-05

## 2026-12-05 审查修复轮（P1/P2 修复 + 终审）

> 背景：跨包安全与健壮性审查（P1/P2/P3）由多个 agent 修复后，本轮做只读终审并更新本文件。
> 只读抽查了修复后的代码（非仅看测试名），并跑全量工具链。

- [x] **已修复类别（按类，不逐条列 40 项）**
  - 注入 / 终端安全：新增 `ui.Sanitize`/`SanitizeLines` 统一净化 app 顶栏/菜单/alert、files 文件名/日志/错误、DNS 结果、preview 日志与请求路径、packs 输出/display；preview 禁止目录列表并拒绝越界符号链接；packs 输出限长（4 MiB）+ `Release` 生命周期 + 结果行尾部 ANSI 剥离。
  - ANSI / 布局：根模型不再对模块 `View` 做宽度截断；about/buttonbar 改为「先截断后着色」；download 归一化跳过着色行；packs 结果行兼容 ANSI。
  - 文件操作 / 路径：覆盖粘贴改「同目录临时名 + 提交（失败/取消恢复旧目标）」；EXDEV 剪切源删除失败不再删目标副本；位置屏与输入路径用 `Stat` 跟随符号链接（Termux storage）；zip 解压拒绝「预置符号链接组件」；zip 4GB 超限二次确认后可解压（`AllowOverLimit`）；`archive.ListEntries` 提供结构化目录语义；外部工具解压设置独立进程组 + 组杀 + `WaitDelay`。
  - 网络：Ping 终止事件必达（不再与 `ctx.Done()` 竞争）并区分取消/中断；DNS 查询 ctx 取消可打断 Read、事务 ID/QR 校验、拒绝杂散应答；DoH 与自定义服务器改走注入 resolver（C-05 / ENV E-04）。
  - 下载：meta 缺失或 part 超大的临时候选不再被信任；Dest 在引擎内预约，避免任务互抢临时文件；禁用 HTTP 自动解压（保持原始字节）；完成前校验落盘大小；Model 单 waiter 轮询 + `Resume` + `Close`（暂停保留续传）。
  - 换源：非 Termux 源行不改写并给 warning（不写坏第三方源）；回滚先快照选中备份（防 5 份轮转把正在回滚的最旧一份删掉），暂存 + 撤销栈回滚；busy 状态与 `Close` 取消。
  - 附加包：entry 实体路径复核（防符号链接逃逸包目录）、重复 name 进 ScanError、manifest ≤ 1 MiB、`timeout_sec` 1..3600 夹取、输出 4 MiB 限长、`NewCommand`/`Release` 定时器与 context 释放。
  - 其他：详情 nil 守卫、panic 隔离、C-04 文案集中；CI 增加 gofmt / vet / race 步骤。

- [x] **终审验收（2026-12-05，本机；默认环境 + 强制颜色双跑）**
  - `gofmt -l .` 空；`go vet ./...` 空；`go build ./...` 通过；`/tmp/statbin/staticcheck ./...` 空。
  - 默认环境 `go test -count=1 ./...` 全绿（10 包）。
  - 强制颜色 `env -u NO_COLOR CLICOLOR_FORCE=1 TERM=xterm-256color go test -count=1 ./...` **全绿（10 包）**；
    `go test ./internal/mirror` 在强制颜色下亦全绿（含 `TestMirrorColorModeKeepsNoticeAndProgress` 子进程断言）。

- [x] **终审残余（收尾轮已解决，2026-12-05）**
  - `internal/mirror` 着色行二次截断已修：`baseLines` 对含 ANSI 的行不再做 `ui.Truncate`，可见宽度由各 render 函数在纯文本阶段保证；`renderRow`/`renderNotice` 已接 `ui.Sanitize`，`overlayConfirm` 内容先净化再入框。新增彩色模式子进程测试（`TestMirrorColorModeKeepsNoticeAndProgress`/`TestMirrorColorModeChild`，断言真彩色下 notice/进度尾部字符完整、无被切断的 ANSI、行宽不超限）与 `TestModelSanitizesExternalText`（notice/备份 TargetID/确认框净化）。
  - 4 个颜色模式误报测试已改为「剥掉完整 SGR 后再断言/量宽」：`app.TestAboutNarrowLayoutAndScroll`、`netprobe.TestDNSViewSanitizesNetworkText`、`netprobe.TestPingViewSanitizesHostAndError`、`ui.TestButtonBarViewWidth`；强制颜色下逐个复跑均 PASS。
  - 终审结论：彩色终端（Termux 默认）与无色环境均无已知残余 UI/注入缺陷。

- [x] **第二轮：缺陷修复 + 需求变更（2026-12-05，外部复审后）**
  - **BUG-010（P0）** 新建 `internal/netcert`；download / mirror.synctime / netprobe.DoH 三处 `http.Transport` 显式注入 `RootCAs`。真机验证：HTTPS Release 下载 13133 B 分 4 段 Range 完成、同步时间取到日期、DoH `example.com` NOERROR。环境事实补入 `ENV E-10`。
  - **BUG-011（P3）** 换源自动确认框重复的「执行前会自动备份」已删。
  - **BUG-012（P1）+ CHG-002** 文件管理器删除底部按钮栏；双击空格弹 2 列网格操作菜单（文件项 2×5 十项 / `../` 2×3 五项）；`q` 退多选；越界不绕回；窄屏单列降级。
  - **BUG-013（P1）** 文件类型判定重做：FUSE 假 +x 不再作判据，改 ELF/shebang 内容嗅探；补全文本后缀表；新增图片/音频/视频/文档/磁盘镜像/字体六类（图标 `p/m/v/b/i/f`）。真机实测 `t.csv`→文本、`t.img`→镜像 `i`、`realbin`(ELF)→可执行 `*`、`run.sh`→文本、`pic.jpg`→图片 `p`，五个文件全部 `777` 仍判对。
  - **BUG-014（P3）** `ViewWithPlaceholder` 改 Faint + 保留光标。
  - **BUG-015（P3）** 不可用项改「红色 `* ` + 灰字」；`TestUnavailableMarkStyle` 有回归保护（人为去掉着色即报错）。
  - **CHG-001/003** 主菜单两级：文件 / 网络类 / Termux 配置 / 其他；二级 `网络Ping`、`网络DNS解析` 无空格；顶栏蓝/青、底栏黄键+灰说明。
  - **新增模块** `internal/vf`（校验文件，SHA-256）、`internal/xd`（解压缩文件）；`internal/files` 增加 FM-15 选择模式。
  - 验证：`gofmt` 空、`go vet` 空、`go build` OK、`go test -count=1 ./...` **12 包全绿（509 个测试函数）**；真机 TUI 逐屏实测通过。

- [x] **本轮顺带修正的文档漂移（2026-12-05）**
  - `ENV E-10` 新增 TLS 根证书环境事实（CA 在 `$PREFIX/etc/tls/cert.pem`，静态二进制读不到）。
  - `ENV E-02` 修正：`7zz` / `unrar` **已安装**（原写「未装」）。
  - `SPEC` 新增 P-01 主包范围铁律、U-04a、FM-04a~d、FM-07/08/09/14/15、VF/XD 两章；`KEYMAP` 重写 K-FM、新增 K-VF/K-XD。

- [ ] **剩余需用户裁决的文档冲突（按 A-13，本轮未改）**
  1. MR-09「只换 scheme+host」与真实 Termux 镜像路径不一致（实现按实际路径处理，M3 已备注；2026-12-05 实测字面规则会 404）。
  2. M5 附加包「交互式直通终端 / ANSI 输出」（PACKAGING PK-12）与 PK-02「JSON over stdio，stdout 只取最后一行」的口径。
  3. PACKAGING prerm 脚本 `set -e` + `[ -L ... ] &&`（别名不存在时 prerm 返回非 0）；PACKAGING 的 CI 示例与实际 workflow（gofmt/vet/race）不一致。
  4. ~~KEYMAP：文件管理按钮栏新增「详情」~~ → **已解决**：按钮栏整体移除（CHG-002）。
  5. BUG-007 主菜单 EOF 口径、BUG-008 顶栏极窄屏物理冲突仍待裁决。
  6. ~~ENV E-02 漂移：7zz/unrar 已安装而文档写未装~~ → **已修正**（2026-12-05）。
  7. 大小写口径：DEB-06 / PK-10 的「大小写不敏感」与 Linux 大小写敏感/文件名处理需文档明确边界。

- [x] **CHG-007 已实现（2026-12-05，实现方交付）**
  - `internal/pkgmgr`：`pkg install -y <pkg>` 流式输出、300s、Esc 取消、`7zz→7zip` / `unrar→unrar` 映射。
  - XD 压缩格式屏 = zip / 7z / tar.gz；灰项 `* 缺少 7zz，按 Enter 安装` → 确认→执行→刷新继续。
  - AR-09 接线：扩展格式提示屏能直跳附加包管理。
  - 真机：卸 7zz 后灰项显示正确，`n` 取消不执行。**真实 `pkg install` 仍未跑一次**。

- [x] **文档漂移修正（2026-12-05，规格方）**
  - XC-02 删 rar；XC-03 / XC-07 同步；K-XC-01 改为光标不跳过 + Enter 代装；XD-03 指向 AR-09。

- [ ] **仍待真机验收（附加包）**
  1. SAF 写操作（create / mkdir / rm / read / write）全未真机跑过。
  2. `.gz/.bz2/.xz/.zst` 递归主包与附加包都与 `accepts` 重叠（见 CHG-EXT-001 第六节结论）。
  3. `lz4` 未安装；`cab` 无样本。

- [x] **SAF 9 条命令真机验证（2026-12-05，规格方实跑）**
  - `managedir` / `dirs` / `ls` / `stat` / `read` / `write` / `create` / `mkdir` / `rm` **全部 exit=0**。
  - 实测链：`mkdir trux-saftest` → `create truxfile.txt` → `write`（16 字节）→ `read` 回 `hello-saf-12345` → `rm` 文件 → `rm` 目录 → 根目录复查 0 残留。
  - `mkdir` / `create` **会直接输出新条目 URI**（不只看 exit code）。

- [x] **ENV E-11 新增**：`lz4` 在当前 iscas 镜像下装不上（`lz4=1.10.0-1` 精确依赖 `liblz4=1.10.0-1`，而本地已装 1.11.1）。

- [x] **端到端实测（2026-12-05 20:20，规格方）**
  - 环境：Ubuntu proot `go1.22.2`（Termux 无 go），两仓库 `build` / `vet` / `test` 全绿（主包 13 包、插件 7 包）。
  - **发现致命缺陷**：插件 deb 内二进制 `GOOS=linux`，真机解压立即 `SIGSYS (faccessat2)` 崩溃；改用 `GOOS=android` 重编后全部功能正常。详见 ENV E-12。
  - 重编后实测通过：`.tar.zst` 解压（内容 `hello-tar-zst` 正确）、单文件 `.gz` 解压、`.gz` 压缩、MD5 校验（与 `md5sum` 一致）、SAF 列表（目录大小显示 `—`）。
  - **主包二进制同样是 `GOOS=linux`**，风险未解除。

- [x] **M8 / PK-23 融合式接入已交付并复核（2026-12-05 21:00）**
  - 实现：`internal/packs` capabilities 解析与聚合、`internal/packrun`（无 TTY、JSON over stdio）、`xd`/`vf`/`app` 动态接入。
  - 复核结果：`vcore`(6ed92cc) `go test ./...` **15 包全绿**；插件 `vplug`(015660f) **9 包全绿**。
  - manifest 核对：`extra_menu=false`、`accepts=[]`、capabilities 含 archive/hash/storage，符合 MM-01 / P-EXT-02。
  - 真机（实现方）：融合解压、MD5 算法屏、压缩屏附加格式、本地存储入口、卸包回退均通过。

- [ ] **FIX-03：两处待处理**
  1. `v2026.12.05` tag 被移动 + Release 删重建 → 新发 `v2026.12.08`；`PACKAGING` 第 7 节已加 tag 铁律。详见 `changes/FIX-03-tag-and-capability-split.md`。
  2. 插件 manifest 的 `formats` 被 unpack/pack 共用 → 主包代码已正确（按每条 capability 的 ops 过滤），**只需插件拆两条**，出 `P-EXT-03`。

- [x] **M9 `saf:/` 虚拟文件系统已交付并复核（2026-12-05 21:50）**
  - 主包 `0ad8638`（v2026.12.11）/ 插件 `ae75fce`（v0.3.2）。
  - 合规：`grep -rn 'content://\|termux-saf' internal/` **零命中**，`SAFFS` 为纯 dumb proxy（V-04a）。
  - 测试：主包 **16 包全绿**（含 `internal/vfs`），插件 **11 包全绿**（含 `saf`/`safpath`/`storageui`）。
  - SAF 六命令实测闭环：`saf-roots` → `saf-list`（size/mtime 真实）→ `saf-read` → `saf-write` → 回读一致 → `saf-rm` 文件+目录。

- [x] **M10 关于页捐赠入口已交付并复核（2026-12-05 23:50）**
  - 主包 `bc9c9b5` + CI 修复 `202518a`（v2026.12.13）；`internal/donate` 新增 4 文件 + 3 测试文件，`about.go` +296 行。
  - 合规：`NG-09` 白名单已同步（qrterminal v3.2.1 / rsc.io/qr / x/term）；AB-02 第三方组件清单已含三项。
  - 测试：`go test ./...` **16 包 ok**（另 2 包无测试文件）。
  - **复核实测**（复核方执行，非实现方自述）：真实 `donate/donate.json` → `Load` → `Resolve` → `RenderQR` 输出 **37 列 × 19 行**，与 `prompts/testdata/qr-golden-wxp.txt` **逐字符完全一致**；将输出反渲染为 PNG 后 `zbarimg --raw` 解出 `wxp://f2f0K3vmer28NF-_9cz0wK5UGDLGjk_Lydimm_16d0SWPIE`，内容正确。
  - deb 资源：`$PREFIX/share/trux-toolbox/donate/` 下三个文件已随 v2026.12.13 安装到位。
  - [ ] 待用户在真机确认：关于页字段顺序与「3 个渠道 >」显示、子菜单三项、终端内二维码**用另一台设备实际扫一次**。
  - 已知限制：`image` / `text` 动作仅 fake runner 单测，未在真机真正拉起看图器与剪贴板。

- [ ] **FIX-07（文档勘误，本轮已修）**：`SPEC AB-04` 原写「33 模块 + 4 模块静区 = 41 → 37 字符宽」算术自相矛盾；实际 payload 53 字节 → **version 3（29 模块）** + 左右各 4 静区 = 37 列。已在 SPEC 修正并注明「37×19 是当前微信收款码的实测值，随 payload 长度变化」。

- [ ] **FIX-04 遗留**：空根 Enter 未打开管理界面；V-10 大文件（>100MB）确认未实现；主包侧 SAF 写仅 fake 测。详见 `changes/FIX-04-m9-review.md`。
