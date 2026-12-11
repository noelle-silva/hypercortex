> 归属：[长期验证原子](../README.md)

# verify-ui-property：界面级随机属性探索

以 `eucli-inst` 托管真实 `hypercortex-backend.exe` 与 Vite 开发服务器，再用无头 `playwright-cli` 驱动真实页面，按确定性伪随机序列连续执行多步加权交互，并在每一步后校验硬不变量。全程运行数据落在租约目录，结束后自动回收进程树并核验零污染、租约回收与证据完整。

## 用法

```powershell
# 外层（默认）：现场编译后台到系统临时目录，24 步、种子 20261210
node .dev-tools/general-verification-tools/verify-ui-property/run.mjs

# 指定种子与步数
node .dev-tools/general-verification-tools/verify-ui-property/run.mjs --seed 20261211 --steps 40

# 复用已编译的后台可执行文件
node .dev-tools/general-verification-tools/verify-ui-property/run.mjs --backend-exe <backend-exe 路径>
```

外层读取仓根 `launch/eucli-inst.toml`，执行 `eucli-inst run --var backend_exe=<path> -- node run.mjs --inner --seed <seed> --steps <steps>`，因此运行前必须把工作树改动提交干净（清单开启 `git_clean = true`）。

- `--seed <n>`：伪随机种子，十进制整数 `0..4294967295`，默认 `20261210`；同一种子与步数必然得到相同动作序列。
- `--steps <n>`：随机交互步数，`1..500`，默认 `24`。
- 非法参数立即以非零码退出；`-h/--help` 打印用法。

## 随机驱动

内层使用纯确定性 Mulberry32 伪随机生成器，随机性只来自 `--seed`：动作选择与动作参数都不读取时钟或 `Math.random()`。所有 UI 状态等待都是带超时的条件轮询，不使用盲目 `sleep`。

## 动作空间

| 动作 | 权重 | 行为 |
| --- | --- | --- |
| `open_and_close_repo_switcher` | 3 | 打开仓库切换菜单，确认菜单可见后按 Esc 关闭 |
| `open_and_close_quick_search` | 3 | 打开快速搜索浮层，确认输入框可见后按 Esc 关闭 |
| `fill_quick_search_query` | 3 | 打开快速搜索，填入种子派生的查询串并确认输入框已接受，再关闭 |
| `press_navigation_key` | 3 | 点击「附件」或「全部笔记」导航键，确认页面浮层打开后按 Esc 关闭 |
| `resize_viewport` | 2 | 在若干固定视口间切换，并确认 `window.innerWidth/innerHeight` 已生效 |
| `reload_page` | 1 | 刷新页面，重新安装页面异常监听并等待默认仓库工作区恢复就绪 |

## 逐步骤硬不变量

每一步动作完成后立即校验：

1. 页面未捕获异常（`error` 与 `unhandledrejection`）与 `console error` 均为 0；
2. `button[aria-label="切换仓库"]` 与主工作区持续健康挂载，且没有初始化失败弹窗；
3. `reload_page` 后默认仓库工作区恢复就绪，异常计数仍为 0。

全部步骤通过后留存终态截图 `ui-property-final.png`（大于 1KB）与 `verify-ui-property.report.json`（`ok: true`、`seed`、`steps`、完整 `trace`）。

## 故障复现

任意一步违背不变量时，内层会立即截取 `ui-property-failure.png`，写出含 `seed`、`failedStep`、`trace`、`reproduceCommand` 的报告 JSON，并向 stderr 打印可直接复现的命令，例如：

```powershell
node .dev-tools/general-verification-tools/verify-ui-property/run.mjs --seed 20261210 --steps 7
```

复现命令把步数收敛到失败步，使用同一种子即可重放相同的动作序列并再次触发同一故障。

## 隔离与回收

- 后台、Vite 与浏览器仅写入 `eucli-inst` 分配的 data/temp 目录；无头浏览器会话按租约标识命名，`finally` 必定关闭；
- 外层强制校验 `eucli-inst` 退出码、`protect: clean`、租约已从 `ls --json` 消失、报告 `ok: true`、trace 完整以及截图大小；
- 现场编译的后台可执行文件位于 `os.tmpdir()` 下的独立临时目录，结束后必定清理。
