# BUG-001：缺 .gitignore，build/ 会进 git

| 字段 | 值 |
|---|---|
| 级别 | **P1** |
| 状态 | 待修 |
| 类型 | 工程卫生 |
| 责任人 | 实现方（但需先补 docs/） |

## 现象

仓库根目录没有 `.gitignore`。`build/` 目录共 6.1 MB，包含编译产物和 deb：

```
2.7M  build/bin/TruxToolbox
2.7M  build/pkgroot/（deb 文件树的副本）
776K  build/trux-toolbox-core_0.1.0-1_aarch64.deb
```

## 实测证据

```
$ git add -An .
add '.github/workflows/build-deb.yml'
add 'LICENSE'
add 'README.md'
add 'build/bin/TruxToolbox'                         ← 2.7 M 二进制
add 'build/pkgroot/DEBIAN/control'
add 'build/pkgroot/data/.../bin/TruxToolbox'
add 'build/pkgroot/data/.../bin/trux'
add 'build/trux-toolbox-core_0.1.0-1_aarch64.deb'    ← 776 K
...
```

## 后果

1. 仓库体积膨胀，第一次提交就 6 MB+。
2. 每次重新编译，build/bin/TruxToolbox 产生整文件 diff，git 历史迅速不可读。
3. .deb 入库后，如果有人 pull 后直接 apt install ./build/*.deb，会装到一个与源码不同步的旧版本。
4. GitHub Actions 里 build/ 是临时产物，入库没有任何意义。

## 根本原因

**这是文档遗漏，不是实现方的错。**

```
$ grep -rn 'gitignore' docs/*.md AGENTS.md prompts/*.md
（无任何命中）
```

prompts/M0-skeleton.md 的「可改文件白名单」里列了 go.mod、LICENSE、README.md、docs/STATUS.md，**没有 .gitignore**。

## 修复建议

### 第 1 步：先改文档（走 A-13 流程）

在 prompts/M0-skeleton.md 第 20 行的白名单中加一行：

```diff
 go.mod
 docs/STATUS.md         (新建)
+.gitignore             (新建)
 LICENSE
 README.md
```

并在 AGENTS.md 第三节「代码结构约定」的目录树末尾补：

```diff
 scripts/build-deb.sh          打包脚本
+.gitignore                    排除 build/ 等编译产物
 docs/                         事实源（不改）
```

### 第 2 步：新建 .gitignore

```gitignore
# 编译产物与打包输出（scripts/build-deb.sh 会在每次构建时重建）
/build/

# 本地二进制
*.deb

# 编辑器与系统杂项
.DS_Store
*.swp
*~
```

### 第 3 步：验证

```sh
git add -An . | grep -c 'build/'   # 必须输出 0
git add -An . | head              # 确认只剩源码与文档
```

## 验收判据

- git add -An . 输出中不出现任何 build/ 路径
- git status --short 中 build/ 不再出现
- go build ./... 与 scripts/build-deb.sh 仍然正常工作（.gitignore 只影响 git，不影响文件系统）
