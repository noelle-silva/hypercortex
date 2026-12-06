package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hyp-cli/internal/hypcore"
)

// patchFacePayload 是改字测试的固定后端响应：只带版本，批量执行事实缺失时
// 由 CLI 按本地已知项数回落（专门的 fallback 用例覆盖该路径）。
func patchFacePayload() map[string]any {
	return map[string]any{
		"meta":     map[string]any{"id": "n1", "title": "标题", "dir": "Notes/2026-12/n1", "createdAtMs": 1000, "updatedAtMs": 2000},
		"manifest": faceSavePayload(2000)["manifest"],
		"version":  2000,
	}
}

// newPatchFaceCLI 装配一个只响应 patchFace 的 mock 服务与便携配置目录。
func newPatchFaceCLI(t *testing.T) (*mockServer, string) {
	t.Helper()
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.patchFace": {patchFacePayload(), patchFacePayload(), patchFacePayload(), patchFacePayload(), patchFacePayload(), patchFacePayload(), patchFacePayload()},
	})
	dataDir := setupPortableData(t, m.srv.URL)
	return m, dataDir
}

// patchCallEdits 取出最近一次 patchFace 调用的 edits 参数。
func patchCallEdits(t *testing.T, m *mockServer) []any {
	t.Helper()
	edits, ok := m.lastCall().Params["edits"].([]any)
	if !ok {
		t.Fatalf("edits param missing or wrong type: %#v", m.lastCall().Params)
	}
	return edits
}

// --edits 单个对象：old / new 别名规范化后发往后端。
func TestNotePatchFaceEditsSingleObject(t *testing.T) {
	m, dataDir := newPatchFaceCLI(t)

	code, out, errOut := runCLI(append(baseCLIArgs(dataDir), "note", "patch-face", "--dir", "Notes/2026-12/n1", "--face-id", "text",
		"--edits", `{"old":"旧片段","new":"新片段","replaceAll":true}`), "")
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	edits := patchCallEdits(t, m)
	if len(edits) != 1 {
		t.Fatalf("edits = %#v", edits)
	}
	edit := edits[0].(map[string]any)
	if edit["oldString"] != "旧片段" || edit["newString"] != "新片段" || edit["replaceAll"] != true {
		t.Fatalf("normalized edit = %#v", edit)
	}
	if _, exists := edit["old"]; exists {
		t.Fatalf("short alias must not be forwarded: %#v", edit)
	}
	if !strings.Contains(out, "应用 1 项") || !strings.Contains(out, "替换 1 处") {
		t.Fatalf("summary missing from text output: %q", out)
	}
}

// --edits 数组：oldString / newString 长名与 replaceAll 原样透传，--json 暴露执行事实。
func TestNotePatchFaceEditsArrayJSON(t *testing.T) {
	m, dataDir := newPatchFaceCLI(t)

	code, out, errOut := runCLI(append(baseCLIArgs(dataDir), "note", "patch-face", "--dir", "Notes/2026-12/n1", "--face-id", "text",
		"--json", "--edits", `[{"oldString":"旧1","newString":"新1"},{"oldString":"旧2","newString":"新2","replaceAll":true}]`), "")
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	edits := patchCallEdits(t, m)
	if len(edits) != 2 {
		t.Fatalf("edits = %#v", edits)
	}
	second := edits[1].(map[string]any)
	if second["oldString"] != "旧2" || second["newString"] != "新2" || second["replaceAll"] != true {
		t.Fatalf("second edit = %#v", second)
	}
	parsed := decodeJSONOutput(t, out)
	data, _ := parsed["data"].(map[string]any)
	if data["editsApplied"] != float64(2) || data["replacements"] != float64(2) {
		t.Fatalf("data = %#v", data)
	}
	for _, key := range []string{"noteId", "dir", "faceId", "version"} {
		if _, exists := data[key]; !exists {
			t.Fatalf("data missing %q: %#v", key, data)
		}
	}
}

// --edits-file -：从 stdin 读取多行数组，空 new 表示删除。
func TestNotePatchFaceEditsFileFromStdin(t *testing.T) {
	m, dataDir := newPatchFaceCLI(t)
	stdin := "[\n  {\"old\": \"第一段\", \"new\": \"\"},\n  {\"old\": \"第二段\", \"new\": \"替换文本\"}\n]\n"

	code, out, errOut := runCLI(append(baseCLIArgs(dataDir), "note", "patch-face", "--dir", "Notes/2026-12/n1", "--face-id", "text",
		"--edits-file", "-"), stdin)
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	edits := patchCallEdits(t, m)
	if len(edits) != 2 {
		t.Fatalf("edits = %#v", edits)
	}
	first := edits[0].(map[string]any)
	if first["oldString"] != "第一段" || first["newString"] != "" {
		t.Fatalf("first edit = %#v", first)
	}
	if _, exists := first["replaceAll"]; exists {
		t.Fatalf("replaceAll must be omitted when false: %#v", first)
	}
}

// --edits-file - 单个对象：也允许从 stdin 读取单个补丁对象。
func TestNotePatchFaceEditsFileSingleObjectFromStdin(t *testing.T) {
	m, dataDir := newPatchFaceCLI(t)

	code, out, errOut := runCLI(append(baseCLIArgs(dataDir), "note", "patch-face", "--dir", "Notes/2026-12/n1", "--face-id", "text",
		"--edits-file", "-"), `{"old":"旧","new":"新"}`)
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	edit := patchCallEdits(t, m)[0].(map[string]any)
	if edit["oldString"] != "旧" || edit["newString"] != "新" {
		t.Fatalf("edit = %#v", edit)
	}
}

// --edits-file <path>：从文件读取批量补丁。
func TestNotePatchFaceEditsFileFromPath(t *testing.T) {
	m, dataDir := newPatchFaceCLI(t)
	path := filepath.Join(t.TempDir(), "edits.json")
	if err := os.WriteFile(path, []byte(`[{"old":"甲","new":"乙"}]`), 0o600); err != nil {
		t.Fatal(err)
	}

	code, out, errOut := runCLI(append(baseCLIArgs(dataDir), "note", "patch-face", "--dir", "Notes/2026-12/n1", "--face-id", "text",
		"--edits-file", path), "")
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	edit := patchCallEdits(t, m)[0].(map[string]any)
	if edit["oldString"] != "甲" || edit["newString"] != "乙" {
		t.Fatalf("edit = %#v", edit)
	}
}

// --edits-file - 容忍 UTF-8 BOM（Windows PowerShell 重定向常见）。
func TestNotePatchFaceEditsFileToleratesBOM(t *testing.T) {
	m, dataDir := newPatchFaceCLI(t)

	code, out, errOut := runCLI(append(baseCLIArgs(dataDir), "note", "patch-face", "--dir", "Notes/2026-12/n1", "--face-id", "text",
		"--edits-file", "-"), "\ufeff[{\"old\":\"甲\",\"new\":\"乙\"}]")
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	if edit := patchCallEdits(t, m)[0].(map[string]any); edit["oldString"] != "甲" {
		t.Fatalf("edit = %#v", edit)
	}
}

// 校验失败：全部在发请求前快速失败，退出码 2，且不产生任何 RPC 调用。
func TestNotePatchFaceEditsValidationFailsBeforeRPC(t *testing.T) {
	cases := []struct {
		name string
		args []string
		code string
		want string
	}{
		{
			name: "非法 JSON",
			args: []string{"--edits", `{"old":`},
			code: hypcore.CodeInvalidJSON,
			want: "INVALID_JSON",
		},
		{
			name: "空数组",
			args: []string{"--edits", `[]`},
			code: hypcore.CodeInvalidArgument,
			want: "must not be an empty array",
		},
		{
			name: "顶层为字符串",
			args: []string{"--edits", `"文本"`},
			code: hypcore.CodeInvalidArgument,
			want: "JSON object or a non-empty array",
		},
		{
			name: "顶层为 null",
			args: []string{"--edits", `null`},
			code: hypcore.CodeInvalidArgument,
			want: "JSON object or a non-empty array",
		},
		{
			name: "未知键",
			args: []string{"--edits", `[{"old":"a","new":"b","mode":"x"}]`},
			code: hypcore.CodeInvalidArgument,
			want: "unknown field",
		},
		{
			name: "缺少 old",
			args: []string{"--edits", `[{"new":"b"}]`},
			code: hypcore.CodeInvalidArgument,
			want: "requires \"oldString\"",
		},
		{
			name: "缺少 new",
			args: []string{"--edits", `[{"old":"a"}]`},
			code: hypcore.CodeInvalidArgument,
			want: "requires \"newString\"",
		},
		{
			name: "old 与 oldString 并存",
			args: []string{"--edits", `[{"old":"a","oldString":"a","new":"b"}]`},
			code: hypcore.CodeInvalidArgument,
			want: "cannot specify both",
		},
		{
			name: "new 与 newString 并存",
			args: []string{"--edits", `{"old":"a","new":"b","newString":"b"}`},
			code: hypcore.CodeInvalidArgument,
			want: "cannot specify both",
		},
		{
			name: "old 为空串",
			args: []string{"--edits", `{"old":"","new":"b"}`},
			code: hypcore.CodeInvalidArgument,
			want: "must not be empty",
		},
		{
			name: "replaceAll 类型错误",
			args: []string{"--edits", `{"old":"a","new":"b","replaceAll":"yes"}`},
			code: hypcore.CodeInvalidArgument,
			want: "must be a boolean",
		},
		{
			name: "edits 与 old 混用",
			args: []string{"--edits", `{"old":"a","new":"b"}`, "--old", "a"},
			code: hypcore.CodeInvalidArgument,
			want: "cannot combine",
		},
		{
			name: "edits 与 replace-all 混用",
			args: []string{"--edits", `{"old":"a","new":"b"}`, "--replace-all"},
			code: hypcore.CodeInvalidArgument,
			want: "cannot combine",
		},
		{
			name: "edits 与 edits-file 混用",
			args: []string{"--edits", `{"old":"a","new":"b"}`, "--edits-file", "-"},
			code: hypcore.CodeInvalidArgument,
			want: "cannot specify both --edits and --edits-file",
		},
		{
			name: "空 stdin",
			args: []string{"--edits-file", "-"},
			code: hypcore.CodeInvalidArgument,
			want: "内容为空",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, dataDir := newPatchFaceCLI(t)
			args := append(baseCLIArgs(dataDir), "note", "patch-face", "--dir", "Notes/2026-12/n1", "--face-id", "text")
			args = append(args, tc.args...)
			code, out, errOut := runCLI(args, "")
			if code != ExitUsage {
				t.Fatalf("code = %d, want %d (out=%q err=%q)", code, ExitUsage, out, errOut)
			}
			if !strings.Contains(errOut, "code="+tc.code) {
				t.Fatalf("err = %q, want code %s", errOut, tc.code)
			}
			if !strings.Contains(errOut, tc.want) {
				t.Fatalf("err = %q, want fragment %q", errOut, tc.want)
			}
			if len(m.calls) != 0 {
				t.Fatalf("validation must fail before any RPC, calls=%#v", m.calls)
			}
		})
	}
}

// 经典单条参数保持不变：仍走 oldString / newString / replaceAll 通道。
func TestNotePatchFaceClassicParamsUnchanged(t *testing.T) {
	m, dataDir := newPatchFaceCLI(t)

	code, _, errOut := runCLI(append(baseCLIArgs(dataDir), "note", "patch-face", "--dir", "Notes/2026-12/n1", "--face-id", "text",
		"--old", "旧", "--new", "新", "--replace-all"), "")
	if code != 0 {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	params := m.lastCall().Params
	if _, exists := params["edits"]; exists {
		t.Fatalf("classic call must not send edits: %#v", params)
	}
	if params["oldString"] != "旧" || params["newString"] != "新" || params["replaceAll"] != true {
		t.Fatalf("params = %#v", params)
	}
}

// hyp exec patch_face 同样支持 edits（短别名与长名均可）。
func TestExecPatchFaceWithEdits(t *testing.T) {
	cases := []struct {
		name  string
		json  string
		count float64
	}{
		{name: "短别名", json: `{"faceId":"text","dir":"Notes/2026-12/n1","edits":[{"old":"旧1","new":"新1"},{"old":"旧2","new":"新2"}]}`, count: 2},
		{name: "长名", json: `{"faceId":"text","dir":"Notes/2026-12/n1","edits":[{"oldString":"旧1","newString":"新1","replaceAll":true}]}`, count: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, dataDir := newPatchFaceCLI(t)
			code, out, errOut := runCLI(append(baseCLIArgs(dataDir), "exec", "patch_face", "--input", tc.json, "--json"), "")
			if code != 0 {
				t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
			}
			edits := patchCallEdits(t, m)
			if len(edits) == 0 {
				t.Fatal("edits must be forwarded")
			}
			first := edits[0].(map[string]any)
			if first["oldString"] != "旧1" || first["newString"] != "新1" {
				t.Fatalf("first edit = %#v", first)
			}
			parsed := decodeJSONOutput(t, out)
			data, _ := parsed["data"].(map[string]any)
			if data["editsApplied"] != tc.count {
				t.Fatalf("data = %#v, want editsApplied=%v", data, tc.count)
			}
		})
	}
}

// hyp exec patch_face：edits 与经典参数混用必须在本地快速失败（退出码 2）。
func TestExecPatchFaceRejectsMixedEditsAndOldString(t *testing.T) {
	m, dataDir := newPatchFaceCLI(t)
	code, out, errOut := runCLI(append(baseCLIArgs(dataDir), "exec", "patch_face", "--input",
		`{"faceId":"text","dir":"Notes/2026-12/n1","oldString":"旧","newString":"新","edits":[{"old":"a","new":"b"}]}`), "")
	if code != ExitUsage {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	if !strings.Contains(errOut, "cannot be combined") {
		t.Fatalf("err = %q", errOut)
	}
	if len(m.calls) != 0 {
		t.Fatalf("validation must fail before any RPC: %#v", m.calls)
	}
}

// hyp note patch-face --help 必须列出批量补丁参数与 stdin 示例。
func TestNotePatchFaceHelpMentionsEdits(t *testing.T) {
	code, out, errOut := runCLI([]string{"note", "patch-face", "--help"}, "")
	if code != 0 || errOut != "" {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	for _, fragment := range []string{"--edits", "--edits-file", "--edits-file -", "PowerShell"} {
		if !strings.Contains(out, fragment) {
			t.Fatalf("help missing %q: %q", fragment, out)
		}
	}
}

// hyp exec patch_face --help 的参数清单必须包含 edits 且说明其类型。
func TestExecPatchFaceHelpMentionsEdits(t *testing.T) {
	code, out, errOut := runCLI([]string{"exec", "patch_face", "--help"}, "")
	if code != 0 || errOut != "" {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	if !strings.Contains(out, "edits") || !strings.Contains(out, "object | object[]") {
		t.Fatalf("exec help missing edits schema: %q", out)
	}
}

// 后端回报的 editsApplied / replacements 原样透出到结构化输出与渲染摘要。
func TestNotePatchFaceEditsSurfacesBackendCounters(t *testing.T) {
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.patchFace": {map[string]any{
			"meta":         map[string]any{"id": "n1", "dir": "d", "updatedAtMs": 2000},
			"manifest":     faceSavePayload(2000)["manifest"],
			"version":      2000,
			"editsApplied": 2,
			"replacements": 5,
		}},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, errOut := runCLI(append(baseCLIArgs(dataDir), "note", "patch-face", "--dir", "d", "--face-id", "text",
		"--edits", `[{"old":"a","new":"b"},{"old":"c","new":"d","replaceAll":true}]`), "")
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	if !strings.Contains(out, "应用 2 项") || !strings.Contains(out, "替换 5 处") {
		t.Fatalf("backend counters not rendered: %q", out)
	}
	if !strings.Contains(out, "editsApplied=2") || !strings.Contains(out, "replacements=5") {
		t.Fatalf("backend counters missing from facts: %q", out)
	}
}

// 后端未回报 editsApplied / replacements 时（旧后端）回落为本地可确定的下界，且不破坏既有字段。
func TestNotePatchFaceEditsFallbackWhenBackendOmitsCounters(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{
			"meta":     map[string]any{"id": "n1", "dir": "d", "updatedAtMs": 2000},
			"manifest": faceSavePayload(2000)["manifest"],
			"version":  2000,
		}})
	}))
	t.Cleanup(server.Close)
	dataDir := setupPortableData(t, server.URL)

	code, out, errOut := runCLI(append(baseCLIArgs(dataDir), "note", "patch-face", "--dir", "d", "--face-id", "text",
		"--json", "--edits", `[{"old":"a","new":"b"},{"old":"c","new":"d"}]`), "")
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	parsed := decodeJSONOutput(t, out)
	data, _ := parsed["data"].(map[string]any)
	if data["editsApplied"] != float64(2) || data["replacements"] != float64(2) {
		t.Fatalf("fallback data = %#v", data)
	}
	if data["noteId"] != "n1" || data["dir"] != "d" || data["faceId"] != "text" || data["version"] != float64(2000) {
		t.Fatalf("existing fields broken: %#v", data)
	}
}
