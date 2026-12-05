package hypcore

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// runListFaceKinds 选面：列出可用于新建笔记的面类型清单。
func runListFaceKinds(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionListFaceKinds)
	if err != nil {
		return failure("open hyp session", err, ActionListFaceKinds, "", nil)
	}
	raw, err := s.client.call(ctx, "hypercortex.notes.listFacePlugins", map[string]any{})
	if err != nil {
		return s.fail("list face kinds", err, nil)
	}
	kinds := []faceKindInfo{}
	if err := json.Unmarshal(raw, &kinds); err != nil {
		return s.fail("decode face kinds result", err, nil)
	}
	facts := []resultFact{intFact("count", len(kinds))}
	return s.succeed(ActionListFaceKinds, renderFaceKinds(kinds), facts, map[string]any{"count": len(kinds), "data": map[string]any{"kinds": kinds}})
}

// runListFaces 只读列出笔记的全部面：走 loadManifest，绝不改动 updatedAtMs、绝不写盘。
// 提供 faceId 时只返回该面的详情，便于精确查看单个面的设置。
func runListFaces(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionListFaces)
	if err != nil {
		return failure("open hyp session", err, ActionListFaces, "", nil)
	}
	dir, err := s.resolveNoteDir(ctx, input)
	if err != nil {
		return s.fail("parse list_faces request", err, nil)
	}
	faceFilter, err := stringArg(input, "faceId", false)
	if err != nil {
		return s.fail("parse list_faces request", err, nil)
	}
	manifest, err := s.loadManifest(ctx, dir)
	if err != nil {
		return s.fail("list faces", err, map[string]any{"dir": dir})
	}
	faceIDs := orderedFaceIDs(*manifest)
	if faceFilter != "" {
		if _, ok := manifest.Faces[faceFilter]; !ok {
			return s.fail("list faces", coded(codeFaceNotFound, "笔记面不存在：%s（笔记 %s 的面：%s）", faceFilter, firstNonEmpty(manifest.ID, dir), strings.Join(faceIDs, "、")), map[string]any{"dir": dir, "noteId": manifest.ID, "faceId": faceFilter})
		}
		faceIDs = []string{faceFilter}
	}
	infos := make([]FaceInfo, 0, len(faceIDs))
	for _, faceID := range faceIDs {
		face := manifest.Faces[faceID]
		settings := face.Settings
		if settings == nil {
			settings = map[string]any{}
		}
		infos = append(infos, FaceInfo{
			FaceID:   faceID,
			Kind:     face.Kind,
			Title:    face.Title,
			File:     face.File,
			Settings: settings,
		})
	}
	facts := []resultFact{intFact("faces", len(infos))}
	if faceFilter != "" {
		facts = append(facts, textFact("faceId", faceFilter))
	}
	metadata := map[string]any{
		"noteId": manifest.ID,
		"dir":    dir,
		"count":  len(infos),
		"data": map[string]any{
			"noteId":      manifest.ID,
			"dir":         dir,
			"title":       manifest.Title,
			"updatedAtMs": int64(manifest.UpdatedAtMs),
			"faceOrder":   nonNilStrings(manifest.FaceOrder),
			"faces":       infos,
		},
	}
	return s.succeed(ActionListFaces, renderFaceList(manifest.Title, infos), facts, metadata)
}

// FaceInfo 是只读面清单中的一个面条目（导出供 CLI 层读取结构化 data）。
type FaceInfo struct {
	FaceID   string         `json:"faceId"`
	Kind     string         `json:"kind"`
	Title    string         `json:"title"`
	File     string         `json:"file"`
	Settings map[string]any `json:"settings"`
}

// renderFaceList 渲染面清单：逐个面给出标识、类型、标题、文件与当前设置。
func renderFaceList(noteTitle string, infos []FaceInfo) string {
	var builder strings.Builder
	builder.WriteString("## 面清单\n\n")
	if noteTitle != "" {
		fmt.Fprintf(&builder, "- 笔记：%s\n\n", noteTitle)
	}
	if len(infos) == 0 {
		builder.WriteString("该笔记没有任何面。\n")
		return builder.String()
	}
	for index, info := range infos {
		fmt.Fprintf(&builder, "%d. %s（kind=%s，faceId=%s）\n", index+1, firstNonEmpty(info.Title, info.FaceID), info.Kind, info.FaceID)
		if info.File != "" {
			fmt.Fprintf(&builder, "   文件：%s\n", info.File)
		}
		if settings := renderFaceSettingsText(info.Settings); settings != "" {
			fmt.Fprintf(&builder, "   设置：%s\n", settings)
		} else {
			builder.WriteString("   设置：（空）\n")
		}
	}
	return builder.String()
}

// runSaveFaceOrder 调整面排序：提交新的面顺序（未列出的面自动补齐到末尾）。
func runSaveFaceOrder(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionSaveFaceOrder)
	if err != nil {
		return failure("open hyp session", err, ActionSaveFaceOrder, "", nil)
	}
	dir, err := s.resolveNoteDir(ctx, input)
	if err != nil {
		return s.fail("parse save_face_order request", err, nil)
	}
	faceOrder, err := stringListArg(input, "faceOrder")
	if err != nil {
		return s.fail("parse save_face_order request", err, nil)
	}
	if len(faceOrder) == 0 {
		return s.fail("parse save_face_order request", fmt.Errorf("argument \"faceOrder\" must list at least one face id"), nil)
	}
	expectedVersion, err := expectedVersionArg(input)
	if err != nil {
		return s.fail("parse save_face_order request", err, nil)
	}

	params := map[string]any{"packageDir": dir, "faceOrder": faceOrder}
	setNumber(params, "expectedVersion", expectedVersion)
	raw, err := s.client.call(ctx, "hypercortex.notes.saveFaceOrder", params)
	if err != nil {
		return s.fail("save face order", err, map[string]any{"dir": dir})
	}
	var result noteSaveResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return s.fail("decode save face order result", err, nil)
	}
	version := noteResultVersion(result)
	facts := []resultFact{
		textFact("noteId", result.Meta.ID),
		textFact("faceOrder", strings.Join(result.Manifest.FaceOrder, ",")),
		numberFact("version", version),
	}
	metadata := map[string]any{"noteId": result.Meta.ID, "dir": dir, "version": int64(version), "faceOrder": result.Manifest.FaceOrder}
	return s.succeed(ActionSaveFaceOrder, renderFaceOrder(result, dir), facts, metadata)
}

// runSaveFaceSettings 改某个面的设置：补丁语义，值为 null 表示删除该设置项。
func runSaveFaceSettings(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionSaveFaceSettings)
	if err != nil {
		return failure("open hyp session", err, ActionSaveFaceSettings, "", nil)
	}
	dir, err := s.resolveNoteDir(ctx, input)
	if err != nil {
		return s.fail("parse save_face_settings request", err, nil)
	}
	faceID, err := stringArg(input, "faceId", true)
	if err != nil {
		return s.fail("parse save_face_settings request", err, nil)
	}
	settings, err := mapArg(input, "settings")
	if err != nil {
		return s.fail("parse save_face_settings request", err, nil)
	}
	if _, ok := argumentValue(input, "settings"); !ok {
		return s.fail("parse save_face_settings request", fmt.Errorf("argument \"settings\" is required"), nil)
	}
	expectedVersion, err := expectedVersionArg(input)
	if err != nil {
		return s.fail("parse save_face_settings request", err, nil)
	}

	params := map[string]any{"packageDir": dir, "faceId": faceID, "settings": settings}
	setNumber(params, "expectedVersion", expectedVersion)
	raw, err := s.client.call(ctx, "hypercortex.notes.saveFaceSettings", params)
	if err != nil {
		return s.fail("save face settings", err, map[string]any{"dir": dir, "faceId": faceID})
	}
	var result noteSaveResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return s.fail("decode save face settings result", err, nil)
	}
	version := noteResultVersion(result)
	// 回显保存后该面的实际设置：写入侧与读取侧使用同一渲染，设置是否生效当场可验证。
	savedSettings := result.Manifest.Faces[faceID].Settings
	facts := []resultFact{
		textFact("noteId", result.Meta.ID),
		textFact("faceId", faceID),
		numberFact("version", version),
	}
	if settingsText := renderFaceSettingsText(savedSettings); settingsText != "" {
		facts = append(facts, textFact("settings", settingsText))
	}
	metadata := map[string]any{"noteId": result.Meta.ID, "faceId": faceID, "version": int64(version), "settings": savedSettings}
	return s.succeed(ActionSaveFaceSettings, renderFaceSettings(result, dir, faceID, savedSettings), facts, metadata)
}

// runDeleteFace 删面：默认移入回收站，mode=permanent 时永久删除。
// 永久删除不可恢复且不进回收站，必须显式 confirm=true，否则在发 RPC 之前快速失败。
// 回收站中的面需在 HyperCortex 界面侧的回收站里恢复，工具集不提供恢复动作。
func runDeleteFace(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionDeleteFace)
	if err != nil {
		return failure("open hyp session", err, ActionDeleteFace, "", nil)
	}
	dir, err := s.resolveNoteDir(ctx, input)
	if err != nil {
		return s.fail("parse delete_face request", err, nil)
	}
	faceID, err := stringArg(input, "faceId", true)
	if err != nil {
		return s.fail("parse delete_face request", err, nil)
	}
	mode, err := stringArg(input, "mode", false)
	if err != nil {
		return s.fail("parse delete_face request", err, nil)
	}
	mode = strings.ToLower(mode)
	if mode != "" && mode != "trash" && mode != "permanent" {
		return s.fail("parse delete_face request", fmt.Errorf("argument \"mode\" must be one of trash, permanent"), nil)
	}
	confirm, err := boolArg(input, "confirm")
	if err != nil {
		return s.fail("parse delete_face request", err, nil)
	}
	if mode == "permanent" && !confirm {
		return s.fail("delete face", coded(codeConfirmationRequired,
			"永久删除不可恢复且不会进入回收站：请加 --yes（或 confirm: true）显式确认，或改用默认的 --mode trash 移入回收站"), map[string]any{"dir": dir, "faceId": faceID})
	}

	params := map[string]any{"packageDir": dir, "faceId": faceID}
	setString(params, "mode", mode)
	raw, err := s.client.call(ctx, "hypercortex.notes.deleteFace", params)
	if err != nil {
		return s.fail("delete face", err, map[string]any{"dir": dir, "faceId": faceID})
	}
	var result noteSaveResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return s.fail("decode delete face result", err, nil)
	}
	remaining := orderedFaceIDs(result.Manifest)
	version := noteResultVersion(result)
	facts := []resultFact{
		textFact("noteId", result.Meta.ID),
		textFact("faceId", faceID),
		numberFact("version", version),
		intFact("remainingFaces", len(remaining)),
	}
	metadata := map[string]any{
		"noteId":           result.Meta.ID,
		"dir":              dir,
		"faceId":           faceID,
		"version":          int64(version),
		"remainingFaces":   len(remaining),
		"remainingFaceIds": remaining,
	}
	content := renderDeleteFace(result, dir, faceID, mode, remaining)
	return s.succeed(ActionDeleteFace, content, facts, metadata)
}

// publishAlreadyUpToDate 判断发布失败是否只是「内容与最新版本一致」：
// 优先认后端错误码，其次认稳定文案，两种口径都视为幂等跳过而非失败。
func publishAlreadyUpToDate(err error) bool {
	if errorCode(err) == "ALREADY_UP_TO_DATE" {
		return true
	}
	return strings.Contains(err.Error(), "无需重复发布")
}

// runPublishVersion 存版本快照：为笔记当前内容发布一个具名提交。
// 内容与最新版本一致时按幂等成功返回（skipped=true），退出码为 0。
func runPublishVersion(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionPublishVersion)
	if err != nil {
		return failure("open hyp session", err, ActionPublishVersion, "", nil)
	}
	dir, err := s.resolveNoteDir(ctx, input)
	if err != nil {
		return s.fail("parse publish_version request", err, nil)
	}
	commitName, err := stringArg(input, "commitName", true)
	if err != nil {
		return s.fail("parse publish_version request", err, nil)
	}
	// 发布前先取历史版本中的同名提交（新版本自身尚未产生，无需排除）：
	// 发布成功后据此给出重名提示；只读检查失败不影响发布本身，如实记入 metadata。
	priorDuplicateIDs, duplicateCheckErr := s.duplicateCommitVersionIDs(ctx, dir, "", commitName)
	raw, err := s.client.call(ctx, "hypercortex.notes.versions.publish", map[string]any{"packageDir": dir, "commitName": commitName})
	if err != nil {
		if publishAlreadyUpToDate(err) {
			facts := []resultFact{
				textFact("dir", dir),
				textFact("commitName", commitName),
				textFact("skipped", "true"),
				textFact("code", "ALREADY_UP_TO_DATE"),
			}
			metadata := map[string]any{
				"dir":        dir,
				"commitName": commitName,
				"skipped":    true,
				"code":       "ALREADY_UP_TO_DATE",
			}
			return s.succeed(ActionPublishVersion, renderPublishSkipped(dir, commitName), facts, metadata)
		}
		return s.fail("publish version", err, map[string]any{"dir": dir})
	}
	var summary noteVersionSummary
	if err := json.Unmarshal(raw, &summary); err != nil {
		return s.fail("decode publish version result", err, nil)
	}
	facts := []resultFact{
		textFact("versionId", summary.VersionID),
		textFact("commitName", summary.CommitName),
	}
	if summary.CreatedAtMs > 0 {
		facts = append(facts, numberFact("createdAtMs", summary.CreatedAtMs))
	}
	metadata := map[string]any{"dir": dir, "versionId": summary.VersionID, "commitName": summary.CommitName, "skipped": false}
	content := renderPublishVersion(dir, summary)
	// 同名提交名提示：发布已成功，仅回显历史版本中的重名情况，绝不改变成功结果。
	if duplicateCheckErr != nil {
		content += fmt.Sprintf("- 同名历史版本检查失败：%v\n", duplicateCheckErr)
		metadata["duplicateCheckError"] = duplicateCheckErr.Error()
	} else if count := len(priorDuplicateIDs); count > 0 {
		content += duplicateCommitNameNotice(count, priorDuplicateIDs)
		facts = append(facts, textFact("duplicateCommitName", "true"), intFact("duplicateCommitCount", count))
		metadata["duplicateCommitName"] = true
		metadata["duplicateCommitCount"] = count
	}
	return s.succeed(ActionPublishVersion, content, facts, metadata)
}

// duplicateCommitVersionIDs 返回既有版本历史中与新发布版本同名的历史版本 id（排除新版本自身）。
// 查询失败不吞错：由调用方如实呈现「检查失败」，发布结果本身保持不变。
func (s session) duplicateCommitVersionIDs(ctx context.Context, dir string, versionID string, commitName string) ([]string, error) {
	raw, err := s.client.call(ctx, "hypercortex.notes.versions.list", map[string]any{"packageDir": dir})
	if err != nil {
		return nil, err
	}
	var all []noteVersionSummary
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, err
	}
	ids := make([]string, 0)
	for _, version := range all {
		if version.VersionID == versionID || version.CommitName != commitName {
			continue
		}
		ids = append(ids, version.VersionID)
	}
	return ids, nil
}

// duplicateCommitNameNotice 渲染同名历史版本提示行：列出数量与版本 id，并给出可操作的区分建议。
func duplicateCommitNameNotice(count int, ids []string) string {
	return fmt.Sprintf("- 同名历史版本：%d 个（%s）——如需区分建议在提交名中加日期/序号\n", count, strings.Join(ids, "、"))
}

// renderFaceKinds 渲染面类型清单：每个面类型附带其设置声明（键名、类型与默认值），
// 调用方无需猜测合法设置项，save_face_settings 的正向路径可由此闭环。
func renderFaceKinds(kinds []faceKindInfo) string {
	var builder strings.Builder
	builder.WriteString("## 可用面类型\n\n")
	if len(kinds) == 0 {
		builder.WriteString("未声明任何面类型。\n")
		return builder.String()
	}
	for _, kind := range kinds {
		if strings.TrimSpace(kind.Kind) == "" {
			continue
		}
		label := firstNonEmpty(kind.Label, kind.Kind)
		fmt.Fprintf(&builder, "- %s（%s）", label, kind.Kind)
		if kind.DefaultFaceID != "" {
			fmt.Fprintf(&builder, " ｜ 默认面 id：%s", kind.DefaultFaceID)
		}
		builder.WriteString("\n")
		if len(kind.Settings) == 0 {
			builder.WriteString("  设置：无\n")
			continue
		}
		for _, field := range kind.Settings {
			fmt.Fprintf(&builder, "  设置项 %s（%s）：%s；默认 %s", field.Key, field.Kind, firstNonEmpty(field.Label, field.Key), settingDefaultText(field))
			if field.Kind == "enum" && len(field.Options) > 0 {
				values := make([]string, 0, len(field.Options))
				for _, option := range field.Options {
					values = append(values, option.Value)
				}
				fmt.Fprintf(&builder, "；可选 %s", strings.Join(values, "/"))
			}
			if field.Kind == "number" && field.Min != nil && field.Max != nil {
				fmt.Fprintf(&builder, "；范围 %s~%s", numberText(*field.Min), numberText(*field.Max))
			}
			builder.WriteString("\n")
		}
	}
	return builder.String()
}

// settingDefaultText 渲染设置项的默认值文本；无默认值时标注无。
func settingDefaultText(field faceSettingField) string {
	if field.Default == nil {
		return "（无）"
	}
	return settingValueText(field.Default)
}

// numberText 渲染数值：整数不带小数点，小数去尾零。
func numberText(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

// renderFaceOrder 渲染面排序结果。
func renderFaceOrder(result noteSaveResult, dir string) string {
	var builder strings.Builder
	builder.WriteString("## 调整面顺序\n\n")
	fmt.Fprintf(&builder, "- noteId：%s\n", result.Meta.ID)
	fmt.Fprintf(&builder, "- dir：%s\n", dir)
	if len(result.Manifest.FaceOrder) > 0 {
		fmt.Fprintf(&builder, "- 新面顺序：%s\n", strings.Join(result.Manifest.FaceOrder, "、"))
	}
	builder.WriteString(fmt.Sprintf("- 版本（updatedAtMs）：%d\n", int64(noteResultVersion(result))))
	return builder.String()
}

// renderFaceSettings 渲染面设置修改结果：回显保存后该面的实际设置。
func renderFaceSettings(result noteSaveResult, dir string, faceID string, settings map[string]any) string {
	var builder strings.Builder
	builder.WriteString("## 修改面设置\n\n")
	fmt.Fprintf(&builder, "- noteId：%s\n", result.Meta.ID)
	fmt.Fprintf(&builder, "- dir：%s\n", dir)
	fmt.Fprintf(&builder, "- faceId：%s\n", faceID)
	if text := renderFaceSettingsText(settings); text != "" {
		fmt.Fprintf(&builder, "- 当前设置：%s\n", text)
	} else {
		builder.WriteString("- 当前设置：（空）\n")
	}
	builder.WriteString(fmt.Sprintf("- 版本（updatedAtMs）：%d\n", int64(noteResultVersion(result))))
	return builder.String()
}

// renderDeleteFace 渲染删面结果：给出剩余面数（删到 0 面时醒目警告）与救援路径。
func renderDeleteFace(result noteSaveResult, dir string, faceID string, mode string, remaining []string) string {
	var builder strings.Builder
	builder.WriteString("## 删除面\n\n")
	fmt.Fprintf(&builder, "- noteId：%s\n", result.Meta.ID)
	fmt.Fprintf(&builder, "- dir：%s\n", dir)
	fmt.Fprintf(&builder, "- faceId：%s\n", faceID)
	if mode == "permanent" {
		builder.WriteString("- 删除方式：永久删除\n")
	} else {
		builder.WriteString("- 删除方式：移入回收站\n")
	}
	fmt.Fprintf(&builder, "- 剩余面：%d", len(remaining))
	if len(remaining) > 0 {
		builder.WriteString("（" + strings.Join(remaining, "、") + "）")
	}
	builder.WriteString("\n")
	if len(remaining) == 0 {
		builder.WriteString("- ⚠ 警告：该笔记已没有任何面！\n")
	}
	builder.WriteString(fmt.Sprintf("- 版本（updatedAtMs）：%d\n", int64(noteResultVersion(result))))
	builder.WriteString("- 救援：--mode trash 删除的面可在 HyperCortex 界面回收站恢复；历史内容可用 hyp version list / read 找回\n")
	return builder.String()
}

// renderPublishVersion 渲染版本快照结果。
func renderPublishVersion(dir string, summary noteVersionSummary) string {
	var builder strings.Builder
	builder.WriteString("## 版本快照\n\n")
	fmt.Fprintf(&builder, "- dir：%s\n", dir)
	fmt.Fprintf(&builder, "- 版本 id：%s\n", summary.VersionID)
	fmt.Fprintf(&builder, "- 提交名：%s\n", summary.CommitName)
	if stamp := displayTime(summary.CreatedAtMs); stamp != "" {
		fmt.Fprintf(&builder, "- 发布时间：%s\n", stamp)
	}
	return builder.String()
}

// renderPublishSkipped 渲染幂等跳过的发布结果：当前内容与最新版本一致，未重复发布。
func renderPublishSkipped(dir string, commitName string) string {
	var builder strings.Builder
	builder.WriteString("## 版本快照（已跳过）\n\n")
	fmt.Fprintf(&builder, "- dir：%s\n", dir)
	fmt.Fprintf(&builder, "- 提交名：%s\n", commitName)
	builder.WriteString("- 结果：当前内容与最新发布版本一致，已跳过重复发布（code=ALREADY_UP_TO_DATE）\n")
	return builder.String()
}
