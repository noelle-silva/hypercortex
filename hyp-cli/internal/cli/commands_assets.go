package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"hyp-cli/internal/hypcore"
)

func runAssetGroup(ctx context.Context, args []string, ioStreams IO) int {
	sub, rest, err := splitSubcommand(args)
	if err != nil {
		return writeCLIError(ioStreams, "asset", "", hasFlag(args, "--json", ""), err)
	}
	if sub == "" || strings.EqualFold(sub, "help") {
		printAssetHelp(ioStreams.Stdout)
		return 0
	}
	switch strings.ToLower(sub) {
	case "search":
		return runAssetSearch(ctx, rest, ioStreams)
	case "list":
		return runAssetList(ctx, rest, ioStreams)
	case "upload":
		return runAssetUpload(ctx, rest, ioStreams)
	case "update-meta":
		return runAssetUpdateMeta(ctx, rest, ioStreams)
	default:
		return runUnknownSubcommand(ioStreams, "asset", sub, rest)
	}
}

func runAssetSearch(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "query", short: "q", kind: flagString},
		{name: "fields", kind: flagRepeatable},
		{name: "kind", kind: flagString},
		{name: "size-from", kind: flagString},
		{name: "size-to", kind: flagString},
		{name: "updated-from-ms", kind: flagString},
		{name: "updated-to-ms", kind: flagString},
		{name: "limit", kind: flagString},
		{name: "offset", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionSearchAssets, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printAssetSearchHelp(ioStreams.Stdout)
		return 0
	}
	arguments := map[string]any{}
	if pf.has("query") {
		arguments["query"] = pf.str("query")
	} else if len(pf.position) == 1 {
		arguments["query"] = pf.position[0]
	} else if len(pf.position) > 1 {
		return writeCLIError(ioStreams, hypcore.ActionSearchAssets, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[1]))
	}
	if pf.has("fields") {
		arguments["fields"] = splitRepeatableList(pf.list("fields"))
	}
	if pf.has("kind") {
		arguments["kind"] = pf.str("kind")
	}
	if pf.has("size-from") {
		v, err := pf.floatVal("size-from")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSearchAssets, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["sizeFrom"] = v
	}
	if pf.has("size-to") {
		v, err := pf.floatVal("size-to")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSearchAssets, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["sizeTo"] = v
	}
	if pf.has("updated-from-ms") {
		v, err := pf.floatVal("updated-from-ms")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSearchAssets, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["updatedFromMs"] = v
	}
	if pf.has("updated-to-ms") {
		v, err := pf.floatVal("updated-to-ms")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSearchAssets, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["updatedToMs"] = v
	}
	if pf.has("limit") {
		v, err := pf.intVal("limit")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSearchAssets, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["limit"] = v
	}
	if pf.has("offset") {
		v, err := pf.intVal("offset")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSearchAssets, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["offset"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionSearchAssets, pf, arguments)
}

func runAssetList(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "limit", kind: flagString},
		{name: "offset", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionListAssets, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printAssetListHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionListAssets, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("limit") {
		v, err := pf.intVal("limit")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionListAssets, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["limit"] = v
	}
	if pf.has("offset") {
		v, err := pf.intVal("offset")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionListAssets, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["offset"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionListAssets, pf, arguments)
}

// runAssetUpload 上传附件：支持四种写法（--file、位置参数、--files JSON、--files-file）。
// --display-name 只在逐文件写法下可用，且数量必须与文件数完全一致——绝不部分配对、其余静默兜底。
func runAssetUpload(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "file", kind: flagRepeatable},
		{name: "display-name", kind: flagRepeatable},
		{name: "files", kind: flagString},
		{name: "files-file", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionUploadAssets, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printAssetUploadHelp(ioStreams.Stdout)
		return 0
	}
	hasBulk := pf.has("files") || pf.has("files-file")
	paths := append([]string{}, pf.list("file")...)
	paths = append(paths, pf.position...)
	displayNames := pf.list("display-name")

	if pf.has("files") && pf.has("files-file") {
		return writeCLIError(ioStreams, hypcore.ActionUploadAssets, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("cannot specify both --files and --files-file"))
	}
	if hasBulk && (len(paths) > 0 || len(displayNames) > 0) {
		return writeCLIError(ioStreams, hypcore.ActionUploadAssets, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("cannot mix --files/--files-file with --file/positional paths or --display-name"))
	}

	arguments := map[string]any{}
	if hasBulk {
		items, err := readBulkUploadItems(pf, ioStreams.Stdin)
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionUploadAssets, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["files"] = items
	} else {
		if len(paths) == 0 {
			return writeCLIError(ioStreams, hypcore.ActionUploadAssets, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("no files to upload: pass --file PATH, positional paths, --files JSON or --files-file"))
		}
		if pf.has("display-name") && len(displayNames) != len(paths) {
			return writeCLIError(ioStreams, hypcore.ActionUploadAssets, pf.str("repo"), pf.flagBool("json"),
				hypcore.Errorf(hypcore.CodeInvalidArgument,
					"--display-name 数量（%d）必须与文件数量（%d）完全一致：请要么省略 --display-name，要么为每个文件提供一个显示名", len(displayNames), len(paths)))
		}
		items := make([]any, 0, len(paths))
		for i, p := range paths {
			entry := map[string]any{"path": p}
			if i < len(displayNames) && strings.TrimSpace(displayNames[i]) != "" {
				entry["displayName"] = displayNames[i]
			}
			items = append(items, entry)
		}
		arguments["files"] = items
	}
	return executeAction(ctx, ioStreams, hypcore.ActionUploadAssets, pf, arguments)
}

// readBulkUploadItems 读取批量上传清单：--files JSON 或 --files-file 文件/标准输入。
func readBulkUploadItems(pf *parsedFlags, stdin io.Reader) ([]any, error) {
	raw := pf.str("files")
	if pf.has("files-file") {
		text, err := readTextFromFileOrStdin(pf.str("files-file"), stdin)
		if err != nil {
			return nil, err
		}
		raw = text
	}
	return decodeJSONArray(raw, "--files")
}

func runAssetUpdateMeta(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "asset-id", kind: flagString},
		{name: "ext", kind: flagString},
		{name: "display-name", kind: flagString},
		{name: "remark", kind: flagString},
		{name: "tags", kind: flagRepeatable},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionUpdateAssetMetadata, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printAssetUpdateMetaHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionUpdateAssetMetadata, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("asset-id") {
		arguments["assetId"] = pf.str("asset-id")
	}
	if pf.has("ext") {
		arguments["ext"] = pf.str("ext")
	}
	if pf.has("display-name") {
		arguments["displayName"] = pf.str("display-name")
	}
	if pf.has("remark") {
		arguments["remark"] = pf.str("remark")
	}
	if pf.has("tags") {
		arguments["tags"] = splitRepeatableList(pf.list("tags"))
	}
	return executeAction(ctx, ioStreams, hypcore.ActionUpdateAssetMetadata, pf, arguments)
}

func printAssetHelp(w io.Writer) {
	writeText(w, `hyp asset - 附件查询、上传与元数据更新

用法:
  hyp asset search [-q/--query Q] [--fields f1,f2] [--kind image|video|audio|document]
                   [--size-from N] [--size-to N] [--updated-from-ms MS] [--updated-to-ms MS]
                   [--limit N] [--offset N]
  hyp asset list [--limit N] [--offset N]
  hyp asset upload (--file PATH [--display-name NAME]... | PATH... | --files JSON | --files-file PATH)
  hyp asset update-meta --asset-id <ID> [--ext EXT] [--display-name NAME] [--remark TEXT] [--tags t1,t2]

子命令帮助:
  hyp asset search --help      搜索参数、匹配维度与分页语义
  hyp asset list --help        清单分页参数
  hyp asset upload --help      四种上传写法与 --files JSON 字段
  hyp asset update-meta --help 增量补丁语义与寻址规则
`)
}

func printAssetSearchHelp(w io.Writer) {
	writeText(w, `hyp asset search - 搜索附件（文本关键词 + 类型 / 大小 / 时间过滤 + 分页）

用法:
  hyp asset search [QUERY] [选项]

位置参数:
  QUERY                可选关键词；等价于 --query。传入多个位置参数会直接报错。

选项:
  -q, --query <Q>      关键词；同时给出位置参数时以 --query 为准
  --fields <f1,f2>     参与文本匹配的维度，可重复或逗号分隔；合法值：name（名称）、
                       remark（备注）、tags（标签）；缺省为三项全部匹配
  --kind <K>           附件类型过滤；合法值：image（图片）、video（视频）、
                       audio（音频）、document（文档）
  --size-from <N>      最小字节数（含）；非负整数
  --size-to <N>        最大字节数（含）；非负整数
  --updated-from-ms <MS>  更新时间下界（毫秒时间戳）
  --updated-to-ms <MS>    更新时间上界（毫秒时间戳）
  --limit <N>          本页条数；显式传入时必须为正整数，<= 0 报 INVALID_ARGUMENT
  --offset <N>         起始位置；显式传入时不得为负数，< 0 报 INVALID_ARGUMENT

输出:
  正文按更新时间倒序列出附件；--json 的 metadata.data 包含 {items, total}，
  metadata 始终回显实际生效的 limit / offset，还有下一页时给出 nextOffset。

示例:
  hyp asset search 参考 --repo notes
  hyp asset search --kind image --size-from 1024 --limit 20
  hyp asset search --fields tags --query 设计 --offset 20 --limit 20 --repo notes
`)
}

func printAssetListHelp(w io.Writer) {
	writeText(w, `hyp asset list - 列出附件池（按修改时间倒序）

用法:
  hyp asset list [--limit N] [--offset N]

选项:
  --limit <N>   本页条数；显式传入时必须为正整数，<= 0 报 INVALID_ARGUMENT；缺省返回全部
  --offset <N>  起始位置；显式传入时不得为负数，< 0 报 INVALID_ARGUMENT

输出:
  --json 的 metadata.data 包含 {items, total}；有下一页时给出 nextOffset。

示例:
  hyp asset list --repo notes
  hyp asset list --limit 50 --offset 50 --repo notes
`)
}

func printAssetUploadHelp(w io.Writer) {
	writeText(w, `hyp asset upload - 上传本机文件到附件池

用法（四种写法任选其一，不能混用）:
  hyp asset upload --file <PATH> [--file <PATH>...] [--display-name <NAME>...]
  hyp asset upload <PATH> [<PATH>...] [--display-name <NAME>...]
  hyp asset upload --files '<JSON 数组>'
  hyp asset upload --files-file <-|路径>

选项:
  --file <PATH>           待上传文件路径，可重复；相对路径会按当前工作目录解析为绝对路径
  --display-name <NAME>   附件显示名，可重复；只在逐文件写法下可用，
                          且数量必须与文件数完全一致（要么全部提供，要么一个都不传）
  --files <JSON>          JSON 数组，每个元素为对象，字段：
                            path         必填，文件路径（相对路径按当前工作目录解析）
                            displayName  可选，显示名；空串等价于未提供
                          出现其他字段会直接报错，不会静默忽略
  --files-file <-|路径>   从文件读取上述 JSON 数组；传 - 表示从标准输入读取

说明:
  上传前会先在本地检查源文件；源文件不存在时报 FILE_NOT_FOUND 并给出解析后的绝对路径。
  上传成功后正文给出完整 assetId（带扩展名，如 <hash>.png）与引用标记；
  --json 的 metadata.items 每项包含 assetId / rawAssetId / name / ext / kind / mime / marker，
  metadata.assetIds 为可直接复用的完整编号清单。

示例:
  hyp asset upload --file .\图.png --display-name 封面图 --repo notes
  hyp asset upload .\a.pdf .\b.pdf --repo notes
  hyp asset upload --files '[{"path":"C:\\tmp\\a.png","displayName":"参考图"}]' --repo notes
  echo '[{"path":"./a.png"}]' | hyp asset upload --files-file - --repo notes
`)
}

func printAssetUpdateMetaHelp(w io.Writer) {
	writeText(w, `hyp asset update-meta - 修改附件显示名 / 备注 / 标签（增量补丁）

用法:
  hyp asset update-meta --asset-id <ID> [--ext <EXT>]
                        [--display-name <NAME>] [--remark <TEXT>] [--tags <t1,t2>]

选项:
  --asset-id <ID>        必填。推荐直接传完整编号（如 abc.png），也接受裸编号（如 abc）
  --ext <EXT>            扩展名（如 png）。完整编号通常无需再传；裸编号且附件池中唯一时自动解析
  --display-name <NAME>  显示名；显式传空串表示清空
  --remark <TEXT>        备注；显式传空串表示清空
  --tags <t1,t2>         标签清单，可重复或逗号分隔；显式传空串表示清空全部标签

语义（安全增量补丁，与 note update-meta 一致）:
  - displayName / remark / tags 至少要传一个，全部不传报 INVALID_ARGUMENT，绝不静默清空元数据
  - 只传部分字段时：工具先查询该附件当前元数据，未传入的字段保留原值后整组提交
  - 显式传空串按清空处理（如 --remark ""）
  - 只传裸编号且未传 --ext：自动在附件池中定位；找不到报 ASSET_NOT_FOUND，
    命中多个不同扩展名时报 INVALID_ARGUMENT 并要求显式传 --ext
  - 同时显式传 --ext 时不做额外查询；未提供的字段会按空值提交，正文会给出醒目提示

输出:
  --json 的 metadata.asset 为完整结构化附件对象；metadata.assetId 为完整带扩展名编号。

示例:
  hyp asset update-meta --asset-id abc.png --remark "首页封面" --repo notes
  hyp asset update-meta --asset-id abc --tags 设计,封面 --repo notes
  hyp asset update-meta --asset-id abc.png --remark "" --repo notes
`)
}
