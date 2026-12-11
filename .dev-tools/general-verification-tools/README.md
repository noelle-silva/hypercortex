> 归属：[开发工具与分支适配器总览](../README.md)

# 通用验证原子

本目录收纳与具体业务无关、可跨项目复用的长期验证工具。每个子目录都是一个独立的「验证原子」，拥有自己的入口、测试与说明；验证命令只依赖 Node 标准库与对应的外部扫描器，不进入产品源码。

## 验证原子清单

| 工具 | 干嘛的 | 入口 |
| --- | --- | --- |
| [verify-static-lint](verify-static-lint/README.md) | 三语言统一静态检查：`tsc --noEmit`、`eslint .`、`backend-go` / `hyp-cli` 双 Go 模块 `golangci-lint`、Rust `cargo clippy -- -D warnings`；`--rust-test` 复用同一零污染保护执行 Rust 单测 | `node verify-static-lint/run.mjs` |
| [verify-secret-scan](verify-secret-scan/README.md) | 基于 gitleaks 的静态密钥扫描，覆盖工作树、暂存区与全历史 | `node verify-secret-scan/run.mjs` |
| [verify-ui-light](verify-ui-light/README.md) | 轻量快检档界面验收：`eucli-inst` 托管真实 Go 后台与 Vite，无头 `playwright-cli` 完成仓库创建与持久化回环 | `node verify-ui-light/run.mjs` |
| [verify-ui-property](verify-ui-property/README.md) | 界面级随机属性探索：`eucli-inst` 托管真实后台与 Vite，无头 `playwright-cli` 按确定性伪随机序列执行多步加权交互并逐步校验硬不变量，失败留存最小复现信息 | `node verify-ui-property/run.mjs` |
| [verify-desktop-silent](verify-desktop-silent/README.md) | 完整静默实机档验收：租约内桌面副本、Win32 隐藏窗口硬核验、真机 WebView2 CDP 运行时断言与进程树/端口清零 | `node verify-desktop-silent/run.mjs` |
| [verify-testdata](verify-testdata/README.md) | 测试数据生成器端到端验收：`eucli-inst` 命名租约、真实侧车 WebSocket RPC 载荷核验、冻结异常样本反证与 `clean` 安全回收 | `node verify-testdata/run.mjs` |

## `eucli-run` 封装入口

底层原子统一由仓根 `eucli-run.json` 的 `atom-*` 动作声明，封装层只按动作名串行调用：

| 封装 | 串行动作 | 用途 |
| --- | --- | --- |
| `verify-static` | `atom-static-lint` → `atom-secret-scan` → `atom-version-check` | 静态检查、密钥扫描与版本一致性 |
| `verify-unit` | `atom-test-build` → `atom-test-unit` → `atom-test-cli` → `atom-test-go` → `atom-test-rust` → `atom-test-property` → `atom-test-secret-scan` → `atom-test-testdata` | 构建脚本单测、前端单测、双 Go 模块单测、Rust 单测、属性测试、密钥扫描单测与测试数据生成器单测 |
| `verify-ui-fast` | `atom-ui-light` → `atom-ui-property` | 轻量快检档界面验收与界面级随机属性探索 |
| `verify-fast` | `verify-static` → `atom-test-property` → `atom-ui-light` | 静态检查、代码级属性测试与轻量界面验收的快速组合 |
| `verify-all` | `verify-static` → `verify-unit` → `verify-ui-fast` → `atom-inst-testdata` → `atom-desktop-silent` | 顶层全量闭环：静态检查、全部单测、两档界面验收、测试数据端到端验收与完整静默实机档 |

属性测试与随机探索相关动作：

- `atom-test-property`：`pnpm run test:property`，以 `vitest.property.config.ts` 执行 `src/**/*.property.test.ts`；
- `atom-ui-property`：`node .dev-tools/general-verification-tools/verify-ui-property/run.mjs`，界面级随机属性探索的默认 24 步入口。

密钥扫描相关动作：

- `atom-secret-scan`：以仓根 `.gitleaks.toml` 依次执行 `dir`、`staged`、`git` 三种范围的静态密钥扫描（默认 `all`）；
- `atom-test-secret-scan`：密钥扫描原子的参数解析、三级定位与真实 `gitleaks` 负向反证单测。

测试数据生成器相关动作：

- `testdata-list`：`node .dev-tools/eucli-testdata/cli.mjs list`，列出生成器预设与主题清单；
- `atom-test-testdata`：并行执行生成器单测与 `verify-testdata` 纯函数单测；
- `atom-inst-testdata`：`node .dev-tools/general-verification-tools/verify-testdata/run.mjs`，真实 `eucli-inst` 隔离实例端到端验收。

在仓库根运行封装：

```text
eucli-run run hypercortex verify-static
eucli-run run hypercortex verify-unit
```

封装统一使用 `ProcessStartInfo('cmd.exe')` `/d /c` 的无插值命令形态：只按动作名从 `eucli-run.json` 取值，不做 PowerShell 变量替换，失败立即透传退出码。因此任意封装都可以安全地嵌套引用其他封装；也可在仓库根直接以 `pwsh` 执行同名动作命令完成同样演练。

<!-- edm-dep: eucli-run.json @ 2e681c29af0e -->
