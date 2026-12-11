> 归属：[长期验证原子](../README.md)

# verify-desktop-silent：完整静默实机档验收

在 `eucli-inst` 租约临时目录内组装独立桌面副本，注入合法 `launch.local.json`，以 `--fw-launched --fw-action hide` 静默启动真实 Tauri 客户端与 WebView2，并通过 CDP 完成真机运行时断言。

## 用法

```powershell
# 外层（默认）：按顺序探测 dist-app/v5-windows/package、dist-app/v5-windows-dev/package
node .dev-tools/general-verification-tools/verify-desktop-silent/run.mjs

# 没有应用包时先执行 pnpm run build:app:dev
node .dev-tools/general-verification-tools/verify-desktop-silent/run.mjs --build-if-missing

# 指定已装配的应用包
node .dev-tools/general-verification-tools/verify-desktop-silent/run.mjs --app-dir dist-app/v5-windows-dev/package
```

外层读取仓根 `launch/eucli-inst-desktop.toml`，执行 `eucli-inst run --var app_dir=<path> -- node run.mjs --inner`。

## 验收项

- 源应用包只读复制到 `<temp>/app`，`launch.local.json` 以 JSON 序列化写入，指向租约数据目录；
- `WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS` 注入动态 CDP 端口，`/json/version` 与 `/json/list` 出现应用页面目标；
- Win32 `EnumWindows` / `EnumDesktopWindows` / `IsWindowVisible` / `GetClassName` 跨桌面核验：可见应用窗口数为 0、`Tauri Window` 不可见、`MainWindowHandle` 为 0 或仅指向 IME / `Tao Thread Event Target` 等基础设施窗口；
- `msedgewebview2.exe` 命令行指向本次租约数据目录；
- 真机页面中 `typeof window.__TAURI_INTERNALS__ === 'object'`，默认仓库工作区真实渲染完成；
- `console error` 与页面未捕获异常均为 0，留存截图与 `verify-desktop-silent.report.json`；
- 外层核验 `protect: clean`、`<leaseTempDir>\app\` 与租约数据目录相关残留进程为 0、CDP 端口已关闭、租约已回收。

## 接入与回收

- 优先 `playwright-cli attach --cdp`，失败时自动回退 `chrome-devtools`，`finally` 必定 `detach` / `stop`；
- 桌面进程树由 `launch-desktop-silent.mjs` 在信号与异常退出时用 `taskkill /T /F` 回收；
- 所有等待均为带超时的条件轮询，不使用盲目 `sleep`。
