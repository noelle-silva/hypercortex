package cli

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"hyp-cli/internal/hypcore"
)

// faceSavePayload 构造一个含 text / html 两面的保存结果：供面与版本相关用例共用。
func faceSavePayload(version float64) map[string]any {
	return map[string]any{
		"meta": map[string]any{"id": "n1", "title": "标题", "dir": "Notes/2026-12/n1", "createdAtMs": 1000, "updatedAtMs": version},
		"manifest": map[string]any{
			"schemaVersion": 2, "id": "n1", "title": "标题", "createdAtMs": 1000, "updatedAtMs": version,
			"faceOrder": []any{"text", "html"},
			"faces": map[string]any{
				"text": map[string]any{"id": "text", "kind": "markdown", "title": "文本", "file": "text.md"},
				"html": map[string]any{"id": "html", "kind": "html", "title": "网页", "file": "html-view.html", "settings": map[string]any{"displayMode": "natural"}},
			},
		},
		"version": version,
	}
}

func decodeCLIOutput(t *testing.T, raw string) hypcore.ExecutionOutput {
	t.Helper()
	var parsed hypcore.ExecutionOutput
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatalf("decode json output: %v (raw=%q)", err, raw)
	}
	return parsed
}

// decodeCLIData 从 --json 输出中取出结构化数据对象：优先顶层 data，
// 不存在时回退 metadata.data（兼容 data 提升到顶层之前的输出布局）。
func decodeCLIData(t *testing.T, raw string) map[string]any {
	t.Helper()
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatalf("decode json output: %v (raw=%q)", err, raw)
	}
	if data, ok := parsed["data"].(map[string]any); ok {
		return data
	}
	metadata, _ := parsed["metadata"].(map[string]any)
	if data, ok := metadata["data"].(map[string]any); ok {
		return data
	}
	t.Fatalf("json output has neither top-level data nor metadata.data: %q", raw)
	return nil
}

func runBaseCLI(t *testing.T, m *mockServer, dataDir string, args ...string) (int, string, string) {
	t.Helper()
	full := append([]string{"--data-dir", dataDir, "-r", "notes"}, args...)
	return runCLI(full, "")
}

// 反馈 #32：预算连头部都装不下时必须明确失败（OUTPUT_BUDGET_TOO_SMALL），绝不返回 <= offset 的 nextOffset。
func TestNoteReadBudgetTooSmallFailsInsteadOfLooping(t *testing.T) {
	save := faceSavePayload(2000)
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.loadManifest": {save["manifest"]},
		"hypercortex.notes.loadFace": {
			map[string]any{"id": "text", "noteId": "n1", "face": map[string]any{"id": "text", "kind": "markdown", "title": "文本"}, "content": "第一行", "exists": true},
			map[string]any{"id": "html", "noteId": "n1", "face": map[string]any{"id": "html", "kind": "html", "title": "网页"}, "content": "", "exists": false},
		},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, _, errOut := runBaseCLI(t, m, dataDir, "note", "read", "--dir", "Notes/2026-12/n1", "--max-output-chars", "20")
	if code == 0 {
		t.Fatalf("expected failure exit 1, got %d: %s", code, errOut)
	}
	if !strings.Contains(errOut, "code=OUTPUT_BUDGET_TOO_SMALL") || !strings.Contains(errOut, "--max-output-chars") {
		t.Fatalf("failure must name the budget problem: %q", errOut)
	}
	for _, line := range strings.Split(errOut, "\n") {
		if strings.Contains(line, "nextOffset=") {
			t.Fatalf("failure must not suggest a nextOffset: %q", errOut)
		}
	}
}

func TestNoteReadBudgetErrorSuggestsMinimumBudget(t *testing.T) {
	save := faceSavePayload(2000)
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.loadManifest": {save["manifest"]},
		"hypercortex.notes.loadFace": {
			map[string]any{"id": "text", "noteId": "n1", "face": map[string]any{"id": "text", "kind": "markdown", "title": "文本"}, "content": "第一行", "exists": true},
			map[string]any{"id": "html", "noteId": "n1", "face": map[string]any{"id": "html", "kind": "html", "title": "网页"}, "content": "", "exists": false},
		},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, _ := runBaseCLI(t, m, dataDir, "note", "read", "--dir", "Notes/2026-12/n1", "--max-output-chars", "20", "--json")
	if code == 0 {
		t.Fatalf("expected failure, got code %d", code)
	}
	parsed := decodeCLIOutput(t, out)
	suggested, ok := parsed.Metadata["suggestedMinOutputChars"].(float64)
	if !ok || suggested < 21 {
		t.Fatalf("metadata must carry suggestedMinOutputChars > 20: %#v", parsed.Metadata)
	}
	if parsed.Metadata["code"] != "OUTPUT_BUDGET_TOO_SMALL" {
		t.Fatalf("metadata = %#v", parsed.Metadata)
	}
}

// 反馈 #3：nextOffset 必须严格大于 offset，且 metadata 始终带 totalLines 与结构化 faces。
func TestNoteReadMetadataCarriesTotalLinesAndFaces(t *testing.T) {
	save := faceSavePayload(2000)
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.loadManifest": {save["manifest"]},
		"hypercortex.notes.loadFace": {
			map[string]any{"id": "text", "noteId": "n1", "face": map[string]any{"id": "text", "kind": "markdown", "title": "文本"}, "content": "甲\n乙\n丙", "exists": true},
			map[string]any{"id": "html", "noteId": "n1", "face": map[string]any{"id": "html", "kind": "html", "title": "网页"}, "content": "<p>x</p>", "exists": true},
		},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, _ := runBaseCLI(t, m, dataDir, "note", "read", "--dir", "Notes/2026-12/n1", "--offset", "2", "--limit", "2", "--json")
	if code != 0 {
		t.Fatalf("code=%d out=%q", code, out)
	}
	parsed := decodeCLIOutput(t, out)
	if parsed.Metadata["totalLines"] != float64(4) {
		t.Fatalf("totalLines = %#v", parsed.Metadata["totalLines"])
	}
	faces, ok := parsed.Metadata["faces"].([]any)
	if !ok || len(faces) != 2 {
		t.Fatalf("faces = %#v", parsed.Metadata["faces"])
	}
	first := faces[0].(map[string]any)
	for _, key := range []string{"faceId", "kind", "title", "empty", "settings", "startLine", "endLine"} {
		if _, ok := first[key]; !ok {
			t.Fatalf("face entry missing %q: %#v", key, first)
		}
	}
	offset := parsed.Metadata["offset"].(float64)
	next, ok := parsed.Metadata["nextOffset"].(float64)
	if !ok || next <= offset {
		t.Fatalf("nextOffset must be > offset: offset=%v next=%v", offset, parsed.Metadata["nextOffset"])
	}
	data := decodeCLIData(t, out)
	if data["totalLines"] != float64(4) || data["returnedLines"] != float64(2) {
		t.Fatalf("data = %#v", data)
	}
	if !strings.Contains(data["rawContent"].(string), "乙\n丙") {
		t.Fatalf("rawContent = %q", data["rawContent"])
	}
}

// 反馈 #12：空面显式渲染「（空）」，面标题数与 faceCount 一致。
func TestNoteReadRendersEmptyFaceExplicitly(t *testing.T) {
	save := faceSavePayload(2000)
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.loadManifest": {save["manifest"]},
		"hypercortex.notes.loadFace": {
			map[string]any{"id": "text", "noteId": "n1", "face": map[string]any{"id": "text", "kind": "markdown", "title": "文本"}, "content": "有内容", "exists": true},
			map[string]any{"id": "html", "noteId": "n1", "face": map[string]any{"id": "html", "kind": "html", "title": "网页"}, "content": "", "exists": false},
		},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, _ := runBaseCLI(t, m, dataDir, "note", "read", "--dir", "Notes/2026-12/n1")
	if code != 0 {
		t.Fatalf("code=%d out=%q", code, out)
	}
	if !strings.Contains(out, "面 1/2") || !strings.Contains(out, "面 2/2") {
		t.Fatalf("both face headers must be rendered: %q", out)
	}
	if !strings.Contains(out, "### 面 2/2：网页（kind=html，faceId=html）\n（空）") {
		t.Fatalf("empty face must render （空）: %q", out)
	}
	if !strings.Contains(out, "faces=2") {
		t.Fatalf("faces count must stay 2: %q", out)
	}
}

// 反馈 #3：blankOnly —— 窗口内全是空白行时明确标注。
func TestNoteReadMarksBlankOnlyWindow(t *testing.T) {
	save := faceSavePayload(2000)
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.loadManifest": {save["manifest"]},
		"hypercortex.notes.loadFace": {
			map[string]any{"id": "text", "noteId": "n1", "face": map[string]any{"id": "text", "kind": "markdown", "title": "文本"}, "content": "\n\n正文", "exists": true},
			map[string]any{"id": "html", "noteId": "n1", "face": map[string]any{"id": "html", "kind": "html", "title": "网页"}, "content": "", "exists": false},
		},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, _ := runBaseCLI(t, m, dataDir, "note", "read", "--dir", "Notes/2026-12/n1", "--offset", "1", "--limit", "1", "--json")
	if code != 0 {
		t.Fatalf("code=%d out=%q", code, out)
	}
	parsed := decodeCLIOutput(t, out)
	if parsed.Metadata["blankOnly"] != true {
		t.Fatalf("blankOnly = %#v", parsed.Metadata["blankOnly"])
	}
}

// 反馈 #36：--raw 只输出纯净正文行，且可与其他命令的管道拼接。
func TestNoteReadRawOutputsPureBody(t *testing.T) {
	save := faceSavePayload(2000)
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.loadManifest": {save["manifest"]},
		"hypercortex.notes.loadFace": {
			map[string]any{"id": "text", "noteId": "n1", "face": map[string]any{"id": "text", "kind": "markdown", "title": "文本"}, "content": "甲行\n乙行", "exists": true},
			map[string]any{"id": "html", "noteId": "n1", "face": map[string]any{"id": "html", "kind": "html", "title": "网页"}, "content": "", "exists": false},
		},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, _ := runBaseCLI(t, m, dataDir, "note", "read", "--dir", "Notes/2026-12/n1", "--raw")
	if code != 0 {
		t.Fatalf("code=%d out=%q", code, out)
	}
	if strings.TrimSpace(out) != "甲行\n乙行" {
		t.Fatalf("raw output must be pure body lines: %q", out)
	}
	if strings.Contains(out, "[hyp]") || strings.Contains(out, "### 面") {
		t.Fatalf("raw output must not carry decorations: %q", out)
	}
}

// 反馈 #3：search_notes / list_face_kinds / list_versions / note_relations 的 metadata.data 结构化。
func TestSearchNotesValidatesPagingAndCarriesData(t *testing.T) {
	m := newMockServer(t, map[string][]any{
		"hypercortex.search.query": {map[string]any{
			"kinds":            []any{map[string]any{"kind": "markdown", "label": "文本"}},
			"appliedFaceKinds": []any{},
			"total":            1,
			"items":            []any{map[string]any{"noteId": "n1", "title": "标题", "dir": "Notes/2026-12/n1", "updatedAtMs": 2000}},
		}},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	// limit <= 0 快速失败。
	for _, flag := range []string{"--limit"} {
		code, _, errOut := runBaseCLI(t, m, dataDir, "note", "search", flag, "0")
		if code == 0 || !strings.Contains(errOut, "code=INVALID_ARGUMENT") || !strings.Contains(errOut, "limit") {
			t.Fatalf("limit 0 must fail with INVALID_ARGUMENT: code=%d err=%q", code, errOut)
		}
	}
	// offset < 0 快速失败。
	code, _, errOut := runBaseCLI(t, m, dataDir, "note", "search", "--offset", "-1")
	if code == 0 || !strings.Contains(errOut, "code=INVALID_ARGUMENT") {
		t.Fatalf("offset -1 must fail: code=%d err=%q", code, errOut)
	}
	if len(m.calls) != 0 {
		t.Fatalf("validation must fail before RPC, calls=%#v", m.calls)
	}

	code, out, _ := runBaseCLI(t, m, dataDir, "note", "search", "-q", "标题", "--limit", "2", "--offset", "0", "--json")
	if code != 0 {
		t.Fatalf("code=%d out=%q", code, out)
	}
	parsed := decodeCLIOutput(t, out)
	if parsed.Metadata["limit"] != float64(2) || parsed.Metadata["offset"] != float64(0) {
		t.Fatalf("metadata must echo limit/offset: %#v", parsed.Metadata)
	}
	data := decodeCLIData(t, out)
	if _, ok := data["items"].([]any); !ok {
		t.Fatalf("data.items missing: %#v", data)
	}
	if _, ok := data["kinds"].([]any); !ok {
		t.Fatalf("data.kinds missing: %#v", data)
	}
}

func TestListFaceKindsCarriesStructuredData(t *testing.T) {
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.listFacePlugins": {[]any{map[string]any{"kind": "markdown", "label": "文本", "defaultFaceId": "text"}}},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, _ := runBaseCLI(t, m, dataDir, "face", "kinds", "--json")
	if code != 0 {
		t.Fatalf("code=%d out=%q", code, out)
	}
	data := decodeCLIData(t, out)
	kinds, ok := data["kinds"].([]any)
	if !ok || len(kinds) != 1 {
		t.Fatalf("data.kinds = %#v", data["kinds"])
	}
}

func TestNoteRelationsCarriesStructuredData(t *testing.T) {
	m := newMockServer(t, map[string][]any{
		"hypercortex.refs.queryRelations": {map[string]any{
			"nodes": []any{map[string]any{"noteId": "n1", "distance": 0}},
			"edges": []any{map[string]any{"fromNoteId": "n1", "toNoteId": "n2"}},
		}},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, _ := runBaseCLI(t, m, dataDir, "note", "relations", "--note-id", "n1", "--json")
	if code != 0 {
		t.Fatalf("code=%d out=%q", code, out)
	}
	data := decodeCLIData(t, out)
	if _, ok := data["nodes"].([]any); !ok {
		t.Fatalf("data.nodes = %#v", data["nodes"])
	}
	if _, ok := data["edges"].([]any); !ok {
		t.Fatalf("data.edges = %#v", data["edges"])
	}
}

// 反馈 #1：face list 只读；face settings --get 走只读接口，绝不 bump 版本。
func TestFaceListIsReadOnly(t *testing.T) {
	manifest := faceSavePayload(2000)["manifest"]
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.loadManifest": {manifest},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, _ := runBaseCLI(t, m, dataDir, "face", "list", "--dir", "Notes/2026-12/n1", "--json")
	if code != 0 {
		t.Fatalf("code=%d out=%q", code, out)
	}
	data := decodeCLIData(t, out)
	if data["noteId"] != "n1" {
		t.Fatalf("data = %#v", data)
	}
	faces, ok := data["faces"].([]any)
	if !ok || len(faces) != 2 {
		t.Fatalf("data.faces = %#v", data["faces"])
	}
	first := faces[0].(map[string]any)
	for _, key := range []string{"faceId", "kind", "title", "file", "settings"} {
		if _, ok := first[key]; !ok {
			t.Fatalf("face entry missing %q: %#v", key, first)
		}
	}
	for _, call := range m.calls {
		if call.Method != "hypercortex.notes.loadManifest" {
			t.Fatalf("face list must only read the manifest, calls=%#v", m.calls)
		}
	}
}

func TestFaceSettingsGetIsReadOnly(t *testing.T) {
	manifest := faceSavePayload(2000)["manifest"]
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.loadManifest": {manifest},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, _ := runBaseCLI(t, m, dataDir, "face", "settings", "--dir", "Notes/2026-12/n1", "--face-id", "html", "--get")
	if code != 0 {
		t.Fatalf("code=%d out=%q", code, out)
	}
	if !strings.Contains(out, "设置：displayMode=natural") || !strings.Contains(out, "faceId=html") {
		t.Fatalf("get output must show current settings: %q", out)
	}
	if len(m.calls) != 1 || m.calls[0].Method != "hypercortex.notes.loadManifest" {
		t.Fatalf("--get must not write: calls=%#v", m.calls)
	}

	missing := newMockServer(t, map[string][]any{"hypercortex.notes.loadManifest": {manifest}})
	missingDir := setupPortableData(t, missing.srv.URL)
	code, _, errOut := runBaseCLI(t, missing, missingDir, "face", "settings", "--dir", "Notes/2026-12/n1", "--face-id", "ghost", "--get")
	if code == 0 || !strings.Contains(errOut, "FACE_NOT_FOUND") {
		t.Fatalf("missing face => code=%d err=%q", code, errOut)
	}
}

// 反馈 #2：--settings-file 报错前缀正确；--settings 失败附 shell 引号提示；--settings-kv 免引号。
func TestFaceSettingsErrorMessagesAndKv(t *testing.T) {
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.saveFaceSettings": {faceSavePayload(2100)},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	// --settings-file 内容非法：前缀必须是 --settings-file。
	badFile := t.TempDir() + "/bad.json"
	if err := writeTestFile(badFile, "{not json"); err != nil {
		t.Fatalf("write bad json: %v", err)
	}
	code, _, errOut := runBaseCLI(t, m, dataDir, "face", "settings", "--dir", "Notes/2026-12/n1", "--face-id", "html", "--settings-file", badFile)
	if code == 0 || !strings.Contains(errOut, "--settings-file") || strings.Contains(errOut, "for --settings:") {
		t.Fatalf("--settings-file error must name --settings-file: code=%d err=%q", code, errOut)
	}

	// --settings 非法：附加 shell 引号排查提示。
	code, _, errOut = runBaseCLI(t, m, dataDir, "face", "settings", "--dir", "Notes/2026-12/n1", "--face-id", "html", "--settings", "{bad}")
	if code == 0 || !strings.Contains(errOut, "单引号") || !strings.Contains(errOut, "--settings-kv") {
		t.Fatalf("--settings error must carry shell hint: code=%d err=%q", code, errOut)
	}

	// --settings-kv 免引号：null 删除、true/false 与数字自动转换、字符串原样。
	code, _, errOut = runBaseCLI(t, m, dataDir, "face", "settings", "--dir", "Notes/2026-12/n1", "--face-id", "html",
		"--settings-kv", "displayMode=natural,fixedScale=0.8", "--settings-kv", "legacy=null,enabled=true")
	if code != 0 {
		t.Fatalf("settings-kv => code=%d err=%q", code, errOut)
	}
	settings := m.lastCall().Params["settings"].(map[string]any)
	if settings["displayMode"] != "natural" {
		t.Fatalf("displayMode = %#v", settings["displayMode"])
	}
	if settings["fixedScale"] != 0.8 {
		t.Fatalf("fixedScale = %#v", settings["fixedScale"])
	}
	if value, ok := settings["legacy"]; !ok || value != nil {
		t.Fatalf("legacy must be submitted as null: %#v", settings)
	}
	if settings["enabled"] != true {
		t.Fatalf("enabled = %#v", settings["enabled"])
	}

	// 无 --get 且无写入参数：快速失败。
	code, _, errOut = runBaseCLI(t, m, dataDir, "face", "settings", "--dir", "Notes/2026-12/n1", "--face-id", "html")
	if code == 0 || !strings.Contains(errOut, "--get") {
		t.Fatalf("missing settings must mention --get: code=%d err=%q", code, errOut)
	}
}

// 反馈 #7：face delete --mode permanent 必须显式确认，且失败时不发 RPC。
func TestFaceDeletePermanentRequiresConfirmation(t *testing.T) {
	// 删除后的响应清单只剩 text 面（后端已移除被删面）。
	payload := faceSavePayload(2200)
	payload["manifest"].(map[string]any)["faceOrder"] = []any{"text"}
	payload["manifest"].(map[string]any)["faces"] = map[string]any{"text": map[string]any{"id": "text", "kind": "markdown", "title": "文本", "file": "text.md"}}
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.deleteFace": {payload},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, _, errOut := runBaseCLI(t, m, dataDir, "face", "delete", "--dir", "Notes/2026-12/n1", "--face-id", "html", "--mode", "permanent")
	if code == 0 || !strings.Contains(errOut, "CONFIRMATION_REQUIRED") || !strings.Contains(errOut, "回收站") {
		t.Fatalf("permanent without confirmation must fail fast: code=%d err=%q", code, errOut)
	}
	if len(m.calls) != 0 {
		t.Fatalf("no RPC may be sent before confirmation, calls=%#v", m.calls)
	}

	code, out, errOut := runBaseCLI(t, m, dataDir, "face", "delete", "--dir", "Notes/2026-12/n1", "--face-id", "html", "--mode", "permanent", "--yes")
	if code != 0 {
		t.Fatalf("confirmed permanent => code=%d out=%q err=%q", code, out, errOut)
	}
	if !strings.Contains(out, "remainingFaces=1") || !strings.Contains(out, "永久删除") {
		t.Fatalf("delete output must report remaining faces: %q", out)
	}
	if !strings.Contains(out, "恢复") || !strings.Contains(out, "version list") {
		t.Fatalf("delete output must carry rescue hints: %q", out)
	}
}

func TestFaceDeleteWarnsWhenNoFacesRemain(t *testing.T) {
	payload := faceSavePayload(2200)
	payload["manifest"].(map[string]any)["faceOrder"] = []any{}
	payload["manifest"].(map[string]any)["faces"] = map[string]any{}
	m := newMockServer(t, map[string][]any{"hypercortex.notes.deleteFace": {payload}})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, errOut := runBaseCLI(t, m, dataDir, "face", "delete", "--dir", "Notes/2026-12/n1", "--face-id", "html")
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	if !strings.Contains(out, "已没有任何面") || !strings.Contains(out, "remainingFaces=0") {
		t.Fatalf("zero-face warning missing: %q", out)
	}
}

// 反馈 #5：publish 幂等去重。
func TestVersionPublishSkipsWhenUpToDate(t *testing.T) {
	m := newMockServer(t, nil)
	m.failures["hypercortex.notes.versions.publish"] = map[string]any{"message": "当前内容与最新发布版本一致，无需重复发布"}
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, errOut := runBaseCLI(t, m, dataDir, "version", "publish", "--dir", "Notes/2026-12/n1", "--commit-name", "初稿", "--json")
	if code != 0 {
		t.Fatalf("up-to-date publish must exit 0: code=%d out=%q err=%q", code, out, errOut)
	}
	parsed := decodeCLIOutput(t, out)
	if parsed.Status != hypcore.StatusSuccess || parsed.Metadata["skipped"] != true || parsed.Metadata["code"] != "ALREADY_UP_TO_DATE" {
		t.Fatalf("parsed = %#v", parsed)
	}
	if !strings.Contains(parsed.Content, "跳过重复发布") {
		t.Fatalf("content = %q", parsed.Content)
	}

	// 后端返回 ALREADY_UP_TO_DATE 错误码同样视为幂等跳过。
	codeErr := newMockServer(t, nil)
	codeErr.failures["hypercortex.notes.versions.publish"] = map[string]any{"message": "内容一致", "code": "ALREADY_UP_TO_DATE"}
	codeDir := setupPortableData(t, codeErr.srv.URL)
	code, out, errOut = runBaseCLI(t, codeErr, codeDir, "version", "publish", "--dir", "Notes/2026-12/n1", "--commit-name", "初稿")
	if code != 0 || !strings.Contains(out, "skipped=true") {
		t.Fatalf("backend code path => code=%d out=%q err=%q", code, out, errOut)
	}
}

// 反馈 #5：list_versions 的 --limit 与 noteId。
func TestVersionListLimitAndNoteId(t *testing.T) {
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.versions.list": {[]any{
			map[string]any{"versionId": "v3", "commitName": "三稿", "createdAtMs": 3000},
			map[string]any{"versionId": "v2", "commitName": "二稿", "createdAtMs": 2000},
			map[string]any{"versionId": "v1", "commitName": "初稿", "createdAtMs": 1000},
		}},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, _ := runBaseCLI(t, m, dataDir, "version", "list", "--dir", "Notes/2026-12/n1", "--limit", "2", "--json")
	if code != 0 {
		t.Fatalf("code=%d out=%q", code, out)
	}
	parsed := decodeCLIOutput(t, out)
	if parsed.Metadata["count"] != float64(2) || parsed.Metadata["total"] != float64(3) {
		t.Fatalf("metadata = %#v", parsed.Metadata)
	}
	data := decodeCLIData(t, out)
	versions := data["versions"].([]any)
	if len(versions) != 2 {
		t.Fatalf("data.versions = %#v", versions)
	}

	// 按 --note-id 寻址时 metadata 回显 noteId（经搜索索引解析目录）。
	byID := newMockServer(t, map[string][]any{
		"hypercortex.search.query": {map[string]any{
			"total": 1,
			"items": []any{map[string]any{"noteId": "n1", "title": "标题", "dir": "Notes/2026-12/n1"}},
		}},
		"hypercortex.notes.versions.list": {[]any{map[string]any{"versionId": "v1", "commitName": "初稿", "createdAtMs": 1000}}},
	})
	byIDDir := setupPortableData(t, byID.srv.URL)
	code, out, _ = runBaseCLI(t, byID, byIDDir, "version", "list", "--note-id", "n1", "--json")
	if code != 0 {
		t.Fatalf("by note-id => code=%d out=%q", code, out)
	}
	byIDParsed := decodeCLIOutput(t, out)
	if byIDParsed.Metadata["noteId"] != "n1" {
		t.Fatalf("metadata must echo noteId: %#v", byIDParsed.Metadata)
	}

	before := len(m.calls)
	code, _, errOut := runBaseCLI(t, m, dataDir, "version", "list", "--dir", "Notes/2026-12/n1", "--limit", "0")
	if code == 0 || !strings.Contains(errOut, "INVALID_ARGUMENT") {
		t.Fatalf("limit 0 => code=%d err=%q", code, errOut)
	}
	if len(m.calls) != before {
		t.Fatalf("invalid limit must fail before RPC, calls=%#v", m.calls)
	}
}

// 反馈 #5：version diff。
func TestVersionDiffRendersUnifiedDiff(t *testing.T) {
	manifest := map[string]any{
		"schemaVersion": 2, "id": "n1", "title": "标题", "faceOrder": []any{"text"},
		"faces": map[string]any{"text": map[string]any{"id": "text", "kind": "markdown", "title": "文本", "file": "text.md"}},
	}
	fromSnapshot := map[string]any{
		"versionId": "v1", "noteId": "n1", "packageDir": "Notes/2026-12/n1", "commitName": "初稿", "createdAtMs": 1000,
		"manifest": manifest,
		"faces":    map[string]any{"text": map[string]any{"manifest": map[string]any{"id": "text", "kind": "markdown", "title": "文本"}, "content": "甲\n乙\n丙"}},
	}
	toSnapshot := map[string]any{
		"versionId": "v2", "noteId": "n1", "packageDir": "Notes/2026-12/n1", "commitName": "二稿", "createdAtMs": 2000,
		"manifest": manifest,
		"faces":    map[string]any{"text": map[string]any{"manifest": map[string]any{"id": "text", "kind": "markdown", "title": "文本"}, "content": "甲\n乙改\n丙\n丁"}},
	}
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.versions.load": {fromSnapshot, toSnapshot},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, errOut := runBaseCLI(t, m, dataDir, "version", "diff", "--dir", "Notes/2026-12/n1", "--from", "v1", "--to", "v2", "--json")
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	parsed := decodeCLIOutput(t, out)
	if parsed.Metadata["addedLines"] != float64(2) || parsed.Metadata["removedLines"] != float64(1) {
		t.Fatalf("diff summary = %#v", parsed.Metadata)
	}
	data := decodeCLIData(t, out)
	diff := data["diff"].(string)
	for _, fragment := range []string{"-乙", "+乙改", "+丁", " 甲"} {
		if !strings.Contains(diff, fragment) {
			t.Fatalf("diff missing %q: %q", fragment, diff)
		}
	}
	changed := data["changedFaces"].([]any)
	if len(changed) != 1 || changed[0].(map[string]any)["faceId"] != "text" {
		t.Fatalf("changedFaces = %#v", changed)
	}
	if len(m.calls) != 2 {
		t.Fatalf("diff must load both snapshots, calls=%#v", m.calls)
	}
}

func TestVersionDiffReportsIdenticalContent(t *testing.T) {
	manifest := map[string]any{
		"schemaVersion": 2, "id": "n1", "title": "标题", "faceOrder": []any{"text"},
		"faces": map[string]any{"text": map[string]any{"id": "text", "kind": "markdown", "title": "文本", "file": "text.md"}},
	}
	snapshot := map[string]any{
		"versionId": "v1", "noteId": "n1", "packageDir": "Notes/2026-12/n1", "commitName": "初稿", "createdAtMs": 1000,
		"manifest": manifest,
		"faces":    map[string]any{"text": map[string]any{"manifest": map[string]any{"id": "text", "kind": "markdown", "title": "文本"}, "content": "相同"}},
	}
	other := map[string]any{}
	for key, value := range snapshot {
		other[key] = value
	}
	other["versionId"] = "v2"
	m := newMockServer(t, map[string][]any{"hypercortex.notes.versions.load": {snapshot, other}})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, _ := runBaseCLI(t, m, dataDir, "version", "diff", "--dir", "Notes/2026-12/n1", "--from", "v1", "--to", "v2")
	if code != 0 || !strings.Contains(out, "完全一致") {
		t.Fatalf("identical diff => code=%d out=%q", code, out)
	}
}

// 反馈 #20：#create_note 一步写正文；append_note 追加内容。
func TestNoteCreateWritesContentInOneStep(t *testing.T) {
	createPayload := map[string]any{
		"meta": map[string]any{"id": "n2", "title": "新笔记", "dir": "Notes/2026-12/n2", "createdAtMs": 1000, "updatedAtMs": 1100},
		"manifest": map[string]any{
			"schemaVersion": 2, "id": "n2", "title": "新笔记", "faceOrder": []any{"text"},
			"faces": map[string]any{"text": map[string]any{"id": "text", "kind": "markdown", "title": "文本", "file": "text.md"}},
		},
	}
	writePayload := faceSavePayload(1200)
	writePayload["meta"].(map[string]any)["id"] = "n2"
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.create":    {createPayload},
		"hypercortex.notes.saveFaces": {writePayload},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, errOut := runBaseCLI(t, m, dataDir, "note", "create", "--title", "新笔记", "--face-kind", "markdown", "--content", "第一行")
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	if !strings.Contains(out, "facesWritten=1") {
		t.Fatalf("create must report written faces: %q", out)
	}
	if len(m.calls) != 2 || m.calls[1].Method != "hypercortex.notes.saveFaces" {
		t.Fatalf("create must chain saveFaces, calls=%#v", m.calls)
	}
	writeInput := m.calls[1].Params["input"].(map[string]any)
	if writeInput["id"] != "n2" || writeInput["packageDir"] != "Notes/2026-12/n2" {
		t.Fatalf("write input = %#v", writeInput)
	}
	faces := writeInput["faces"].([]any)
	if faces[0].(map[string]any)["content"] != "第一行" {
		t.Fatalf("faces = %#v", faces)
	}
}

// 反馈 #20：单面快捷写正文省略 --face-kind 时按 --face-kinds / 默认 markdown 推断类型。
func TestNoteCreateInfersFaceKindFromContent(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		wantKind string
	}{
		{
			name:     "默认 markdown",
			args:     []string{"note", "create", "--title", "新笔记", "--content", "第一行"},
			wantKind: "markdown",
		},
		{
			name:     "单一 --face-kinds 自动采用",
			args:     []string{"note", "create", "--title", "新笔记", "--face-kinds", "markdown", "--content", "第一行"},
			wantKind: "markdown",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			createPayload := map[string]any{
				"meta": map[string]any{"id": "n2", "title": "新笔记", "dir": "Notes/2026-12/n2", "createdAtMs": 1000, "updatedAtMs": 1100},
				"manifest": map[string]any{
					"schemaVersion": 2, "id": "n2", "title": "新笔记", "faceOrder": []any{"text"},
					"faces": map[string]any{"text": map[string]any{"id": "text", "kind": "markdown", "title": "文本", "file": "text.md"}},
				},
			}
			writePayload := faceSavePayload(1200)
			writePayload["meta"].(map[string]any)["id"] = "n2"
			m := newMockServer(t, map[string][]any{
				"hypercortex.notes.create":    {createPayload},
				"hypercortex.notes.saveFaces": {writePayload},
			})
			dataDir := setupPortableData(t, m.srv.URL)

			code, out, errOut := runBaseCLI(t, m, dataDir, tc.args...)
			if code != 0 {
				t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
			}
			if len(m.calls) != 2 || m.calls[1].Method != "hypercortex.notes.saveFaces" {
				t.Fatalf("create must chain saveFaces, calls=%#v", m.calls)
			}
			face := m.calls[1].Params["input"].(map[string]any)["faces"].([]any)[0].(map[string]any)
			if face["kind"] != tc.wantKind || face["content"] != "第一行" {
				t.Fatalf("face = %#v, want kind=%s content=第一行", face, tc.wantKind)
			}
			if !strings.Contains(out, "facesWritten=1") {
				t.Fatalf("create must report written faces: %q", out)
			}
		})
	}
}

func TestNoteCreateRejectsAmbiguousFaceKind(t *testing.T) {
	m := newMockServer(t, nil)
	dataDir := setupPortableData(t, m.srv.URL)

	code, _, errOut := runBaseCLI(t, m, dataDir, "note", "create", "--title", "新笔记", "--face-kinds", "markdown,html", "--content", "第一行")
	if code == 0 || !strings.Contains(errOut, "--face-kind") {
		t.Fatalf("ambiguous kinds must fail naming --face-kind: code=%d err=%q", code, errOut)
	}
	if len(m.calls) != 0 {
		t.Fatalf("validation must fail before any RPC, calls=%#v", m.calls)
	}
}

func TestNoteCreateReportsContentWriteFailure(t *testing.T) {
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.create": {faceSavePayload(1100)},
	})
	m.failures["hypercortex.notes.saveFaces"] = map[string]any{"message": "面类型不支持"}
	dataDir := setupPortableData(t, m.srv.URL)

	code, _, errOut := runBaseCLI(t, m, dataDir, "note", "create", "--title", "新笔记", "--content", "x", "--face-kind", "markdown")
	if code == 0 || !strings.Contains(errOut, "笔记已创建") || !strings.Contains(errOut, "写入正文失败") {
		t.Fatalf("partial failure must be explicit: code=%d err=%q", code, errOut)
	}
}

func TestNoteAppendReadsThenWrites(t *testing.T) {
	manifest := faceSavePayload(2000)["manifest"]
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.loadManifest": {manifest},
		"hypercortex.notes.loadFace":     {map[string]any{"id": "text", "noteId": "n1", "face": map[string]any{"id": "text", "kind": "markdown", "title": "文本"}, "content": "旧行一\n旧行二", "exists": true}},
		"hypercortex.notes.saveFaces":    {faceSavePayload(2300)},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, errOut := runBaseCLI(t, m, dataDir, "note", "append", "--dir", "Notes/2026-12/n1", "--face-id", "text", "--content", "新行", "--expected-version", "2000")
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	if len(m.calls) != 3 {
		t.Fatalf("append must load manifest + face then save, calls=%#v", m.calls)
	}
	saveParams := m.calls[2].Params
	written := saveParams["input"].(map[string]any)["faces"].([]any)[0].(map[string]any)
	if written["content"] != "旧行一\n旧行二\n新行" {
		t.Fatalf("appended content = %#v", written["content"])
	}
	if saveParams["expectedVersion"] != float64(2000) {
		t.Fatalf("expectedVersion = %#v", saveParams["expectedVersion"])
	}
	if !strings.Contains(out, "appendedLines=1") || !strings.Contains(out, "totalLines=3") {
		t.Fatalf("append facts missing: %q", out)
	}
}

func TestNoteAppendRejectsMissingFace(t *testing.T) {
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.loadManifest": {faceSavePayload(2000)["manifest"]},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, _, errOut := runBaseCLI(t, m, dataDir, "note", "append", "--dir", "Notes/2026-12/n1", "--face-id", "ghost", "--content", "x")
	if code == 0 || !strings.Contains(errOut, "FACE_NOT_FOUND") || !strings.Contains(errOut, "text、html") {
		t.Fatalf("missing face must list available faces: code=%d err=%q", code, errOut)
	}
}

// 反馈 #35：write_note 省略 --title 沿用原标题、省略 --note-id 沿用清单 id。
func TestNoteWriteOmittedTitleKeepsOriginal(t *testing.T) {
	manifest := map[string]any{
		"schemaVersion": 2, "id": "n1", "title": "原标题", "faceOrder": []any{"text"},
		"faces": map[string]any{"text": map[string]any{"id": "text", "kind": "markdown", "title": "文本", "file": "text.md"}},
	}
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.tryReadManifest": {manifest},
		"hypercortex.notes.saveFaces":       {faceSavePayload(2400)},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, errOut := runBaseCLI(t, m, dataDir, "note", "write", "--dir", "Notes/2026-12/n1", "--face-kind", "markdown", "--content", "正文")
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	noteInput := m.lastCall().Params["input"].(map[string]any)
	if noteInput["title"] != "原标题" {
		t.Fatalf("title must fall back to existing: %#v", noteInput)
	}
	if noteInput["id"] != "n1" {
		t.Fatalf("id must fall back to manifest: %#v", noteInput)
	}
	if !strings.Contains(out, "titleChanged=false") {
		t.Fatalf("output must state title unchanged: %q", out)
	}
}

func TestNoteWriteExplicitTitleReportsChange(t *testing.T) {
	manifest := map[string]any{
		"schemaVersion": 2, "id": "n1", "title": "原标题", "faceOrder": []any{"text"},
		"faces": map[string]any{"text": map[string]any{"id": "text", "kind": "markdown", "title": "文本", "file": "text.md"}},
	}
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.tryReadManifest": {manifest},
		"hypercortex.notes.saveFaces":       {faceSavePayload(2400)},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, errOut := runBaseCLI(t, m, dataDir, "note", "write", "--dir", "Notes/2026-12/n1", "--title", "新标题")
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	if !strings.Contains(out, "titleChanged=true") {
		t.Fatalf("output must state title changed: %q", out)
	}
	if m.lastCall().Params["input"].(map[string]any)["title"] != "新标题" {
		t.Fatalf("title = %#v", m.lastCall().Params["input"])
	}
}

// 空写入守卫：什么都没提交的 note write 直接 exit 2 + INVALID_ARGUMENT，
// 不发出任何写 RPC，绝不无谓推进 updatedAtMs。
func TestNoteWriteRejectsEmptyNoOp(t *testing.T) {
	m := newMockServer(t, nil)
	dataDir := setupPortableData(t, m.srv.URL)
	base := []string{"--data-dir", dataDir, "-r", "notes"}

	code, out, errOut := runCLI(append(base, "note", "write", "--note-id", "n1"), "")
	if code != ExitUsage {
		t.Fatalf("empty note write => code=%d out=%q err=%q", code, out, errOut)
	}
	for _, fragment := range []string{"code=INVALID_ARGUMENT", "未提交任何变更（title / noteDescription / tags / faces 至少提供一个）"} {
		if !strings.Contains(errOut, fragment) {
			t.Fatalf("stderr %q missing %q", errOut, fragment)
		}
	}
	m.mu.Lock()
	calls := len(m.calls)
	m.mu.Unlock()
	if calls != 0 {
		t.Fatalf("empty write must not reach backend, calls=%d", calls)
	}

	// --json 模式同样以 INVALID_ARGUMENT 失败并携带错误码。
	code, stdout, _ := runCLI(append(base, "--json", "note", "write", "--dir", "Notes/2026-12/n1"), "")
	if code != ExitUsage {
		t.Fatalf("empty note write --json => code=%d stdout=%q", code, stdout)
	}
	if data := jsonDataField(t, stdout); data != nil {
		t.Fatalf("failed empty write must not carry data: %#v", data)
	}
	parsed := jsonOutput(t, stdout)
	if parsed.Metadata["code"] != hypcore.CodeInvalidArgument {
		t.Fatalf("metadata = %#v", parsed.Metadata)
	}
	m.mu.Lock()
	calls = len(m.calls)
	m.mu.Unlock()
	if calls != 0 {
		t.Fatalf("empty write must not reach backend, calls=%d", calls)
	}
}

// 反馈 #34 / #4：--title-file / --commit-name-file。
func TestTitleFileAndCommitNameFile(t *testing.T) {
	dir := t.TempDir()
	titleFile := dir + "/title.txt"
	if err := writeTestFile(titleFile, "含 & | < > ^ 的标题\n"); err != nil {
		t.Fatalf("write title file: %v", err)
	}
	commitFile := dir + "/commit.txt"
	if err := writeTestFile(commitFile, "二稿 & 修订\n"); err != nil {
		t.Fatalf("write commit file: %v", err)
	}
	manifest := map[string]any{
		"schemaVersion": 2, "id": "n1", "title": "原标题", "faceOrder": []any{"text"},
		"faces": map[string]any{"text": map[string]any{"id": "text", "kind": "markdown", "title": "文本", "file": "text.md"}},
	}
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.tryReadManifest":  {manifest},
		"hypercortex.notes.saveFaces":        {faceSavePayload(2400)},
		"hypercortex.notes.versions.publish": {map[string]any{"versionId": "v9", "commitName": "二稿 & 修订", "createdAtMs": 2500}},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, _, errOut := runBaseCLI(t, m, dataDir, "note", "write", "--dir", "Notes/2026-12/n1", "--title-file", titleFile)
	if code != 0 {
		t.Fatalf("write --title-file => code=%d err=%q", code, errOut)
	}
	if got := m.lastCall().Params["input"].(map[string]any)["title"]; got != "含 & | < > ^ 的标题" {
		t.Fatalf("title from file = %#v", got)
	}

	code, out, errOut := runBaseCLI(t, m, dataDir, "version", "publish", "--dir", "Notes/2026-12/n1", "--commit-name-file", commitFile)
	if code != 0 {
		t.Fatalf("publish --commit-name-file => code=%d out=%q err=%q", code, out, errOut)
	}
	if got := m.lastCall().Params["commitName"]; got != "二稿 & 修订" {
		t.Fatalf("commitName from file = %#v", got)
	}
}

// 反馈 #34：--note-id 寻址经搜索索引解析出目录。
func TestNoteReadByNoteIdResolvesDir(t *testing.T) {
	m := newMockServer(t, map[string][]any{
		"hypercortex.search.query": {map[string]any{
			"total": 1,
			"items": []any{map[string]any{"noteId": "n1", "title": "标题", "dir": "Notes/2026-12/n1"}},
		}},
		"hypercortex.notes.loadManifest": {faceSavePayload(2000)["manifest"]},
		"hypercortex.notes.loadFace": {
			map[string]any{"id": "text", "noteId": "n1", "face": map[string]any{"id": "text", "kind": "markdown", "title": "文本"}, "content": "正文", "exists": true},
			map[string]any{"id": "html", "noteId": "n1", "face": map[string]any{"id": "html", "kind": "html", "title": "网页"}, "content": "", "exists": false},
		},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, errOut := runBaseCLI(t, m, dataDir, "note", "read", "--note-id", "n1")
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	if !strings.Contains(out, "正文") || !strings.Contains(out, "dir：Notes/2026-12/n1") {
		t.Fatalf("resolved dir missing: %q", out)
	}
	if m.calls[0].Method != "hypercortex.search.query" {
		t.Fatalf("search must resolve dir first, calls=%#v", m.calls)
	}
	params := m.calls[0].Params
	if params["query"] != "n1" || params["limit"] != float64(100) {
		t.Fatalf("resolve params = %#v", params)
	}
}

func TestNoteReadByNoteIdReportsNotFound(t *testing.T) {
	m := newMockServer(t, map[string][]any{
		"hypercortex.search.query": {map[string]any{"total": 0, "items": []any{}}},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, _, errOut := runBaseCLI(t, m, dataDir, "note", "read", "--note-id", "ghost")
	if code == 0 || !strings.Contains(errOut, "NOTE_NOT_FOUND") {
		t.Fatalf("missing note => code=%d err=%q", code, errOut)
	}
}

// 反馈 #34：note relations 允许用 --dir 替代 --note-id。
func TestNoteRelationsResolvesDirToNoteID(t *testing.T) {
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.loadManifest": {faceSavePayload(2000)["manifest"]},
		"hypercortex.refs.queryRelations": {map[string]any{
			"nodes": []any{}, "edges": []any{},
		}},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, errOut := runBaseCLI(t, m, dataDir, "note", "relations", "--dir", "Notes/2026-12/n1")
	if code != 0 {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	if !strings.Contains(out, "关注点：n1") {
		t.Fatalf("noteId must come from manifest: %q", out)
	}
}

// 反馈 #23：所有带 expectedVersion 的写动作都拒绝非正整数。
func TestExpectedVersionRejectsNonPositive(t *testing.T) {
	m := newMockServer(t, nil)
	dataDir := setupPortableData(t, m.srv.URL)

	cases := [][]string{
		{"note", "write", "--dir", "d", "--expected-version", "0"},
		{"note", "write", "--dir", "d", "--expected-version", "-5"},
		{"note", "patch-face", "--dir", "d", "--face-id", "text", "--old", "a", "--new", "b", "--expected-version", "0"},
		{"note", "update-meta", "--dir", "d", "--title", "t", "--expected-version", "-1"},
		{"note", "append", "--dir", "d", "--content", "x", "--expected-version", "0"},
		{"face", "order", "--dir", "d", "--face-order", "text", "--expected-version", "0"},
		{"face", "settings", "--dir", "d", "--face-id", "text", "--settings", "{}", "--expected-version", "-2"},
	}
	for _, args := range cases {
		code, _, errOut := runBaseCLI(t, m, dataDir, args...)
		if code == 0 || !strings.Contains(errOut, "code=INVALID_ARGUMENT") || !strings.Contains(errOut, "expectedVersion") {
			t.Fatalf("args=%v => code=%d err=%q", args, code, errOut)
		}
	}
	if len(m.calls) != 0 {
		t.Fatalf("validation must fail before any RPC, calls=%#v", m.calls)
	}
}

// 反馈 #25 / #31：每个子命令都有专属 --help。
func TestSubcommandHelpCoverage(t *testing.T) {
	topics := [][]string{
		{"note", "search"}, {"note", "read"}, {"note", "relations"}, {"note", "create"},
		{"note", "write"}, {"note", "patch-face"}, {"note", "update-meta"}, {"note", "append"},
		{"face", "kinds"}, {"face", "list"}, {"face", "order"}, {"face", "settings"}, {"face", "delete"},
		{"version", "list"}, {"version", "read"}, {"version", "publish"}, {"version", "diff"},
	}
	for _, args := range topics {
		code, out, errOut := runCLI(append(append([]string{}, args...), "--help"), "")
		if code != 0 || errOut != "" {
			t.Fatalf("%v --help => code=%d err=%q", args, code, errOut)
		}
		if !strings.Contains(out, "用法") {
			t.Fatalf("%v --help must print usage: %q", args, out)
		}
		if !strings.Contains(out, "hyp "+strings.Join(args, " ")) {
			t.Fatalf("%v --help must name the subcommand: %q", args, out)
		}
	}
}

// 反馈 #3：version read 的续读元信息与 --raw。
func TestVersionReadMetadataAndRaw(t *testing.T) {
	manifest := map[string]any{
		"schemaVersion": 2, "id": "n1", "title": "标题", "updatedAtMs": 1500, "faceOrder": []any{"text"},
		"faces": map[string]any{"text": map[string]any{"id": "text", "kind": "markdown", "title": "文本", "file": "text.md"}},
	}
	snapshot := map[string]any{
		"versionId": "v1", "noteId": "n1", "packageDir": "Notes/2026-12/n1", "commitName": "初稿", "createdAtMs": 1700,
		"manifest": manifest,
		"faces":    map[string]any{"text": map[string]any{"manifest": map[string]any{"id": "text", "kind": "markdown", "title": "文本"}, "content": "甲\n乙\n丙"}},
	}
	m := newMockServer(t, map[string][]any{"hypercortex.notes.versions.load": {snapshot, snapshot}})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, _ := runBaseCLI(t, m, dataDir, "version", "read", "--dir", "Notes/2026-12/n1", "--version-id", "v1", "--json")
	if code != 0 {
		t.Fatalf("code=%d out=%q", code, out)
	}
	parsed := decodeCLIOutput(t, out)
	if parsed.Metadata["totalLines"] != float64(3) {
		t.Fatalf("totalLines = %#v", parsed.Metadata)
	}
	if _, ok := parsed.Metadata["faces"].([]any); !ok {
		t.Fatalf("faces = %#v", parsed.Metadata["faces"])
	}
	data := decodeCLIData(t, out)
	if data["rawContent"] != "甲\n乙\n丙" {
		t.Fatalf("rawContent = %#v", data["rawContent"])
	}

	code, out, _ = runBaseCLI(t, m, dataDir, "version", "read", "--dir", "Notes/2026-12/n1", "--version-id", "v1", "--raw")
	if code != 0 {
		t.Fatalf("raw => code=%d out=%q", code, out)
	}
	if strings.TrimSpace(out) != "甲\n乙\n丙" {
		t.Fatalf("raw output = %q", out)
	}
}

// 反馈 #32：version read 的预算保护。
func TestVersionReadBudgetTooSmallFails(t *testing.T) {
	manifest := map[string]any{
		"schemaVersion": 2, "id": "n1", "title": "标题", "faceOrder": []any{"text"},
		"faces": map[string]any{"text": map[string]any{"id": "text", "kind": "markdown", "title": "文本", "file": "text.md"}},
	}
	snapshot := map[string]any{
		"versionId": "v1", "noteId": "n1", "packageDir": "Notes/2026-12/n1", "createdAtMs": 1700,
		"manifest": manifest,
		"faces":    map[string]any{"text": map[string]any{"manifest": map[string]any{"id": "text", "kind": "markdown", "title": "文本"}, "content": "正文"}},
	}
	m := newMockServer(t, map[string][]any{"hypercortex.notes.versions.load": {snapshot}})
	dataDir := setupPortableData(t, m.srv.URL)

	code, _, errOut := runBaseCLI(t, m, dataDir, "version", "read", "--dir", "Notes/2026-12/n1", "--version-id", "v1", "--max-output-chars", "20")
	if code == 0 || !strings.Contains(errOut, "OUTPUT_BUDGET_TOO_SMALL") {
		t.Fatalf("version read budget => code=%d err=%q", code, errOut)
	}
}

func writeTestFile(path string, content string) error {
	return os.WriteFile(path, []byte(content), 0o600)
}
