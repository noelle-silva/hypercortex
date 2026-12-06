> 归属：[仓库总入口](../README.md)

# hyp-cli (`hyp`)

HyperCortex 知识库的统一读写命令行工具（纯 Go、零外部依赖单二进制 `hyp.exe`），通过 HyperCortex 外部访问服务（HTTP `/rpc` + Bearer 仓库密钥）工作。

**核心边界与安全约束**
- **便携数据目录**：配置与密钥永远跟随可执行文件，不写 `%APPDATA%` 或 `~/.config`。覆盖优先级：`--data-dir <DIR>` > 环境变量 `HYP_DATA_DIR` > `<exe 同级>/hyp-data/config.json`。
- **无默认仓库机制**：所有远端读写命令必须显式传入 `-r/--repo <ID>`（`ref check` 与平台级只读 `guide` 除外），防止多仓库误读误写；`config show` 与 `repo list` 永不输出原始密钥。
- **乐观锁防覆盖**：写操作支持 `--expected-version` 校验，避免并发静默覆盖。

## 初始化与接入

```powershell
hyp config set --endpoint http://127.0.0.1:43210
hyp repo add --id notes --key <你的访问钥匙> --desc "主力知识库"
hyp repo list
```

## 命令分组与帮助入口

命令分组：`config` · `repo` · `note` · `face` · `version` · `asset` · `fav` · `trash` · `ref`（外部文档引用核对与锚定）· `guide`（从应用实时拉取平台指南）· `exec`（全部底层动作 JSON 直通）。  
各命令完整参数、选项与动作 schema 以内置帮助为准：

```powershell
hyp --help
hyp help <命令组> <子命令>
hyp exec --list-actions
```

## 输出与分级退出码

- 支持全局 `--json` 输出结构化 `{status, content, data?, error?, metadata}`；失败必带机器可读错误码。
- 退出码：`0` 成功 · `1` 其他错误 · `2` 参数/用法错 · `3` 配置/仓库错 · `4` 网络/超时 · `5` 资源不存在 · `6` 并发/版本冲突。

## 构建与测试

```powershell
go -C hyp-cli test ./...
go -C hyp-cli build -o hyp.exe ./cmd/hyp
```

<!-- edm-dep: hyp-cli/eucli-cli.json @ c8cb02ee0d40 -->
<!-- edm-dep: hyp-cli/cmd/hyp/main.go @ c8cb02ee0d40 -->
