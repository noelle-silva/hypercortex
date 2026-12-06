package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// facePatchEdit 是面内容增量替换的单条编辑：oldString 必须命中面内容；
// replaceAll 为 true 时替换全部匹配，否则要求唯一匹配。
type facePatchEdit struct {
	OldString  string
	NewString  string
	ReplaceAll bool
}

// patchNoteFace 单条替换入口：委托批量通道执行，保持既有调用方签名不变。
func (svc *service) patchNoteFace(scope string, packageDir string, faceID string, oldString string, newString string, replaceAll bool, expectedVersion *float64) (any, error) {
	return svc.patchNoteFaceEdits(scope, packageDir, faceID, []facePatchEdit{{
		OldString:  oldString,
		NewString:  newString,
		ReplaceAll: replaceAll,
	}}, expectedVersion)
}

// patchNoteFaceEdits 对笔记某个面的内容做批量增量替换（原子执行）：
// 先校验参数并一次性加载面内容、只做一次版本校验；全部编辑按顺序在内存中依次生效
// （第 i+1 项编辑作用于第 i 项编辑产出的文本）。
// 任一项编辑失败立即中止，不产生任何磁盘写入与版本推进；全部成功后才保存一次，
// 结果显式回报 editsApplied（应用补丁数）与 replacements（实际替换处数）。
// expectedVersion 与 saveNoteFaces 共用同一防覆盖保险丝语义。
func (svc *service) patchNoteFaceEdits(scope string, packageDir string, faceID string, edits []facePatchEdit, expectedVersion *float64) (any, error) {
	dir := strings.TrimSpace(packageDir)
	face := strings.TrimSpace(faceID)
	if dir == "" || face == "" {
		return nil, errors.New("缺少笔记目录或面标识")
	}
	if len(edits) == 0 {
		return nil, errors.New("至少需要一项替换编辑")
	}
	for index, edit := range edits {
		if edit.OldString != "" {
			continue
		}
		// 单条替换保持既有文案；批量补丁点名具体项，便于调用方定位。
		if len(edits) == 1 {
			return nil, errors.New("待替换的旧文本不能为空")
		}
		return nil, fmt.Errorf("第 %d 项补丁的待替换旧文本不能为空", index+1)
	}
	doc, err := svc.loadNoteFace(scope, dir, face)
	if err != nil {
		return nil, err
	}
	// 防覆盖保险丝：整批编辑只校验一次，与单条替换语义一致。
	if err := checkVersionConflict(noteVersionScope, expectedVersion, doc.UpdatedAtMs); err != nil {
		return nil, err
	}
	content := doc.Content
	totalReplacements := 0
	for index, edit := range edits {
		count := strings.Count(content, edit.OldString)
		if count == 0 {
			if len(edits) == 1 {
				return nil, coded(codePatchNotFound, "未找到要替换的旧文本：请在面内容中确认该文本存在后再修改")
			}
			return nil, coded(codePatchNotFound, "第 %d 项补丁未找到要替换的旧文本：请在面内容中确认该文本存在后再修改", index+1)
		}
		if count > 1 && !edit.ReplaceAll {
			if len(edits) == 1 {
				return nil, coded(codePatchNotUnique, "旧文本在面内容中不唯一（出现 %d 次），请提供更多上下文或使用 replaceAll 全部替换", count)
			}
			return nil, coded(codePatchNotUnique, "第 %d 项补丁旧文本在面内容中不唯一（出现 %d 次），请提供更多上下文或使用 replaceAll 全部替换", index+1, count)
		}
		if edit.ReplaceAll {
			content = strings.ReplaceAll(content, edit.OldString, edit.NewString)
			totalReplacements += count
		} else {
			content = strings.Replace(content, edit.OldString, edit.NewString, 1)
			totalReplacements++
		}
	}
	// 标题显式回填原值：保存接口对缺失标题的语义是归一为「未命名」，patch 必须保持标题不变。
	saved, err := svc.saveNoteFacesInput(scope, map[string]any{
		"id":         doc.NoteID,
		"title":      doc.NoteTitle,
		"packageDir": dir,
		"faces": []any{
			map[string]any{"faceId": nonEmpty(strings.TrimSpace(doc.Face.ID), face), "kind": doc.Face.Kind, "content": content},
		},
	})
	if err != nil {
		return nil, err
	}
	result := attachSaveVersion(saved)
	if record, ok := result.(map[string]any); ok {
		record["editsApplied"] = len(edits)
		record["replacements"] = totalReplacements
	}
	return result, nil
}

// facePatchEditsField 解析 RPC 的批量补丁参数 edits：
// 键缺失时返回 hasEdits=false（走单条替换兼容通道）；显式提供时必须是编辑对象组成的非空数组，
// 且不得与顶层 oldString / newString / replaceAll 混用。
func facePatchEditsField(params json.RawMessage) ([]facePatchEdit, bool, error) {
	payload := map[string]json.RawMessage{}
	_ = json.Unmarshal(params, &payload)
	raw, ok := payload["edits"]
	if !ok {
		return nil, false, nil
	}
	for _, key := range []string{"oldString", "newString", "replaceAll"} {
		if _, present := payload[key]; present {
			return nil, false, fmt.Errorf("参数 edits 不能与 %s 同时提供：批量替换请把全部修改写入 edits，单条替换请改用 oldString / newString / replaceAll", key)
		}
	}
	if trimmed := strings.TrimSpace(string(raw)); !strings.HasPrefix(trimmed, "[") {
		return nil, false, errors.New("参数 edits 必须是编辑对象组成的 JSON 数组")
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, false, errors.New("参数 edits 必须是编辑对象组成的 JSON 数组")
	}
	if len(items) == 0 {
		return nil, false, errors.New("参数 edits 不能为空数组：至少需要一项替换编辑")
	}
	edits := make([]facePatchEdit, 0, len(items))
	for index, item := range items {
		edit, err := facePatchEditFromRaw(index, item)
		if err != nil {
			return nil, false, err
		}
		edits = append(edits, edit)
	}
	return edits, true, nil
}

// facePatchEditFromRaw 严格解析单条补丁：只接受 oldString / newString / replaceAll 三个键，
// 键必须真实存在且类型正确；newString 允许空串（表示删除文本），oldString 不允许为空。
func facePatchEditFromRaw(index int, raw json.RawMessage) (facePatchEdit, error) {
	prefix := fmt.Sprintf("第 %d 项补丁", index+1)
	if trimmed := strings.TrimSpace(string(raw)); !strings.HasPrefix(trimmed, "{") {
		return facePatchEdit{}, fmt.Errorf("%s必须是对象", prefix)
	}
	record := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &record); err != nil || record == nil {
		return facePatchEdit{}, fmt.Errorf("%s必须是对象", prefix)
	}
	unknown := make([]string, 0)
	for key := range record {
		switch key {
		case "oldString", "newString", "replaceAll":
		default:
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return facePatchEdit{}, fmt.Errorf("%s包含未知字段 %s（仅支持 oldString / newString / replaceAll）", prefix, unknown[0])
	}
	oldRaw, ok := record["oldString"]
	if !ok {
		return facePatchEdit{}, fmt.Errorf("%s缺少 oldString", prefix)
	}
	oldString, err := patchEditStringValue(oldRaw)
	if err != nil {
		return facePatchEdit{}, fmt.Errorf("%s的 oldString 必须是字符串", prefix)
	}
	if oldString == "" {
		return facePatchEdit{}, fmt.Errorf("%s的 oldString 不能为空", prefix)
	}
	newRaw, ok := record["newString"]
	if !ok {
		return facePatchEdit{}, fmt.Errorf("%s缺少 newString（删除文本请传空串）", prefix)
	}
	newString, err := patchEditStringValue(newRaw)
	if err != nil {
		return facePatchEdit{}, fmt.Errorf("%s的 newString 必须是字符串（删除文本请传空串）", prefix)
	}
	replaceAll := false
	if replaceRaw, ok := record["replaceAll"]; ok {
		var value any
		if err := json.Unmarshal(replaceRaw, &value); err != nil {
			return facePatchEdit{}, fmt.Errorf("%s的 replaceAll 必须是布尔值", prefix)
		}
		typed, ok := value.(bool)
		if !ok {
			return facePatchEdit{}, fmt.Errorf("%s的 replaceAll 必须是布尔值", prefix)
		}
		replaceAll = typed
	}
	return facePatchEdit{OldString: oldString, NewString: newString, ReplaceAll: replaceAll}, nil
}

// patchEditStringValue 严格读取字符串值：JSON null 与数字 / 布尔等非字符串类型一律拒绝。
func patchEditStringValue(raw json.RawMessage) (string, error) {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", err
	}
	text, ok := value.(string)
	if !ok {
		return "", errors.New("值不是字符串")
	}
	return text, nil
}
