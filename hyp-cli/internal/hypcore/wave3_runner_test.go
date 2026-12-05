package hypcore

import (
	"strings"
	"testing"
)

// 空面不得与后续非空面的行区间重叠：空面固定为 0..0。
func TestExecuteReadNoteEmptyFaceLineRangeDoesNotOverlap(t *testing.T) {
	manifest := map[string]any{
		"schemaVersion": 2,
		"id":            "note-1",
		"title":         "标题甲",
		"updatedAtMs":   2000,
		"faceOrder":     []any{"text", "html"},
		"faces": map[string]any{
			"text": map[string]any{"id": "text", "kind": "markdown", "title": "文本", "file": "text.md"},
			"html": map[string]any{"id": "html", "kind": "html", "title": "网页", "file": "face.html"},
		},
	}
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.loadManifest": {manifest},
		"hypercortex.notes.loadFace": {
			map[string]any{"id": "text", "noteId": "note-1", "face": map[string]any{"id": "text", "kind": "markdown", "title": "文本"}, "content": "", "exists": true},
			map[string]any{"id": "html", "noteId": "note-1", "face": map[string]any{"id": "html", "kind": "html", "title": "网页"}, "content": "<p>甲</p>\n<p>乙</p>", "exists": true},
		},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{"action": "read_note", "dir": "Notes/2026-09/note-1"}))
	requireSuccess(t, result)

	for _, key := range []string{"faces", "data"} {
		source := result.Metadata
		if key == "data" {
			source, _ = result.Metadata["data"].(map[string]any)
		}
		faces, ok := source["faces"].([]faceWindowInfo)
		if !ok || len(faces) != 2 {
			t.Fatalf("%s.faces = %#v", key, source["faces"])
		}
		empty, body := faces[0], faces[1]
		if !empty.Empty || empty.StartLine != 0 || empty.EndLine != 0 {
			t.Fatalf("%s empty face = %#v", key, empty)
		}
		if body.Empty || body.StartLine != 1 || body.EndLine != 2 {
			t.Fatalf("%s body face = %#v", key, body)
		}
		if empty.EndLine >= body.StartLine {
			t.Fatalf("%s empty range overlaps body: empty=%#v body=%#v", key, empty, body)
		}
	}
}

// read_note 的 data 同时暴露 version 与 updatedAtMs，二者同源且相等（向后兼容）。
func TestExecuteReadNoteDataCarriesVersionAndUpdatedAt(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.loadManifest": {map[string]any{
			"schemaVersion": 2, "id": "note-1", "title": "标题甲", "updatedAtMs": 2000,
			"faceOrder": []any{"text"},
			"faces":     map[string]any{"text": map[string]any{"id": "text", "kind": "markdown", "title": "文本", "file": "text.md"}},
		}},
		"hypercortex.notes.loadFace": {map[string]any{"id": "text", "noteId": "note-1", "face": map[string]any{"id": "text", "kind": "markdown", "title": "文本"}, "content": "正文", "exists": true}},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{"action": "read_note", "dir": "Notes/2026-09/note-1"}))
	requireSuccess(t, result)

	data, ok := result.Metadata["data"].(map[string]any)
	if !ok {
		t.Fatalf("data = %#v", result.Metadata["data"])
	}
	version, hasVersion := data["version"]
	updatedAt, hasUpdatedAt := data["updatedAtMs"]
	if !hasVersion || !hasUpdatedAt {
		t.Fatalf("data must carry version and updatedAtMs: %#v", data)
	}
	if version != int64(2000) || updatedAt != int64(2000) || version != updatedAt {
		t.Fatalf("version = %#v, updatedAtMs = %#v", version, updatedAt)
	}
}

// note_relations 在本地校验 direction：非法值快速失败（INVALID_ARGUMENT），且不发 RPC。
func TestExecuteNoteRelationsValidatesDirection(t *testing.T) {
	f := newFixture(t, nil)
	f.setRepos(twoReposJSON(f.server.URL))

	for _, direction := range []any{"sideways", "BOTH!", "out"} {
		result := execute(t, f.input(map[string]any{"action": "note_relations", "noteId": "n1", "direction": direction}))
		if result.Status != StatusFailed {
			t.Fatalf("direction=%v status = %s", direction, result.Status)
		}
		if result.Metadata["code"] != CodeInvalidArgument {
			t.Fatalf("direction=%v metadata = %#v", direction, result.Metadata)
		}
		if !strings.Contains(result.Content, "both, outgoing, incoming") {
			t.Fatalf("direction=%v content = %q", direction, result.Content)
		}
	}
	if calls := f.callList(); len(calls) != 0 {
		t.Fatalf("validation must fail before RPC: %#v", calls)
	}

	for _, direction := range []string{"", "both", "outgoing", "incoming"} {
		other := newFixture(t, map[string][]any{
			"hypercortex.refs.queryRelations": {map[string]any{"nodes": []any{}, "edges": []any{}}},
		})
		other.setRepos(twoReposJSON(other.server.URL))
		result := execute(t, other.input(map[string]any{"action": "note_relations", "noteId": "n1", "direction": direction}))
		requireSuccess(t, result)
		calls := other.callList()
		if len(calls) != 1 {
			t.Fatalf("direction=%q calls = %#v", direction, calls)
		}
		if direction == "" {
			if _, has := calls[0].Params["direction"]; has {
				t.Fatalf("empty direction must be omitted: %#v", calls[0].Params)
			}
		} else if calls[0].Params["direction"] != direction {
			t.Fatalf("direction param = %#v", calls[0].Params)
		}
	}
}

// 后端 UNKNOWN_RELATION_DIRECTION 统一映射为 INVALID_ARGUMENT（退出码 2）。
func TestExecuteNoteRelationsMapsBackendDirectionCode(t *testing.T) {
	f := newFixture(t, nil)
	f.setRepos(twoReposJSON(f.server.URL))
	f.mu.Lock()
	f.failures["hypercortex.refs.queryRelations"] = "不支持的引用方向：sideways"
	f.failureCodes["hypercortex.refs.queryRelations"] = CodeUnknownRelationDirection
	f.mu.Unlock()

	result := execute(t, f.input(map[string]any{"action": "note_relations", "noteId": "n1", "direction": "both"}))
	if result.Status != StatusFailed {
		t.Fatalf("status = %s", result.Status)
	}
	if result.Metadata["code"] != CodeInvalidArgument {
		t.Fatalf("metadata = %#v", result.Metadata)
	}
	if !strings.Contains(result.Content, "both, outgoing, incoming") {
		t.Fatalf("content = %q", result.Content)
	}
}

// 单面笔记（纯 mindmap / html）省略 faceId 时自动追加到该唯一面。
func TestExecuteAppendNoteInfersSingleFace(t *testing.T) {
	manifest := map[string]any{
		"schemaVersion": 2, "id": "note-1", "title": "纯思维导图", "updatedAtMs": 1700,
		"faceOrder": []any{"mindmap"},
		"faces":     map[string]any{"mindmap": map[string]any{"id": "mindmap", "kind": "mindmap", "title": "导图", "file": "mindmap.json"}},
	}
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.loadManifest": {manifest},
		"hypercortex.notes.loadFace":     {map[string]any{"id": "mindmap", "noteId": "note-1", "face": map[string]any{"id": "mindmap", "kind": "mindmap", "title": "导图"}, "content": "旧内容", "exists": true}},
		"hypercortex.notes.saveFaces":    {noteSavePayload("note-1", "d", 1800)},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{"action": "append_note", "dir": "d", "content": "新内容"}))
	requireSuccess(t, result)
	if result.Metadata["faceId"] != "mindmap" {
		t.Fatalf("metadata = %#v", result.Metadata)
	}
	params := f.callList()[2].Params
	face := params["input"].(map[string]any)["faces"].([]any)[0].(map[string]any)
	if face["faceId"] != "mindmap" || face["kind"] != "mindmap" || face["content"] != "旧内容\n新内容" {
		t.Fatalf("face = %#v", face)
	}
}

// 多面笔记省略 faceId 时优先 text 面（向后兼容）。
func TestExecuteAppendNotePrefersTextFace(t *testing.T) {
	manifest := noteSavePayload("note-1", "d", 1700)["manifest"].(map[string]any)
	manifest["faceOrder"] = []any{"html", "text"}
	manifest["faces"].(map[string]any)["html"] = map[string]any{"id": "html", "kind": "html", "title": "网页", "file": "face.html"}
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.loadManifest": {manifest},
		"hypercortex.notes.loadFace":     {map[string]any{"id": "text", "noteId": "note-1", "face": map[string]any{"id": "text", "kind": "markdown", "title": "文本"}, "content": "旧", "exists": true}},
		"hypercortex.notes.saveFaces":    {noteSavePayload("note-1", "d", 1800)},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{"action": "append_note", "dir": "d", "content": "新"}))
	requireSuccess(t, result)
	if result.Metadata["faceId"] != "text" {
		t.Fatalf("metadata = %#v", result.Metadata)
	}
	face := f.callList()[2].Params["input"].(map[string]any)["faces"].([]any)[0].(map[string]any)
	if face["faceId"] != "text" || face["content"] != "旧\n新" {
		t.Fatalf("face = %#v", face)
	}
}

// 多面笔记且无 text 面时无法推断目标面：快速失败并列出已有面，不发写入 RPC。
func TestExecuteAppendNoteRejectsAmbiguousMultiFace(t *testing.T) {
	manifest := map[string]any{
		"schemaVersion": 2, "id": "note-1", "title": "多媒体笔记", "updatedAtMs": 1700,
		"faceOrder": []any{"mindmap", "html"},
		"faces": map[string]any{
			"mindmap": map[string]any{"id": "mindmap", "kind": "mindmap", "title": "导图", "file": "mindmap.json"},
			"html":    map[string]any{"id": "html", "kind": "html", "title": "网页", "file": "face.html"},
		},
	}
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.loadManifest": {manifest},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{"action": "append_note", "dir": "d", "content": "新"}))
	requireFailure(t, result, "请显式指定 faceId")
	if result.Metadata["code"] != codeFaceNotFound {
		t.Fatalf("metadata = %#v", result.Metadata)
	}
	for _, faceID := range []string{"mindmap", "html"} {
		if !strings.Contains(result.Content, faceID) {
			t.Fatalf("content must list existing faces %q: %q", faceID, result.Content)
		}
	}
	if calls := f.callList(); len(calls) != 1 {
		t.Fatalf("ambiguous append must not write: %#v", calls)
	}
}

// publish_version 的同名提交提示：首次发布无提示；同名再次发布追加提示并标注结构化字段。
func TestExecutePublishVersionWarnsDuplicateCommitName(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.versions.publish": {
			map[string]any{"versionId": "v1", "commitName": "初稿", "createdAtMs": 1700},
			map[string]any{"versionId": "v2", "commitName": "初稿", "createdAtMs": 1800},
		},
		// 发布前查询历史：首次发布前为空，第二次发布前已有同名的 v1。
		"hypercortex.notes.versions.list": {
			[]any{},
			[]any{map[string]any{"versionId": "v1", "commitName": "初稿", "createdAtMs": 1700}},
		},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	first := execute(t, f.input(map[string]any{"action": "publish_version", "dir": "d", "commitName": "初稿"}))
	requireSuccess(t, first)
	if strings.Contains(first.Content, "同名历史版本") {
		t.Fatalf("first publish must not warn: %q", first.Content)
	}
	if _, has := first.Metadata["duplicateCommitName"]; has {
		t.Fatalf("first publish metadata = %#v", first.Metadata)
	}

	second := execute(t, f.input(map[string]any{"action": "publish_version", "dir": "d", "commitName": "初稿"}))
	requireSuccess(t, second)
	if !strings.Contains(second.Content, "- 同名历史版本：1 个（v1）——如需区分建议在提交名中加日期/序号") {
		t.Fatalf("second publish content = %q", second.Content)
	}
	if second.Metadata["duplicateCommitName"] != true || second.Metadata["duplicateCommitCount"] != 1 {
		t.Fatalf("second publish metadata = %#v", second.Metadata)
	}
	data, ok := second.Metadata["data"].(map[string]any)
	if !ok || data["duplicateCommitName"] != true || data["duplicateCommitCount"] != 1 {
		t.Fatalf("second publish data = %#v", second.Metadata["data"])
	}
	if second.Metadata["skipped"] != false {
		t.Fatalf("duplicate notice must not change success result: %#v", second.Metadata)
	}
}
