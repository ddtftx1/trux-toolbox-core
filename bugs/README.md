# TruxToolbox 缺陷记录（bugs/）

> 本目录是**缺陷台账**，不是需求文档。`docs/` 仍是唯一需求事实源，本目录只记录「实现与 docs 不一致」「docs 自身矛盾」「工程卫生问题」三类。
>
> 复审人：Operit（外部复审，非实现方）
> 复审日期：2026-12-05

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

## 缺陷索引

| 编号 | 级别 | 标题 | 状态 |
|---|---|---|---|
| [BUG-010](BUG-010-tls-ca-missing.md) | **P0** | 静态 Go 二进制读不到 CA 证书，全部 HTTPS 失败 | **待修** |
| [BUG-012](BUG-012-button-bar-only-one-path.md) | **P1** | 文件管理器进按钮栏只有「滑到底」一条路，大目录不可用 | **待修（CHG-002 会顺带解决）** |
| [BUG-013](BUG-013-fuse-exec-bit.md) | **P1** | 共享存储假 +x 位导致全判可执行；`.csv`/`.img` 分类缺失 | **待修** |
| [BUG-014](BUG-014-placeholder-not-dim.md) | P3 | 下载输入框 placeholder 无样式，与真实输入无法区分 | 待修 |
| [BUG-015](BUG-015-star-mark-color.md) | P3 | 不可用项星号被整行灰显拖灰，应改红色 | 待修 |
| [BUG-016](BUG-016-pkg-uninstall-missing-y.md) | **P1** | `pkg uninstall` 缺 `-y`，deb 附加包在界面里删不掉 | **待修** |
| [BUG-017](BUG-017-zip-umask-perm.md) | P2 | zip 解压文件未显式 chmod，umask=077 下变 0600 | **待修** |
| [BUG-001](BUG-001-gitignore-missing.md) | P1 | 缺 .gitignore，build/ 6.1 MB 会进 git | ✅ 已修 |
| [BUG-002](BUG-002-ci-dispatch-version.md) | P1 | CI 手动触发（workflow_dispatch）必然构建失败 | ✅ 已修 |
| [BUG-003](BUG-003-config-overwrite.md) | P2 | dismissIMEHint 用全新 config 覆盖整个配置文件 | ✅ 已修 |
| [BUG-004](BUG-004-wrap-width1.md) | P2 | ui.Wrap 在 width=1 且宽字符时行宽溢出 | ✅ 已修 |
| [BUG-005](BUG-005-pointer-receiver.md) | P3 | dismissIMEHint 指针接收者被值接收者方法调用 | ✅ 已修 |
| [BUG-006](BUG-006-ime-hint-wordbreak.md) | P3 | 首次提示把 Enter 拆成 En / ter | ✅ 已修 |
| [BUG-007](BUG-007-eof-row-ambiguity.md) | P3 | 主菜单无 EOF 行，U-07 口径需裁决 | 待你裁决 |
| [BUG-008](BUG-008-spec-physical-conflict.md) | P3 | U-01「左侧永不截断」与极窄屏物理冲突 | 待你裁决 |
| [BUG-009](BUG-009-setenv-parallel.md) | P3 | t.Setenv 与并行测试共存，存在 flake 隐患 | ✅ 部分修（app 包已注入路径） |

## 旧缺陷的修复验证（我亲手核过）

| 编号 | 修复内容 | 我的验证 |
|---|---|---|
| BUG-001 | `.gitignore` 已建（/build/、*.deb、/trux、/TruxToolbox） | `git add -An .` 不再出现 build/ |
| BUG-002 | workflow 用 `VERSION` env，dispatch 回退 `0.0.0-dev.N`；build-deb.sh 早期校验数字开头 | 读代码确认两处都改了 |
| BUG-003 | `dismissIMEHint` 改调 `saveUISetting`（读-改-写） | 读代码确认 |
| BUG-004 | `ui.Wrap` 重写为字素簇 + 宽度兜底 | 读代码确认（含 emoji ZWJ 处理） |
| BUG-005 | `handleKey` 改指针接收者 | 读代码确认 |
| BUG-006 | 提示拆成 `imeHintText` + `imeHintAction` 两段 | 读代码确认，Enter 不会跨行 |
| BUG-009 | 新增 `configDirWith` / `newWithConfigDir` 注入路径 | app 包已无 Setenv；其余包剩下的是非并行用例 |

## 关于 BUG-007 / BUG-008

这两条是 **docs 自身的问题**，需要你先在 `docs/SPEC.md` 里定口径，实现方才能动：

- **BUG-007**：U-07 说「所有列表末行固定 EOF」，但主菜单算不算「列表」没定义。当前实现：文件列表有 EOF，主菜单没有。
- **BUG-008**：U-01 说「左侧永不截断」，但宽度 < 18 列时物理上不可能同时满足「顶栏 1 行」和「不截断」。当前实现选择了硬截断。

我建议两条都选「改文档」：U-07 限定为「文件/内容列表」，U-01 补一条窄屏降级规则。详见各自文件里的选项分析。

## 最要紧的事

**BUG-010 必须先修。** 它是这次复审唯一发现的 P0，而且现有测试架构**结构上不可能**发现它：

- 单测全用 `httptest.NewServer`（明文 HTTP），不校验证书
- `grep -rn NewTLSServer` 零命中
- proot Ubuntu 有完整 `/etc/ssl/certs`，所以 `go test` 在开发环境永远绿
- 只有「真机跑二进制 + 真的发一次 HTTPS 请求」才会暴露

修复只需要三处各加一行 `TLSClientConfig: netcert.TLSConfig()`，但**必须先补 `docs/ENV.md` 的 E-05**，否则下一个接手的人还会再漏一次。
