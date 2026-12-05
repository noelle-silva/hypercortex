# HyperCortex 变更记录

## 未发布

- `v0.4.13` / `hyp-cli v0.2.3`：拒绝 `note write` 空参数空操作（返回 `INVALID_ARGUMENT` / 退出码 2，避免无意义推进 `updatedAtMs` 误伤乐观锁）；附件去重上传响应新增 `reused` 与 `reusedCount` 可观测标识；收藏夹附件操作（`add / remove / move`）传入裸 hash 时回显归一后的完整 `resolvedTargetId`；`note read` 与 `version read` 帮助补充空面 `0..0` 行区间说明。
- `v0.4.12` / `hyp-cli v0.2.2`：修复空面 `startLine/endLine` 倒序重叠（改为 `0..0`）、`note read` 补齐 `data.version`、`note relations --direction` 统一校验码与退出码 2、`note append` 支持单面自动推断、`version publish` 同名历史快照提示与 `duplicateCommitName`、`face order` 兼容全角分隔符与未知 ID 反引号清晰提示、收藏夹 `VERSION_CONFLICT` 明示重读顶层 `data.updatedAtMs`，并同步顶层 `hyp --help` 与各子命令帮助文档。
- `v0.4.11` / `hyp-cli v0.2.1`：后端 `search_notes` 面类型硬过滤（列表与搜索双模式，索引升 v2）与 `UNKNOWN_SEARCH_FIELD`、收藏夹严格递增 `updatedAtMs` 乐观锁与裸 hash `assetId` 全支持、附件去重 `displayName` 一致性、`patch_face` 独立错误码（`PATCH_NOT_UNIQUE` / `PATCH_NOT_FOUND`）；`hyp-cli` 本地参数校验统一退出码 2（`INVALID_ARGUMENT`）+ 单面类型自动推断、`note create` 前置校验杜绝孤儿笔记、写命令补齐 `--json` 顶层 `data` 并去重 `metadata.error`、子命令与 `exec` JSON 键拼写建议及必填参数汇总、`repo add/remove` 机器可读配置告警；`fw-app.build.json` 改为直接从 `src-tauri/binaries/` 装配 Go 后端。
- 升级 `tauri` 至 `2.13.0`、`tauri-build` 至 `2.8.0` 以适配 Cargo 1.100 构建目录布局，并重新打包发布 `v0.4.10` 以包含最新 Go 后端（修复 `v0.4.9` 打包到旧版后端的问题）。
- 后端写接口语义全面加固：乐观锁升级为显式指针校验（`expectedVersion <= 0` 触发 `VERSION_CONFLICT`）；搜索 `faceKinds` 与 `faceOrder` 校验未知面类型/面 ID（`UNKNOWN_FACE_KIND` / `FACE_NOT_FOUND`）；面设置严格区分未知设置项与非法值（`UNKNOWN_FACE_SETTING` / `INVALID_FACE_SETTING`），空设置 `{}` 不改动 `updatedAtMs`；同类型多面返回领域错误 `DUPLICATE_FACE_KIND`；版本重复发布透传 `ALREADY_UP_TO_DATE`；裸 hash 附件 ID 唯一时自动解析；附件上传去重保留显式 `displayName`。
- 未知笔记面类型改为快速失败：新建与保存接口提交非法面类型时直接报错，不再静默丢弃；校验在产生任何磁盘副作用之前完成。
- 附件上传源文件缺失时报错明示「源文件不存在」，不再误报为附件不存在。
- 新建收藏夹与收藏条目的标识格式与界面侧统一（36 进制毫秒时间前缀 + 随机后缀），不再两套格式并存。
- 笔记版本标识内嵌时间改用本地时间，与界面展示一致（原先内嵌 UTC，差 8 小时）。
- 新增收藏夹语义写入口（建夹 / 改夹 / 放入 / 移出 / 挪夹）：调用者只表达意图，后端内部读改写并统一带防覆盖保险丝（expectedVersion），写入成功回传新版本；放入校验目标真实存在，收藏夹引用拒绝自引用与环。
- 新增笔记元数据增量入口：只改提交的标题 / 简介 / 标签字段，缺失沿用旧值，与保存接口共用同一防覆盖保险丝。
- 新增附件同步上传入口：复用现有上传管道，一次调用等待全部落盘后直接返回附件编号与引用标记，不产生界面用的上传任务记录。
- 面顺序与面设置两个既有入口补上防覆盖保险丝：与笔记 / 收藏夹同语义，写入成功回传新版本标记。
- 调整索引页失效引用卡片交互：点击卡片本体不再直接清理引用，避免误触删除。
- 保留失效引用的明确清理入口：进入编辑状态后，通过卡片右上角菜单清理。
- 补充失效引用卡片说明文字，使提示与当前交互一致。
- 顶部栏「收藏夹」右侧新增「全局关系图」入口：用 canvas 渲染全仓库笔记的全局关系图，节点取自笔记索引（含无引用的孤立笔记）、边取自引用索引；支持滚轮对着光标缩放、拖空白处平移、悬停高亮节点及其直接邻居、拖动节点时重加热仿真、点击节点跳转到对应笔记，并提供斥力与往中心收的紧凑度两个布局参数调节。该页与主页 / 收藏夹 / 附件 / 全部笔记走同一套页面机制，可在设置里自由选择独立页面或模态窗。
