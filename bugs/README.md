# TruxToolbox 缺陷记录（bugs/）

> 本目录是**已修复缺陷的档案**，只收录已经修完并验证过的条目；未修 / 待确认的放 `../bugs-pending/`。
> `docs/` 仍是唯一需求事实源。
>
> 复审人：Operit（外部复审，非实现方）
> 复审日期：2026-12-05（复核：2026-12-06）
>
> 新建条目前先看 [`_模板.md`](_模板.md)：字段、编号、级别与自查脚本都在那里。

## 复审环境

| 项 | 值 |
|---|---|
| 设备 | XD-SEE00-2301（紫光展锐 T616 / aarch64） |
| Go 工具链 | ubuntu proot（proot-distro login ubuntu）内 /usr/local/go/bin/go，go1.22.12 |
| Termux 本身 | **无 go**，符合 docs/ENV.md 的预设 |
| 模块代理 | proot 内依赖已存在 /root/go/pkg/mod，用 GOPROXY=off 即可离线构建 |

## 复审基线（已通过）

以下项**实测通过**，后续改动不得回退：

| 检查 | 结果 |
|---|---|
| gofmt -l . | 空 |
| go vet ./... | 空（10 个包） |
| go build | OK，静态链接（无 PT_INTERP），EM_AARCH64 |
| go test ./... | 全绿（10 个包，427 个测试函数） |
| docs/ 审计（A-13） | SPEC/KEYMAP/ENV/PACKAGING mtime 仍为 12-04 22:0x，**未改** |
| .gitignore | 已生效，`git add -An .` 不再带 build/ |
| 依赖白名单（NG-09） | 仅 bubbletea/lipgloss/x-text + 测试用 termenv，合规 |
| 变异测试（mirror 改写） | 破坏 siteRoot 映射后 7 个子用例 + 1 集成测试报错 → 有防护力 |
| 变异测试（zip slip） | 两道防线全拆后 TestZipSlipRejected 报错 → 有防护力 |
| 真实镜像可达性 | tuna / ustc 的 Termux 路径均 HTTP 200；MR-09 字面规则（只换 host）均 **404** |

## 真机 TUI 实测（120 项中抽测）

| 功能 | 结果 |
|---|---|
| 主菜单 8 项 + Esc 确认框 | ✓ |
| 文件管理器列表 / EOF 行 / 三档宽度 / 中文对齐 | ✓ |
| 双击空格进详情页（名称/格式/大小/所有者/权限/时间） | ✓ |
| 排序屏（字段 × 方向） | ✓ |
| 权限不足降级（/data、/data/data） | ✓ 显示「无法读取目录：permission denied」 |
| 网络 Ping（ICMP→TCP 自动降级 + 原因 + min/avg/max/mdev） | ✓ 实测 223.5.5.5，4/4 成功，avg=32.0ms |
| 网络 DNS（A 记录 + TTL + 耗时） | ✓ example.com → 104.20.23.154 / 172.66.147.243 |
| 换源（15 镜像测速 + 自动排序 + 二次确认） | ✓ 选出 apt/pip/cargo |
| 下载（未授权存储回退提示） | ✓ 回退到 /data/data/com.termux/files/home |
| 下载（HTTPS 实际传输） | ❌ **全部失败，见 BUG-010** |
| 设置（IME 提示开关） | ✓ |
| 关于页 8 字段 + 作者格式 | ✓ AdroitHare8579(ddtftx1) |
| 复制邮箱 | ✓ 显示「已复制到剪贴板」 |

## 收录标准

本目录**只收已修复的 bug**，不收待修、待确认、观察中的条目。
“是不是 bug”不做额外卡口：实现与 `docs/` / 协议不一致、真机或 CI 故障、测试或构建流程的设计缺陷，
只要**已经修完并有验证**，就建条目；没修完的放 `../bugs-pending/`。

不问修得彻不彻底：只要主路径已验证可用就收；不因为“修得不漂亮”而不记。

## 已修复索引

> 未修 / 待确认：见 [`../bugs-pending/README.md`](../bugs-pending/README.md)。

| 编号 | 级别 | 标题 | 修复 |
|---|---|---|---|
| [BUG-010](BUG-010-tls-ca-missing.md) | **P0** | 静态 Go 二进制读不到 CA 证书，全部 HTTPS 失败 | ✅ 已修（复核 2026-12-06）|
| [BUG-012](BUG-012-button-bar-only-one-path.md) | **P1** | 文件管理器进按钮栏只有「滑到底」一条路，大目录不可用 | ✅ 已修（复核 2026-12-06）|
| [BUG-013](BUG-013-fuse-exec-bit.md) | **P1** | 共享存储假 +x 位导致全判可执行；`.csv`/`.img` 分类缺失 | ✅ 已修（复核 2026-12-06）|
| [BUG-014](BUG-014-placeholder-not-dim.md) | P3 | 下载输入框 placeholder 无样式，与真实输入无法区分 | ✅ 已修（复核 2026-12-06）|
| [BUG-016](BUG-016-pkg-uninstall-missing-y.md) | **P1** | `pkg uninstall` 缺 `-y`，deb 附加包在界面里删不掉 | ✅ 已修 2026-12-05（FIX-02）|
| [BUG-017](BUG-017-zip-umask-perm.md) | P2 | zip 解压文件未显式 chmod，umask=077 下变 0600 | ✅ 已修 2026-12-05（FIX-02）|
| [BUG-018](BUG-018-argv-empty-array.md) | P2 | 无参请求把 `argv` 序列化为 `null`，违反 PACKAGING 必含字段 | ✅ 已修 2026-12-05（FIX-02）|
| [BUG-001](BUG-001-gitignore-missing.md) | P1 | 缺 .gitignore，build/ 6.1 MB 会进 git | ✅ 已修 |
| [BUG-002](BUG-002-ci-dispatch-version.md) | P1 | CI 手动触发（workflow_dispatch）必然构建失败 | ✅ 已修 |
| [BUG-003](BUG-003-config-overwrite.md) | P2 | dismissIMEHint 用全新 config 覆盖整个配置文件 | ✅ 已修 |
| [BUG-004](BUG-004-wrap-width1.md) | P2 | ui.Wrap 在 width=1 且宽字符时行宽溢出 | ✅ 已修 |
| [BUG-005](BUG-005-pointer-receiver.md) | P3 | dismissIMEHint 指针接收者被值接收者方法调用 | ✅ 已修 |
| [BUG-006](BUG-006-ime-hint-wordbreak.md) | P3 | 首次提示把 Enter 拆成 En / ter | ✅ 已修 |

## 旧缺陷的修复验证（我亲手核过）

| 编号 | 修复内容 | 我的验证 |
|---|---|---|
| BUG-001 | `.gitignore` 已建（/build/、*.deb、/trux、/TruxToolbox） | `git add -An .` 不再出现 build/ |
| BUG-002 | workflow 用 `VERSION` env，dispatch 回退 `0.0.0-dev.N`；build-deb.sh 早期校验数字开头 | 读代码确认两处都改了 |
| BUG-003 | `dismissIMEHint` 改调 `saveUISetting`（读-改-写） | 读代码确认 |
| BUG-004 | `ui.Wrap` 重写为字素簇 + 宽度兜底 | 读代码确认（含 emoji ZWJ 处理） |
| BUG-005 | `handleKey` 改指针接收者 | 读代码确认 |
| BUG-006 | 提示拆成 `imeHintText` + `imeHintAction` 两段 | 读代码确认，Enter 不会跨行 |

## 已移到待修目录的两条

BUG-007（U-07 主菜单算不算列表）与 BUG-008（U-01 与极窄屏物理冲突）是 **docs 自身的口径问题**，
不是已修复条目，已移到 [`../bugs-pending/`](../bugs-pending/README.md)。
在 `docs/SPEC.md` 里定口径并完成后，再按流程移回本目录、更新索引。

## 最要紧的事

**BUG-010 已修（2026-12-06 复核）**：`internal/netcert` 已落地 `Pool()`，
`internal/download/client.go`、`internal/netprobe/dns.go`、`internal/mirror/synctime.go`
三处均改用 `RootCAs: netcert.Pool()`，并有 `internal/netcert/netcert_test.go` 覆盖。
后续新增任何 `http.Client` 必须走同一证书池，不得各自 `http.DefaultTransport`。
