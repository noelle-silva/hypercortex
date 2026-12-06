package hypcore

import (
	"strings"
	"testing"
)

// patchFaceFixture 装配一个只响应 patchFace 的直通引擎测试环境。
func patchFaceFixture(t *testing.T, result map[string]any) *fixture {
	t.Helper()
	f := newFixture(t, map[string][]any{"hypercortex.notes.patchFace": {result}})
	f.setRepos(twoReposJSON(f.server.URL))
	return f
}

// 引擎层：edits 数组经规范化后发往后端，执行事实进入 metadata 与 data。
func TestExecutePatchFaceWithEditsArray(t *testing.T) {
	f := patchFaceFixture(t, map[string]any{
		"meta":         map[string]any{"id": "note-1", "dir": "d", "updatedAtMs": 1900},
		"manifest":     noteSavePayload("note-1", "d", 1900)["manifest"],
		"version":      1900,
		"editsApplied": 2,
		"replacements": 3,
	})

	result := execute(t, f.input(map[string]any{
		"action": "patch_face",
		"dir":    "d",
		"faceId": "text",
		"edits": []any{
			map[string]any{"old": "旧1", "new": "新1"},
			map[string]any{"oldString": "旧2", "newString": "新2", "replaceAll": true},
		},
	}))
	requireSuccess(t, result)
	params := f.callList()[0].Params
	edits, ok := params["edits"].([]any)
	if !ok || len(edits) != 2 {
		t.Fatalf("edits param = %#v", params)
	}
	if _, exists := params["oldString"]; exists {
		t.Fatalf("classic params must not be sent with edits: %#v", params)
	}
	first := edits[0].(map[string]any)
	if first["oldString"] != "旧1" || first["newString"] != "新1" {
		t.Fatalf("first edit = %#v", first)
	}
	if _, exists := first["replaceAll"]; exists {
		t.Fatalf("replaceAll must be omitted when false: %#v", first)
	}
	second := edits[1].(map[string]any)
	if second["oldString"] != "旧2" || second["newString"] != "新2" || second["replaceAll"] != true {
		t.Fatalf("second edit = %#v", second)
	}
	if result.Metadata["editsApplied"] != 2 || result.Metadata["replacements"] != 3 {
		t.Fatalf("metadata = %#v", result.Metadata)
	}
	data, _ := result.Metadata["data"].(map[string]any)
	if data["editsApplied"] != 2 || data["replacements"] != 3 {
		t.Fatalf("data = %#v", data)
	}
	if !strings.Contains(result.Content, "应用 2 项") || !strings.Contains(result.Content, "替换 3 处") {
		t.Fatalf("content = %q", result.Content)
	}
}

// 引擎层：单个补丁对象同样被接受并规范化为单元素清单。
func TestExecutePatchFaceWithSingleEditObject(t *testing.T) {
	f := patchFaceFixture(t, noteSavePayload("note-1", "d", 1900))

	result := execute(t, f.input(map[string]any{
		"action": "patch_face",
		"dir":    "d",
		"faceId": "text",
		"edits":  map[string]any{"old": "旧", "new": ""},
	}))
	requireSuccess(t, result)
	edits, ok := f.callList()[0].Params["edits"].([]any)
	if !ok || len(edits) != 1 {
		t.Fatalf("edits param = %#v", f.callList()[0].Params)
	}
	edit := edits[0].(map[string]any)
	if edit["oldString"] != "旧" || edit["newString"] != "" {
		t.Fatalf("edit = %#v", edit)
	}
}

// 引擎层：edits 与经典参数混用、空数组与错误类型一律 INVALID_ARGUMENT，且不发 RPC。
func TestExecutePatchFaceEditsValidation(t *testing.T) {
	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{
			name: "与 oldString 混用",
			args: map[string]any{"oldString": "旧", "newString": "新", "edits": []any{map[string]any{"old": "a", "new": "b"}}},
			want: "cannot be combined",
		},
		{
			name: "与 replaceAll 混用",
			args: map[string]any{"replaceAll": true, "edits": []any{map[string]any{"old": "a", "new": "b"}}},
			want: "cannot be combined",
		},
		{
			name: "空数组",
			args: map[string]any{"edits": []any{}},
			want: "must not be an empty array",
		},
		{
			name: "错误类型",
			args: map[string]any{"edits": "文本"},
			want: "JSON object or a non-empty array",
		},
		{
			name: "条目非对象",
			args: map[string]any{"edits": []any{"文本"}},
			want: "must be an object",
		},
		{
			name: "未知键",
			args: map[string]any{"edits": []any{map[string]any{"old": "a", "new": "b", "mode": "x"}}},
			want: "unknown field",
		},
		{
			name: "缺少 old",
			args: map[string]any{"edits": []any{map[string]any{"new": "b"}}},
			want: "requires \"oldString\"",
		},
		{
			name: "缺少 new",
			args: map[string]any{"edits": []any{map[string]any{"old": "a"}}},
			want: "requires \"newString\"",
		},
		{
			name: "old 与 oldString 并存",
			args: map[string]any{"edits": []any{map[string]any{"old": "a", "oldString": "a", "new": "b"}}},
			want: "cannot specify both",
		},
		{
			name: "new 与 newString 并存",
			args: map[string]any{"edits": map[string]any{"old": "a", "new": "b", "newString": "b"}},
			want: "cannot specify both",
		},
		{
			name: "old 为空串",
			args: map[string]any{"edits": map[string]any{"old": "", "new": "b"}},
			want: "must not be empty",
		},
		{
			name: "replaceAll 类型错误",
			args: map[string]any{"edits": map[string]any{"old": "a", "new": "b", "replaceAll": "yes"}},
			want: "must be a boolean",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := patchFaceFixture(t, noteSavePayload("note-1", "d", 1900))
			args := map[string]any{"action": "patch_face", "dir": "d", "faceId": "text"}
			for key, value := range tc.args {
				args[key] = value
			}
			result := execute(t, f.input(args))
			if result.Status != StatusFailed {
				t.Fatalf("status = %s, want failed (content = %s)", result.Status, result.Content)
			}
			if !strings.Contains(result.Content, tc.want) {
				t.Fatalf("content = %q, want fragment %q", result.Content, tc.want)
			}
			if result.Metadata["code"] != CodeInvalidArgument {
				t.Fatalf("code = %#v, want %s", result.Metadata["code"], CodeInvalidArgument)
			}
			if calls := f.callList(); len(calls) != 0 {
				t.Fatalf("validation must fail before any RPC: %#v", calls)
			}
		})
	}
}

// 引擎层：只提供 edits 时不应再要求 oldString / newString 必填。
func TestPatchFaceEditsSatisfiesRequiredArguments(t *testing.T) {
	if err := validateArguments(ExecutionInput{Arguments: map[string]any{
		"action": "patch_face", "faceId": "text", "edits": []any{map[string]any{"old": "a", "new": "b"}},
	}}, ActionPatchFace); err != nil {
		t.Fatalf("edits must satisfy required arguments: %v", err)
	}
	err := validateArguments(ExecutionInput{Arguments: map[string]any{
		"action": "patch_face", "faceId": "text",
	}}, ActionPatchFace)
	if err == nil || !strings.Contains(err.Error(), "oldString") {
		t.Fatalf("missing classic args must still be rejected: %v", err)
	}
}

// 引擎层：后端回报缺失时回落为本地下界，既有字段保持不变。
func TestExecutePatchFaceEditsCounterFallback(t *testing.T) {
	f := patchFaceFixture(t, noteSavePayload("note-1", "d", 1900))

	result := execute(t, f.input(map[string]any{
		"action": "patch_face",
		"dir":    "d",
		"faceId": "text",
		"edits": []any{
			map[string]any{"old": "a", "new": "b"},
			map[string]any{"old": "c", "new": "d"},
		},
	}))
	requireSuccess(t, result)
	if result.Metadata["editsApplied"] != 2 || result.Metadata["replacements"] != 2 {
		t.Fatalf("metadata = %#v", result.Metadata)
	}
	data, _ := result.Metadata["data"].(map[string]any)
	for _, key := range []string{"noteId", "dir", "faceId", "version"} {
		if _, exists := data[key]; !exists {
			t.Fatalf("data missing %q: %#v", key, data)
		}
	}
}

// 引擎层：经典单条替换路径完全不变（仍发 oldString / newString）。
func TestExecutePatchFaceClassicPathUnchanged(t *testing.T) {
	f := patchFaceFixture(t, noteSavePayload("note-1", "d", 1900))

	result := execute(t, f.input(map[string]any{
		"action":    "patch_face",
		"dir":       "d",
		"faceId":    "text",
		"oldString": "旧",
		"newString": "新",
	}))
	requireSuccess(t, result)
	params := f.callList()[0].Params
	if params["oldString"] != "旧" || params["newString"] != "新" {
		t.Fatalf("params = %#v", params)
	}
	if _, exists := params["edits"]; exists {
		t.Fatalf("classic path must not send edits: %#v", params)
	}
	if result.Metadata["editsApplied"] != 1 || result.Metadata["replacements"] != 1 {
		t.Fatalf("metadata = %#v", result.Metadata)
	}
	if !strings.Contains(result.Content, "替换方式：唯一匹配") {
		t.Fatalf("classic render changed: %q", result.Content)
	}
}
