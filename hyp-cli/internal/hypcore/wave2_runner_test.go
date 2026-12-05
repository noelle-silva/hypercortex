package hypcore

import (
	"strings"
	"testing"
)

// create_note 在发 RPC 前本地校验面类型唯一性：重复声明不得留下孤儿笔记。
func TestCreateNoteRejectsDuplicateFaceKindsBeforeRPC(t *testing.T) {
	f := newFixture(t, nil)
	f.setRepos(twoReposJSON(f.server.URL))

	cases := []map[string]any{
		{"action": "create_note", "title": "T", "faceKinds": []any{"markdown", "markdown"}},
		{"action": "create_note", "title": "T", "faces": []any{
			map[string]any{"kind": "markdown", "content": "a"},
			map[string]any{"kind": "markdown", "content": "b"},
		}},
	}
	for _, arguments := range cases {
		result := execute(t, f.input(arguments))
		requireFailure(t, result, "最多只能有一个面")
		if result.Metadata["code"] != CodeDuplicateFaceKind {
			t.Fatalf("code = %#v (metadata=%#v)", result.Metadata["code"], result.Metadata)
		}
		for _, internal := range []string{"text.md", "html-view.html", "html.html"} {
			if strings.Contains(result.Content, internal) {
				t.Fatalf("message must not leak internal filename %q: %q", internal, result.Content)
			}
		}
	}
	if calls := f.callList(); len(calls) != 0 {
		t.Fatalf("no RPC may be sent, calls=%#v", calls)
	}
}

// 声明 --face-kinds 与一步写正文（同类型）是正常用法，不得判为重复。
func TestCreateNoteAllowsDeclaredKindAndMatchingFace(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.create":    {noteSavePayload("note-1", "Notes/2026-09/note-1", 1100)},
		"hypercortex.notes.saveFaces": {noteSavePayload("note-1", "Notes/2026-09/note-1", 1200)},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action":    "create_note",
		"title":     "T",
		"faceKinds": []any{"markdown"},
		"faces":     []any{map[string]any{"kind": "markdown", "content": "正文"}},
	}))
	requireSuccess(t, result)
	if calls := f.callList(); len(calls) != 2 {
		t.Fatalf("calls = %#v", calls)
	}
}

// 引擎层注册的必填参数一次报全（exec 直通据此给出完整缺失清单）。
func TestValidateArgumentsNamesAllMissing(t *testing.T) {
	f := newFixture(t, nil)
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{"action": "diff_versions", "dir": "d"}))
	requireFailure(t, result, "missing required argument(s)")
	if !strings.Contains(result.Content, "from, to") {
		t.Fatalf("all missing required arguments must be named at once: %q", result.Content)
	}
}

// exec 直通：未知参数键附编辑距离候选；缺失必填一次报全。
func TestValidateArgumentsSuggestsAndAggregates(t *testing.T) {
	f := newFixture(t, nil)
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{"action": "search_notes", "qurey": "x"}))
	requireFailure(t, result, "qurey (did you mean: query?)")
	if result.Metadata["code"] != CodeInvalidArgument {
		t.Fatalf("metadata = %#v", result.Metadata)
	}

	result = execute(t, f.input(map[string]any{"action": "diff_versions", "dir": "d"}))
	requireFailure(t, result, "missing required argument(s)")
	for _, key := range []string{"from", "to"} {
		if !strings.Contains(result.Content, key) {
			t.Fatalf("missing %q in %q", key, result.Content)
		}
	}
	if result.Metadata["code"] != CodeMissingRequiredArgument {
		t.Fatalf("metadata = %#v", result.Metadata)
	}
}

// 写动作默认携带结构化 data：字段与读动作同一口径（干净，不含信封身份字段）。
func TestWriteResultsCarryStructuredData(t *testing.T) {
	save := noteSavePayload("note-1", "Notes/2026-09/note-1", 1700)
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.patchFace":       {save},
		"hypercortex.notes.tryReadManifest": {save["manifest"]},
		"hypercortex.notes.saveFaces":       {noteSavePayload("note-1", "Notes/2026-09/note-1", 1800)},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	patch := execute(t, f.input(map[string]any{"action": "patch_face", "dir": "Notes/2026-09/note-1", "faceId": "text", "oldString": "旧", "newString": "新"}))
	requireSuccess(t, patch)
	data, ok := patch.Metadata["data"].(map[string]any)
	if !ok {
		t.Fatalf("patch data = %#v", patch.Metadata["data"])
	}
	for _, key := range []string{"noteId", "dir", "faceId", "version"} {
		if _, exists := data[key]; !exists {
			t.Fatalf("data missing %q: %#v", key, data)
		}
	}
	for _, envelopeKey := range []string{"action", "repo", "repoDescription", "description"} {
		if _, exists := data[envelopeKey]; exists {
			t.Fatalf("data must not carry envelope key %q: %#v", envelopeKey, data)
		}
	}

	write := execute(t, f.input(map[string]any{
		"action": "write_note", "dir": "Notes/2026-09/note-1",
		"faces": []any{map[string]any{"kind": "markdown", "content": "x"}},
	}))
	requireSuccess(t, write)
	writeData, ok := write.Metadata["data"].(map[string]any)
	if !ok {
		t.Fatalf("write data = %#v", write.Metadata["data"])
	}
	for _, key := range []string{"noteId", "dir", "version", "facesWritten"} {
		if _, exists := writeData[key]; !exists {
			t.Fatalf("data missing %q: %#v", key, writeData)
		}
	}
}

// patch_face 语义失败按结构化码 / 中文文案归入 PATCH_NOT_UNIQUE / PATCH_NOT_FOUND。
func TestPatchFaceSemanticErrorCodes(t *testing.T) {
	cases := []struct {
		name    string
		message string
		code    string
		want    string
	}{
		{"结构化码优先", "旧文本命中多处", CodePatchNotUnique, "not unique"},
		{"中文文案不唯一", "旧文本在面内容中不唯一（出现 2 次），请提供更多上下文或使用 replaceAll", "", "not unique"},
		{"中文文案未找到", "未找到要替换的旧文本", "", "not found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, nil)
			f.failures["hypercortex.notes.patchFace"] = tc.message
			f.failureCodes["hypercortex.notes.patchFace"] = tc.code
			f.setRepos(twoReposJSON(f.server.URL))

			result := execute(t, f.input(map[string]any{"action": "patch_face", "dir": "d", "faceId": "text", "oldString": "旧", "newString": "新"}))
			requireFailure(t, result, "patch face")
			wantCode := CodePatchNotFound
			if tc.want == "not unique" {
				wantCode = CodePatchNotUnique
			}
			if result.Metadata["code"] != wantCode {
				t.Fatalf("code = %#v, want %s (metadata=%#v)", result.Metadata["code"], wantCode, result.Metadata)
			}
		})
	}
}

// parse 作用域失败统一带 INVALID_ARGUMENT：本地校验绝不落入无码 / 通用失败。
func TestParseScopeFailuresCarryInvalidArgument(t *testing.T) {
	f := newFixture(t, nil)
	f.setRepos(twoReposJSON(f.server.URL))

	cases := []map[string]any{
		{"action": "note_relations", "noteId": "n1", "limit": 3},
		{"action": "delete_face", "dir": "d", "faceId": "text", "mode": "nuke"},
		{"action": "update_note_metadata", "dir": "d"},
	}
	for _, arguments := range cases {
		result := execute(t, f.input(arguments))
		if result.Status != StatusFailed {
			t.Fatalf("action=%v status = %s", arguments["action"], result.Status)
		}
		if result.Metadata["code"] != CodeInvalidArgument {
			t.Fatalf("action=%v metadata = %#v", arguments["action"], result.Metadata)
		}
	}
}

// SuggestName 是子命令 / JSON 键 / 标志共用的编辑距离建议器。
func TestSuggestNameHelpers(t *testing.T) {
	cases := []struct {
		input      string
		candidates []string
		want       string
	}{
		{"searches", []string{"search", "read"}, "search"},
		{"writ", []string{"search", "read", "write"}, "write"},
		{"qurey", []string{"query", "fields"}, "query"},
		{"completely-different", []string{"read", "write"}, ""},
	}
	for _, tc := range cases {
		if got := SuggestName(tc.input, tc.candidates); got != tc.want {
			t.Fatalf("SuggestName(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
	if LevenshteinDistance("kitten", "sitting") != 3 {
		t.Fatalf("levenshtein distance = %d", LevenshteinDistance("kitten", "sitting"))
	}
}
