> 归属：[长期验证原子](../README.md)

# verify-static-lint：统一静态检查

把本仓库的 5 项静态检查串成一个原子：TypeScript 类型检查、ESLint、双 Go 模块 `golangci-lint`、Rust `cargo clippy`。任一项失败立即非零退出，不产生任何构建产物污染。纯 Node ESM、零第三方依赖。

## 命令

```powershell
# 默认：5 项静态检查串行执行，全部通过才算通过
node .dev-tools/general-verification-tools/verify-static-lint/run.mjs

# 仅执行 Rust 测试（复用同一套零污染保护）
node .dev-tools/general-verification-tools/verify-static-lint/run.mjs --rust-test
```

## 检查项

| 顺序 | 检查 | 命令 |
| --- | --- | --- |
| 1 | TypeScript 类型检查 | `pnpm run typecheck` |
| 2 | TypeScript / React 广义 Lint | `pnpm run lint` |
| 3 | Go 本地侧车广义 Lint | `golangci-lint config verify` + `run --max-issues-per-linter=0 --max-same-issues=0 ./...`（`backend-go/`） |
| 4 | Go CLI 广义 Lint | 同上（`hyp-cli/`） |
| 5 | Rust 桌面外壳广义 Lint | `cargo clippy --manifest-path src-tauri/Cargo.toml --all-targets -- -D warnings` |

## Rust 零污染保护

每次 Rust 检查或测试都在 `try / finally` 中执行以下保护：

1. 启动前快照 `src-tauri/gen/schemas/*.json` 的原始字节；结束时按字节恢复被改写文件，删除本次新生成的 schema 文件；快照前不存在的目录在清空后移除。
2. 仅当 `dist/index.html` 或 `src-tauri/binaries/hypercortex-backend-<hostTriple>.exe` 缺失时创建最小临时占位；结束时删除自建占位与因此新建的空目录，绝不触碰既有真实产物。
3. 默认 `src-tauri/target` 路径长度超过 100 字符且外部未设置 `CARGO_TARGET_DIR` 时，自动指向 `path.join(os.tmpdir(), 'hypercortex-cargo-target')`，规避 Windows 路径长度限制。

## 约定

- 执行前校验仓库根的 `fw-app.json`（项目声明）、双模块 `.golangci.yml` 与 `src-tauri/Cargo.toml`；
- 子进程输出直通终端，失败时给出 `FAIL | <检查项> | exit=<code>` 与通过计数；
- 退出码：全部通过 `0`，检查失败 `1`，参数或环境错误 `2`。
