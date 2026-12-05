package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	hypcli "hyp-cli"
	"hyp-cli/internal/hypcore"
)

func runVersionGroup(ctx context.Context, args []string, ioStreams IO) int {
	sub, rest, err := splitSubcommand(args)
	if err != nil {
		return writeCLIError(ioStreams, "version", "", hasFlag(args, "--json", ""), err)
	}
	if sub == "" {
		if hasFlag(rest, "--help", "-h") {
			printVersionHelp(ioStreams.Stdout)
			return 0
		}
		if hasFlag(rest, "--json", "") {
			ver := hypcli.Version()
			return writeCoreOutput(ioStreams, hypcore.ExecutionOutput{
				Status:  hypcore.StatusSuccess,
				Content: fmt.Sprintf("hyp %s", ver),
				Metadata: map[string]any{
					"name":    "hyp-cli",
					"version": ver,
				},
			}, true)
		}
		fmt.Fprintf(ioStreams.Stdout, "hyp %s\n", hypcli.Version())
		return 0
	}
	if strings.EqualFold(sub, "help") {
		printVersionHelp(ioStreams.Stdout)
		return 0
	}
	switch strings.ToLower(sub) {
	case "list":
		return runVersionList(ctx, rest, ioStreams)
	case "read":
		return runVersionRead(ctx, rest, ioStreams)
	case "publish":
		return runVersionPublish(ctx, rest, ioStreams)
	case "diff":
		return runVersionDiff(ctx, rest, ioStreams)
	default:
		return runUnknownSubcommand(ioStreams, "version", sub, rest)
	}
}

func runVersionList(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
		{name: "note-id", kind: flagString},
		{name: "limit", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionListVersions, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printVersionListHelp(ioStreams.Stdout)
		return 0
	}
	arguments := map[string]any{}
	if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
	} else if pf.has("note-id") {
		arguments["noteId"] = pf.str("note-id")
	} else if len(pf.position) == 1 {
		arguments["dir"] = pf.position[0]
	} else if len(pf.position) > 1 {
		return writeCLIError(ioStreams, hypcore.ActionListVersions, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[1]))
	}
	if pf.has("limit") {
		v, err := pf.intVal("limit")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionListVersions, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["limit"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionListVersions, pf, arguments)
}

func runVersionRead(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
		{name: "note-id", kind: flagString},
		{name: "version-id", kind: flagString},
		{name: "offset", kind: flagString},
		{name: "limit", kind: flagString},
		{name: "raw", kind: flagBool},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionReadVersion, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printVersionReadHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionReadVersion, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
	}
	if pf.has("note-id") {
		arguments["noteId"] = pf.str("note-id")
	}
	if pf.has("version-id") {
		arguments["versionId"] = pf.str("version-id")
	}
	if pf.has("offset") {
		v, err := pf.intVal("offset")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionReadVersion, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["offset"] = v
	}
	if pf.has("limit") {
		v, err := pf.intVal("limit")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionReadVersion, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["limit"] = v
	}
	return executeReadAction(ctx, ioStreams, hypcore.ActionReadVersion, pf, arguments)
}

func runVersionPublish(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
		{name: "note-id", kind: flagString},
		{name: "commit-name", kind: flagString},
		{name: "commit-name-file", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionPublishVersion, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printVersionPublishHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionPublishVersion, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
	}
	if pf.has("note-id") {
		arguments["noteId"] = pf.str("note-id")
	}
	commitName, err := textFlagOrFile(pf, "commit-name", "commit-name-file", ioStreams.Stdin)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionPublishVersion, pf.str("repo"), pf.flagBool("json"), err)
	}
	if commitName != "" {
		arguments["commitName"] = commitName
	}
	return executeAction(ctx, ioStreams, hypcore.ActionPublishVersion, pf, arguments)
}

func runVersionDiff(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
		{name: "note-id", kind: flagString},
		{name: "from", kind: flagString},
		{name: "to", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionDiffVersions, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printVersionDiffHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionDiffVersions, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
	}
	if pf.has("note-id") {
		arguments["noteId"] = pf.str("note-id")
	}
	if pf.has("from") {
		arguments["from"] = pf.str("from")
	}
	if pf.has("to") {
		arguments["to"] = pf.str("to")
	}
	return executeAction(ctx, ioStreams, hypcore.ActionDiffVersions, pf, arguments)
}

func printVersionHelp(w io.Writer) {
	fmt.Fprint(w, `hyp version - 查看 CLI 版本或管理笔记版本快照

用法:
  hyp version                                    查看 CLI 版本
  hyp version list    (--dir <DIR> | --note-id <ID>) [--limit N]
  hyp version read    (--dir <DIR> | --note-id <ID>) --version-id <VID> [--offset N] [--limit N] [--raw]
  hyp version publish (--dir <DIR> | --note-id <ID>) (--commit-name <NAME> | --commit-name-file <PATH|->)
  hyp version diff    (--dir <DIR> | --note-id <ID>) --from <V1> --to <V2>

每个子命令都有专属帮助:
  hyp version <子命令> --help
`)
}

func printVersionListHelp(w io.Writer) {
	fmt.Fprint(w, `hyp version list - 列出笔记的版本快照（按发布时间倒序）

用法:
  hyp version list (--dir <DIR> | --note-id <ID>) [--limit N]

寻址:
  --dir <DIR>        笔记目录；也可作为唯一位置参数传入
  --note-id <ID>     笔记 id；未提供 --dir 时经搜索索引精确解析目录

参数:
  --limit <N>        只返回最近的 N 个版本，必须为正整数；缺省返回全部

输出:
  逐个版本给出 versionId、提交名、发布时间与面清单；[hyp] 信息条含 count/total/latest。
  --json 时 metadata 含 noteId，metadata.data 含 versions 完整结构化清单。
`)
}

func printVersionReadHelp(w io.Writer) {
	fmt.Fprint(w, `hyp version read - 读取版本快照正文（按行续读）

用法:
  hyp version read (--dir <DIR> | --note-id <ID>) --version-id <VID> [--offset N] [--limit N] [--raw]

参数:
  --dir <DIR>        笔记目录；--note-id <ID> 可替代，经搜索索引解析目录
  --version-id <VID> 版本 id（必填）
  --offset <N>       起始行号，1 基，跨面连续；缺省 1。单位：行
  --limit <N>        本次最多返回的行数，正整数；缺省不限。单位：行
  --raw              纯文本模式只输出纯净正文行（不含装饰标题行），便于直接管道拼接

输出:
  与 hyp note read 同一套续读机制：metadata 始终包含 totalLines 与结构化 faces 清单
  [{faceId, kind, title, empty, settings, startLine, endLine}]；空面显式渲染「（空）」。
  （1 基闭区间；空面 empty=true 时固定为 startLine=0, endLine=0，不占正文行）
  本次返回全是空白行时 metadata.blankOnly=true；offset 超出范围时正文写明总行数。
  预算连头部都装不下时报 OUTPUT_BUDGET_TOO_SMALL（附建议最小预算）。
`)
}

func printVersionPublishHelp(w io.Writer) {
	fmt.Fprint(w, `hyp version publish - 为笔记当前内容发布版本快照

用法:
  hyp version publish (--dir <DIR> | --note-id <ID>)
                      (--commit-name <NAME> | --commit-name-file <PATH|->)

参数:
  --dir <DIR>                 笔记目录；--note-id <ID> 可替代，经搜索索引解析目录
  --commit-name <NAME>        提交名（必填）
  --commit-name-file <PATH|-> 从文件读取提交名（"-" 从 stdin）

Windows 命令行提示:
  提交名含 & | < > ^ 等 cmd 元字符时，--commit-name 会被 shell 解析成命令分隔或重定向，
  请改用 --commit-name-file（或加引号转义）：例如 echo 修复&调整 | hyp version publish --commit-name-file -
  含 & | < > ^ 的提交名一律推荐 --commit-name-file，避免被截断或误执行。

幂等行为:
  内容与最新发布版本一致时按成功返回（退出码 0）：metadata.skipped=true、code=ALREADY_UP_TO_DATE，
  正文明确说明已跳过重复发布，不会报失败。
`)
}

func printVersionDiffHelp(w io.Writer) {
	fmt.Fprint(w, `hyp version diff - 对比两个版本快照

用法:
  hyp version diff (--dir <DIR> | --note-id <ID>) --from <V1> --to <V2>

参数:
  --dir <DIR>        笔记目录；--note-id <ID> 可替代，经搜索索引解析目录
  --from <V1>        起始版本 id（必填）
  --to <V2>          目标版本 id（必填）

输出:
  按面逐行输出 unified diff 风格差异（" " 上下文、"-" 删除、"+" 新增），并给出变化面数与增 / 删行数摘要。
  --json 时 metadata.data 含 {addedLines, removedLines, changedFaces:[{faceId,kind,title,addedLines,removedLines}], diff}。
  内容完全一致时正文明确说明「两个版本的正文内容完全一致」。
`)
}
