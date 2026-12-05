package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"hyp-cli/internal/hypcore"
)

func runTrashGroup(ctx context.Context, args []string, ioStreams IO) int {
	sub, rest, err := splitSubcommand(args)
	if err != nil {
		return writeCLIError(ioStreams, "trash", "", hasFlag(args, "--json", ""), err)
	}
	if sub == "" || strings.EqualFold(sub, "help") {
		printTrashHelp(ioStreams.Stdout)
		return 0
	}
	switch strings.ToLower(sub) {
	case "list":
		pf, err := parseFlags(rest, nil)
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionListTrash, "", hasFlag(rest, "--json", ""), err)
		}
		if pf.flagBool("help") {
			printTrashListHelp(ioStreams.Stdout)
			return 0
		}
		if len(pf.position) > 0 {
			return writeCLIError(ioStreams, hypcore.ActionListTrash, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
		}
		return executeAction(ctx, ioStreams, hypcore.ActionListTrash, pf, map[string]any{})
	default:
		return writeCLIError(ioStreams, "trash", "", hasFlag(rest, "--json", ""), fmt.Errorf("unknown trash subcommand %q", sub))
	}
}

func printTrashHelp(w io.Writer) {
	fmt.Fprint(w, `hyp trash - 回收站只读查看

用法:
  hyp trash list

说明:
  仅支持只读查看；恢复需在 HyperCortex 界面侧的回收站操作。

子命令帮助:
  hyp trash list --help   回收站条目字段与结构化数据
`)
}

func printTrashListHelp(w io.Writer) {
	fmt.Fprint(w, `hyp trash list - 查看回收站条目（只读）

用法:
  hyp trash list [--repo <ID>]

选项:
  --repo <ID>  必填（全局选项 -r/--repo），目标仓库 id

输出:
  正文按条目列出「[类型] 标题」、id、删除时间与原位置；
  --json 的 metadata.data 包含 {items, total}，每项含
  kind / id / title / dir / assetId / ext / noteId / faceId /
  createdAtMs / updatedAtMs / deletedAtMs / originalDir。

说明:
  本命令只读；恢复与彻底删除需在 HyperCortex 界面侧的回收站操作。

示例:
  hyp trash list --repo notes
`)
}
