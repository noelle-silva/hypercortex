> 归属：[仓库总入口](../README.md)

# launch：启动配置

让同一个 App 在一台机器上同时跑多份、互不干扰。

## 文件

- `launch.example.json`：示例，进 git。花括号里的是占位，开分支时由 eucli-cf 替换成这个分支的值。
- `launch.local.json`：真正生效的那份，不进 git。开分支时自动生成；手工使用时把示例复制过来，把占位换成实际的值。

## 配置项

| 项 | 作用 | 不写时 |
|---|---|---|
| `instance` | 实例名，追加到程序标识后，单实例锁按它区分 | 用默认标识 |
| `dataDir` | 实例根目录（绝对路径），其下放 `data`（应用数据）与 `webview2`（内嵌浏览器内核数据） | 程序本体旁边 |
| `devServerPort` | 开发时前端开发服务器的端口 | 1432 |

三项都可省略；整个文件不存在时，App 按默认方式启动。

## 生效路径

- `pnpm run build:resources`（开发启动与开发构建都会执行）把 `launch.local.json` 复制到开发程序本体旁边；本地没有这份文件时，同时清掉本体旁边残留的旧副本。
- App 启动时只读本体旁边的这一份，与从哪里启动无关。
- `pnpm run dev`（vite 配置）与 `pnpm run tauri:dev` 都按 `devServerPort` 对齐前端开发服务器端口。
- 正式发版包从不包含这份文件。

## eucli-inst 隔离托管清单

`eucli-inst.toml` 与 `eucli-inst-desktop.toml` 声明两档隔离验证运行：端口与 data/temp/logs/evidence/user_data 目录由 `eucli-inst` 统一分配，运行数据不落源码工作区。两档都开启 `[protect] git_clean = true`，托管运行前后核验工作区与 `data` 目录零污染。

| 清单 | 用途 | 模板变量 | 验收原子 |
| --- | --- | --- | --- |
| `eucli-inst.toml` | 轻量快检档：拉起真实 Go 后台与 Vite 开发服务器 | `backend_exe`（后台可执行文件路径） | [verify-ui-light](../.dev-tools/general-verification-tools/verify-ui-light/README.md) |
| `eucli-inst-desktop.toml` | 完整静默实机档：租约临时目录组装桌面副本并隐藏启动 | `app_dir`（装配好的应用包目录） | [verify-desktop-silent](../.dev-tools/general-verification-tools/verify-desktop-silent/README.md) |

清单中的 `[env]` 支持 `{{instance}}`、`{{port.<名称>}}`、`{{dir.<名称>}}` 与 `{{var.<名称>}}` 模板变量；未声明或拼错的变量由 `eucli-inst` 直接拒绝，不会原样输出。

<!-- edm-dep: launch/launch.example.json @ a8319309bf42 -->
