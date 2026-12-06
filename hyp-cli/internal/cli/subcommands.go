package cli

import (
	"fmt"
	"io"

	"hyp-cli/internal/hypcore"
)

// 各命令组接受的子命令清单：既用于未知子命令的 did you mean 提示，
// 也作为帮助与路由的唯一事实源。别名与主名并列登记。
var groupSubcommands = map[string][]string{
	"note":    {"search", "read", "relations", "create", "write", "patch-face", "update-meta", "append"},
	"face":    {"kinds", "list", "order", "settings", "delete"},
	"version": {"list", "read", "publish", "diff"},
	"asset":   {"search", "list", "upload", "update-meta"},
	"fav":     {"list", "create-folder", "update-folder", "add", "remove", "rm", "move", "mv"},
	"trash":   {"list"},
	"ref":     {"check", "pin"},
	"repo":    {"list", "add", "remove", "rm"},
	"config":  {"path", "show", "set"},
}

// unknownSubcommandError 构造未知子命令错误：附编辑距离最近的候选与帮助入口。
func unknownSubcommandError(group string, sub string) error {
	message := "unknown " + group + " subcommand " + `"` + sub + `"` + "（运行 hyp " + group + " --help 查看用法）"
	if suggestion := hypcore.SuggestName(sub, groupSubcommands[group]); suggestion != "" {
		message += "; did you mean: " + suggestion + "?"
	}
	return hypcore.Errorf(hypcore.CodeUnknownCommand, "%s", message)
}

// unknownGroupSubcommand 是各组未知子命令的统一出口：写出带码错误并按 --json 开关输出。
func unknownGroupSubcommand(ioStreams IO, group string, sub string, args []string) int {
	return writeCLIError(ioStreams, group, "", hasFlag(args, "--json", ""), unknownSubcommandError(group, sub))
}

// groupHelpPrinter 是各组总帮助的渲染入口：未知子命令提示可直接指向正确的帮助文案。
var groupHelpPrinter = map[string]func(io.Writer){
	"note":    printNoteHelp,
	"face":    printFaceHelp,
	"version": printVersionHelp,
	"asset":   printAssetHelp,
	"fav":     printFavoritesHelp,
	"trash":   printTrashHelp,
	"ref":     printRefHelp,
	"guide":   printGuideHelp,
	"repo":    printRepoHelp,
	"config":  printConfigHelp,
}

// runUnknownSubcommand 是未知子命令的统一处理：--json 模式输出结构化失败，
// 文本模式输出「错误 + 该组正确子命令清单」，只给失败、不留半截用法说明。
func runUnknownSubcommand(ioStreams IO, group string, sub string, args []string) int {
	jsonMode := hasFlag(args, "--json", "")
	if jsonMode {
		return writeCLIError(ioStreams, group, "", true, unknownSubcommandError(group, sub))
	}
	code := writeCLIError(ioStreams, group, "", false, unknownSubcommandError(group, sub))
	if printer, ok := groupHelpPrinter[group]; ok {
		fmt.Fprintln(ioStreams.Stderr)
		printer(ioStreams.Stderr)
	}
	return code
}
