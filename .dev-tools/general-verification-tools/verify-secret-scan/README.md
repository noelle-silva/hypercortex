> 归属：[长期验证原子](../README.md)

# verify-secret-scan：静态密钥扫描

以 [gitleaks](https://github.com/gitleaks/gitleaks) 为核心的通用静态密钥扫描原子。纯 Node ESM、零第三方依赖，扫描前校验仓库标记，扫描时强制携带配置与脱敏参数。

## 命令

```powershell
# 默认：工作树 + 暂存区 + 全历史，三项全部通过才算通过
node .dev-tools/general-verification-tools/verify-secret-scan/run.mjs

# 单模式
node .dev-tools/general-verification-tools/verify-secret-scan/run.mjs --mode dir
node .dev-tools/general-verification-tools/verify-secret-scan/run.mjs --mode staged
node .dev-tools/general-verification-tools/verify-secret-scan/run.mjs --mode git
```

## 参数

| 参数 | 作用 | 缺省 |
| --- | --- | --- |
| `--root <dir>` | 目标仓库根目录 | 本脚本所在仓库 |
| `--gitleaks-bin <path>` | gitleaks 可执行文件 | 依次查找 `GITLEAKS_BIN`、`PATH` |
| `--mode <mode>` | `all` / `dir` / `staged` / `git` | `all` |
| `-h` / `--help` | 显示帮助 | — |

## 约定

- 扫描前校验目标根的 `fw-app.json`（项目声明）与 `.gitleaks.toml`（启用默认规则集）；
- 始终携带 `--config`、`--no-banner`、`--redact`，报告以 JSON 输出到 stdout，发现泄露时输出已脱敏；
- `git` 模式固定携带 `--log-opts=--all`，覆盖所有分支与标签的历史，而非仅当前分支 `HEAD`；
- 退出码：全部通过 `0`，发现泄露 `1`，参数或环境错误 `2`；
- 单测：`node --test ".dev-tools/general-verification-tools/verify-secret-scan/**/*.test.mjs"`，其中包含运行期拼接陷阱凭据的真实 gitleaks 拦截与脱敏反证。

## 配置范围

仓根 `.gitleaks.toml` 继承 gitleaks 默认规则集，只排除构建、依赖、缓存与运行目录及二进制文件；测试源码不得整目录放行，个别已知误报必须按「精确路径 + 精确字面量」最小放行并注明原因。
