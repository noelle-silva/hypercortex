# hyp-cli (`hyp`)

`hyp-cli` 是 HyperCortex 知识库的统一读写命令行工具，将原 `hypercortex_reader` 与 `hypercortex_writer` 融合并扩展为 **29 项能力**（12 项只读 + 17 项写入），编译为单个零外部依赖的 Go 可执行文件 `hyp.exe`，直接维护在 HyperCortex 仓库内。

它通过 HyperCortex 开放的外部访问服务（HTTP `/rpc` + Bearer 仓库密钥）工作，具备防覆盖版本校验（`expectedVersion`）、跨面连续行号续读、结构化 `--json`（顶层 `data` 字段 + 干净 `content` + `metadata.statusLine`）、分层退出码（`0` 成功 / `2` 参数 / `3` 配置 / `4` 网络 / `5` 不存在 / `6` 冲突 / `1` 其他）、统一机器可读错误码与固定 `[hyp]` 信息条。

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
- `--json`：以结构化 JSON 输出 `{status, content, data?, error?, metadata}`（剥离 `[hyp]` 状态行至 `metadata.statusLine`，失败必带 `metadata.code`）
- `-v, --version`：打印版本号
- `-h, --help`：支持顶层、命令组与子命令三级帮助（`hyp help <命令组> <子命令>` 或 `hyp <命令组> <子命令> --help`）

### 便携配置与仓库管理

- `hyp config path`
- `hyp config show`
- `hyp config set [--endpoint URL] [--max-output-chars N]`
- `hyp repo list`
- `hyp repo add --id <ID> --key <KEY> [--desc <DESC>]`
- `hyp repo remove --id <ID>`

### 笔记（`note`）

- `hyp note search [-q QUERY] [--fields title,description,tags,content] [--face-kinds markdown] [--folder-id ID] [--updated-from-ms MS] [--updated-to-ms MS] [--limit N] [--offset N]`
- `hyp note read (--dir <DIR> | --note-id <ID>) [--offset N] [--limit N] [--raw]`
- `hyp note relations (--note-id <ID> | --dir <DIR>) [--radius N] [--direction both|outgoing|incoming] [--section nodes|edges] [--limit N] [--offset N]`
- `hyp note create [--title T | --title-file PATH] [--note-description D] [--tags t1,t2] [--face-kinds k1,k2] [--faces JSON | --faces-file PATH | [--face-kind K] [--face-id ID] (--content TEXT | --content-file PATH)]`
- `hyp note write (--dir <DIR> | --note-id <ID>) [--title T | --title-file PATH] [--note-description D] [--tags t1,t2] [--face-kinds k1,k2] [--faces JSON | --faces-file PATH | [--face-kind K] [--face-id ID] (--content TEXT | --content-file PATH)] [--expected-version V]`
- `hyp note append (--dir <DIR> | --note-id <ID>) [--face-id ID] (--content TEXT | --content-file PATH) [--expected-version V]`
- `hyp note patch-face (--dir <DIR> | --note-id <ID>) --face-id <ID> (--old TEXT | --old-file PATH) (--new TEXT | --new-file PATH) [--replace-all] [--expected-version V]`
- `hyp note patch-face (--dir <DIR> | --note-id <ID>) --face-id <ID> (--edits JSON | --edits-file PATH|-) [--expected-version V]`（批量补丁：单个 `{old,new}` 对象或非空数组，按顺序原子执行；与 `--old`/`--new`/`--replace-all` 互斥）
- `hyp note update-meta (--dir <DIR> | --note-id <ID>) [--title T | --title-file PATH] [--note-description D] [--tags t1,t2] [--expected-version V]`

### 面（`face`）

- `hyp face kinds`
- `hyp face list (--dir <DIR> | --note-id <ID>) [--face-id ID]`（纯只读，不改动版本号）
- `hyp face order (--dir <DIR> | --note-id <ID>) --face-order id1,id2 [--expected-version V]`
- `hyp face settings (--dir <DIR> | --note-id <ID>) --face-id <ID> (--get | --settings JSON | --settings-file PATH | --settings-kv k=v) [--expected-version V]`
- `hyp face delete (--dir <DIR> | --note-id <ID>) --face-id <ID> [--mode trash|permanent] [--yes]`

### 版本快照（`version`）

- `hyp version`（无子命令时打印 CLI 版本）
- `hyp version list (--dir <DIR> | --note-id <ID>) [--limit N]`
- `hyp version read (--dir <DIR> | --note-id <ID>) --version-id <VID> [--offset N] [--limit N] [--raw]`
- `hyp version publish (--dir <DIR> | --note-id <ID>) (--commit-name NAME | --commit-name-file PATH)`（内容未变时幂等跳过，退出码 0）
- `hyp version diff (--dir <DIR> | --note-id <ID>) --from <V1> --to <V2>`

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

按全部 29 个动作名直接传入 JSON（支持 `--input-file -` 从标准输入读取、`--list-actions [--json]` 查询全部动作 schema、`hyp exec <action> --help` 查看单动作参数与示例）：

```powershell
hyp exec --list-actions
hyp exec read_note --help
hyp exec search_notes -r notes --input '{"query":"设计","limit":5}'
hyp exec write_note -r notes --input-file payload.json
```

## 构建与测试

```powershell
go -C hyp-cli test ./...
go -C hyp-cli build -o hyp.exe ./cmd/hyp
```
