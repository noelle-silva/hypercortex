# 读写工作流与安全协作约定

通过 `hyp` CLI 或外部 `/rpc` 接口读写 HyperCortex 时，遵循以下约定可以避免并发覆盖、误改仓库与上下文截断问题。

## 1. 寻址与多仓库隔离

- **无默认仓库**：所有远端读写命令都必须显式传入 `-r <仓库id>`（`hyp guide` 与 `hyp ref check` 例外）。先用 `hyp repo list` 确认已注册仓库 id。
- **优先使用 `--note-id`**：`noteId` 终身不变；即使笔记标题修改或目录迁移，仍可精准定位。多数笔记命令同时支持 `--note-id` 与 `--dir`。

## 2. 乐观锁防覆盖（`--expected-version`）

桌面界面与外部 CLI 可能同时修改同一篇笔记或收藏夹。推荐采用「先读后写」流程：

1. 先读取目标笔记（`hyp note read -r <仓库> --note-id <ID> --json`），取返回中的 `data.version`（与 `data.updatedAtMs` 同源）。
2. 执行写入时传入 `--expected-version <version>`。
3. 若期间他人或界面已改过内容，后端会返回 `VERSION_CONFLICT`（CLI 退出码 `6`），此时应重新读取最新内容再合并写入，避免静默覆盖。

> **收藏夹注意**：`fav` 写操作（建文件夹、增删移动收藏）的 `--expected-version` 必须取 `hyp fav list --json` 顶层的 `data.updatedAtMs`，不要取单个文件夹对象的 `updatedAtMs`。

## 3. 选择最合适粒度的写操作

| 场景 | 推荐命令 | 说明 |
| --- | --- | --- |
| 局部改几处文字 | `hyp note patch-face` | 支持单条 `--old/--new` 或批量原子 `--edits` / `--edits-file`，无需整篇回传。 |
| 末尾追加内容 | `hyp note append` | 单面笔记可省略 `--face-id`；多面笔记建议显式指定面。 |
| 仅改标题 / 简介 / 标签 | `hyp note update-meta` | 不触碰任何面的正文文件。 |
| 新建或整篇覆写多面内容 | `hyp note create` / `hyp note write` | 复杂正文建议用 `--content-file` / `--faces-file` 传入，避免 Shell 引号转义问题。 |

## 4. 附件与正文协作

1. 先调用 `hyp asset upload -r <仓库> <文件路径...>` 上传文件；同内容附件会自动去重复用。
2. 从返回结果中取出 `marker`（如 `{{asset:<id>.png||320}}`），写入笔记正文。
3. 如需补充可读名称、备注或标签，可用 `hyp asset update-meta` 更新附件元数据。

## 5. 大文档续读与里程碑快照

- **分段续读**：`hyp note read` 按跨面连续行号支持 `--offset` 与 `--limit`，配合 `--max-output-chars` 控制单次输出体积；需要纯净正文管道输出时加 `--raw`。
- **发布快照**：重大改写前或阶段定稿后，用 `hyp version publish` 打一份命名快照；事后可用 `hyp version list` / `hyp version read` / `hyp version diff` 回溯对比。
