> 归属：[文档总索引](README.md)

# 开发、构建与测试

本应用采用 Tauri v2（Rust）+ React/Vite（pnpm）+ Go sidecar 架构，仓内附带独立 Go CLI 子模块（见 [hyp-cli/README.md](../hyp-cli/README.md)）。完整脚本清单以 `package.json` 为准，应用声明以 `fw-app.json` 为准。

如需自定义输出目录或多实例并行调试，先看 [dev/README.md](../dev/README.md) 与 [launch/README.md](../launch/README.md)。

## 常用开发与构建入口

```powershell
pnpm run tauri:dev           # 开发启动（前端端口按 launch/launch.local.json 对齐）
pnpm run build:backend       # 编译 Go sidecar
pnpm run build:ui            # typecheck + backend + vite + resources
pnpm run build:app:dev       # 装配开发态程序目录
pnpm run build:app           # 装配正式态程序目录
pnpm run apps:version:check  # 校验版本号一致性
pnpm run face:new            # 生成新笔记面脚手架
```

## 自动化验证

自动化验证统一由仓根 `eucli-run.json` 声明、经 `eucli-run` 封装串行调用；原子分工与完整动作清单见 [.dev-tools/README.md](../.dev-tools/README.md)。

```powershell
eucli-run run hypercortex verify-fast    # 静态检查 + 属性测试 + 轻量界面验收
eucli-run run hypercortex verify-all     # 全量闭环：静态检查、全部单测、界面验收、测试数据与静默实机档
eucli-run run hypercortex testdata-list  # 列出测试数据生成器的预设与主题
```

- 静态检查、密钥扫描、界面验收与测试数据端到端等底层原子：[.dev-tools/general-verification-tools/README.md](../.dev-tools/general-verification-tools/README.md)；
- 可复现测试数据生成器的生成、叠层与清理：[.dev-tools/eucli-testdata/README.md](../.dev-tools/eucli-testdata/README.md)；
- 单项测试与构建脚本仍可直接运行，完整命令以 `package.json` 的 `scripts` 及各工具 README 为准。

<!-- edm-dep: package.json @ 2d398a15294e -->
<!-- edm-dep: fw-app.json @ 17432eb05d6a -->
