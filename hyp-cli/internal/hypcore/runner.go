// Package hypcore 是 hyp-cli 的统一核心引擎：融合原 hypercortex_reader（10 项读能力）
// 与 hypercortex_writer（16 项写能力），通过 HyperCortex 外部访问入口（HTTP /rpc）
// 提供完整的知识库读写能力。
package hypcore

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

const (
	// 读动作（12 项）
	ActionSearchNotes   = "search_notes"
	ActionReadNote      = "read_note"
	ActionNoteRelations = "note_relations"
	ActionListFavorites = "list_favorites"
	ActionListRepos     = "list_repos"
	ActionSearchAssets  = "search_assets"
	ActionListAssets    = "list_assets"
	ActionListTrash     = "list_trash"
	ActionListVersions  = "list_versions"
	ActionReadVersion   = "read_version"
	ActionListFaces     = "list_faces"
	ActionDiffVersions  = "diff_versions"

	// 写动作（17 项）
	ActionListFaceKinds        = "list_face_kinds"
	ActionCreateNote           = "create_note"
	ActionWriteNote            = "write_note"
	ActionPatchFace            = "patch_face"
	ActionAppendNote           = "append_note"
	ActionSaveFaceOrder        = "save_face_order"
	ActionSaveFaceSettings     = "save_face_settings"
	ActionDeleteFace           = "delete_face"
	ActionPublishVersion       = "publish_version"
	ActionUpdateNoteMetadata   = "update_note_metadata"
	ActionUploadAssets         = "upload_assets"
	ActionUpdateAssetMetadata  = "update_asset_metadata"
	ActionCreateFavoriteFolder = "create_favorite_folder"
	ActionUpdateFavoriteFolder = "update_favorite_folder"
	ActionAddFavoriteItem      = "add_favorite_item"
	ActionRemoveFavoriteItem   = "remove_favorite_item"
	ActionMoveFavoriteItem     = "move_favorite_item"
)

// 笔记、面与版本动作的局部错误码：文案可改，码不变，供调用方程序化区分。
const (
	codeInvalidArgument      = "INVALID_ARGUMENT"
	codeNoteNotFound         = "NOTE_NOT_FOUND"
	codeFaceNotFound         = "FACE_NOT_FOUND"
	codeConfirmationRequired = "CONFIRMATION_REQUIRED"
	codeOutputBudgetTooSmall = "OUTPUT_BUDGET_TOO_SMALL"
)

// AllActions 返回全部 29 个受支持动作的稳定有序列表。
func AllActions() []string {
	out := make([]string, 0, len(actionArgumentNames))
	for action := range actionArgumentNames {
		out = append(out, action)
	}
	sort.Strings(out)
	return out
}

// ActionParamNames 返回某个动作允许的「动作专属」参数名（声明顺序的副本）。
// 公共参数（action / repo / maxOutputChars / timeoutMs / description）对全部动作都合法，
// 因此不在返回值中重复；动作名大小写不敏感。
func ActionParamNames(action string) ([]string, bool) {
	names, ok := actionArgumentNames[strings.ToLower(strings.TrimSpace(action))]
	if !ok {
		return nil, false
	}
	out := make([]string, len(names))
	copy(out, names)
	return out, true
}

// actionArgumentNames 是每个动作允许的参数名清单（公共参数除外）：分发前统一校验，
// 未知参数快速失败，杜绝「传了但没生效」的静默忽略。
var actionArgumentNames = map[string][]string{
	// 读动作（12 项）
	ActionSearchNotes:   {"query", "fields", "faceKinds", "folderId", "updatedFromMs", "updatedToMs", "limit", "offset"},
	ActionReadNote:      {"dir", "noteId", "offset", "limit"},
	ActionNoteRelations: {"dir", "noteId", "radius", "direction", "section", "limit", "offset"},
	ActionListFavorites: {"folderId", "depth", "foldersOnly", "fields", "tags"},
	ActionListRepos:     {},
	ActionSearchAssets:  {"query", "fields", "kind", "sizeFrom", "sizeTo", "updatedFromMs", "updatedToMs", "limit", "offset"},
	ActionListAssets:    {"limit", "offset"},
	ActionListTrash:     {},
	ActionListVersions:  {"dir", "noteId", "limit"},
	ActionReadVersion:   {"dir", "noteId", "versionId", "offset", "limit"},
	ActionListFaces:     {"dir", "noteId", "faceId"},
	ActionDiffVersions:  {"dir", "noteId", "from", "to"},

	// 写动作（17 项）
	ActionListFaceKinds:        {},
	ActionCreateNote:           {"title", "noteDescription", "tags", "faceKinds", "faces"},
	ActionWriteNote:            {"dir", "noteId", "title", "noteDescription", "tags", "faceKinds", "faces", "expectedVersion"},
	ActionPatchFace:            {"dir", "noteId", "faceId", "oldString", "newString", "replaceAll", "edits", "expectedVersion"},
	ActionAppendNote:           {"dir", "noteId", "faceId", "content", "expectedVersion"},
	ActionSaveFaceOrder:        {"dir", "noteId", "faceOrder", "expectedVersion"},
	ActionSaveFaceSettings:     {"dir", "noteId", "faceId", "settings", "expectedVersion"},
	ActionDeleteFace:           {"dir", "noteId", "faceId", "mode", "confirm"},
	ActionPublishVersion:       {"dir", "noteId", "commitName"},
	ActionUpdateNoteMetadata:   {"dir", "noteId", "title", "noteDescription", "tags", "expectedVersion"},
	ActionUploadAssets:         {"files"},
	ActionUpdateAssetMetadata:  {"assetId", "ext", "displayName", "remark", "tags"},
	ActionCreateFavoriteFolder: {"title", "folderDescription", "folderId", "expectedVersion"},
	ActionUpdateFavoriteFolder: {"folderId", "title", "folderDescription", "expectedVersion"},
	ActionAddFavoriteItem:      {"folderId", "kind", "targetId", "expectedVersion"},
	ActionRemoveFavoriteItem:   {"folderId", "kind", "targetId", "expectedVersion"},
	ActionMoveFavoriteItem:     {"fromFolderId", "toFolderId", "kind", "targetId", "expectedVersion"},
}

// actionRequiredArguments 是无备选寻址方案的必填参数清单：分发前一次性点名全部缺失项，
// 避免调用方逐个试错。dir / noteId 这类「二选一」寻址由各动作处理器自行校验。
var actionRequiredArguments = map[string][]string{
	ActionReadVersion:      {"versionId"},
	ActionDiffVersions:     {"from", "to"},
	ActionPatchFace:        {"faceId", "oldString"},
	ActionAppendNote:       {"content"},
	ActionSaveFaceOrder:    {"faceOrder"},
	ActionSaveFaceSettings: {"faceId"},
	ActionDeleteFace:       {"faceId"},
	ActionPublishVersion:   {"commitName"},
}

// actionRequiredAlternatives 声明必填参数可被另一参数替代：
// 外层键为动作名，中层键为必填参数名，值为可替代它的参数清单；提供任一替代参数即视为已满足。
var actionRequiredAlternatives = map[string]map[string][]string{
	// patch_face 的 oldString / newString 可由批量补丁 edits 替代。
	ActionPatchFace: {"oldString": {"edits"}, "newString": {"edits"}},
}

// ActionAlternativeArguments 返回某动作必填参数的可替代参数清单（副本）；无替代时返回 nil。
// 供 CLI 的直通入口在发请求前按同一口径校验必填项。
func ActionAlternativeArguments(action string, key string) []string {
	alternatives := actionRequiredAlternatives[strings.ToLower(strings.TrimSpace(action))]
	names := alternatives[key]
	if len(names) == 0 {
		return nil
	}
	out := make([]string, len(names))
	copy(out, names)
	return out
}

// commonArgumentNames 是全部动作共用的参数名：含惯例「调用原因」description 与超时/输出预算。
var commonArgumentNames = []string{"action", "repo", "maxOutputChars", "timeoutMs", "description"}

// Execute 执行一次统一动作（读或写）。
func Execute(ctx context.Context, input ExecutionInput) ExecutionOutput {
	if err := ctx.Err(); err != nil {
		return failure("execution cancelled", err, "", "", nil)
	}
	if input.Arguments == nil {
		input.Arguments = map[string]any{}
	}
	action, err := stringArg(input, "action", true)
	if err != nil {
		return failure("parse hyp request", err, "", "", nil)
	}
	action = strings.ToLower(action)
	if _, ok := actionArgumentNames[action]; !ok {
		return failure("parse hyp request", fmt.Errorf("unsupported action %q", action), action, "", map[string]any{"action": action})
	}
	if err := validateArguments(input, action); err != nil {
		return failure("parse hyp request", err, action, "", map[string]any{"action": action})
	}
	switch action {
	// 读动作
	case ActionSearchNotes:
		return runSearchNotes(ctx, input)
	case ActionReadNote:
		return runReadNote(ctx, input)
	case ActionNoteRelations:
		return runNoteRelations(ctx, input)
	case ActionListFavorites:
		return runListFavorites(ctx, input)
	case ActionListRepos:
		return runListRepos(input)
	case ActionSearchAssets:
		return runSearchAssets(ctx, input)
	case ActionListAssets:
		return runListAssets(ctx, input)
	case ActionListTrash:
		return runListTrash(ctx, input)
	case ActionListVersions:
		return runListVersions(ctx, input)
	case ActionReadVersion:
		return runReadVersion(ctx, input)
	case ActionListFaces:
		return runListFaces(ctx, input)
	case ActionDiffVersions:
		return runDiffVersions(ctx, input)

	// 写动作
	case ActionListFaceKinds:
		return runListFaceKinds(ctx, input)
	case ActionCreateNote:
		return runCreateNote(ctx, input)
	case ActionWriteNote:
		return runWriteNote(ctx, input)
	case ActionPatchFace:
		return runPatchFace(ctx, input)
	case ActionAppendNote:
		return runAppendNote(ctx, input)
	case ActionSaveFaceOrder:
		return runSaveFaceOrder(ctx, input)
	case ActionSaveFaceSettings:
		return runSaveFaceSettings(ctx, input)
	case ActionDeleteFace:
		return runDeleteFace(ctx, input)
	case ActionPublishVersion:
		return runPublishVersion(ctx, input)
	case ActionUpdateNoteMetadata:
		return runUpdateNoteMetadata(ctx, input)
	case ActionUploadAssets:
		return runUploadAssets(ctx, input)
	case ActionUpdateAssetMetadata:
		return runUpdateAssetMetadata(ctx, input)
	case ActionCreateFavoriteFolder:
		return runCreateFavoriteFolder(ctx, input)
	case ActionUpdateFavoriteFolder:
		return runUpdateFavoriteFolder(ctx, input)
	case ActionAddFavoriteItem:
		return runAddFavoriteItem(ctx, input)
	case ActionRemoveFavoriteItem:
		return runRemoveFavoriteItem(ctx, input)
	case ActionMoveFavoriteItem:
		return runMoveFavoriteItem(ctx, input)
	default:
		return failure("parse hyp request", fmt.Errorf("unsupported action %q", action), action, "", map[string]any{"action": action})
	}
}

// validateArguments 校验本次调用参数都在该动作允许的清单内，并一次性点名全部缺失必填项：
// 未知参数与缺失参数都快速失败，杜绝「传了但没生效」与逐个试错。
// 未知参数附编辑距离最近的候选（did you mean），缺失必填一次报全。
func validateArguments(input ExecutionInput, action string) error {
	allowed := map[string]bool{}
	for _, key := range commonArgumentNames {
		allowed[key] = true
	}
	for _, key := range actionArgumentNames[action] {
		allowed[key] = true
	}
	candidates := append(append([]string{}, commonArgumentNames...), actionArgumentNames[action]...)
	unknown := make([]string, 0)
	for key := range input.Arguments {
		if !allowed[key] {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		parts := make([]string, 0, len(unknown))
		for _, key := range unknown {
			message := key
			if suggestion := SuggestName(key, candidates); suggestion != "" {
				message += " (did you mean: " + suggestion + "?)"
			}
			parts = append(parts, message)
		}
		return coded(codeInvalidArgument, "unknown argument(s) for action %s: %s", action, strings.Join(parts, ", "))
	}
	missing := make([]string, 0)
	for _, key := range actionRequiredArguments[action] {
		if value, ok := argumentValue(input, key); ok && !isBlankArgument(value) {
			continue
		}
		if requiredAlternativeProvided(input, action, key) {
			continue
		}
		missing = append(missing, key)
	}
	if len(missing) > 0 {
		return coded(CodeMissingRequiredArgument, "missing required argument(s) for action %s: %s", action, strings.Join(missing, ", "))
	}
	return nil
}

// requiredAlternativeProvided 判断必填参数是否被声明的替代参数满足（见 actionRequiredAlternatives）。
func requiredAlternativeProvided(input ExecutionInput, action string, key string) bool {
	for _, alternative := range actionRequiredAlternatives[action][key] {
		if value, ok := argumentValue(input, alternative); ok && !isBlankArgument(value) {
			return true
		}
	}
	return false
}

// isBlankArgument 判断参数是否为「空值」：空串与纯空白都视为未提供，其余类型（含 false / 0）视为已提供。
func isBlankArgument(value any) bool {
	text, ok := value.(string)
	return ok && strings.TrimSpace(text) == ""
}

// session 是一次动作执行的公共装配：解析后的仓库条目、对外客户端、输出上限与动作名。
type session struct {
	entry       RepoEntry
	client      *rpcClient
	maxOutput   int
	action      string
	description string
}

// openSession 装配一次动作执行：装载便携配置、解析仓库并建立客户端；
// 任何一步失败都快速失败并说明修复位置。
func openSession(input ExecutionInput, action string) (session, error) {
	cfg, err := loadValidatedConfig(input)
	if err != nil {
		return session{}, err
	}
	selector, err := stringArg(input, "repo", false)
	if err != nil {
		return session{}, err
	}
	entry, err := cfg.Resolve(selector)
	if err != nil {
		return session{}, err
	}
	timeoutMs := input.TimeoutMs
	if argTimeout, err := intArg(input, "timeoutMs"); err != nil {
		return session{}, err
	} else if argTimeout > 0 {
		timeoutMs = argTimeout
	}
	client := newRPCClient(cfg.Endpoint, entry.Key, timeoutMs)
	maxOutput, err := effectiveMaxOutputChars(input, cfg)
	if err != nil {
		return session{}, err
	}
	description, err := stringArg(input, "description", false)
	if err != nil {
		return session{}, err
	}
	return session{
		entry:       entry,
		client:      client,
		maxOutput:   maxOutput,
		action:      strings.ToLower(action),
		description: description,
	}, nil
}

// succeed 组合正文与信息条，并返回成功输出。
// 未显式声明 data 的动作自动提炼一份结构化 data 视图：全部读写动作在 --json 模式下
// 都拥有干净的顶层 data，字段口径与读动作保持一致。
func (s session) succeed(action string, payload string, facts []resultFact, metadata map[string]any) ExecutionOutput {
	content, truncated := composeContent(payload, action, s.entry.ID, facts, s.maxOutput)
	return s.successOutput(action, content, truncated, metadata)
}

// succeedWithHint 与 succeed 相同，但正文发生截断时在正文末尾（信息条之前）
// 追加可行动提示；提示与正文共用同一字符预算，保证提示本身完整可读。
func (s session) succeedWithHint(action string, payload string, hint string, facts []resultFact, metadata map[string]any) ExecutionOutput {
	content, truncated := composeContent(payload, action, s.entry.ID, facts, s.maxOutput)
	if truncated {
		reduced := s.maxOutput - runeCount(hint)
		if reduced < 1 {
			reduced = 1
		}
		body, _ := truncateBody(payload, reduced)
		// 提示与正文共用预算：拼上提示后通常回到预算内，因此必须显式携带 truncated 事实，
		// 保证信息条与 metadata 的口径一致。
		content, _ = composeContent(strings.TrimRight(body, "\n")+hint, action, s.entry.ID, withFact(facts, "truncated", "true"), s.maxOutput)
	}
	return s.successOutput(action, content, truncated, metadata)
}

// successOutput 完成成功结果的信封装配：补全动作 / 仓库 / 调用备注与 data 视图。
func (s session) successOutput(action, content string, truncated bool, metadata map[string]any) ExecutionOutput {
	if metadata == nil {
		metadata = map[string]any{}
	}
	metadata["action"] = action
	metadata["repo"] = s.entry.ID
	if s.entry.Description != "" {
		metadata["repoDescription"] = s.entry.Description
	}
	if s.description != "" {
		metadata["description"] = s.description
	}
	if truncated {
		metadata["truncated"] = true
	}
	if _, ok := metadata["data"]; !ok {
		if data := structuredDataView(metadata); data != nil {
			metadata["data"] = data
		}
	}
	return ExecutionOutput{Status: StatusSuccess, Content: content, Metadata: metadata}
}

// structuredDataView 从成功结果元数据提炼结构化 data 视图：
// 剔除信封身份字段（动作、仓库、调用备注）与状态字段，其余业务结果字段原样保留。
func structuredDataView(metadata map[string]any) map[string]any {
	if len(metadata) == 0 {
		return nil
	}
	envelopeKeys := map[string]bool{
		"action": true, "repo": true, "repoDescription": true, "description": true,
		"truncated": true, "code": true, "error": true, "data": true,
	}
	out := make(map[string]any, len(metadata))
	for key, value := range metadata {
		if envelopeKeys[key] || value == nil {
			continue
		}
		out[key] = value
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// fail 返回带仓库身份的失败输出：失败同样携带信息条（动作、仓库、标识符与错误码）。
func (s session) fail(scope string, err error, metadata map[string]any) ExecutionOutput {
	if metadata == nil {
		metadata = map[string]any{}
	}
	metadata["repo"] = s.entry.ID
	return failure(scope, err, s.action, s.entry.ID, metadata)
}

// queryMetadata 只在关键词非空时附加查询元数据。
func queryMetadata(query string) map[string]any {
	if strings.TrimSpace(query) == "" {
		return nil
	}
	return map[string]any{"query": query}
}

// validationScopePrefix 是参数解析 / 校验失败的作用域前缀：
// 以它开头的失败统一归入 INVALID_ARGUMENT（退出码 2），不依赖每条错误手工带码。
const validationScopePrefix = "parse "

// isValidationScope 判断失败作用域是否是本地参数解析 / 校验阶段。
func isValidationScope(scope string) bool {
	return strings.HasPrefix(scope, validationScopePrefix)
}

// failure 是统一的失败输出：如实说明失败原因，不返回假成功；
// 失败同样携带信息条（动作、仓库、标识符与错误码）。
func failure(scope string, err error, action string, repoID string, metadata map[string]any) ExecutionOutput {
	if metadata == nil {
		metadata = map[string]any{}
	}
	errorMessage := scope
	if err != nil {
		errorMessage = scope + ": " + err.Error()
	}
	// 失败码统一在这里落库：错误自带码优先；参数解析 / 校验阶段（parse ... request）
	// 一律归入 INVALID_ARGUMENT，保证本地校验失败绝不会以 EXECUTION_FAILED 漏出。
	if code := errorCode(err); code != "" {
		metadata["code"] = code
	} else if isValidationScope(scope) {
		metadata["code"] = codeInvalidArgument
	}
	metadata["error"] = errorMessage
	if action != "" {
		metadata["action"] = action
	}
	if repoID != "" {
		metadata["repo"] = repoID
	}
	content := composeFailure(errorMessage, action, repoID, metadata)
	return ExecutionOutput{Status: StatusFailed, Content: content, Error: errorMessage, Metadata: metadata}
}
