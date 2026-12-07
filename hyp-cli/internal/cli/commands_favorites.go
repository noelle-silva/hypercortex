package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"hyp-cli/internal/hypcore"
)

func runFavoritesGroup(ctx context.Context, args []string, ioStreams IO) int {
	sub, rest, err := splitSubcommand(args)
	if err != nil {
		return writeCLIError(ioStreams, "fav", "", hasFlag(args, "--json", ""), err)
	}
	if sub == "" || strings.EqualFold(sub, "help") {
		printFavoritesHelp(ioStreams.Stdout)
		return 0
	}
	switch strings.ToLower(sub) {
	case "list":
		return runFavList(ctx, rest, ioStreams)
	case "create-folder":
		return runFavCreateFolder(ctx, rest, ioStreams)
	case "update-folder":
		return runFavUpdateFolder(ctx, rest, ioStreams)
	case "add":
		return runFavAddItem(ctx, rest, ioStreams)
	case "remove", "rm":
		return runFavRemoveItem(ctx, rest, ioStreams)
	case "move", "mv":
		return runFavMoveItem(ctx, rest, ioStreams)
	default:
		return runUnknownSubcommand(ioStreams, "fav", sub, rest)
	}
}

// runFavList 查看收藏夹树：范围 / 深度 / 骨架 / 字段 / 标签过滤彼此正交，
// 无参数调用保持完整全量输出。
func runFavList(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "folder-id", kind: flagString},
		{name: "depth", kind: flagString},
		{name: "folders-only", kind: flagBool},
		{name: "fields", kind: flagRepeatable},
		{name: "tag", kind: flagRepeatable},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionListFavorites, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printFavListHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionListFavorites, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("folder-id") {
		arguments["folderId"] = pf.str("folder-id")
	}
	if pf.has("depth") {
		v, err := pf.intVal("depth")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionListFavorites, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["depth"] = v
	}
	if pf.has("folders-only") {
		arguments["foldersOnly"] = pf.flagBool("folders-only")
	}
	if pf.has("fields") {
		arguments["fields"] = splitRepeatableList(pf.list("fields"))
	}
	if pf.has("tag") {
		arguments["tags"] = splitRepeatableList(pf.list("tag"))
	}
	return executeAction(ctx, ioStreams, hypcore.ActionListFavorites, pf, arguments)
}

func runFavCreateFolder(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "title", kind: flagString},
		{name: "folder-description", kind: flagString},
		{name: "folder-id", kind: flagString},
		{name: "expected-version", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionCreateFavoriteFolder, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printFavCreateFolderHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionCreateFavoriteFolder, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("title") {
		arguments["title"] = pf.str("title")
	}
	if pf.has("folder-description") {
		arguments["folderDescription"] = pf.str("folder-description")
	}
	if pf.has("folder-id") {
		arguments["folderId"] = pf.str("folder-id")
	}
	if pf.has("expected-version") {
		v, err := pf.floatVal("expected-version")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionCreateFavoriteFolder, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["expectedVersion"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionCreateFavoriteFolder, pf, arguments)
}

func runFavUpdateFolder(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "folder-id", kind: flagString},
		{name: "title", kind: flagString},
		{name: "folder-description", kind: flagString},
		{name: "expected-version", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionUpdateFavoriteFolder, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printFavUpdateFolderHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionUpdateFavoriteFolder, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("folder-id") {
		arguments["folderId"] = pf.str("folder-id")
	}
	if pf.has("title") {
		arguments["title"] = pf.str("title")
	}
	if pf.has("folder-description") {
		arguments["folderDescription"] = pf.str("folder-description")
	}
	if pf.has("expected-version") {
		v, err := pf.floatVal("expected-version")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionUpdateFavoriteFolder, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["expectedVersion"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionUpdateFavoriteFolder, pf, arguments)
}

func runFavAddItem(ctx context.Context, args []string, ioStreams IO) int {
	return runFavItemMutation(ctx, args, ioStreams, hypcore.ActionAddFavoriteItem)
}

func runFavRemoveItem(ctx context.Context, args []string, ioStreams IO) int {
	return runFavItemMutation(ctx, args, ioStreams, hypcore.ActionRemoveFavoriteItem)
}

func runFavItemMutation(ctx context.Context, args []string, ioStreams IO, action string) int {
	specs := []flagSpec{
		{name: "folder-id", kind: flagString},
		{name: "kind", kind: flagString},
		{name: "target-id", kind: flagString},
		{name: "expected-version", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, action, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		if action == hypcore.ActionAddFavoriteItem {
			printFavAddHelp(ioStreams.Stdout)
		} else {
			printFavRemoveHelp(ioStreams.Stdout)
		}
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, action, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("folder-id") {
		arguments["folderId"] = pf.str("folder-id")
	}
	if pf.has("kind") {
		arguments["kind"] = pf.str("kind")
	}
	if pf.has("target-id") {
		arguments["targetId"] = pf.str("target-id")
	}
	if pf.has("expected-version") {
		v, err := pf.floatVal("expected-version")
		if err != nil {
			return writeCLIError(ioStreams, action, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["expectedVersion"] = v
	}
	return executeAction(ctx, ioStreams, action, pf, arguments)
}

func runFavMoveItem(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "from-folder-id", kind: flagString},
		{name: "to-folder-id", kind: flagString},
		{name: "kind", kind: flagString},
		{name: "target-id", kind: flagString},
		{name: "expected-version", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionMoveFavoriteItem, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printFavMoveHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionMoveFavoriteItem, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("from-folder-id") {
		arguments["fromFolderId"] = pf.str("from-folder-id")
	}
	if pf.has("to-folder-id") {
		arguments["toFolderId"] = pf.str("to-folder-id")
	}
	if pf.has("kind") {
		arguments["kind"] = pf.str("kind")
	}
	if pf.has("target-id") {
		arguments["targetId"] = pf.str("target-id")
	}
	if pf.has("expected-version") {
		v, err := pf.floatVal("expected-version")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionMoveFavoriteItem, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["expectedVersion"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionMoveFavoriteItem, pf, arguments)
}

func printFavoritesHelp(w io.Writer) {
	fmt.Fprint(w, `hyp fav - 收藏夹与收藏条目管理（别名：favorite / favorites）

用法:
  hyp fav list [--folder-id ID] [--depth N] [--folders-only] [--fields 列表] [--tag 标签 ...]
  hyp fav create-folder --title <T> [--folder-description D] [--folder-id PARENT] [--expected-version V]
  hyp fav update-folder --folder-id <ID> [--title T] [--folder-description D] [--expected-version V]
  hyp fav add --folder-id <ID> --kind note|asset|folder --target-id <TID> [--expected-version V]
  hyp fav remove --folder-id <ID> --kind note|asset|folder --target-id <TID> [--expected-version V]
  hyp fav move --from-folder-id <FROM> --to-folder-id <TO> --kind note|asset|folder --target-id <TID> [--expected-version V]

版本字段与乐观锁（务必区分树的版本与单个文件夹的版本）:
  fav 写操作的 --expected-version 必须填【顶层 data.updatedAtMs】——整棵收藏夹树的
  版本（毫秒时间戳），来自 fav list --json 或上一次写操作的结果。
  - 不是 data.version：那是收藏夹数据结构格式版本，固定为 1，与内容无关；
  - 也不是 data.folders[].updatedAtMs：那是单个文件夹自身的修改时间，不能用于乐观锁，
    传它通常直接导致 VERSION_CONFLICT。

  读-改-写示例（先读树的版本，再写入）:
    hyp fav list -r notes --json                                  # 取顶层 data.updatedAtMs
    hyp fav create-folder -r notes --title 设计 --expected-version <data.updatedAtMs>

子命令帮助:
  hyp fav list --help            树形层级、缩进规则与结构化数据
  hyp fav create-folder --help   建夹参数
  hyp fav update-folder --help   改夹参数
  hyp fav add --help             放入条目
  hyp fav remove --help          移出条目
  hyp fav move --help            挪夹
`)
}

func printFavListHelp(w io.Writer) {
	fmt.Fprint(w, `hyp fav list - 查看收藏夹树与内容（渐进式展开）

用法:
  hyp fav list [--folder-id <ID>] [--depth <N>] [--folders-only] [--fields <列表>] [--tag <标签> ...]

选项:
  --folder-id <ID>   从指定收藏夹开始列出（缺省为根收藏夹）；不存在报 FOLDER_NOT_FOUND
  --depth <N>        最大展开层级：0 只看起始夹与折叠摘要，1 展开直接子项并折叠子夹；
                     缺省不限深度。被折叠的子夹在正文中标注（已折叠：N 子夹，M 篇笔记）
  --folders-only     仅输出收藏夹骨架（不列笔记明细与附件），每行附带直属 / 递归计数
  --fields <列表>    自定义字段，合法值：title、id、tags、desc、folder-desc；
                     缺省 title,id,folder-desc；传 title 即极简纯标题树
                     （逗号 / 全角逗号 / 顿号分隔，也可重复传参）
  --tag <标签>       按标签过滤笔记；多个 --tag 为 AND 交集（须同时包含全部标签），
                     仅保留匹配笔记及其祖先父夹路径；过滤下隐藏附件项

输出:
  正文按深度优先渲染收藏夹树：根为 "### 标题（id）"，每层子条目严格比所属收藏夹
  多缩进两个空格（子收藏夹、笔记、附件同规则），层级只由缩进决定。
  收藏指向已删除 / 不存在的笔记时显式标注「[缺失]」。
  --json 的 data 为结构化树：
    {version, rootFolderId, updatedAtMs, folders, refsByFolderId, notesById, folderStats}
  其中 folders 以收藏夹 id 为键，refsByFolderId 以收藏夹 id 为键保存条目数组
  （每项含 id / folderId / kind / targetId / createdAtMs / updatedAtMs）。
  notesById 给出可见笔记的元数据（每项必含 exists，按 --fields 裁剪 title/description/tags）；
  folderStats 给出每个可见夹的直属 / 递归计数；notesById 与 refsByFolderId 会随
  --folder-id / --depth / --tag / --folders-only 裁剪到本次实际可见范围，
  顶层 updatedAtMs 始终是整棵收藏夹树的乐观锁版本（写操作用它做 --expected-version）。
  发生 --max-output-chars 截断时，正文末尾会提示用 --depth / --folders-only / --folder-id 缩小范围。

示例:
  hyp fav list --repo notes
  hyp fav list --repo notes --depth 1
  hyp fav list --repo notes --fields title
  hyp fav list --repo notes --tag 设计 --tag 待办 --folders-only
`)
}

func printFavCreateFolderHelp(w io.Writer) {
	fmt.Fprint(w, `hyp fav create-folder - 新建收藏夹

用法:
  hyp fav create-folder --title <T> [--folder-description <D>] [--folder-id <PARENT>] [--expected-version <V>]

选项:
  --title <T>               必填，收藏夹标题
  --folder-description <D>  可选，收藏夹说明
  --folder-id <PARENT>      可选，上级收藏夹 id；缺省在根收藏夹下新建
  --expected-version <V>    可选，乐观锁版本：必须填【顶层 data.updatedAtMs】（整棵收藏夹树
                            的版本，毫秒时间戳，正整数），取自 fav list --json 或上一次写操作结果；
                            不是 data.version（格式版本，固定 1），
                            也不是 data.folders[].updatedAtMs（单个文件夹的修改时间）

输出:
  正文与 metadata 给出新收藏夹的 folderId、parentId 与写入后的版本（updatedAtMs）。

读-改-写示例:
  hyp fav list --json                          # 取顶层 data.updatedAtMs（不是 folders[].updatedAtMs）
  hyp fav create-folder --title 设计资料 --expected-version <data.updatedAtMs> --repo notes
`)
}

func printFavUpdateFolderHelp(w io.Writer) {
	fmt.Fprint(w, `hyp fav update-folder - 修改收藏夹标题 / 说明（增量补丁）

用法:
  hyp fav update-folder --folder-id <ID> [--title <T>] [--folder-description <D>] [--expected-version <V>]

选项:
  --folder-id <ID>          必填，收藏夹 id
  --title <T>               可选，新标题（非空）
  --folder-description <D>  可选，新说明；显式传空串表示清空
  --expected-version <V>    可选，乐观锁版本：必须填【顶层 data.updatedAtMs】（整棵收藏夹树
                            的版本，毫秒时间戳，正整数），不是 data.version（格式版本，固定 1），
                            也不是 data.folders[].updatedAtMs（单个文件夹的修改时间）

说明:
  --title 与 --folder-description 至少要传一个，全部不传报参数错误。
  只提交传入的字段，未传入的字段保持不变。

读-改-写示例:
  hyp fav list --json                                  # 取顶层 data.updatedAtMs（不是 folders[].updatedAtMs）
  hyp fav update-folder --folder-id f_1 --title 新名字 --expected-version <data.updatedAtMs> --repo notes
`)
}

func printFavAddHelp(w io.Writer) {
	fmt.Fprint(w, `hyp fav add - 把笔记 / 附件 / 子收藏夹放入收藏夹

用法:
  hyp fav add --folder-id <ID> --kind <K> --target-id <TID> [--expected-version <V>]

选项:
  --folder-id <ID>        必填，目标收藏夹 id
  --kind <K>              必填，条目类型；合法值：note（笔记）、asset（附件）、folder（收藏夹）
  --target-id <TID>       必填，被收藏对象的标识：
                            note    笔记 id（如 note-1）
                            asset   附件完整编号（如 abc.png）或后端可解析的裸编号
                            folder  收藏夹 id
  --expected-version <V>  可选，乐观锁版本：必须填【顶层 data.updatedAtMs】（整棵收藏夹树
                          的版本，毫秒时间戳，正整数），不是 data.version（格式版本，固定 1），
                          也不是 data.folders[].updatedAtMs（单个文件夹的修改时间）

输出:
  正文中的「收藏记录 id（refId）」只是收藏记录自身的标识，仅用于展示；
  remove / move 请继续使用 --kind 与 --target-id 寻址，不要使用 refId。

读-改-写示例:
  hyp fav list --json                             # 取顶层 data.updatedAtMs
  hyp fav add --folder-id f_1 --kind note --target-id note-1 --expected-version <data.updatedAtMs> --repo notes

示例:
  hyp fav add --folder-id f_1 --kind asset --target-id abc.png --repo notes
`)
}

func printFavRemoveHelp(w io.Writer) {
	fmt.Fprint(w, `hyp fav remove - 把条目从收藏夹移出（别名：rm，不删除被收藏对象本身）

用法:
  hyp fav remove --folder-id <ID> --kind <K> --target-id <TID> [--expected-version <V>]

选项:
  --folder-id <ID>        必填，收藏夹 id
  --kind <K>              必填，条目类型；合法值：note、asset、folder
  --target-id <TID>       必填，被移出对象的标识（笔记 id / 附件编号 / 收藏夹 id）；
                          请勿使用 add 输出中的 refId
  --expected-version <V>  可选，乐观锁版本：必须填【顶层 data.updatedAtMs】（整棵收藏夹树
                          的版本，毫秒时间戳，正整数），不是 data.version（格式版本，固定 1），
                          也不是 data.folders[].updatedAtMs（单个文件夹的修改时间）

读-改-写示例:
  hyp fav list --json                             # 取顶层 data.updatedAtMs
  hyp fav remove --folder-id f_1 --kind note --target-id note-1 --expected-version <data.updatedAtMs> --repo notes

示例:
  hyp fav remove --folder-id f_1 --kind asset --target-id abc.png --repo notes
`)
}

func printFavMoveHelp(w io.Writer) {
	fmt.Fprint(w, `hyp fav move - 把条目从一个收藏夹挪到另一个收藏夹（别名：mv）

用法:
  hyp fav move --from-folder-id <FROM> --to-folder-id <TO> --kind <K> --target-id <TID> [--expected-version <V>]

选项:
  --from-folder-id <FROM> 必填，来源收藏夹 id
  --to-folder-id <TO>     必填，目标收藏夹 id（不能与来源相同）
  --kind <K>              必填，条目类型；合法值：note、asset、folder
  --target-id <TID>       必填，被移动对象的标识；请勿使用 add 输出中的 refId
  --expected-version <V>  可选，乐观锁版本：必须填【顶层 data.updatedAtMs】（整棵收藏夹树
                          的版本，毫秒时间戳，正整数），不是 data.version（格式版本，固定 1），
                          也不是 data.folders[].updatedAtMs（单个文件夹的修改时间）

读-改-写示例:
  hyp fav list --json                             # 取顶层 data.updatedAtMs
  hyp fav move --from-folder-id f_1 --to-folder-id f_2 --kind note --target-id note-1 --expected-version <data.updatedAtMs> --repo notes

示例:
  hyp fav move --from-folder-id f_1 --to-folder-id f_2 --kind asset --target-id a.png --repo notes
`)
}
