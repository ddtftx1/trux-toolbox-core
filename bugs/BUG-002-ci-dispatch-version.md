# BUG-002：CI 手动触发（workflow_dispatch）必然构建失败

| 字段 | 值 |
|---|---|
| 级别 | **P1** |
| 状态 | 待修 |
| 类型 | 构建脚本 / CI |
| 责任人 | 实现方（scripts/build-deb.sh + workflow） |

## 现象

`.github/workflows/build-deb.yml` 声明了两种触发：

```yaml
on:
  push:
    tags: ['v*']
  workflow_dispatch:      # ← 手动触发
```

构建时版本号来自：

```yaml
-ldflags="-s -w -X main.version=${GITHUB_REF_NAME#v}"
```

```sh
./scripts/build-deb.sh "${GITHUB_REF_NAME#v}"
```

## 触发条件分析

| 触发方式 | GITHUB_REF_NAME | `${GITHUB_REF_NAME#v}` | 结果 |
|---|---|---|---|
| push tag `v0.1.0` | `v0.1.0` | `0.1.0` | ✅ 正常 |
| push tag `v1.2.3` | `v1.2.3` | `1.2.3` | ✅ 正常 |
| **workflow_dispatch（在 master 上）** | `master` | `master` | ❌ **失败** |
| **workflow_dispatch（在 main 上）** | `main` | `main` | ❌ **失败** |

## 实测证据

`scripts/build-deb.sh` 第 15-17 行的字符白名单会**放行** `master`：

```sh
case "$VERSION" in
'' | *[!0-9A-Za-z.+~-]*) usage ;;
esac
```

```
$ V=master; case "$V" in "" | *[!0-9A-Za-z.+~-]*) echo BLOCKED ;; *) echo PASSED ;; esac
PASSED
```

到了 `dpkg-deb` 这一步才报错（我实测）：

```
$ dpkg-deb --root-owner-group -Zxz --build ./pkg /tmp/t.deb
dpkg-deb: error: parsing file './pkg/DEBIAN/control' near line 2 package 't':
 'Version' field value 'master-1': version number does not start with digit
exit=2
```

## 后果

手动触发 CI （最常见的调试方式）**100% 失败**，而且失败发生在打包最后一步，白跑几分钟。

更隐蔽的是：`-X main.version=master` 会让程序内版本号变成 `master`，即使打包侥幸通过，`TruxToolbox --version` 也会输出 `TruxToolbox vmaster` 这种非法版本号。

## 根本原因

Debian 的 `Version` 字段有硬性语法要求：

```
[epoch:]upstream_version[-debian_revision]
```

`upstream_version` **必须以数字开头**（细则见 Debian Policy 5.6.12）。`master` / `main` 都不满足。

## 修复建议

### 方案 A（推荐）：workflow_dispatch 时回退到 dev 版本号

改 `.github/workflows/build-deb.yml`：

```yaml
env:
  # tag 触发取 tag 名去 v；其他触发（手动/分支）用 0.0.0-dev
  VERSION: ${{ startsWith(github.ref, 'refs/tags/v') && github.ref_name || format('0.0.0-dev.{0}', github.run_number) }}
```

然后所有步骤引用 `${{ env.VERSION }}`，注意去掉原来的 `#v` 截断：

```yaml
- name: Build
  run: |
    CGO_ENABLED=0 GOOS=linux GOARCH=arm64 \
      go build -trimpath -ldflags="-s -w -X main.version=${VERSION#v}" \
      -o build/bin/TruxToolbox ./cmd/trux
- name: Package
  run: ./scripts/build-deb.sh "${VERSION#v}"
```

这样手动触发会得到 `0.0.0-dev.42-1` 这种合法版本号，能被 `dpkg-deb` 接受，而且一眼看得出不是正式版。

### 方案 B（补充，不管选哪个都建议加）：在 build-deb.sh 里早期报错

目前是到 `dpkg-deb` 才失败，报错信息对不熟悉 Debian 版本规范的人很不友好。建议在第 15 行的白名单后追加一条检查：

```sh
case "$VERSION" in
'' | *[!0-9A-Za-z.+~-]*) usage ;;
esac

# Debian Policy 5.6.12：upstream_version 必须以数字开头
case "$VERSION" in
[0-9]*) : ;;
*)
	echo "错误: 版本号必须以数字开头（当前 '$VERSION'），例如 0.1.0 —— 见 docs/PACKAGING.md" >&2
	exit 2
	;;
esac
```

## 验收判据

1. 在 PR 分支上手动触发 `workflow_dispatch`，CI 全绿，产出的 deb 能被 `dpkg-deb -f xxx.deb Version` 读出合法版本号。
2. 推 `v0.1.1` tag，产出的仍然是 `Version: 0.1.1-1`。
3. 手动执行 `./scripts/build-deb.sh master` 应**立即**报错退出，而不是跑到 `dpkg-deb` 才炸。

## 附：与文档的关系

`docs/PACKAGING.md` 第 16 条（PK-16）规定了 `-X main.version=...` 是版本注入的唯一渠道，但**没规定版本号必须数字开头**。建议在 PK-16 后补一句：

> 版本号必须满足 Debian Policy 5.6.12（`upstream_version` 以数字开头）。tag 触发的版本号由 `${GITHUB_REF_NAME#v}` 得到；手动触发必须以 `0.0.0-dev.` 开头。
