> 归属：[开发工具](../README.md)

# eucli-testdata：hypercortex 测试数据生成器

开发期测试数据生成器：在独立目录生成可重复、可核验的 `hypercortex` 数据目录（知识库仓库池、多面笔记、收藏夹、附件、回收站与外部访问配置），用于全新空态、多实体展示、规模压力与损坏样本回归。纯 Node ESM 实现，零第三方依赖，不修改产品源码、`package.json` 或 `pnpm-lock.yaml`。

全部 6 颗主题原子（`base` + 5 主题）与 3 套自由叠层封装均已挂载：

- 预设：`fresh-empty`、`showcase`、`stress-vault`；
- 主题：`base`、`knowledge-showcase`、`bulk-knowledge`、`access-config`、`custom-inject`、`corrupt-and-legacy`。

## 快速开始

在仓库根运行：

```powershell
node .dev-tools/eucli-testdata/cli.mjs list --json
node .dev-tools/eucli-testdata/cli.mjs generate --out "$env:TEMP\hypercortex-demo"
node .dev-tools/eucli-testdata/cli.mjs generate --out "$env:TEMP\hypercortex-demo" --preset showcase --json
node .dev-tools/eucli-testdata/cli.mjs generate --out "$env:TEMP\hypercortex-demo" --append --json
node .dev-tools/eucli-testdata/cli.mjs clean --out "$env:TEMP\hypercortex-demo" --json
```

`generate` 的常用参数：

| 参数 | 说明 |
| --- | --- |
| `--out <dir>` | 输出目录，必填；必须是仓库之外的安全目录 |
| `--root <dir>` | 仓库根，缺省时从工具所在位置向上定位 |
| `--preset <name>` | 预设名称；与 `--topics` 同时给出时先预设后显式去重合并 |
| `--topics <a,b>` | 主题名称列表，逗号分隔 |
| `--seed <int>` | 随机种子，默认 `20261211` |
| `--scale <int>` | 生成规模，默认 `1`，必须 >= 1 |
| `--reset` | 清空并重建本工具生成的目录 |
| `--append` | 在已有生成目录追加批次 |
| `--custom-file <path>` | 读取自定义规格原文 |
| `--custom-json <json>` | 直接提供自定义规格原文 |
| `--json` | 以 JSON 输出结果 |

退出码：成功 `0`，运行失败 `1`，参数错误 `2`。`clean --json` 额外返回 `removed`，表示目录是否真的从文件系统消失。

## 预设（自由叠层封装）

封装只声明主题组合与主题缺省值，不携带生成逻辑；`base` 由引擎自动前置，无需写入封装。

| 预设 | 主题组合 | 用途 |
| --- | --- | --- |
| `fresh-empty` | 仅引擎自动前置的 `base` | 全新空知识库起始态：空仓库池、空索引与 `port: 0` 外部访问配置 |
| `showcase` | `knowledge-showcase`、`access-config` | 多实体完整演示态：多篇互引笔记、多面文档、收藏夹、PNG 素材与占位密钥 |
| `stress-vault` | `knowledge-showcase`、`bulk-knowledge` | 展示数据之上按 `--scale` 叠加批量笔记与交叉引用 |

## 主题原子

| 主题 | 类别 | 落盘模式 | 职责 |
| --- | --- | --- | --- |
| `base` | base | 常规 | 数据升级账本、应用元数据、外部访问配置与默认仓库池骨架索引；`--append` 时只核验并复用 |
| `knowledge-showcase` | curated | 常规 | 3 篇互引 Markdown 笔记、思维导图面、HTML 面、2 层收藏夹、1 张 1×1 PNG 素材与 1 条可恢复回收站记录 |
| `bulk-knowledge` | synthetic | 常规 | 由 `--scale` 线性放缩的确定性批量笔记、分组标签与交叉引用 |
| `access-config` | curated | 常规 | 写入 `state/hypercortex-access.json` 的确定性占位密钥；默认 `port: 0` |
| `custom-inject` | custom | 常规 | 按 JSON 规格注入自定义笔记标题、收藏夹名称或仓库标记 |
| `corrupt-and-legacy` | legacy | standaloneRaw | 冻结高版本账本、损坏迁移账本与损坏仓库身份样本，禁止 `--append` 或与常规主题混跑 |

### custom-inject 规格

只允许下列三个字段，至少提供一个非空字符串：

```json
{
  "noteTitle": "自定义注入笔记",
  "folderTitle": "自定义注入收藏夹",
  "repoTitle": "自定义仓库标记"
}
```

- `noteTitle`：追加一篇批次隔离的合成 Markdown 笔记；
- `folderTitle`：追加一个批次隔离的收藏夹，并在根收藏夹建立引用；同时提供 `noteTitle` 时一并收藏该笔记；
- `repoTitle`：更新默认仓库名称（仓库标记）。

未知字段、空规格与非法 JSON 一律显式报错，不静默忽略。

### corrupt-and-legacy 变体

`corrupt-and-legacy` 在 `<outDir>/` 下生成 3 个隔离变体目录：

- `future-version/`：`_migrations.json` 中 `dataVersion = 999`，触发真实侧车启动期高版本拦截；
- `corrupt-migrations/`：迁移账本被截断，命中侧车 JSON 解析失败路径；
- `corrupt-repos/`：仓库身份文件被截断，侧车仓库池扫描时安全跳过该仓库。

可通过 `--custom-json '{"variant":"corrupt-migrations"}'` 只生成指定变体；`all-variants` 或空变体生成全部。

## 数据契约来源

所有文件名、字段名与版本号均以真实 Go 源码为准，引擎不硬编码版本数字：

- `backend-go/migration.go`：`currentDataVersion`、`_migrations.json` 与高版本拒绝语义；
- `backend-go/note_face_manifest.go`：`noteFaceSchemaVersion`（笔记包 `manifest.json` 的 `schemaVersion`）；
- `backend-go/types.go`：`noteIndexVersion`、`hypercortex-index.json`、`hypercortex-metadata.json`、`hypercortex-favorites.json`、`hypercortex-refs.json`、`hypercortex-search.json`、`hypercortex-assets-index.json`、`manifest.json`、`trash-meta.json`；
- `backend-go/note_search.go`：`noteSearchIndexVersion`；
- `backend-go/asset_metadata.go`：`assetIndexVersion`、`assetMetadataVersion`；
- `backend-go/shared/asset_file_types.json`：扩展名 → MIME / 类别的唯一映射源；
- `backend-go/repos.go`、`backend-go/access.go`、`backend-go/face_plugin_assembly.go`：仓库身份、仓库回收站、外部访问配置与插件声明状态；
- `backend-go/faceplugins/{markdown,mindmap,html}/`：`text.md`、`mindmap.json`、`html-view.html` 与能力画像。

`engine/paths.mjs` 在每次运行时解析上述整数常量；分支升级数据版本后生成器自动跟随。

## 输出结构

```text
<outDir>/
  .testdata-manifest.json          # 本工具独占的批次清单
  _migrations.json
  state/
    hypercortex-metadata.json
    hypercortex-access.json
  repos/<32 位十六进制仓库标识>/
    hypercortex-repo.json
    hypercortex-repo-state.json
    face-plugins-state.json
    hypercortex-index.json
    hypercortex-favorites.json
    hypercortex-refs.json
    hypercortex-search.json
    hypercortex-assets-index.json
    Notes/2026-01/<笔记标识>/
      manifest.json
      text.md / mindmap.json / html-view.html
    Assets/images/2026-01/<附件标识>.png
    Trash/2026-01/<笔记标识>/
      manifest.json
      trash-meta.json
      text.md
```

- 笔记标识以 `YYYYMM` 日期前缀开头，保证月份目录可确定性推导；
- `face-plugins-state.json` 保留空声明指纹：真实侧车首次激活仓库时会按当前插件声明重建引用索引与搜索索引并回写指纹，生成器不复制插件声明；
- `--append` 的 `base` 只核验上述基底文件与仓库池，绝不覆盖已有内容；其余主题按批次前缀生成互不冲突的标识与名称。

清单 `.testdata-manifest.json` 由本工具独占维护：

```json
{
  "tool": "hypercortex-testdata",
  "schemaVersion": 1,
  "dataSchemaVersion": 2,
  "dataVersion": 9,
  "batches": [
    {
      "batchIndex": 1,
      "batchPrefix": "b001",
      "mode": "fresh",
      "seed": 20261211,
      "preset": "showcase",
      "topics": ["base", "knowledge-showcase", "access-config"],
      "counts": { "base": { "migrations": 1, "metadata": 1, "access": 1, "repos": 1 } }
    }
  ]
}
```

## 确定性

- 批次基准时间固定为 `Date.UTC(2026, 0, 1) + batchIndex * 86400000`，绝不读取当前时钟；
- 每个主题的伪随机源由 `(seed, batchIndex, topicName)` 经 FNV-1a 与 mulberry32 派生；
- 仓库标识由 `seed` 派生，相同参数在两个独立目录生成的产物逐字节一致。

## 安全守则

- 输出目录必须是仓库之外、文件系统根目录之外、当前用户主目录之外，且不能是当前工作目录、仓库根、仓库根的任意子路径或上级目录；
- 路径判定前先消解已存在父目录的符号链接；
- `fresh` 只接受不存在或为空的目录；
- `reset` 只接受空目录或带本工具合法清单的生成器目录；
- `clean` 只删除带本工具合法清单的目录，普通目录与外来清单一律拒绝；
- `append` 要求合法清单且数据契约版本一致；
- `fresh` / `reset` 在新建目录后若主题失败，自动回滚删除，不留半成品。

## 目录与模块

```text
.dev-tools/eucli-testdata/
  cli.mjs                 CLI 入口：挂载全部主题与预设
  presets.mjs             新增 2 套自由叠层封装
  engine/
    errors.mjs            统一错误类型
    validation.mjs        共享值校验
    atomic-file.mjs       原子落盘
    paths.mjs             仓库根定位、动态契约版本解析、输出目录守卫
    prng.mjs              确定性伪随机源与十六进制标识派生
    manifest.mjs          批次清单结构与读写
    lifecycle.mjs         fresh / reset / append / clean 生命周期
    png.mjs               零依赖 PNG 二进制构造
    repo-io.mjs           仓库池、笔记包、收藏夹、附件、回收站与派生索引 IO
    runner.mjs            批次上下文与主题编排
  topics/
    base.mjs              必备基底主题
    knowledge-showcase.mjs 多实体展示主题
    bulk-knowledge.mjs    确定性规模压力主题
    access-config.mjs     外部访问占位密钥主题
    custom-inject.mjs     定向注入主题
    corrupt-and-legacy.mjs 冻结异常样本主题
  tests/                  node:test 单测
```

## 主题接口

```js
{
  name: 'topic-name',
  category: 'base' | 'curated' | 'synthetic' | 'custom' | 'legacy',
  description: '主题说明',
  standaloneRaw: false,
  generate(context) {
    return { counts: { metric: 1 }, notes: ['可选说明'] }
  },
}
```

- `generate` 返回对象可省略；`counts` 为可选的非负整数指标表，`notes` 为可选的字符串说明数组；
- `standaloneRaw: true` 的主题不前置 `base`，且禁止与常规主题混跑、禁止用于 `--append`；
- 常规主题自动前置 `base`；
- 预设对象为 `{ name, description, topics, defaults? }`。

## 验证

```text
node --test ".dev-tools/eucli-testdata/tests/**/*.test.mjs" ".dev-tools/general-verification-tools/verify-testdata/**/*.test.mjs"
node .dev-tools/eucli-testdata/cli.mjs list --json
node .dev-tools/general-verification-tools/verify-testdata/run.mjs
```

单测覆盖受保护路径守卫、完整生命周期、逐字节确定性、非生成器目录反证、版本不匹配拒绝、`standaloneRaw` 约束、预设展开与叠加去重、主题产物合法性（含 PNG 头校验）与 CLI 退出码；`verify-testdata` 覆盖真实 `eucli-inst` 租约、真实侧车 RPC、冻结样本反证与 `clean` 安全回收。
