> 归属：[长期验证原子](../README.md)

# verify-ui-light：轻量快检档界面验收

以 `eucli-inst` 托管真实 `hypercortex-backend.exe` 与 Vite 开发服务器，再用无头 `playwright-cli` 驱动真实页面完成仓库创建与持久化回环。全程运行数据落在租约目录，结束后自动回收进程树并核验零污染与证据。

## 用法

```powershell
# 外层（默认）：现场编译后台到系统临时目录，交给 eucli-inst 托管执行
node .dev-tools/general-verification-tools/verify-ui-light/run.mjs

# 复用已编译的后台可执行文件
node .dev-tools/general-verification-tools/verify-ui-light/run.mjs --backend-exe D:\build\hypercortex-backend.exe
```

外层读取仓根 `launch/eucli-inst.toml`，执行 `eucli-inst run --var backend_exe=<path> -- node run.mjs --inner`。

## 验收项

- 开发桥接端点返回 HTTP 200、`Cache-Control: no-store`、`ws://127.0.0.1:` 地址与租约数据目录一致；
- 默认仓库工作区就绪（`button[aria-label="切换仓库"]` 可见且可用，无初始化失败弹窗）；
- 切换仓库 → 新建仓库… → 输入 `烟测仓库-01` 并提交，切换按钮文本更新；
- 刷新后工作区仍就绪，且 `烟测仓库-01` 已持久化（当前激活仓库或存在于菜单中）；
- `console error` 与页面未捕获异常均为 0，留存 `ui-light-verified.png` 与 `verify-ui-light.report.json`。

## 隔离与回收

- 后台、Vite 与浏览器仅写入 `eucli-inst` 分配的 data/temp 目录；无头浏览器会话按租约标识命名，`finally` 必定关闭；
- 外层强制校验 `eucli-inst` 退出码、`protect: clean`、租约已从 `ls --json` 消失，以及截图与报告完整；
- 所有等待均为带超时的条件轮询，不使用盲目 `sleep`。
