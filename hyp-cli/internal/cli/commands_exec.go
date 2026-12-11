package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"hyp-cli/internal/hypcore"
)

// actionHelpOrder 是 exec 帮助中动作的展示顺序：按命令组的业务分类聚合，
// 与根帮助的命令组顺序一致；未列入的动作按字典序追加在末尾。
var actionHelpOrder = []string{
	hypcore.ActionSearchNotes, hypcore.ActionReadNote, hypcore.ActionNoteRelations,
	hypcore.ActionCreateNote, hypcore.ActionWriteNote, hypcore.ActionPatchFace, "append_note", hypcore.ActionUpdateNoteMetadata,
	hypcore.ActionListFaceKinds, "list_faces", hypcore.ActionSaveFaceOrder, hypcore.ActionSaveFaceSettings, hypcore.ActionDeleteFace,
	hypcore.ActionListVersions, hypcore.ActionReadVersion, "diff_versions", hypcore.ActionPublishVersion,
	hypcore.ActionSearchAssets, hypcore.ActionListAssets, hypcore.ActionUploadAssets, hypcore.ActionUpdateAssetMetadata,
	hypcore.ActionListFavorites, hypcore.ActionCreateFavoriteFolder, hypcore.ActionUpdateFavoriteFolder,
	hypcore.ActionAddFavoriteItem, hypcore.ActionRemoveFavoriteItem, hypcore.ActionMoveFavoriteItem,
	hypcore.ActionListRepos, hypcore.ActionListTrash,
}

// actionCategories 是动作名到业务分类的稳定映射：帮助与清单按它聚合展示。
var actionCategories = map[string]string{
	hypcore.ActionSearchNotes: "note", hypcore.ActionReadNote: "note", hypcore.ActionNoteRelations: "note",
	hypcore.ActionCreateNote: "note", hypcore.ActionWriteNote: "note", hypcore.ActionPatchFace: "note",
	"append_note": "note", hypcore.ActionUpdateNoteMetadata: "note",
	hypcore.ActionListFaceKinds: "face", "list_faces": "face", hypcore.ActionSaveFaceOrder: "face",
	hypcore.ActionSaveFaceSettings: "face", hypcore.ActionDeleteFace: "face",
	hypcore.ActionListVersions: "version", hypcore.ActionReadVersion: "version",
	"diff_versions": "version", hypcore.ActionPublishVersion: "version",
	hypcore.ActionSearchAssets: "asset", hypcore.ActionListAssets: "asset",
	hypcore.ActionUploadAssets: "asset", hypcore.ActionUpdateAssetMetadata: "asset",
	hypcore.ActionListFavorites: "favorite", hypcore.ActionCreateFavoriteFolder: "favorite",
	hypcore.ActionUpdateFavoriteFolder: "favorite", hypcore.ActionAddFavoriteItem: "favorite",
	hypcore.ActionRemoveFavoriteItem: "favorite", hypcore.ActionMoveFavoriteItem: "favorite",
	hypcore.ActionListRepos: "repo", hypcore.ActionListTrash: "trash",
}

// actionDescriptions 是动作的一句话说明：直接进入动作清单与单动作帮助。
var actionDescriptions = map[string]string{
	hypcore.ActionSearchNotes:          "搜索笔记：关键词、匹配维度、面类型、收藏夹、更新时间范围与分页",
	hypcore.ActionReadNote:             "读取笔记全部面正文，行号跨面连续，支持 offset/limit 续读",
	hypcore.ActionNoteRelations:        "查看笔记引用关系图：半径、方向，可按 nodes/edges 分段翻页",
	hypcore.ActionCreateNote:           "新建空笔记（标题、简介、标签、面类型清单）",
	hypcore.ActionWriteNote:            "整篇写入笔记：一次提交面内容与笔记元数据，未提交的面保持不变",
	hypcore.ActionPatchFace:            "精确替换某个面里的一段文本，可选替换全部匹配；也支持 edits 批量补丁（原子执行）",
	"append_note":                      "在指定面正文末尾追加内容（自动补换行），无需整篇覆写",
	hypcore.ActionUpdateNoteMetadata:   "修改笔记元数据（标题 / 简介 / 标签），只改提交的字段",
	hypcore.ActionListFaceKinds:        "列出可用面类型及其设置声明（键名、类型、默认值与可选项）",
	"list_faces":                       "只读列出某篇笔记的全部面（含当前设置，绝不改动版本号）",
	hypcore.ActionSaveFaceOrder:        "调整面顺序（未列出的面自动补齐到末尾）",
	hypcore.ActionSaveFaceSettings:     "修改某个面的设置：补丁语义，值为 null 表示删除该设置项",
	hypcore.ActionDeleteFace:           "删除面：默认移入回收站，mode=permanent 永久删除",
	hypcore.ActionListVersions:         "列出某篇笔记的版本快照（按发布时间倒序）",
	hypcore.ActionReadVersion:          "读取某个版本快照的正文，与 read_note 同一套续读机制",
	"diff_versions":                    "对比两个版本快照的逐面差异，输出 unified 风格 diff 与增删行数摘要",
	hypcore.ActionPublishVersion:       "为笔记当前内容发布一个具名版本快照",
	hypcore.ActionSearchAssets:         "搜索附件：文本维度、类型、大小、更新时间范围与分页",
	hypcore.ActionListAssets:           "按修改时间倒序列出附件池，支持 limit/offset 分页",
	hypcore.ActionUploadAssets:         "上传本机附件，返回附件编号与可直接写入正文的引用标记",
	hypcore.ActionUpdateAssetMetadata:  "修改附件信息：显示名、备注与标签（增量补丁：未提交字段保留原值）",
	hypcore.ActionListFavorites:        "查看收藏夹结构与其内容：支持 folderId / depth / foldersOnly / fields / tags 渐进式展开",
	hypcore.ActionCreateFavoriteFolder: "在指定收藏夹（缺省为根）下新建子收藏夹",
	hypcore.ActionUpdateFavoriteFolder: "更新收藏夹的标题与说明（只提交要改的字段）",
	hypcore.ActionAddFavoriteItem:      "把笔记、附件或子收藏夹收进指定收藏夹",
	hypcore.ActionRemoveFavoriteItem:   "把条目从收藏夹中摘除（不动被收藏的对象本身）",
	hypcore.ActionMoveFavoriteItem:     "把条目从一个收藏夹移到另一个收藏夹",
	hypcore.ActionListRepos:            "列出本地配置中已注册的仓库条目（不访问 HyperCortex，不展示钥匙）",
	hypcore.ActionListTrash:            "查看回收站条目（只读，恢复需在 HyperCortex 界面侧操作）",
}

// actionArgumentTypes 是常用动作参数的取值形态说明：类型与枚举值来自引擎参数解析与后端目录，
// 未列出的参数一律按动作专属字段透传（参照后端接口文档）。
var actionArgumentTypes = map[string]string{
	"action":            "string（动作名）",
	"repo":              "string（仓库 id，所有远端动作必填）",
	"maxOutputChars":    "integer（1~配置上限）",
	"timeoutMs":         "integer（毫秒）",
	"description":       "string（调用原因，仅记录元数据）",
	"query":             "string（关键词）",
	"fields":            "string[]；笔记枚举 title|description|tags|content，附件枚举 name|remark|tags，list_favorites 枚举 title|id|tags|desc|folder-desc",
	"faceKinds":         "string[]（面类型，见 list_face_kinds）",
	"folderId":          "string（收藏夹 id；list_favorites 中为起始收藏夹）",
	"depth":             "integer（>= 0；list_favorites 最大展开层级，缺省不限）",
	"foldersOnly":       "boolean（list_favorites 仅输出收藏夹骨架，不列笔记与附件）",
	"updatedFromMs":     "number（毫秒时间戳）",
	"updatedToMs":       "number（毫秒时间戳）",
	"limit":             "integer（> 0）",
	"offset":            "integer（>= 1）",
	"dir":               "string（笔记包目录）",
	"noteId":            "string（笔记 id）",
	"radius":            "integer（> 0，缺省 1）",
	"direction":         "string（枚举 both|outgoing|incoming，缺省 both）",
	"section":           "string（枚举 nodes|edges；指定后才允许 limit/offset）",
	"kind":              "string（搜索附件枚举 image|audio|video|document；收藏条目枚举 note|asset|folder；面类型见 list_face_kinds）",
	"sizeFrom":          "number（字节）",
	"sizeTo":            "number（字节）",
	"title":             "string",
	"noteDescription":   "string",
	"folderDescription": "string",
	"tags":              "string[]（笔记或附件的标签；list_favorites 中按 AND 交集过滤笔记）",
	"faces":             "object[]（每项 {faceId?, kind, content}；content 可为空串表示清空）",
	"expectedVersion":   "number（防覆盖版本校验）",
	"faceId":            "string（面 id）",
	"oldString":         "string（逐字匹配，保留原始空白）",
	"newString":         "string（空串表示删除 oldString）",
	"replaceAll":        "boolean（缺省 false，仅替换唯一匹配）",
	"edits":             "object | object[]（批量补丁，每项 {old|oldString, new|newString, replaceAll?}；与 oldString/newString/replaceAll 互斥）",
	"faceOrder":         "string[]（至少一个 faceId）",
	"settings":          "object（值为 null 表示删除该设置项）",
	"mode":              "string（枚举 trash|permanent，缺省 trash）",
	"confirm":           "boolean（永久删除确认开关）",
	"content":           "string（追加的正文内容）",
	"commitName":        "string（版本提交名）",
	"versionId":         "string（版本 id）",
	"from":              "string（起始版本 id）",
	"to":                "string（目标版本 id）",
	"files":             "object[]（每项 {path, displayName?}）",
	"assetId":           "string（附件 id）",
	"ext":               "string（附件扩展名）",
	"displayName":       "string",
	"remark":            "string",
	"targetId":          "string（收藏目标 id）",
	"fromFolderId":      "string（来源收藏夹 id）",
	"toFolderId":        "string（目标收藏夹 id）",
}

// actionRequiredArguments 覆盖各动作的必填专属参数：未列出的动作没有必填的专属参数。
// 条件必填（如 update_note_metadata 至少提交一个字段）在动作说明与参数说明中给出。
var actionRequiredArguments = map[string][]string{
	hypcore.ActionReadNote:             {"dir", "noteId"},
	hypcore.ActionNoteRelations:        {"dir", "noteId"},
	hypcore.ActionWriteNote:            {"dir", "noteId", "title", "faces"},
	hypcore.ActionPatchFace:            {"dir", "faceId", "oldString", "newString"},
	"append_note":                      {"content"},
	"list_faces":                       {},
	hypcore.ActionSaveFaceOrder:        {"dir", "faceOrder"},
	hypcore.ActionSaveFaceSettings:     {"dir", "faceId", "settings"},
	hypcore.ActionDeleteFace:           {"dir", "faceId"},
	hypcore.ActionListVersions:         {"dir"},
	hypcore.ActionReadVersion:          {"dir", "versionId"},
	"diff_versions":                    {"from", "to"},
	hypcore.ActionPublishVersion:       {"dir", "commitName"},
	hypcore.ActionUpdateNoteMetadata:   {"dir"},
	hypcore.ActionUploadAssets:         {"files"},
	hypcore.ActionUpdateAssetMetadata:  {"assetId"},
	hypcore.ActionCreateFavoriteFolder: {"title"},
	hypcore.ActionUpdateFavoriteFolder: {"folderId"},
	hypcore.ActionAddFavoriteItem:      {"folderId", "kind", "targetId"},
	hypcore.ActionRemoveFavoriteItem:   {"folderId", "kind", "targetId"},
	hypcore.ActionMoveFavoriteItem:     {"fromFolderId", "toFolderId", "kind", "targetId"},
}

// execCommonArguments 是全部动作共用的调用参数名（与 hypcore 的公共参数清单一致）。
var execCommonArguments = []string{"action", "repo", "maxOutputChars", "timeoutMs", "description"}

// actionParameter 是动作清单中的单个参数自省视图。
type actionParameter struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
}

// actionSummary 是动作清单中的单个动作自省视图。
type actionSummary struct {
	Name              string            `json:"name"`
	Category          string            `json:"category"`
	Description       string            `json:"description"`
	RequiredArguments []string          `json:"requiredArguments"`
	OptionalArguments []string          `json:"optionalArguments"`
	Parameters        []actionParameter `json:"parameters"`
	CommonArguments   []string          `json:"commonArguments"`
	Usage             string            `json:"usage"`
	Example           string            `json:"example"`
}

// orderedActions 返回按业务分类排序的全部动作名：分类顺序取 actionHelpOrder 的首次出现顺序，
// 只保留当前引擎支持的动作（帮助登记可先行于引擎实现）；actionHelpOrder 未登记的动作
// 按字典序追加在末尾，保证新增动作永远不会从清单里消失。
func orderedActions() []string {
	categoryOrder := make([]string, 0, len(actionCategories))
	seenCategory := map[string]bool{}
	grouped := map[string][]string{}
	seenAction := map[string]bool{}
	for _, action := range actionHelpOrder {
		if !isKnownAction(action) || seenAction[action] {
			continue
		}
		seenAction[action] = true
		category := actionCategory(action)
		if !seenCategory[category] {
			seenCategory[category] = true
			categoryOrder = append(categoryOrder, category)
		}
		grouped[category] = append(grouped[category], action)
	}
	out := make([]string, 0, len(seenAction))
	for _, category := range categoryOrder {
		out = append(out, grouped[category]...)
	}
	tail := make([]string, 0)
	for _, action := range hypcore.AllActions() {
		if !seenAction[action] {
			tail = append(tail, action)
		}
	}
	sort.Strings(tail)
	return append(out, tail...)
}

// actionCategory 返回动作的业务分类；未登记分类的动作归入 other，保证分组标题始终可读。
func actionCategory(action string) string {
	if category, ok := actionCategories[action]; ok && category != "" {
		return category
	}
	return "other"
}

// describeAction 生成单个动作的自省视图：必填 / 可选参数与类型均来自引擎事实源。
func describeAction(action string) actionSummary {
	return actionSummary{
		Name:              action,
		Category:          actionCategory(action),
		Description:       actionDescriptions[action],
		RequiredArguments: requiredActionArguments(action),
		OptionalArguments: optionalActionArguments(action),
		Parameters:        actionParameters(action),
		CommonArguments:   execCommonArguments,
		Usage:             "hyp exec " + action + " -r/--repo <repo> --input '<JSON>'",
		Example:           actionExample(action),
	}
}

// actionParameters 按稳定顺序列出动作专属参数及其类型与必填标记。
func actionParameters(action string) []actionParameter {
	names := hypcore.ActionArguments(action)
	required := requiredActionArguments(action)
	out := make([]actionParameter, 0, len(names))
	for _, name := range names {
		out = append(out, actionParameter{
			Name:     name,
			Type:     describeArgument(name),
			Required: containsString(required, name),
		})
	}
	return out
}

// requiredActionArguments 返回动作的「必然必填」专属参数副本：
// 声明了替代参数的必填项（如 patch_face 的 oldString / newString 可由 edits 替代）
// 不再计入必然必填，改由可选参数清单呈现；未登记的动作没有必填专属参数。
func requiredActionArguments(action string) []string {
	names, ok := actionRequiredArguments[action]
	if !ok {
		return []string{}
	}
	out := make([]string, 0, len(names))
	for _, name := range names {
		if len(hypcore.ActionAlternativeArguments(action, name)) > 0 {
			continue
		}
		out = append(out, name)
	}
	return out
}

// optionalActionArguments 返回动作的可选专属参数：引擎参数清单去掉必然必填项，保持字典序。
func optionalActionArguments(action string) []string {
	required := requiredActionArguments(action)
	out := make([]string, 0, len(hypcore.ActionArguments(action)))
	for _, name := range hypcore.ActionArguments(action) {
		if !containsString(required, name) {
			out = append(out, name)
		}
	}
	return out
}

// actionExampleExtraArguments 补充动作示例中除必填参数外仍需展示的参数：
// 例如 patch_face 的经典单条替换参数在声明上可被 edits 整组替代，不再计入必填，
// 但示例仍应展示这条最常用的调用方式。
var actionExampleExtraArguments = map[string][]string{
	hypcore.ActionPatchFace: {"oldString", "newString"},
}

// actionExample 生成单个动作的 JSON 调用示例：必填参数给出占位值；
// 序列化时关闭 HTML 转义，示例中的占位符原样可读。
func actionExample(action string) string {
	payload := map[string]any{"action": action}
	keys := append(requiredActionArguments(action), actionExampleExtraArguments[action]...)
	for _, key := range keys {
		payload[key] = placeholderValue(key)
	}
	var buffer strings.Builder
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(payload); err != nil {
		return ""
	}
	return "hyp exec " + action + " -r/--repo <repo> --input '" + strings.TrimRight(buffer.String(), "\n") + "'"
}

// placeholderValue 按参数名给出示例占位值，让示例可直接照着改。
func placeholderValue(key string) any {
	switch key {
	case "faces":
		return []map[string]any{{"kind": "markdown", "content": "正文内容"}}
	case "edits":
		return []map[string]any{{"oldString": "旧文本", "newString": "新文本"}}
	case "files":
		return []map[string]any{{"path": "C:/path/to/file.png"}}
	case "faceOrder":
		return []string{"text"}
	case "settings":
		return map[string]any{"displayMode": "natural"}
	default:
		return "<" + key + ">"
	}
}

// describeArgument 返回参数的取值形态说明；未登记的参数标注为透传字段。
func describeArgument(name string) string {
	if text, ok := actionArgumentTypes[name]; ok {
		return text
	}
	return "动作专属字段（按后端接口文档透传）"
}

// containsString 判断字符串切片是否包含目标值。
func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// isKnownAction 判断动作名是否受支持（大小写不敏感）。
func isKnownAction(action string) bool {
	normalized := strings.ToLower(strings.TrimSpace(action))
	for _, known := range hypcore.AllActions() {
		if known == normalized {
			return true
		}
	}
	return false
}

// unknownActionError 构造未知动作错误：附编辑距离最近的候选动作与清单入口。
func unknownActionError(action string) error {
	message := fmt.Sprintf("unsupported action %q (run 'hyp exec --list-actions' for all actions)", action)
	if suggestion := suggestFlagName(strings.ToLower(strings.TrimSpace(action)), hypcore.AllActions()); suggestion != "" {
		message += "; did you mean: " + suggestion + "?"
	}
	return hypcore.Errorf(hypcore.CodeInvalidArgument, "%s", message)
}

// runExecCommand 提供按原始动作名直接以 JSON 入参调用引擎全部能力的直通入口，
// 方便 AI Agent 或脚本按既有 schema 无缝调用；同时提供动作清单与单动作帮助的自省入口。
// readExecArguments 读取直通执行的 JSON 入参：--input 或 --input-file 文件/标准输入。
func readExecArguments(pf *parsedFlags, stdin io.Reader) (map[string]any, error) {
	if !pf.has("input") && !pf.has("input-file") {
		return map[string]any{}, nil
	}
	raw := pf.str("input")
	if pf.has("input-file") {
		text, err := readTextFromFileOrStdin(pf.str("input-file"), stdin)
		if err != nil {
			return nil, err
		}
		raw = text
	}
	if strings.TrimSpace(raw) == "" {
		return map[string]any{}, nil
	}
	return decodeJSONObject(raw, "--input")
}

func runExecCommand(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "input", kind: flagString},
		{name: "input-file", kind: flagString},
		{name: "list-actions", kind: flagBool},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, "exec", "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("list-actions") {
		return writeActionList(ioStreams, pf.flagBool("json"))
	}
	if pf.flagBool("help") || (len(pf.position) == 0 && !pf.has("input") && !pf.has("input-file")) {
		if len(pf.position) == 1 {
			return writeActionHelp(ioStreams, pf.position[0], pf.flagBool("json"))
		}
		printExecHelp(ioStreams.Stdout)
		return ExitOK
	}
	if pf.has("input") && pf.has("input-file") {
		return writeCLIError(ioStreams, "exec", pf.str("repo"), pf.flagBool("json"), hypcore.Errorf(hypcore.CodeInvalidArgument, "cannot specify both --input and --input-file"))
	}
	if len(pf.position) > 1 {
		return writeCLIError(ioStreams, "exec", pf.str("repo"), pf.flagBool("json"), hypcore.Errorf(hypcore.CodeInvalidArgument, "unexpected positional argument: %s", pf.position[1]))
	}

	arguments, err := readExecArguments(pf, ioStreams.Stdin)
	if err != nil {
		return writeCLIError(ioStreams, "exec", pf.str("repo"), pf.flagBool("json"), err)
	}

	action := ""
	if len(pf.position) == 1 {
		action = strings.TrimSpace(pf.position[0])
	}
	if action == "" {
		if fromJSON, ok := arguments["action"].(string); ok {
			action = strings.TrimSpace(fromJSON)
		}
	}
	if action == "" {
		return writeCLIError(ioStreams, "exec", pf.str("repo"), pf.flagBool("json"), hypcore.Errorf(hypcore.CodeMissingRequiredArgument, "action name is required (pass as positional argument or in JSON payload); run 'hyp exec --list-actions' for all actions"))
	}
	// 动作名必须在受支持清单内：未知动作快速失败并给出编辑距离候选，绝不透传到后端。
	if !isKnownAction(action) {
		return writeCLIError(ioStreams, "exec", pf.str("repo"), pf.flagBool("json"), unknownActionError(action))
	}
	action = strings.ToLower(action)
	if err := validateExecArguments(action, arguments); err != nil {
		return writeCLIError(ioStreams, "exec", pf.str("repo"), pf.flagBool("json"), err)
	}
	return executeAction(ctx, ioStreams, action, pf, arguments)
}

// validateExecArguments 在直通入口发请求前做与引擎一致的参数校验：
// 先报未知参数键（附编辑距离候选 did you mean），再一次性点名全部缺失必填项。
func validateExecArguments(action string, arguments map[string]any) error {
	allowed := make([]string, 0, len(execCommonArguments)+len(hypcore.ActionArguments(action)))
	allowed = append(allowed, execCommonArguments...)
	allowed = append(allowed, hypcore.ActionArguments(action)...)
	known := make(map[string]bool, len(allowed))
	for _, key := range allowed {
		known[key] = true
	}
	unknown := make([]string, 0)
	for key := range arguments {
		if !known[key] {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		parts := make([]string, 0, len(unknown))
		for _, key := range unknown {
			message := key
			if suggestion := hypcore.SuggestName(key, allowed); suggestion != "" {
				message += " (did you mean: " + suggestion + "?)"
			}
			parts = append(parts, message)
		}
		return hypcore.Errorf(hypcore.CodeInvalidArgument,
			"unknown argument(s) for action %s: %s", action, strings.Join(parts, ", "))
	}
	return validateExecRequiredArguments(action, arguments)
}

// validateExecRequiredArguments 在直通入口发请求前一次性点名全部缺失的必填参数，
// 而不是让引擎逐个报第一个缺失项。
// 寻址参数 dir / noteId 是二选一：只有两者都缺失时才同时列出（与必填清单口径一致）；
// write_note 的 title 在已有笔记寻址时按引擎语义可省略（沿用原标题），不参与必填报错。
// 声明了替代参数的必填项（如 patch_face 的 oldString / newString 可由 edits 替代）
// 已由 requiredActionArguments 从必填清单中剔除，这里只校验真正必然必填的参数。
func validateExecRequiredArguments(action string, arguments map[string]any) error {
	required := requiredActionArguments(action)
	if len(required) == 0 {
		return nil
	}
	hasAddress := argumentProvided(arguments, "dir") || argumentProvided(arguments, "noteId")
	missing := make([]string, 0, len(required))
	for _, key := range required {
		switch key {
		case "dir", "noteId":
			if hasAddress {
				continue
			}
		case "title":
			if action == hypcore.ActionWriteNote && hasAddress {
				continue
			}
		}
		if requiredArgumentProvided(arguments, key) {
			continue
		}
		missing = append(missing, key)
	}
	if len(missing) == 0 {
		return nil
	}
	return hypcore.Errorf(hypcore.CodeMissingRequiredArgument,
		"missing required argument(s): %s", strings.Join(missing, ", "))
}

// requiredArgumentProvided 判断必填参数是否已提供：newString 允许空串（表示删除旧文本），
// 只要求键真实存在；其余参数缺失、null 与纯空白字符串都视为未提供。
func requiredArgumentProvided(arguments map[string]any, key string) bool {
	if key == "newString" {
		_, ok := arguments[key]
		return ok
	}
	return argumentProvided(arguments, key)
}

// argumentProvided 判断 JSON 入参是否真正提供了某键：缺失、null 与纯空白字符串都视为未提供。
func argumentProvided(arguments map[string]any, key string) bool {
	value, ok := arguments[key]
	if !ok || value == nil {
		return false
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text) != ""
	}
	return true
}

// writeActionList 输出全部动作的结构化参数清单：--json 时 data 为动作数组，
// 文本模式按业务分类渲染可读清单。
func writeActionList(ioStreams IO, jsonMode bool) int {
	actions := orderedActions()
	summaries := make([]actionSummary, 0, len(actions))
	for _, action := range actions {
		summaries = append(summaries, describeAction(action))
	}
	if jsonMode {
		return writeCoreOutput(ioStreams, hypcore.ExecutionOutput{
			Status:   hypcore.StatusSuccess,
			Content:  renderActionList(summaries),
			Metadata: map[string]any{"action": "list_actions", "count": len(summaries)},
			Data:     summaries,
		}, true)
	}
	writeText(ioStreams.Stdout, renderActionList(summaries))
	return ExitOK
}

// renderActionList 渲染动作清单文本：按业务分类分组，逐个列出全部参数名。
func renderActionList(summaries []actionSummary) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "hyp exec 支持的动作（共 %d 项）\n", len(summaries))
	builder.WriteString("提示：所有动作都会访问远端仓库，调用时必须带上公共参数 -r/--repo <ID>（动作清单只列专属参数）。\n\n")
	currentCategory := ""
	for _, summary := range summaries {
		if summary.Category != currentCategory {
			currentCategory = summary.Category
			builder.WriteString("## " + currentCategory + "\n")
		}
		args := "（无专属参数）"
		if len(summary.RequiredArguments) > 0 {
			args = "必填 " + strings.Join(summary.RequiredArguments, ", ")
			if len(summary.OptionalArguments) > 0 {
				args += "；可选 " + strings.Join(summary.OptionalArguments, ", ")
			}
		} else if len(summary.OptionalArguments) > 0 {
			args = "可选 " + strings.Join(summary.OptionalArguments, ", ")
		}
		fmt.Fprintf(&builder, "- %s：%s\n", summary.Name, args)
	}
	builder.WriteString("\n单个动作的详细参数与调用示例：hyp exec <action> --help\n")
	return builder.String()
}

// writeActionHelp 输出单个动作的详细参数说明与 JSON 调用示例；未知动作返回参数错误。
func writeActionHelp(ioStreams IO, action string, jsonMode bool) int {
	action = strings.ToLower(strings.TrimSpace(action))
	if !isKnownAction(action) {
		return writeCLIError(ioStreams, "exec", "", jsonMode, unknownActionError(action))
	}
	summary := describeAction(action)
	content := renderActionHelp(summary)
	if jsonMode {
		return writeCoreOutput(ioStreams, hypcore.ExecutionOutput{
			Status:   hypcore.StatusSuccess,
			Content:  content,
			Metadata: map[string]any{"action": "action_help", "targetAction": action},
			Data:     summary,
		}, true)
	}
	writeText(ioStreams.Stdout, content)
	return ExitOK
}

// renderActionHelp 渲染单个动作的完整帮助文本：说明、参数类型、必填项与 JSON 调用示例。
func renderActionHelp(summary actionSummary) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "hyp exec %s - [%s] %s\n\n", summary.Name, summary.Category, summary.Description)
	builder.WriteString("用法:\n  " + summary.Usage + "\n\n")
	builder.WriteString("专属参数:\n")
	if len(summary.Parameters) == 0 {
		builder.WriteString("  （无专属参数）\n")
	}
	for _, parameter := range summary.Parameters {
		marker := "可选"
		if parameter.Required {
			marker = "必填"
		}
		fmt.Fprintf(&builder, "  %-18s %s  %s\n", parameter.Name, marker, parameter.Type)
	}
	builder.WriteString("\n公共参数（可置于任意位置）:\n")
	for _, name := range summary.CommonArguments {
		fmt.Fprintf(&builder, "  %-18s 可选  %s\n", name, describeArgument(name))
	}
	if len(summary.RequiredArguments) == 0 {
		builder.WriteString("\n必填专属参数: 无（仅需 -r/--repo 与 action）\n")
	} else {
		builder.WriteString("\n必填专属参数: " + strings.Join(summary.RequiredArguments, ", ") + "\n")
	}
	builder.WriteString("\nJSON 调用示例:\n  " + summary.Example + "\n")
	return builder.String()
}

func printExecHelp(w io.Writer) {
	actions := hypcore.AllActions()
	writeFormat(w, `hyp exec - 按原始动作名以 JSON 入参直通调用全部 %d 项能力

用法:
  hyp exec <action> [--input '{"key":"val"}'] [--input-file PATH|-]
  hyp exec --input '{"action":"search_notes","query":"关键词"}'
  hyp exec --list-actions [--json]      列出全部动作的结构化参数清单
  hyp exec <action> --help              查看单个动作的参数说明与 JSON 调用示例

支持的动作（共 %d 项）:
  %s

提示:
  未知动作会给出编辑距离最近的候选（did you mean）；非法 JSON 会提示引号排查建议。
`, len(actions), len(actions), strings.Join(actions, ", "))
}
