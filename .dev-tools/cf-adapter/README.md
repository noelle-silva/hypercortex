# cf-adapter（hypercortex 契约 3 适配器）

基于 v5 Tauri 桌面应用统一契约 3 模板：提供依赖缓存隔离、正式产物构建与清理、隐藏式隔离实例启停与全量回归测试。

## `index.mjs` 子命令

契约 3 适配器命令由 `eucli-cf` 注入 `EUCLI_CF_*` 环境变量后运行：

- `deps` / `build` / `start` / `health` / `stop` / `seed` / `test`：原有契约命令，行为与 `{ "status": "ok" }` 回执不变。
- `package`：真实 Release 编译并打原始 ZIP，产物落当前分支自己的构建区（`EUCLI_CF_BUILD_DIR` 下 `release-cargo-target/`、`release-stage/`、`release-out/`），不触碰 `src-tauri/target/` 与主仓 `runtime/main/`。该子命令面向 `eucli-run`，stdout 只输出单行紧凑 JSON（日志全部走 stderr），字段为 `appId`、`version`、`zipName`、`zipPath`、`sha256`、`sizeBytes`、`stageDir`；失败时 stderr 报错并以退出码 1 结束。

## `run-ephemeral.mjs`（eucli-run.json 隔离调度）

只用 Node 内置模块的极薄调度脚本，供仓库根目录 `eucli-run.json` 调用；分支、工作树与运行区全部由 `eucli-cf` 临时分支承载，不向主源码树与 C 盘 `%TEMP%` 写任何文件。

- `package`：开 `000-ephemeral/pkg-<ts>-<pid>` 临时分支 → 在临时分支工作树内跑 `eucli-cf exec --branch <分支> -- node .dev-tools/cf-adapter/index.mjs package` → 成功时**保留**该临时分支，stdout 输出带 `branch` 字段的单行 JSON 供发布使用；失败时立即退役临时分支并以退出码 1 结束。
- `package-cleanup [branch]`：发布成功或失败后由发布工具回收。传入 `branch` 时只退役该分支（必须以 `000-ephemeral/pkg-` 开头，严防误退役普通开发分支）；不传时扫描 `eucli-cf status`，退役全部 `000-ephemeral/pkg-*` 临时分支。成功时 stdout 输出 `{"status":"ok","retired":[...]}`。
- `test`：开 `000-ephemeral/test-<ts>-<pid>` 临时分支运行 `npm run test`，无论测试成败都在 `finally` 中退役该分支，并按测试退出码退出。

## 发布生命周期

1. `eucli-run run hypercortex package`：`run-ephemeral.mjs package` 产出 `zipPath` 与 `branch`。
2. 发布工具读取 `zipPath` 封装商店包、离线校验并委托 `eucli-release` 上传。
3. 无论发布成功与否，发布工具调用 `eucli-run run hypercortex package-cleanup -- <branch>` 销毁临时分支、工作树与运行区。
