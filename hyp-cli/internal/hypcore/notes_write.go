package hypcore

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// runCreateNote 新建笔记：按提交的标题、简介、标签与面类型清单建立空笔记；
// 若同时提交了面正文（faces），创建成功后立即写入，一步完成建笔记 + 写正文。
func runCreateNote(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionCreateNote)
	if err != nil {
		return failure("open hyp session", err, ActionCreateNote, "", nil)
	}
	title, err := stringArg(input, "title", false)
	if err != nil {
		return s.fail("parse create_note request", err, nil)
	}
	noteDescription, err := stringArg(input, "noteDescription", false)
	if err != nil {
		return s.fail("parse create_note request", err, nil)
	}
	tags, err := stringListArg(input, "tags")
	if err != nil {
		return s.fail("parse create_note request", err, nil)
	}
	faceKinds, err := stringListArg(input, "faceKinds")
	if err != nil {
		return s.fail("parse create_note request", err, nil)
	}
	faces, err := noteFaceContentsArg(input)
	if err != nil {
		return s.fail("parse create_note request", err, nil)
	}
	// 建笔记前先本地校验面类型唯一性：后端一旦建出笔记，正文写入失败就会留下孤儿笔记。
	if err := validateCreateFaceKinds(faces, faceKinds); err != nil {
		return s.fail("parse create_note request", err, nil)
	}

	noteInput := map[string]any{}
	setString(noteInput, "title", title)
	setString(noteInput, "description", noteDescription)
	setStringList(noteInput, "tags", tags)
	setStringList(noteInput, "faceKinds", faceKinds)
	raw, err := s.client.call(ctx, "hypercortex.notes.create", map[string]any{"input": noteInput})
	if err != nil {
		return s.fail("create note", err, nil)
	}
	var result noteSaveResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return s.fail("decode create note result", err, nil)
	}
	noteID := firstNonEmpty(result.Meta.ID, result.Manifest.ID)
	dir := result.Meta.Dir
	if noteID == "" || dir == "" {
		return s.fail("create note", fmt.Errorf("后端未返回完整的笔记身份（noteId=%q，dir=%q）", noteID, dir), nil)
	}

	metadata := map[string]any{"noteId": noteID, "dir": dir, "faceCount": len(result.Manifest.Faces)}
	// 一步写正文：创建成功后立即保存提交的面内容；失败时如实报告「笔记已创建、正文未写入」。
	if len(faces) > 0 {
		writeInput := map[string]any{
			"id":         noteID,
			"packageDir": dir,
			"title":      firstNonEmpty(result.Manifest.Title, title),
			"faces":      faces,
		}
		writeRaw, err := s.client.call(ctx, "hypercortex.notes.saveFaces", map[string]any{"input": writeInput})
		if err != nil {
			return s.fail("create note", fmt.Errorf("笔记已创建（noteId=%s，dir=%s），但写入正文失败：%w", noteID, dir, err), metadata)
		}
		var writeResult noteSaveResult
		if err := json.Unmarshal(writeRaw, &writeResult); err != nil {
			return s.fail("decode create note content result", err, metadata)
		}
		version := noteResultVersion(writeResult)
		metadata["version"] = int64(version)
		metadata["facesWritten"] = len(faces)
		facts := []resultFact{
			textFact("noteId", noteID),
			textFact("dir", dir),
			numberFact("version", version),
			intFact("faces", len(writeResult.Manifest.Faces)),
			intFact("facesWritten", len(faces)),
		}
		return s.succeed(ActionCreateNote, renderNoteWrite("新建笔记（含正文）", writeResult), facts, metadata)
	}

	version := noteResultVersion(result)
	metadata["version"] = int64(version)
	facts := []resultFact{
		textFact("noteId", noteID),
		textFact("dir", dir),
		numberFact("version", version),
		intFact("faces", len(result.Manifest.Faces)),
	}
	return s.succeed(ActionCreateNote, renderNoteWrite("新建笔记", result), facts, metadata)
}

// writeNoteNoChangeMessage 是空写入的统一规则文案：没有提交任何可变内容时直接拒绝，
// 绝不发出无意义的写 RPC（否则 updatedAtMs 被无谓推进，破坏调用方的乐观锁）。
const writeNoteNoChangeMessage = "未提交任何变更（title / noteDescription / tags / faces 至少提供一个）"

// runWriteNote 整篇写入：一次写入提交的面内容与笔记元数据（未提交的面保持不变）。
// dir / noteId 至少提供一个：只给 noteId 时经搜索索引精确解析目录；
// title 可省略：省略时沿用笔记原标题，noteId 省略时沿用清单中的笔记 id。
func runWriteNote(ctx context.Context, input ExecutionInput) ExecutionOutput {
	noteDescription, err := stringArg(input, "noteDescription", false)
	if err != nil {
		return failure("parse write_note request", err, ActionWriteNote, "", nil)
	}
	tags, err := stringListArg(input, "tags")
	if err != nil {
		return failure("parse write_note request", err, ActionWriteNote, "", nil)
	}
	faceKinds, err := stringListArg(input, "faceKinds")
	if err != nil {
		return failure("parse write_note request", err, ActionWriteNote, "", nil)
	}
	faces, err := noteFaceContentsArg(input)
	if err != nil {
		return failure("parse write_note request", err, ActionWriteNote, "", nil)
	}
	expectedVersion, err := expectedVersionArg(input)
	if err != nil {
		return failure("parse write_note request", err, ActionWriteNote, "", nil)
	}
	title, err := stringArg(input, "title", false)
	if err != nil {
		return failure("parse write_note request", err, ActionWriteNote, "", nil)
	}
	// 空写入守卫：纯参数校验，先于配置装载与任何 RPC 快速失败，
	// 杜绝「什么都没改却推进版本」的乐观锁破坏。
	if !writeNoteRequestsChanges(input, title, faceKinds, faces) {
		repoID, _ := stringArg(input, "repo", false)
		return failure("write note", coded(codeInvalidArgument, writeNoteNoChangeMessage), ActionWriteNote, repoID, nil)
	}
	s, err := openSession(input, ActionWriteNote)
	if err != nil {
		return failure("open hyp session", err, ActionWriteNote, "", nil)
	}
	dir, err := s.resolveNoteDir(ctx, input)
	if err != nil {
		return s.fail("parse write_note request", err, nil)
	}
	// 防误建守卫：本动作只更新已有笔记；目录不存在时快速失败，绝不静默创建新笔记。
	existing, err := s.readExistingManifest(ctx, dir)
	if err != nil {
		return s.fail("write note", err, map[string]any{"dir": dir})
	}
	if existing == nil {
		return s.fail("write note", fmt.Errorf("笔记不存在：%s；本动作只更新已有笔记，如需新建请使用 create_note", dir), map[string]any{"dir": dir})
	}
	noteID, err := stringArg(input, "noteId", false)
	if err != nil {
		return s.fail("parse write_note request", err, nil)
	}
	if noteID == "" {
		noteID = existing.ID
	}
	if noteID == "" {
		return s.fail("parse write_note request", fmt.Errorf("笔记清单缺少 id，且未提供 noteId：%s", dir), map[string]any{"dir": dir})
	}
	if existing.ID != "" && existing.ID != noteID {
		return s.fail("write note", fmt.Errorf("笔记目录归属不匹配：%s 属于笔记 %s，提交的 noteId 是 %s", dir, existing.ID, noteID), map[string]any{"dir": dir, "noteId": noteID})
	}
	titleChanged := false
	if title == "" {
		// 省略标题时沿用原标题：彻底消灭「为满足必填参数传占位标题导致静默改名」的隐患。
		title = existing.Title
		if strings.TrimSpace(title) == "" {
			return s.fail("parse write_note request", fmt.Errorf("笔记清单缺少标题，且未提供 title：%s", dir), map[string]any{"dir": dir})
		}
	} else {
		titleChanged = title != existing.Title
	}

	noteInput := map[string]any{"id": noteID, "packageDir": dir, "title": title}
	if _, ok := argumentValue(input, "noteDescription"); ok {
		noteInput["description"] = noteDescription
	}
	if _, ok := argumentValue(input, "tags"); ok {
		noteInput["tags"] = tags
	}
	setStringList(noteInput, "faceKinds", faceKinds)
	if len(faces) > 0 {
		noteInput["faces"] = faces
	}
	params := map[string]any{"input": noteInput}
	setNumber(params, "expectedVersion", expectedVersion)
	raw, err := s.client.call(ctx, "hypercortex.notes.saveFaces", params)
	if err != nil {
		return s.fail("write note", err, map[string]any{"dir": dir, "noteId": noteID})
	}
	var result noteSaveResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return s.fail("decode write note result", err, nil)
	}
	version := noteResultVersion(result)
	facts := []resultFact{
		textFact("noteId", result.Meta.ID),
		textFact("dir", result.Meta.Dir),
		numberFact("version", version),
		intFact("facesWritten", len(faces)),
		textFact("titleChanged", boolText(titleChanged)),
	}
	if !titleChanged {
		facts = append(facts, textFact("title", title))
	}
	metadata := map[string]any{
		"noteId":       result.Meta.ID,
		"dir":          result.Meta.Dir,
		"version":      int64(version),
		"facesWritten": len(faces),
		"title":        title,
		"titleChanged": titleChanged,
	}
	return s.succeed(ActionWriteNote, renderNoteWrite("写入笔记", result)+renderTitleState(title, titleChanged), facts, metadata)
}

// writeNoteRequestsChanges 判断本次写入是否真的提交了可变内容：
// 标题（非空）或显式提交的简介 / 标签（含空值清空语义）或面类型 / 面正文至少一项。
// 全部缺省即空写入，必须拒绝——它只会无谓推进 updatedAtMs，破坏调用方的乐观锁。
func writeNoteRequestsChanges(input ExecutionInput, title string, faceKinds []string, faces []map[string]any) bool {
	if strings.TrimSpace(title) != "" || len(faceKinds) > 0 || len(faces) > 0 {
		return true
	}
	for _, key := range []string{"noteDescription", "tags"} {
		if _, ok := argumentValue(input, key); ok {
			return true
		}
	}
	return false
}

// runPatchFace 精确改字：在某个面里替换一段文本，可选替换全部匹配；
// 也可通过 edits 提交单个补丁对象或批量补丁数组（与经典单条参数互斥）。
func runPatchFace(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionPatchFace)
	if err != nil {
		return failure("open hyp session", err, ActionPatchFace, "", nil)
	}
	dir, err := s.resolveNoteDir(ctx, input)
	if err != nil {
		return s.fail("parse patch_face request", err, nil)
	}
	faceID, err := stringArg(input, "faceId", true)
	if err != nil {
		return s.fail("parse patch_face request", err, nil)
	}
	edits, hasEdits, err := patchFaceEditsArg(input)
	if err != nil {
		return s.fail("parse patch_face request", err, nil)
	}
	expectedVersion, err := expectedVersionArg(input)
	if err != nil {
		return s.fail("parse patch_face request", err, nil)
	}

	params := map[string]any{"packageDir": dir, "faceId": faceID}
	replaceAll := false
	if hasEdits {
		params["edits"] = edits
	} else {
		oldString, newString, replace, err := parseSingleFacePatchArguments(input)
		if err != nil {
			return s.fail("parse patch_face request", err, nil)
		}
		replaceAll = replace
		params["oldString"] = oldString
		params["newString"] = newString
		if replaceAll {
			params["replaceAll"] = true
		}
	}
	setNumber(params, "expectedVersion", expectedVersion)
	raw, err := s.client.call(ctx, "hypercortex.notes.patchFace", params)
	if err != nil {
		return s.fail("patch face", classifyPatchError(err), map[string]any{"dir": dir, "faceId": faceID})
	}
	var result noteSaveResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return s.fail("decode patch face result", err, nil)
	}
	editCount := 1
	if hasEdits {
		editCount = len(edits)
	}
	outcome := patchFaceOutcomeFromResult(hasEdits, editCount, replaceAll, result)
	version := noteResultVersion(result)
	facts := []resultFact{
		textFact("noteId", result.Meta.ID),
		textFact("faceId", faceID),
		numberFact("version", version),
		intFact("editsApplied", outcome.EditsApplied),
		intFact("replacements", outcome.Replacements),
	}
	metadata := map[string]any{
		"noteId":       result.Meta.ID,
		"dir":          dir,
		"faceId":       faceID,
		"version":      int64(version),
		"editsApplied": outcome.EditsApplied,
		"replacements": outcome.Replacements,
	}
	return s.succeed(ActionPatchFace, renderPatchFace(result, faceID, outcome), facts, metadata)
}

// parseSingleFacePatchArguments 解析经典单段替换参数；newString 必须显式提供（可为空串）。
func parseSingleFacePatchArguments(input ExecutionInput) (string, string, bool, error) {
	oldString, err := rawStringArg(input, "oldString", true)
	if err != nil {
		return "", "", false, err
	}
	if _, ok := argumentValue(input, "newString"); !ok {
		return "", "", false, fmt.Errorf("argument \"newString\" is required (use an empty string to delete the old text)")
	}
	newString, err := rawStringArg(input, "newString", false)
	if err != nil {
		return "", "", false, err
	}
	replaceAll, err := boolArg(input, "replaceAll")
	if err != nil {
		return "", "", false, err
	}
	return oldString, newString, replaceAll, nil
}

// classifyPatchError 把 patch_face 的语义失败收敛到两类稳定错误码：
// 旧文本命中多处 → PATCH_NOT_UNIQUE；旧文本不存在 → PATCH_NOT_FOUND。
// 优先认后端结构化错误码，其次认后端稳定文案；其余错误（网络、版本冲突等）原样透传。
func classifyPatchError(err error) error {
	switch errorCode(err) {
	case CodePatchNotUnique, CodePatchNotFound:
		return err
	}
	message := err.Error()
	switch {
	case containsAnyText(message, "不唯一", "多处", "匹配到多", "多于一处", "matches more than once", "not unique"):
		return coded(CodePatchNotUnique, "%s", message)
	case containsAnyText(message, "未找到要替换", "找不到要替换", "未找到旧文本", "未找到匹配", "oldString not found"):
		return coded(CodePatchNotFound, "%s", message)
	default:
		return err
	}
}

// containsAnyText 判断文本是否包含任一子串。
func containsAnyText(text string, fragments ...string) bool {
	for _, fragment := range fragments {
		if strings.Contains(text, fragment) {
			return true
		}
	}
	return false
}

// runAppendNote 在指定面正文末尾追加内容：读当前面内容 → 自动补换行 → 写回，无需整篇覆写。
func runAppendNote(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionAppendNote)
	if err != nil {
		return failure("open hyp session", err, ActionAppendNote, "", nil)
	}
	dir, err := s.resolveNoteDir(ctx, input)
	if err != nil {
		return s.fail("parse append_note request", err, nil)
	}
	faceID, err := stringArg(input, "faceId", false)
	if err != nil {
		return s.fail("parse append_note request", err, nil)
	}
	content, err := rawStringArg(input, "content", true)
	if err != nil {
		return s.fail("parse append_note request", err, nil)
	}
	expectedVersion, err := expectedVersionArg(input)
	if err != nil {
		return s.fail("parse append_note request", err, nil)
	}
	manifest, err := s.loadManifest(ctx, dir)
	if err != nil {
		return s.fail("append note", err, map[string]any{"dir": dir})
	}
	if faceID == "" {
		// 未指定面时按笔记形态推断目标面：唯一面直接命中；多面优先 text；其余快速失败。
		faceID, err = inferAppendFaceID(*manifest)
		if err != nil {
			return s.fail("append note", err, map[string]any{"dir": dir, "noteId": manifest.ID})
		}
	}
	faceMeta, ok := manifest.Faces[faceID]
	if !ok {
		return s.fail("append note", coded(codeFaceNotFound, "笔记面不存在：%s（笔记 %s 的面：%s）", faceID, firstNonEmpty(manifest.ID, dir), strings.Join(orderedFaceIDs(*manifest), "、")), map[string]any{"dir": dir, "noteId": manifest.ID, "faceId": faceID})
	}
	doc, err := s.loadFaceDoc(ctx, dir, faceID)
	if err != nil {
		return s.fail("append note", err, map[string]any{"dir": dir, "faceId": faceID})
	}
	previous := doc.Content
	combined := previous
	if combined != "" && !strings.HasSuffix(combined, "\n") {
		combined += "\n"
	}
	combined += content
	writeInput := map[string]any{
		"id":         firstNonEmpty(manifest.ID, doc.NoteID),
		"packageDir": dir,
		"title":      manifest.Title,
		"faces":      []any{map[string]any{"faceId": faceID, "kind": firstNonEmpty(faceMeta.Kind, doc.Face.Kind), "content": combined}},
	}
	params := map[string]any{"input": writeInput}
	setNumber(params, "expectedVersion", expectedVersion)
	raw, err := s.client.call(ctx, "hypercortex.notes.saveFaces", params)
	if err != nil {
		return s.fail("append note", err, map[string]any{"dir": dir, "noteId": manifest.ID, "faceId": faceID})
	}
	var result noteSaveResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return s.fail("decode append note result", err, nil)
	}
	version := noteResultVersion(result)
	previousLines := len(textLines(previous))
	totalLines := len(textLines(combined))
	facts := []resultFact{
		textFact("noteId", result.Meta.ID),
		textFact("faceId", faceID),
		numberFact("version", version),
		intFact("appendedLines", totalLines-previousLines),
		intFact("totalLines", totalLines),
	}
	metadata := map[string]any{
		"noteId":        result.Meta.ID,
		"dir":           dir,
		"faceId":        faceID,
		"version":       int64(version),
		"previousLines": previousLines,
		"appendedLines": totalLines - previousLines,
		"totalLines":    totalLines,
	}
	return s.succeed(ActionAppendNote, renderAppendNote(result, dir, faceID, totalLines), facts, metadata)
}

// inferAppendFaceID 为未指定 faceId 的 append_note 推断目标面：
//   - 笔记只有一个面时直接命中该面（纯 mindmap / html 笔记无需记 faceId）；
//   - 多面笔记优先 text 面（历史缺省语义，向后兼容）；
//   - 其余情形快速失败并列出笔记现有面，绝不猜测写入目标。
func inferAppendFaceID(manifest noteManifest) (string, error) {
	faceIDs := orderedFaceIDs(manifest)
	if len(faceIDs) == 1 {
		return faceIDs[0], nil
	}
	if _, ok := manifest.Faces["text"]; ok {
		return "text", nil
	}
	return "", coded(codeFaceNotFound, "无法推断追加目标面：笔记 %s 没有唯一的默认面，且不含 text 面；请显式指定 faceId（现有面：%s）", firstNonEmpty(manifest.ID, "（未知）"), strings.Join(faceIDs, "、"))
}

// runUpdateNoteMetadata 改笔记元数据：只改提交的字段（标题 / 简介 / 标签），缺失沿用旧值。
func runUpdateNoteMetadata(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionUpdateNoteMetadata)
	if err != nil {
		return failure("open hyp session", err, ActionUpdateNoteMetadata, "", nil)
	}
	dir, err := s.resolveNoteDir(ctx, input)
	if err != nil {
		return s.fail("parse update_note_metadata request", err, nil)
	}
	metadata := map[string]any{}
	title, err := stringArg(input, "title", false)
	if err != nil {
		return s.fail("parse update_note_metadata request", err, nil)
	}
	if _, ok := argumentValue(input, "title"); ok {
		metadata["title"] = title
	}
	if _, ok := argumentValue(input, "noteDescription"); ok {
		noteDescription, err := stringArg(input, "noteDescription", false)
		if err != nil {
			return s.fail("parse update_note_metadata request", err, nil)
		}
		metadata["description"] = noteDescription
	}
	if _, ok := argumentValue(input, "tags"); ok {
		tags, err := stringListArg(input, "tags")
		if err != nil {
			return s.fail("parse update_note_metadata request", err, nil)
		}
		if tags == nil {
			tags = []string{}
		}
		metadata["tags"] = tags
	}
	if len(metadata) == 0 {
		return s.fail("parse update_note_metadata request", fmt.Errorf("at least one of title, noteDescription, tags is required"), nil)
	}
	expectedVersion, err := expectedVersionArg(input)
	if err != nil {
		return s.fail("parse update_note_metadata request", err, nil)
	}

	params := map[string]any{"packageDir": dir, "metadata": metadata}
	setNumber(params, "expectedVersion", expectedVersion)
	raw, err := s.client.call(ctx, "hypercortex.notes.updateMetadata", params)
	if err != nil {
		return s.fail("update note metadata", err, map[string]any{"dir": dir})
	}
	var result noteMetadataResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return s.fail("decode update note metadata result", err, nil)
	}
	facts := []resultFact{
		textFact("dir", dir),
		numberFact("version", result.Version),
		textFact("changed", boolText(result.Changed)),
	}
	metadataOut := map[string]any{"dir": dir, "version": int64(result.Version), "changed": result.Changed}
	if result.Meta.ID != "" {
		facts = append(facts, textFact("noteId", result.Meta.ID))
		metadataOut["noteId"] = result.Meta.ID
	}
	return s.succeed(ActionUpdateNoteMetadata, renderUpdateNoteMetadata(dir, result), facts, metadataOut)
}

// readExistingManifest 试读笔记清单：笔记不存在返回 nil；其余错误如实返回。
func (s session) readExistingManifest(ctx context.Context, dir string) (*noteManifest, error) {
	raw, err := s.client.call(ctx, "hypercortex.notes.tryReadManifest", map[string]any{"packageDir": dir})
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var manifest noteManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, err
	}
	return &manifest, nil
}

// noteFaceContentsArg 解析 write_note / create_note 提交的面内容清单：条目字段只允许 faceId / kind / content，
// kind 与 content 必须显式提供（content 可为空串表示清空该面），未知字段快速失败。
func noteFaceContentsArg(input ExecutionInput) ([]map[string]any, error) {
	items, err := objectListArg(input, "faces")
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(items))
	for index, item := range items {
		entry := map[string]any{}
		for key := range item {
			switch key {
			case "faceId", "kind", "content":
			default:
				return nil, fmt.Errorf("argument \"faces\" item %d has unknown field %q", index+1, key)
			}
		}
		kind, ok := item["kind"].(string)
		if !ok || strings.TrimSpace(kind) == "" {
			return nil, fmt.Errorf("argument \"faces\" item %d requires a non-empty \"kind\"", index+1)
		}
		content, ok := item["content"].(string)
		if !ok {
			return nil, fmt.Errorf("argument \"faces\" item %d requires a string \"content\" (empty string clears the face)", index+1)
		}
		entry["kind"] = strings.TrimSpace(kind)
		entry["content"] = content
		if faceID, ok := item["faceId"]; ok {
			text, ok := faceID.(string)
			if !ok {
				return nil, fmt.Errorf("argument \"faces\" item %d \"faceId\" must be a string", index+1)
			}
			if trimmed := strings.TrimSpace(text); trimmed != "" {
				entry["faceId"] = trimmed
			}
		}
		out = append(out, entry)
	}
	return out, nil
}

// validateCreateFaceKinds 校验新建笔记的面类型清单：
// 同一清单内同一面类型最多一个面（faceKinds 重复声明，或 faces 里两个同类型面）。
// faces 与 faceKinds 使用同一类型是正常用法（声明 + 一步写正文），不视为重复。
// 校验必须先于 create RPC，避免「笔记已建、正文无效」的孤儿笔记。
func validateCreateFaceKinds(faces []map[string]any, faceKinds []string) error {
	declared := map[string]bool{}
	for _, kind := range faceKinds {
		trimmed := strings.TrimSpace(kind)
		if trimmed == "" {
			continue
		}
		if declared[trimmed] {
			return coded(CodeDuplicateFaceKind, duplicateFaceKindMessage, trimmed)
		}
		declared[trimmed] = true
	}
	seen := map[string]bool{}
	for _, face := range faces {
		kind, _ := face["kind"].(string)
		kind = strings.TrimSpace(kind)
		if kind == "" {
			continue
		}
		if seen[kind] {
			return coded(CodeDuplicateFaceKind, duplicateFaceKindMessage, kind)
		}
		seen[kind] = true
	}
	return nil
}

// duplicateFaceKindMessage 是面类型重复的统一规则文案：只讲规则，不暴露后端内部文件名。
const duplicateFaceKindMessage = "面类型 %s 最多只能有一个面；额外内容请合并到同一面，或使用其他面类型"

// noteResultVersion 取笔记写入结果的新版本标记：优先显式版本，缺省回落到清单更新时间。
func noteResultVersion(result noteSaveResult) float64 {
	if result.Version > 0 {
		return result.Version
	}
	return result.Manifest.UpdatedAtMs
}

// renderNoteWrite 渲染笔记写入结果的公共头部。
func renderNoteWrite(heading string, result noteSaveResult) string {
	var builder strings.Builder
	builder.WriteString("## " + heading + "\n\n")
	fmt.Fprintf(&builder, "- noteId：%s\n", firstNonEmpty(result.Meta.ID, result.Manifest.ID))
	fmt.Fprintf(&builder, "- dir：%s\n", result.Meta.Dir)
	if title := strings.TrimSpace(result.Manifest.Title); title != "" {
		fmt.Fprintf(&builder, "- 标题：%s\n", title)
	}
	if stamp := displayTime(result.Manifest.UpdatedAtMs); stamp != "" {
		fmt.Fprintf(&builder, "- 更新时间：%s（updatedAtMs=%d）\n", stamp, int64(result.Manifest.UpdatedAtMs))
	}
	fmt.Fprintf(&builder, "- 版本（updatedAtMs）：%d\n", int64(noteResultVersion(result)))
	if len(result.Manifest.FaceOrder) > 0 {
		fmt.Fprintf(&builder, "- 面顺序：%s\n", strings.Join(result.Manifest.FaceOrder, "、"))
	}
	return builder.String()
}

// renderTitleState 在写入结果尾部标注标题是否发生变更（省略 title 沿用原文时为「否」）。
func renderTitleState(title string, changed bool) string {
	state := "未变更（沿用原标题）"
	if changed {
		state = "已变更"
	}
	return fmt.Sprintf("- 标题状态：%s（%s）\n", state, title)
}

// renderPatchFace 渲染改字结果：批量补丁给出应用项数与替换处数，经典单条给出匹配方式。
func renderPatchFace(result noteSaveResult, faceID string, outcome patchFaceOutcome) string {
	var builder strings.Builder
	builder.WriteString("## 修改面内容\n\n")
	fmt.Fprintf(&builder, "- noteId：%s\n", result.Meta.ID)
	fmt.Fprintf(&builder, "- faceId：%s\n", faceID)
	if outcome.Batch {
		builder.WriteString(renderPatchFaceEditsSummary(outcome))
	} else if outcome.ReplaceAll {
		builder.WriteString("- 替换方式：全部匹配\n")
	} else {
		builder.WriteString("- 替换方式：唯一匹配\n")
	}
	fmt.Fprintf(&builder, "- 版本（updatedAtMs）：%d\n", int64(noteResultVersion(result)))
	return builder.String()
}

// renderAppendNote 渲染追加结果。
func renderAppendNote(result noteSaveResult, dir string, faceID string, totalLines int) string {
	var builder strings.Builder
	builder.WriteString("## 追加面内容\n\n")
	fmt.Fprintf(&builder, "- noteId：%s\n", result.Meta.ID)
	fmt.Fprintf(&builder, "- dir：%s\n", dir)
	fmt.Fprintf(&builder, "- faceId：%s\n", faceID)
	fmt.Fprintf(&builder, "- 追加后该面共 %d 行\n", totalLines)
	fmt.Fprintf(&builder, "- 版本（updatedAtMs）：%d\n", int64(noteResultVersion(result)))
	return builder.String()
}

// renderUpdateNoteMetadata 渲染笔记元数据修改结果。
func renderUpdateNoteMetadata(dir string, result noteMetadataResult) string {
	var builder strings.Builder
	builder.WriteString("## 修改笔记元数据\n\n")
	if result.Meta.ID != "" {
		fmt.Fprintf(&builder, "- noteId：%s\n", result.Meta.ID)
	}
	fmt.Fprintf(&builder, "- dir：%s\n", dir)
	if !result.Changed {
		builder.WriteString("- 结果：字段与提交值一致，未发生变化\n")
	} else {
		builder.WriteString("- 结果：已更新\n")
	}
	fmt.Fprintf(&builder, "- 版本（updatedAtMs）：%d\n", int64(result.Version))
	return builder.String()
}
