package hypcore

import (
	"fmt"
	"sort"
)

// patchFaceEditsArg 解析 patch_face 的批量补丁参数 edits：
// 未提供时返回 hasEdits=false（走经典单条替换通道）；提供时必须是单个补丁对象或非空补丁对象数组。
// edits 与经典参数（oldString / newString / replaceAll）互斥：同一份修改只允许一种表达方式。
// 统一规范化为 []map[string]any（仅含 oldString、newString 与可选的 replaceAll），
// 后端与 hyp exec 共用同一份参数事实源。
func patchFaceEditsArg(input ExecutionInput) ([]map[string]any, bool, error) {
	raw, hasEdits := input.Arguments["edits"]
	if !hasEdits || raw == nil {
		return nil, false, nil
	}
	for _, key := range []string{"oldString", "newString", "replaceAll"} {
		if _, exists := input.Arguments[key]; exists {
			return nil, false, coded(codeInvalidArgument,
				"argument \"edits\" cannot be combined with %q：批量补丁请把全部修改写入 edits，单条替换请改用 oldString / newString / replaceAll", key)
		}
	}
	edits, err := normalizePatchFaceEdits(raw)
	if err != nil {
		return nil, false, err
	}
	return edits, true, nil
}

// NormalizePatchEdits 把单个补丁对象或补丁对象数组规范化为统一的补丁清单：
// 供 CLI 在发请求前完成与引擎完全一致的批量补丁校验（未知键、别名冲突、缺失必填项），
// 保证用法错误在本地快速失败。
func NormalizePatchEdits(value any) ([]map[string]any, error) {
	return normalizePatchFaceEdits(value)
}

// normalizePatchFaceEdits 把单个补丁对象或补丁对象数组规范化为统一的补丁清单：
// 每项支持 old / oldString 与 new / newString 两种写法（同一项内两种写法不得并用），
// replaceAll 可选（缺省 false）。未知键、类型不符与缺失必填项一律快速失败并点名具体项。
func normalizePatchFaceEdits(value any) ([]map[string]any, error) {
	items, err := patchFaceEditItems(value)
	if err != nil {
		return nil, err
	}
	edits := make([]map[string]any, 0, len(items))
	for index, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, coded(codeInvalidArgument, "argument \"edits\" item %d must be an object", index+1)
		}
		unknown := make([]string, 0)
		for key := range record {
			switch key {
			case "old", "oldString", "new", "newString", "replaceAll":
			default:
				unknown = append(unknown, key)
			}
		}
		if len(unknown) > 0 {
			sort.Strings(unknown)
			return nil, coded(codeInvalidArgument,
				"argument \"edits\" item %d has unknown field %q (supported: old/oldString, new/newString, replaceAll)", index+1, unknown[0])
		}
		oldString, err := patchFaceEditString(record, index, "old", "oldString", true)
		if err != nil {
			return nil, err
		}
		newString, err := patchFaceEditString(record, index, "new", "newString", false)
		if err != nil {
			return nil, err
		}
		edit := map[string]any{"oldString": oldString, "newString": newString}
		if raw, exists := record["replaceAll"]; exists {
			replaceAll, ok := raw.(bool)
			if !ok {
				return nil, coded(codeInvalidArgument, "argument \"edits\" item %d \"replaceAll\" must be a boolean", index+1)
			}
			if replaceAll {
				edit["replaceAll"] = true
			}
		}
		edits = append(edits, edit)
	}
	return edits, nil
}

// patchFaceEditItems 提取补丁清单：接受单个对象（视为单元素清单）或对象数组；
// 其余 JSON 值类型与空数组均拒绝，杜绝「传了但没生效」的静默忽略。
func patchFaceEditItems(value any) ([]any, error) {
	switch typed := value.(type) {
	case map[string]any:
		return []any{typed}, nil
	case []map[string]any:
		items := make([]any, 0, len(typed))
		for _, item := range typed {
			items = append(items, item)
		}
		return items, nil
	case []any:
		if len(typed) == 0 {
			return nil, coded(codeInvalidArgument, "argument \"edits\" must not be an empty array")
		}
		return typed, nil
	default:
		return nil, coded(codeInvalidArgument, "argument \"edits\" must be a JSON object or a non-empty array of objects")
	}
}

// patchFaceEditString 读取补丁项的字符串字段：长名与短别名互斥，二者必须存在其一；
// required 为 true 时不允许空串（oldString 必须非空），false 时空串合法（newString 表示删除）。
func patchFaceEditString(record map[string]any, index int, shortKey string, longKey string, required bool) (string, error) {
	shortRaw, hasShort := record[shortKey]
	longRaw, hasLong := record[longKey]
	if hasShort && hasLong {
		return "", coded(codeInvalidArgument,
			"argument \"edits\" item %d cannot specify both %q and %q", index+1, shortKey, longKey)
	}
	key := longKey
	raw := longRaw
	if hasShort {
		key = shortKey
		raw = shortRaw
	}
	if !hasShort && !hasLong {
		return "", coded(codeInvalidArgument, "argument \"edits\" item %d requires %q", index+1, longKey)
	}
	text, ok := raw.(string)
	if !ok {
		return "", coded(codeInvalidArgument, "argument \"edits\" item %d %q must be a string", index+1, key)
	}
	if required && text == "" {
		return "", coded(codeInvalidArgument, "argument \"edits\" item %d %q must not be empty", index+1, key)
	}
	return text, nil
}

// patchFaceOutcome 汇总一次改字调用的执行事实，用于结构化输出与渲染。
type patchFaceOutcome struct {
	Batch        bool
	EditsApplied int
	Replacements int
	ReplaceAll   bool
}

// patchFaceOutcomeFromResult 合并本地已知事实与后端回报：后端回报优先；
// 旧后端未回报时回落到本地可确定的下界（每项补丁至少替换一处）。
func patchFaceOutcomeFromResult(batch bool, editCount int, replaceAll bool, result noteSaveResult) patchFaceOutcome {
	outcome := patchFaceOutcome{Batch: batch, EditsApplied: editCount, Replacements: editCount, ReplaceAll: replaceAll}
	if result.EditsApplied > 0 {
		outcome.EditsApplied = result.EditsApplied
	}
	if result.Replacements > 0 {
		outcome.Replacements = result.Replacements
	}
	return outcome
}

// renderPatchFaceEditsSummary 渲染批量补丁的简洁摘要行。
func renderPatchFaceEditsSummary(outcome patchFaceOutcome) string {
	return fmt.Sprintf("- 补丁：应用 %d 项，替换 %d 处\n", outcome.EditsApplied, outcome.Replacements)
}
