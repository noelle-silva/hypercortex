package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"hyp-cli/internal/hypcore"
)

func runFaceGroup(ctx context.Context, args []string, ioStreams IO) int {
	sub, rest, err := splitSubcommand(args)
	if err != nil {
		return writeCLIError(ioStreams, "face", "", hasFlag(args, "--json", ""), err)
	}
	if sub == "" || strings.EqualFold(sub, "help") {
		printFaceHelp(ioStreams.Stdout)
		return 0
	}
	switch strings.ToLower(sub) {
	case "kinds":
		pf, err := parseFlags(rest, nil)
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionListFaceKinds, "", hasFlag(rest, "--json", ""), err)
		}
		if pf.flagBool("help") {
			printFaceKindsHelp(ioStreams.Stdout)
			return 0
		}
		if len(pf.position) > 0 {
			return writeCLIError(ioStreams, hypcore.ActionListFaceKinds, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
		}
		return executeAction(ctx, ioStreams, hypcore.ActionListFaceKinds, pf, map[string]any{})
	case "list":
		return runFaceList(ctx, rest, ioStreams)
	case "order":
		return runFaceOrder(ctx, rest, ioStreams)
	case "settings":
		return runFaceSettings(ctx, rest, ioStreams)
	case "delete":
		return runFaceDelete(ctx, rest, ioStreams)
	default:
		return runUnknownSubcommand(ioStreams, "face", sub, rest)
	}
}

func runFaceList(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
		{name: "note-id", kind: flagString},
		{name: "face-id", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionListFaces, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printFaceListHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionListFaces, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
	}
	if pf.has("note-id") {
		arguments["noteId"] = pf.str("note-id")
	}
	if pf.has("face-id") {
		arguments["faceId"] = pf.str("face-id")
	}
	return executeAction(ctx, ioStreams, hypcore.ActionListFaces, pf, arguments)
}

func runFaceOrder(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
		{name: "note-id", kind: flagString},
		{name: "face-order", kind: flagRepeatable},
		{name: "expected-version", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionSaveFaceOrder, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printFaceOrderHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionSaveFaceOrder, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
	}
	if pf.has("note-id") {
		arguments["noteId"] = pf.str("note-id")
	}
	if pf.has("face-order") {
		arguments["faceOrder"] = splitRepeatableList(pf.list("face-order"))
	}
	if pf.has("expected-version") {
		v, err := pf.floatVal("expected-version")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSaveFaceOrder, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["expectedVersion"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionSaveFaceOrder, pf, arguments)
}

func runFaceSettings(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
		{name: "note-id", kind: flagString},
		{name: "face-id", kind: flagString},
		{name: "settings", kind: flagString},
		{name: "settings-file", kind: flagString},
		{name: "settings-kv", kind: flagRepeatable},
		{name: "get", kind: flagBool},
		{name: "expected-version", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionSaveFaceSettings, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printFaceSettingsHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionSaveFaceSettings, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	writeSources := 0
	for _, name := range []string{"settings", "settings-file", "settings-kv"} {
		if pf.has(name) {
			writeSources++
		}
	}
	if writeSources > 1 {
		return writeCLIError(ioStreams, hypcore.ActionSaveFaceSettings, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("cannot specify more than one of --settings, --settings-file, --settings-kv"))
	}
	if pf.has("get") && writeSources > 0 {
		return writeCLIError(ioStreams, hypcore.ActionSaveFaceSettings, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("--get cannot be combined with --settings/--settings-file/--settings-kv"))
	}
	if pf.has("get") && pf.has("expected-version") {
		return writeCLIError(ioStreams, hypcore.ActionSaveFaceSettings, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("--get is read-only and cannot be combined with --expected-version"))
	}
	arguments := map[string]any{}
	if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
	}
	if pf.has("note-id") {
		arguments["noteId"] = pf.str("note-id")
	}
	if pf.has("face-id") {
		arguments["faceId"] = pf.str("face-id")
	}
	// --get 走只读 list_faces：只查该面当前设置，绝不写盘、绝不 bump 版本号。
	if pf.flagBool("get") {
		if !pf.has("face-id") {
			return writeCLIError(ioStreams, hypcore.ActionListFaces, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("--get requires --face-id"))
		}
		return executeAction(ctx, ioStreams, hypcore.ActionListFaces, pf, arguments)
	}
	if pf.has("settings-file") {
		raw, err := readTextFromFileOrStdin(pf.str("settings-file"), ioStreams.Stdin)
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSaveFaceSettings, pf.str("repo"), pf.flagBool("json"), err)
		}
		settingsObj, err := decodeJSONObjectWithHint(raw, "--settings-file", false)
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSaveFaceSettings, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["settings"] = settingsObj
	} else if pf.has("settings") {
		settingsObj, err := decodeJSONObjectWithHint(pf.str("settings"), "--settings", true)
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSaveFaceSettings, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["settings"] = settingsObj
	} else if pf.has("settings-kv") {
		settingsObj, err := hypcore.ParseSettingsKV(pf.list("settings-kv"))
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSaveFaceSettings, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["settings"] = settingsObj
	}
	if !pf.has("settings") && !pf.has("settings-file") && !pf.has("settings-kv") {
		return writeCLIError(ioStreams, hypcore.ActionSaveFaceSettings, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("either --get or one of --settings/--settings-file/--settings-kv is required"))
	}
	if pf.has("expected-version") {
		v, err := pf.floatVal("expected-version")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSaveFaceSettings, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["expectedVersion"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionSaveFaceSettings, pf, arguments)
}

func runFaceDelete(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
		{name: "note-id", kind: flagString},
		{name: "face-id", kind: flagString},
		{name: "mode", kind: flagString},
		{name: "yes", kind: flagBool},
		{name: "confirm", kind: flagBool},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionDeleteFace, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printFaceDeleteHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionDeleteFace, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
	}
	if pf.has("note-id") {
		arguments["noteId"] = pf.str("note-id")
	}
	if pf.has("face-id") {
		arguments["faceId"] = pf.str("face-id")
	}
	if pf.has("mode") {
		arguments["mode"] = pf.str("mode")
	}
	if pf.flagBool("yes") || pf.flagBool("confirm") {
		arguments["confirm"] = true
	}
	return executeAction(ctx, ioStreams, hypcore.ActionDeleteFace, pf, arguments)
}

// decodeJSONObjectWithHint 解析 JSON 对象；当 --settings 解析失败时附加 shell 引号排查提示。
func decodeJSONObjectWithHint(raw string, label string, addShellHint bool) (map[string]any, error) {
	obj, err := decodeJSONObject(raw, label)
	if err != nil && addShellHint {
		return nil, fmt.Errorf("%w；请检查 shell 引号：JSON 需整体用单引号包裹，如 --settings '{\"displayMode\":\"natural\"}'；也可改用 --settings-file <PATH|-> 或 --settings-kv key=value", err)
	}
	return obj, err
}

func printFaceHelp(w io.Writer) {
	fmt.Fprint(w, `hyp face - 面类型查询、面清单、排序、设置与删除

子命令:
  kinds      列出可用于新建笔记的面类型及其设置声明
  list       只读列出某篇笔记的全部面（含当前设置，绝不改动版本号）
  order      调整面顺序
  settings   修改面设置；--get 只读查看当前设置（绝不改动版本号）
  delete     删除面（默认移入回收站；永久删除需 --yes 确认）

每个子命令都有专属帮助:
  hyp face <子命令> --help
`)
}

func printFaceKindsHelp(w io.Writer) {
	fmt.Fprint(w, `hyp face kinds - 列出可用于新建笔记的面类型

用法:
  hyp face kinds

输出:
  逐个面类型给出标签、kind、默认面 id 与设置项声明（键名、类型、默认值、可选值 / 范围）。
  --json 时 metadata.data.kinds 为完整结构化清单。
`)
}

func printFaceListHelp(w io.Writer) {
	fmt.Fprint(w, `hyp face list - 只读列出笔记的全部面

用法:
  hyp face list (--dir <DIR> | --note-id <ID>) [--face-id <ID>]

寻址:
  --dir <DIR>        笔记目录；--note-id <ID> 可替代，经搜索索引精确解析目录

参数:
  --face-id <ID>     只查看指定面的详情；缺省列出全部面

输出:
  按面顺序逐个给出标题、kind、faceId、文件与当前设置。
  --json 时 metadata.data 含 {noteId, dir, title, updatedAtMs, faceOrder, faces:[{faceId,kind,title,file,settings}]}。
  本命令纯只读（走 loadManifest），绝不改动 updatedAtMs。
`)
}

func printFaceOrderHelp(w io.Writer) {
	fmt.Fprint(w, `hyp face order - 调整面顺序

用法:
  hyp face order (--dir <DIR> | --note-id <ID>) --face-order <id1,id2,...> [--expected-version <V>]

参数:
  --dir <DIR>               笔记目录；--note-id <ID> 可替代，经搜索索引解析目录
  --face-order <id1,id2>    新面顺序，至少一个；未列出的面自动补齐到末尾。
                            多个面可用半角逗号（,）或中文全角顿号（、）/ 全角逗号（，）分隔，
                            也可重复传 --face-order 逐个给出
  --expected-version <V>    乐观锁版本（正整数）

示例:
  hyp face order --dir Notes/2026-12/n1 --face-order html,text
  hyp face order --dir Notes/2026-12/n1 --face-order 'html、text'
  hyp face order --dir Notes/2026-12/n1 --face-order html --face-order text
`)
}

func printFaceSettingsHelp(w io.Writer) {
	fmt.Fprint(w, `hyp face settings - 修改面设置（--get 只读查看）

用法:
  hyp face settings (--dir <DIR> | --note-id <ID>) --face-id <ID> --get
  hyp face settings (--dir <DIR> | --note-id <ID>) --face-id <ID>
                    (--settings <JSON> | --settings-file <PATH|-> | --settings-kv <key=value>)...
                    [--expected-version <V>]

参数:
  --dir <DIR>               笔记目录；--note-id <ID> 可替代，经搜索索引解析目录
  --face-id <ID>            目标面标识（必填）
  --get                     只读查看该面当前设置（走 loadManifest，不写盘、不 bump 版本号）
  --settings <JSON>         设置补丁，JSON 对象；值 null 表示删除该设置项
  --settings-file <PATH|->  从文件读取 --settings JSON（"-" 从 stdin）
  --settings-kv <k=v>       免引号键值入口，可重复或逗号分隔；值 null 表示删除，
                            true/false 自动转布尔，数字自动转数字，其余按字符串
  --expected-version <V>    乐观锁版本（正整数）

说明:
  --get 与写入类参数互斥；--settings / --settings-file / --settings-kv 三者只能选一个。
  shell 中直接写 JSON 容易因引号变形，推荐优先使用 --settings-kv。

示例:
  hyp face settings --dir Notes/2026-12/n1 --face-id html --settings-kv displayMode=natural,fixedScale=0.8
  hyp face settings --dir Notes/2026-12/n1 --face-id html --settings-file - < settings.json
  hyp face settings --note-id n1 --face-id html --get
`)
}

func printFaceDeleteHelp(w io.Writer) {
	fmt.Fprint(w, `hyp face delete - 删除面

用法:
  hyp face delete (--dir <DIR> | --note-id <ID>) --face-id <ID> [--mode trash|permanent] [--yes]

参数:
  --dir <DIR>               笔记目录；--note-id <ID> 可替代，经搜索索引解析目录
  --face-id <ID>            目标面标识（必填）
  --mode <M>                trash（默认，移入回收站）或 permanent（永久删除）
  --yes, --confirm          永久删除的显式确认开关（--mode permanent 时必填）

护栏:
  --mode permanent 必须显式传 --yes（或 --confirm），否则在发请求之前快速失败并报 CONFIRMATION_REQUIRED。
  永久删除不可恢复且不会进入回收站；请优先使用默认的 --mode trash。

输出:
  删除成功后给出剩余面数（删到 0 面时附带醒目警告）与救援提示。
  回收站中的面可在 HyperCortex 界面回收站恢复；历史内容可用 hyp version list / read 找回。

示例:
  hyp face delete --dir Notes/2026-12/n1 --face-id html
  hyp face delete --dir Notes/2026-12/n1 --face-id html --mode permanent --yes
`)
}
