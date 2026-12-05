# hyp-cli (`hyp`)

`hyp-cli` 是 HyperCortex 知识库的统一读写命令行工具，将原 `hypercortex_reader`（10 项只读能力）与 `hypercortex_writer`（16 项写入能力）融合为单个零外部依赖的 Go 可执行文件 `hyp.exe`，直接维护在 HyperCortex 仓库内。

它通过 HyperCortex 开放的外部访问服务（HTTP `/rpc` + Bearer 仓库密钥）工作，保留全部业务语义：防覆盖版本校验（`expectedVersion`）、跨面连续行号续读、正文预算行边界截断、机器可读错误码与固定 `[hyp]` 信息条。

## 便携数据目录

配置与密钥**永远便携跟随本体**，不写入 `%APPDATA%` 或 `~/.config`：

- 默认目录：`<hyp.exe 所在目录>/hyp-data/config.json`
- 覆盖优先级：`--data-dir <DIR>` > 环境变量 `HYP_DATA_DIR` > `<exe 同级>/hyp-data`

快速初始化：

```powershell
hyp config set --endpoint http://127.0.0.1:43210
hyp repo add --id notes --key <你的访问钥匙> --desc "主力知识库"
hyp config show
hyp repo list
```

> `config show` 与 `repo list` 永不输出原始访问钥匙。
> **无默认仓库机制**：为避免多仓库误读误写，所有访问 HyperCortex 远端数据的命令都必须显式传入 `-r/--repo <仓库id>`（未传时直接快速失败并列出已注册仓库）。

## 命令一览

### 全局选项（可置于命令任意位置）

- `--data-dir <DIR>`：指定便携数据目录
- `-r, --repo <ID>`：选择已注册的仓库条目（**所有远端读写命令必填**）
- `--max-output-chars <N>`：下调本次正文输出字符数上限（不可超过配置上限，默认上限 50000）
- `--timeout-ms <N>`：单次 HTTP 请求超时（毫秒）
- `--description <TEXT>`：调用原因说明（记录在结果元数据中）
- `--json`：以结构化 JSON 输出 `{status, content, error?, metadata}`
- `-v, --version`：打印版本号

### 便携配置与仓库管理

- `hyp config path`
- `hyp config show`
- `hyp config set [--endpoint URL] [--max-output-chars N]`
- `hyp repo list`
- `hyp repo add --id <ID> --key <KEY> [--desc <DESC>]`
- `hyp repo remove --id <ID>`

### 笔记（`note`）

- `hyp note search [-q QUERY] [--fields title,description,tags,content] [--face-kinds markdown] [--folder-id ID] [--updated-from-ms MS] [--updated-to-ms MS] [--limit N] [--offset N]`
- `hyp note read --dir <DIR> [--offset N] [--limit N]`
- `hyp note relations --note-id <ID> [--radius N] [--direction both|outgoing|incoming] [--section nodes|edges] [--limit N] [--offset N]`
- `hyp note create [--title T] [--note-description D] [--tags t1,t2] [--face-kinds k1,k2]`
- `hyp note write --dir <DIR> --note-id <ID> --title <T> [--note-description D] [--tags t1,t2] [--face-kinds k1,k2] [--faces JSON | --faces-file PATH | --face-kind K --face-id ID (--content TEXT | --content-file PATH)] [--expected-version V]`
- `hyp note patch-face --dir <DIR> --face-id <ID> (--old TEXT | --old-file PATH) (--new TEXT | --new-file PATH) [--replace-all] [--expected-version V]`
- `hyp note update-meta --dir <DIR> [--title T] [--note-description D] [--tags t1,t2] [--expected-version V]`

### 面（`face`）

- `hyp face kinds`
- `hyp face order --dir <DIR> --face-order id1,id2 [--expected-version V]`
- `hyp face settings --dir <DIR> --face-id <ID> (--settings JSON | --settings-file PATH) [--expected-version V]`
- `hyp face delete --dir <DIR> --face-id <ID> [--mode trash|permanent]`

### 版本快照（`version`）

- `hyp version`（无子命令时打印 CLI 版本）
- `hyp version list --dir <DIR>`
- `hyp version read --dir <DIR> --version-id <VID> [--offset N] [--limit N]`
- `hyp version publish --dir <DIR> --commit-name <NAME>`

### 附件（`asset`）

- `hyp asset search [-q QUERY] [--fields name,remark,tags] [--kind image|video|audio|document] [--size-from N] [--size-to N] [--updated-from-ms MS] [--updated-to-ms MS] [--limit N] [--offset N]`
- `hyp asset list [--limit N] [--offset N]`
- `hyp asset upload (--file PATH [--display-name NAME]... | PATH... | --files JSON | --files-file PATH)`
- `hyp asset update-meta --asset-id <ID> [--ext EXT] [--display-name NAME] [--remark TEXT] [--tags t1,t2]`

### 收藏夹（`fav`）与回收站（`trash`）

- `hyp fav list`
- `hyp fav create-folder --title <T> [--folder-description D] [--folder-id PARENT] [--expected-version V]`
- `hyp fav update-folder --folder-id <ID> [--title T] [--folder-description D] [--expected-version V]`
- `hyp fav add --folder-id <ID> --kind note|asset|folder --target-id <TID> [--expected-version V]`
- `hyp fav remove --folder-id <ID> --kind note|asset|folder --target-id <TID> [--expected-version V]`
- `hyp fav move --from-folder-id <FROM> --to-folder-id <TO> --kind note|asset|folder --target-id <TID> [--expected-version V]`
- `hyp trash list`

### 原始动作直通（`exec`）

按原 26 个动作名直接传入 JSON（支持 `--input-file -` 从标准输入读取）：

```powershell
hyp exec search_notes -r notes --input '{"query":"设计","limit":5}'
hyp exec write_note -r notes --input-file payload.json
```

## 构建与测试

```powershell
go -C hyp-cli test ./...
go -C hyp-cli build -o hyp.exe ./cmd/hyp
```
