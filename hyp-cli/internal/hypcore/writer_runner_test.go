package hypcore

import (
	"strings"
	"testing"
)

func noteSavePayload(noteID string, dir string, version float64) map[string]any {
	return map[string]any{
		"meta": map[string]any{
			"id":          noteID,
			"title":       "标题",
			"description": "",
			"dir":         dir,
			"createdAtMs": 1000,
			"updatedAtMs": version,
		},
		"manifest": map[string]any{
			"schemaVersion": 2,
			"id":            noteID,
			"title":         "标题",
			"description":   "",
			"tags":          []any{},
			"createdAtMs":   1000,
			"updatedAtMs":   version,
			"faceOrder":     []any{"text"},
			"faces": map[string]any{
				"text": map[string]any{"id": "text", "kind": "markdown", "title": "文本", "file": "text.md"},
			},
		},
		"version": version,
	}
}

// 反馈 #1：list_faces 纯只读，只调用 loadManifest。
func TestExecuteListFacesIsReadOnly(t *testing.T) {
	payload := noteSavePayload("note-1", "Notes/2026-09/note-1", 1700)
	payload["manifest"].(map[string]any)["faces"].(map[string]any)["html"] = map[string]any{
		"id": "html", "kind": "html", "title": "网页", "file": "html-view.html",
		"settings": map[string]any{"displayMode": "natural"},
	}
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.loadManifest": {payload["manifest"], payload["manifest"], payload["manifest"]},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{"action": "list_faces", "dir": "Notes/2026-09/note-1"}))
	requireSuccess(t, result)
	if !strings.Contains(result.Content, "faceId=text") || !strings.Contains(result.Content, "设置：displayMode=natural") {
		t.Fatalf("content = %q", result.Content)
	}
	calls := f.callList()
	if len(calls) != 1 || calls[0].Method != "hypercortex.notes.loadManifest" {
		t.Fatalf("list_faces must only read the manifest: %#v", calls)
	}
	if result.Metadata["count"] != 2 {
		t.Fatalf("metadata = %#v", result.Metadata)
	}

	filtered := execute(t, f.input(map[string]any{"action": "list_faces", "dir": "Notes/2026-09/note-1", "faceId": "html"}))
	requireSuccess(t, filtered)
	if filtered.Metadata["count"] != 1 {
		t.Fatalf("filtered metadata = %#v", filtered.Metadata)
	}

	missing := execute(t, f.input(map[string]any{"action": "list_faces", "dir": "Notes/2026-09/note-1", "faceId": "ghost"}))
	requireFailure(t, missing, "笔记面不存在")
	if missing.Metadata["code"] != codeFaceNotFound {
		t.Fatalf("metadata = %#v", missing.Metadata)
	}
}

// 反馈 #7：permanent 删除必须 confirm=true，且失败时不发 RPC；成功后报告剩余面数。
func TestExecuteDeleteFacePermanentRequiresConfirm(t *testing.T) {
	payload := noteSavePayload("note-1", "d", 2200)
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.deleteFace": {payload},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	unconfirmed := execute(t, f.input(map[string]any{"action": "delete_face", "dir": "d", "faceId": "text", "mode": "permanent"}))
	requireFailure(t, unconfirmed, "永久删除不可恢复")
	if unconfirmed.Metadata["code"] != codeConfirmationRequired {
		t.Fatalf("metadata = %#v", unconfirmed.Metadata)
	}
	if calls := f.callList(); len(calls) != 0 {
		t.Fatalf("confirmation must fail before RPC: %#v", calls)
	}

	confirmed := execute(t, f.input(map[string]any{"action": "delete_face", "dir": "d", "faceId": "text", "mode": "permanent", "confirm": true}))
	requireSuccess(t, confirmed)
	if confirmed.Metadata["remainingFaces"] != 1 {
		t.Fatalf("metadata = %#v", confirmed.Metadata)
	}
	if !strings.Contains(confirmed.Content, "恢复") || !strings.Contains(confirmed.Content, "version list") {
		t.Fatalf("content must carry rescue hints: %q", confirmed.Content)
	}
}

// 反馈 #5：publish 幂等去重按成功返回。
func TestExecutePublishVersionSkipsUpToDate(t *testing.T) {
	for _, code := range []string{"", "ALREADY_UP_TO_DATE"} {
		f := newFixture(t, nil)
		f.setRepos(twoReposJSON(f.server.URL))
		f.mu.Lock()
		f.failures["hypercortex.notes.versions.publish"] = "当前内容与最新发布版本一致，无需重复发布"
		f.failureCodes["hypercortex.notes.versions.publish"] = code
		f.mu.Unlock()

		result := execute(t, f.input(map[string]any{"action": "publish_version", "dir": "d", "commitName": "初稿"}))
		requireSuccess(t, result)
		if result.Metadata["skipped"] != true || result.Metadata["code"] != "ALREADY_UP_TO_DATE" {
			t.Fatalf("code=%q metadata = %#v", code, result.Metadata)
		}
	}
}

// 反馈 #20：create_note 带 faces 时一步写入。
func TestExecuteCreateNoteWithFacesWritesContent(t *testing.T) {
	created := noteSavePayload("note-1", "Notes/2026-09/note-1", 1700)
	written := noteSavePayload("note-1", "Notes/2026-09/note-1", 1800)
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.create":    {created},
		"hypercortex.notes.saveFaces": {written},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action": "create_note",
		"title":  "新笔记",
		"faces": []any{
			map[string]any{"faceId": "text", "kind": "markdown", "content": "正文"},
		},
	}))
	requireSuccess(t, result)
	calls := f.callList()
	if len(calls) != 2 || calls[0].Method != "hypercortex.notes.create" || calls[1].Method != "hypercortex.notes.saveFaces" {
		t.Fatalf("calls = %#v", calls)
	}
	writeInput := calls[1].Params["input"].(map[string]any)
	if writeInput["id"] != "note-1" || writeInput["packageDir"] != "Notes/2026-09/note-1" {
		t.Fatalf("write input = %#v", writeInput)
	}
	if result.Metadata["facesWritten"] != 1 || result.Metadata["version"] != int64(1800) {
		t.Fatalf("metadata = %#v", result.Metadata)
	}
}

// 反馈 #20：append_note 读旧内容 → 补换行 → 写回，并支持 expectedVersion。
func TestExecuteAppendNoteConcatenatesContent(t *testing.T) {
	manifest := noteSavePayload("note-1", "d", 1700)["manifest"]
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.loadManifest": {manifest},
		"hypercortex.notes.loadFace":     {map[string]any{"id": "text", "noteId": "note-1", "face": map[string]any{"id": "text", "kind": "markdown", "title": "文本"}, "content": "旧一\n旧二", "exists": true}},
		"hypercortex.notes.saveFaces":    {noteSavePayload("note-1", "d", 1800)},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action":          "append_note",
		"dir":             "d",
		"content":         "新行",
		"expectedVersion": float64(1700),
	}))
	requireSuccess(t, result)
	params := f.callList()[2].Params
	face := params["input"].(map[string]any)["faces"].([]any)[0].(map[string]any)
	if face["content"] != "旧一\n旧二\n新行" {
		t.Fatalf("content = %#v", face["content"])
	}
	if params["expectedVersion"] != float64(1700) {
		t.Fatalf("expectedVersion = %#v", params["expectedVersion"])
	}
	if result.Metadata["appendedLines"] != 1 || result.Metadata["totalLines"] != 3 {
		t.Fatalf("metadata = %#v", result.Metadata)
	}
}

// 反馈 #35：write_note 省略 title / noteId 时沿用清单原值。
func TestExecuteWriteNoteFallsBackToExistingFields(t *testing.T) {
	manifest := noteSavePayload("note-1", "Notes/2026-09/note-1", 1700)["manifest"]
	manifest.(map[string]any)["title"] = "原标题"
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.tryReadManifest": {manifest},
		"hypercortex.notes.saveFaces":       {noteSavePayload("note-1", "Notes/2026-09/note-1", 1800)},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action": "write_note",
		"dir":    "Notes/2026-09/note-1",
		"faces":  []any{map[string]any{"kind": "markdown", "content": "正文"}},
	}))
	requireSuccess(t, result)
	noteInput := f.callList()[1].Params["input"].(map[string]any)
	if noteInput["title"] != "原标题" || noteInput["id"] != "note-1" {
		t.Fatalf("note input = %#v", noteInput)
	}
	if result.Metadata["titleChanged"] != false {
		t.Fatalf("metadata = %#v", result.Metadata)
	}
}

// 空写入守卫：什么都没提交的 write_note 在本地快速失败（INVALID_ARGUMENT），
// 一个 RPC 都不发——绝不无谓推进 updatedAtMs 破坏调用方的乐观锁。
func TestExecuteWriteNoteRejectsEmptyNoOp(t *testing.T) {
	f := newFixture(t, nil)
	f.setRepos(twoReposJSON(f.server.URL))

	cases := []map[string]any{
		{"action": "write_note", "dir": "Notes/2026-09/note-1"},
		{"action": "write_note", "noteId": "note-1"},
		{"action": "write_note", "dir": "Notes/2026-09/note-1", "expectedVersion": float64(1700)},
		{"action": "write_note", "dir": "Notes/2026-09/note-1", "faceKinds": []any{}},
	}
	for _, arguments := range cases {
		result := execute(t, f.input(arguments))
		if result.Status != StatusFailed {
			t.Fatalf("arguments=%#v status = %s", arguments, result.Status)
		}
		if result.Metadata["code"] != CodeInvalidArgument {
			t.Fatalf("arguments=%#v metadata = %#v", arguments, result.Metadata)
		}
		if !strings.Contains(result.Content, "未提交任何变更（title / noteDescription / tags / faces 至少提供一个）") {
			t.Fatalf("arguments=%#v content = %q", arguments, result.Content)
		}
	}
	if calls := f.callList(); len(calls) != 0 {
		t.Fatalf("empty write must fail before any RPC: %#v", calls)
	}
}

// 合法的最小变更（只改一项）必须照常写入：空写入守卫不能误伤部分更新。
func TestExecuteWriteNoteAllowsSingleFieldChanges(t *testing.T) {
	cases := []struct {
		name      string
		arguments map[string]any
		assert    func(t *testing.T, noteInput map[string]any)
	}{
		{
			name:      "只改标题",
			arguments: map[string]any{"title": "新标题"},
			assert: func(t *testing.T, noteInput map[string]any) {
				if noteInput["title"] != "新标题" {
					t.Fatalf("title = %#v", noteInput["title"])
				}
			},
		},
		{
			name:      "只改简介",
			arguments: map[string]any{"noteDescription": "新简介"},
			assert: func(t *testing.T, noteInput map[string]any) {
				if noteInput["description"] != "新简介" {
					t.Fatalf("description = %#v", noteInput["description"])
				}
			},
		},
		{
			name:      "只改标签（清空）",
			arguments: map[string]any{"tags": []any{}},
			assert: func(t *testing.T, noteInput map[string]any) {
				tags, hasTags := noteInput["tags"]
				if !hasTags {
					t.Fatalf("tags must be submitted: %#v", noteInput)
				}
				if list, ok := tags.([]any); !ok || len(list) != 0 {
					t.Fatalf("tags = %#v", tags)
				}
			},
		},
		{
			name: "只写正文",
			arguments: map[string]any{"faces": []any{
				map[string]any{"kind": "markdown", "content": "正文"},
			}},
			assert: func(t *testing.T, noteInput map[string]any) {
				if faces, ok := noteInput["faces"].([]any); !ok || len(faces) != 1 {
					t.Fatalf("faces = %#v", noteInput["faces"])
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			manifest := noteSavePayload("note-1", "Notes/2026-09/note-1", 1700)["manifest"].(map[string]any)
			manifest["title"] = "原标题"
			f := newFixture(t, map[string][]any{
				"hypercortex.notes.tryReadManifest": {manifest},
				"hypercortex.notes.saveFaces":       {noteSavePayload("note-1", "Notes/2026-09/note-1", 1800)},
			})
			f.setRepos(twoReposJSON(f.server.URL))

			arguments := map[string]any{"action": "write_note", "dir": "Notes/2026-09/note-1"}
			for key, value := range tc.arguments {
				arguments[key] = value
			}
			result := execute(t, f.input(arguments))
			requireSuccess(t, result)
			calls := f.callList()
			if len(calls) != 2 || calls[1].Method != "hypercortex.notes.saveFaces" {
				t.Fatalf("calls = %#v", calls)
			}
			tc.assert(t, calls[1].Params["input"].(map[string]any))
		})
	}
}

// 反馈 #23：显式 expectedVersion 非正整数直接失败，且不发任何 RPC。
func TestExecuteExpectedVersionMustBePositive(t *testing.T) {
	f := newFixture(t, nil)
	f.setRepos(twoReposJSON(f.server.URL))

	cases := []map[string]any{
		{"action": "write_note", "dir": "d", "expectedVersion": 0},
		{"action": "patch_face", "dir": "d", "faceId": "text", "oldString": "a", "newString": "b", "expectedVersion": -1},
		{"action": "save_face_order", "dir": "d", "faceOrder": []any{"text"}, "expectedVersion": 0},
		{"action": "save_face_settings", "dir": "d", "faceId": "text", "settings": map[string]any{}, "expectedVersion": 0},
		{"action": "update_note_metadata", "dir": "d", "title": "t", "expectedVersion": -3},
		{"action": "append_note", "dir": "d", "content": "x", "expectedVersion": 0},
	}
	for _, arguments := range cases {
		result := execute(t, f.input(arguments))
		requireFailure(t, result, "expectedVersion")
		if result.Metadata["code"] != codeInvalidArgument {
			t.Fatalf("action=%v metadata = %#v", arguments["action"], result.Metadata)
		}
	}
	if calls := f.callList(); len(calls) != 0 {
		t.Fatalf("validation must fail before RPC: %#v", calls)
	}
}

// 反馈 #33：search_notes 显式 limit <= 0 / offset < 0 直接失败，metadata 回显分页参数。
func TestExecuteSearchNotesValidatesAndEchoesPaging(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.search.query": {map[string]any{"total": 0, "items": []any{}}},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	for _, arguments := range []map[string]any{
		{"action": "search_notes", "limit": 0},
		{"action": "search_notes", "limit": -1},
		{"action": "search_notes", "offset": -1},
	} {
		result := execute(t, f.input(arguments))
		requireFailure(t, result, "INVALID_ARGUMENT")
	}
	if calls := f.callList(); len(calls) != 0 {
		t.Fatalf("validation must fail before RPC: %#v", calls)
	}

	result := execute(t, f.input(map[string]any{"action": "search_notes", "limit": 5, "offset": 0}))
	requireSuccess(t, result)
	if result.Metadata["limit"] != 5 || result.Metadata["offset"] != 0 {
		t.Fatalf("metadata = %#v", result.Metadata)
	}
}

// 反馈 #5：version diff 输出逐面差异与增删行数摘要。
func TestExecuteDiffVersionsReportsChanges(t *testing.T) {
	manifest := map[string]any{
		"schemaVersion": 2, "id": "note-1", "title": "标题", "faceOrder": []any{"text"},
		"faces": map[string]any{"text": map[string]any{"id": "text", "kind": "markdown", "title": "文本", "file": "text.md"}},
	}
	from := map[string]any{
		"versionId": "v1", "noteId": "note-1", "packageDir": "d", "createdAtMs": 1000, "manifest": manifest,
		"faces": map[string]any{"text": map[string]any{"manifest": map[string]any{"id": "text", "kind": "markdown", "title": "文本"}, "content": "甲\n乙"}},
	}
	to := map[string]any{
		"versionId": "v2", "noteId": "note-1", "packageDir": "d", "createdAtMs": 2000, "manifest": manifest,
		"faces": map[string]any{"text": map[string]any{"manifest": map[string]any{"id": "text", "kind": "markdown", "title": "文本"}, "content": "甲\n丙"}},
	}
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.loadManifest":  {manifest},
		"hypercortex.notes.versions.load": {from, to},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{"action": "diff_versions", "dir": "d", "from": "v1", "to": "v2"}))
	requireSuccess(t, result)
	if !strings.Contains(result.Content, "-乙") || !strings.Contains(result.Content, "+丙") {
		t.Fatalf("content = %q", result.Content)
	}
	if result.Metadata["addedLines"] != 1 || result.Metadata["removedLines"] != 1 || result.Metadata["changedFaceCount"] != 1 {
		t.Fatalf("metadata = %#v", result.Metadata)
	}
}

// 反馈 #25 / #33：runner 的动作元数据导出。
func TestActionRequiredArgumentsAreDeclared(t *testing.T) {
	for action := range actionRequiredArguments {
		if _, ok := actionArgumentNames[action]; !ok {
			t.Fatalf("required arguments declared for unknown action %q", action)
		}
	}
	f := newFixture(t, nil)
	f.setRepos(twoReposJSON(f.server.URL))
	result := execute(t, f.input(map[string]any{"action": "diff_versions", "dir": "d"}))
	requireFailure(t, result, "missing required argument(s)")
	if !strings.Contains(result.Content, "from") || !strings.Contains(result.Content, "to") {
		t.Fatalf("all missing arguments must be named: %q", result.Content)
	}
}

func TestExecuteListFaceKindsRendersKinds(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.listFacePlugins": {[]any{
			map[string]any{"kind": "markdown", "label": "文本", "defaultFaceId": "text", "defaultFileName": "text.md"},
			map[string]any{"kind": "html", "label": "HTML", "defaultFaceId": "html", "defaultFileName": "html.html", "settings": []any{
				map[string]any{"key": "displayMode", "kind": "enum", "label": "HTML 面显示方式", "default": "fixed-fit", "options": []any{
					map[string]any{"value": "natural", "label": "自然撑开"},
					map[string]any{"value": "fit-window", "label": "随窗口自适应"},
					map[string]any{"value": "fixed-fit", "label": "固定视口缩放"},
				}},
				map[string]any{"key": "fixedScale", "kind": "number", "label": "HTML 面缩放比例", "default": 0.95, "min": 0.25, "max": 2, "step": 0.01},
			}},
		}},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{"action": "list_face_kinds"}))

	requireSuccess(t, result)
	for _, fragment := range []string{
		"文本（markdown）", "HTML（html）", "默认面 id：text",
		"设置：无",
		"设置项 displayMode（enum）", "默认 fixed-fit", "可选 natural/fit-window/fixed-fit",
		"设置项 fixedScale（number）", "默认 0.95", "范围 0.25~2",
	} {
		if !strings.Contains(result.Content, fragment) {
			t.Fatalf("content %q missing %q", result.Content, fragment)
		}
	}
	calls := f.callList()
	if len(calls) != 1 || calls[0].Method != "hypercortex.notes.listFacePlugins" {
		t.Fatalf("calls = %#v", calls)
	}
	if auth := f.authList(); len(auth) != 1 || auth[0] != "Bearer key-notes" {
		t.Fatalf("auth = %#v", auth)
	}
}

func TestExecuteCreateNoteSendsInputAndRendersVersion(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.create": {noteSavePayload("note-1", "Notes/2026-09/note-1", 1700)},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action":          "create_note",
		"title":           "新笔记",
		"noteDescription": "简介",
		"tags":            []any{"甲", "乙"},
		"faceKinds":       []any{"markdown"},
	}))

	requireSuccess(t, result)
	calls := f.callList()
	if len(calls) != 1 {
		t.Fatalf("calls = %#v", calls)
	}
	noteInput, _ := calls[0].Params["input"].(map[string]any)
	if noteInput["title"] != "新笔记" || noteInput["description"] != "简介" {
		t.Fatalf("note input = %#v", noteInput)
	}
	tags, _ := noteInput["tags"].([]any)
	if len(tags) != 2 || tags[0] != "甲" {
		t.Fatalf("tags = %#v", noteInput["tags"])
	}
	if _, ok := calls[0].Params["scope"]; ok {
		t.Fatalf("params must not carry scope: %#v", calls[0].Params)
	}
	for _, fragment := range []string{"noteId：note-1", "dir：Notes/2026-09/note-1", "version=1700"} {
		if !strings.Contains(result.Content, fragment) {
			t.Fatalf("content %q missing %q", result.Content, fragment)
		}
	}
}

func TestExecuteWriteNoteSendsFacesAndExpectedVersion(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.tryReadManifest": {noteSavePayload("note-1", "Notes/2026-09/note-1", 1700)["manifest"]},
		"hypercortex.notes.saveFaces":       {noteSavePayload("note-1", "Notes/2026-09/note-1", 1800)},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action":          "write_note",
		"dir":             "Notes/2026-09/note-1",
		"noteId":          "note-1",
		"title":           "标题",
		"noteDescription": "简介",
		"expectedVersion": float64(1700),
		"faces": []any{
			map[string]any{"faceId": "text", "kind": "markdown", "content": "正文"},
		},
	}))

	requireSuccess(t, result)
	calls := f.callList()
	if len(calls) != 2 || calls[0].Method != "hypercortex.notes.tryReadManifest" || calls[1].Method != "hypercortex.notes.saveFaces" {
		t.Fatalf("calls = %#v", calls)
	}
	params := calls[1].Params
	if params["expectedVersion"] != float64(1700) {
		t.Fatalf("expectedVersion = %#v", params["expectedVersion"])
	}
	noteInput, _ := params["input"].(map[string]any)
	if noteInput["id"] != "note-1" || noteInput["packageDir"] != "Notes/2026-09/note-1" || noteInput["title"] != "标题" {
		t.Fatalf("note input = %#v", noteInput)
	}
	faces, _ := noteInput["faces"].([]any)
	if len(faces) != 1 {
		t.Fatalf("faces = %#v", noteInput["faces"])
	}
	face, _ := faces[0].(map[string]any)
	if face["kind"] != "markdown" || face["content"] != "正文" {
		t.Fatalf("face = %#v", face)
	}
	if !strings.Contains(result.Content, "version=1800") {
		t.Fatalf("content = %q", result.Content)
	}
}

func TestExecuteWriteNoteRejectsUnknownFaceFields(t *testing.T) {
	f := newFixture(t, nil)
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action": "write_note",
		"dir":    "d",
		"noteId": "n",
		"title":  "t",
		"faces": []any{
			map[string]any{"kind": "markdown", "content": "x", "oops": 1},
		},
	}))

	requireFailure(t, result, "unknown field")
	if calls := f.callList(); len(calls) != 0 {
		t.Fatalf("calls = %#v", calls)
	}
}

func TestExecuteWriteNoteRejectsMissingNote(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.tryReadManifest": {nil},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action": "write_note",
		"dir":    "Notes/2026-09/ghost",
		"noteId": "ghost",
		"title":  "标题",
	}))

	requireFailure(t, result, "笔记不存在")
	if !strings.Contains(result.Content, "create_note") {
		t.Fatalf("failure should point to create_note: %q", result.Content)
	}
	calls := f.callList()
	if len(calls) != 1 || calls[0].Method != "hypercortex.notes.tryReadManifest" {
		t.Fatalf("save must not be called: %#v", calls)
	}
}

func TestExecuteWriteNoteRejectsOwnerMismatch(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.tryReadManifest": {noteSavePayload("owner-a", "Notes/2026-09/owner-a", 1700)["manifest"]},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action": "write_note",
		"dir":    "Notes/2026-09/owner-a",
		"noteId": "owner-b",
		"title":  "标题",
	}))

	requireFailure(t, result, "归属不匹配")
}

func TestExecutePatchFaceKeepsRawText(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.patchFace": {noteSavePayload("note-1", "Notes/2026-09/note-1", 1900)},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action":          "patch_face",
		"dir":             "Notes/2026-09/note-1",
		"faceId":          "text",
		"oldString":       "  spaced old  ",
		"newString":       "  spaced new  ",
		"replaceAll":      true,
		"expectedVersion": float64(1800),
	}))

	requireSuccess(t, result)
	params := f.callList()[0].Params
	if params["oldString"] != "  spaced old  " || params["newString"] != "  spaced new  " {
		t.Fatalf("raw text not preserved: %#v", params)
	}
	if params["replaceAll"] != true || params["expectedVersion"] != float64(1800) {
		t.Fatalf("params = %#v", params)
	}
}

func TestExecutePatchFaceRequiresNewString(t *testing.T) {
	f := newFixture(t, nil)
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action":    "patch_face",
		"dir":       "d",
		"faceId":    "text",
		"oldString": "old",
	}))

	requireFailure(t, result, "newString")
}

func TestExecuteSaveFaceOrderAndSettings(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.saveFaceOrder":    {noteSavePayload("note-1", "d", 2000)},
		"hypercortex.notes.saveFaceSettings": {noteSavePayload("note-1", "d", 2100)},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	order := execute(t, f.input(map[string]any{
		"action":          "save_face_order",
		"dir":             "d",
		"faceOrder":       []any{"html", "text"},
		"expectedVersion": float64(1900),
	}))
	requireSuccess(t, order)
	orderParams := f.callList()[0].Params
	faceOrder, _ := orderParams["faceOrder"].([]any)
	if len(faceOrder) != 2 || faceOrder[0] != "html" || orderParams["expectedVersion"] != float64(1900) {
		t.Fatalf("order params = %#v", orderParams)
	}

	settings := execute(t, f.input(map[string]any{
		"action":          "save_face_settings",
		"dir":             "d",
		"faceId":          "html",
		"settings":        map[string]any{"fixedScale": nil, "displayMode": "natural"},
		"expectedVersion": float64(2000),
	}))
	requireSuccess(t, settings)
	settingsParams := f.callList()[1].Params
	patch, _ := settingsParams["settings"].(map[string]any)
	if _, ok := patch["fixedScale"]; !ok || patch["displayMode"] != "natural" {
		t.Fatalf("settings = %#v", patch)
	}
}

func TestExecuteSaveFaceOrderRequiresNonEmptyList(t *testing.T) {
	f := newFixture(t, nil)
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action":    "save_face_order",
		"dir":       "d",
		"faceOrder": []any{},
	}))

	requireFailure(t, result, "faceOrder")
}

func TestExecuteDeleteFaceModes(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.deleteFace": {noteSavePayload("note-1", "d", 2200)},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action": "delete_face",
		"dir":    "d",
		"faceId": "html",
		"mode":   "trash",
	}))
	requireSuccess(t, result)
	params := f.callList()[0].Params
	if params["mode"] != "trash" || params["faceId"] != "html" {
		t.Fatalf("params = %#v", params)
	}
	if _, ok := params["expectedVersion"]; ok {
		t.Fatalf("delete_face must not send expectedVersion: %#v", params)
	}

	bad := execute(t, f.input(map[string]any{
		"action": "delete_face",
		"dir":    "d",
		"faceId": "html",
		"mode":   "weird",
	}))
	requireFailure(t, bad, "mode")
}

func TestExecutePublishVersion(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.versions.publish": {map[string]any{
			"versionId":   "v_20260930_1",
			"commitName":  "初稿",
			"createdAtMs": 1700,
			"title":       "标题",
		}},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action":     "publish_version",
		"dir":        "Notes/2026-09/note-1",
		"commitName": "初稿",
	}))

	requireSuccess(t, result)
	for _, fragment := range []string{"版本 id：v_20260930_1", "提交名：初稿"} {
		if !strings.Contains(result.Content, fragment) {
			t.Fatalf("content %q missing %q", result.Content, fragment)
		}
	}
}

func TestExecuteUpdateNoteMetadataPatchSemantics(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.updateMetadata": {map[string]any{
			"version": 2300,
			"changed": true,
			"meta": map[string]any{
				"id": "note-1", "title": "新标题", "description": "", "dir": "d", "createdAtMs": 1000, "updatedAtMs": 2300,
			},
		}},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action":          "update_note_metadata",
		"dir":             "d",
		"title":           "新标题",
		"expectedVersion": float64(2200),
	}))

	requireSuccess(t, result)
	params := f.callList()[0].Params
	metadata, _ := params["metadata"].(map[string]any)
	if len(metadata) != 1 || metadata["title"] != "新标题" {
		t.Fatalf("metadata = %#v", metadata)
	}
	if params["expectedVersion"] != float64(2200) {
		t.Fatalf("expectedVersion = %#v", params["expectedVersion"])
	}

	empty := execute(t, f.input(map[string]any{"action": "update_note_metadata", "dir": "d"}))
	requireFailure(t, empty, "at least one")
}

func TestExecuteUpdateNoteMetadataAllowsClearingDescription(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.updateMetadata": {map[string]any{"version": 2400, "changed": true}},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action":          "update_note_metadata",
		"dir":             "d",
		"noteDescription": "",
	}))

	requireSuccess(t, result)
	metadata, _ := f.callList()[0].Params["metadata"].(map[string]any)
	value, ok := metadata["description"]
	if !ok || value != "" {
		t.Fatalf("metadata = %#v", metadata)
	}
}

func TestExecuteUploadAssetsWaitsAndRendersMarkers(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.assets.upload.sync": {[]any{
			map[string]any{"assetId": "abc123", "ext": "png", "kind": "image", "name": "图", "marker": "{{asset:abc123.png||320}}"},
		}},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action": "upload_assets",
		"files": []any{
			map[string]any{"path": `C:\tmp\图.png`, "displayName": "图"},
		},
	}))

	requireSuccess(t, result)
	for _, fragment := range []string{"assetId：abc123", "引用标记：{{asset:abc123.png||320}}"} {
		if !strings.Contains(result.Content, fragment) {
			t.Fatalf("content %q missing %q", result.Content, fragment)
		}
	}
	files, _ := f.callList()[0].Params["files"].([]any)
	if len(files) != 1 {
		t.Fatalf("files = %#v", files)
	}
	entry, _ := files[0].(map[string]any)
	if entry["path"] != `C:\tmp\图.png` || entry["displayName"] != "图" {
		t.Fatalf("file entry = %#v", entry)
	}
}

// 上传结果的 reused 可观测性：首次上传 reused=false，重复内容 reused=true；
// data.items / metadata.items 与 reusedCount 三处一致，人读正文追加复用说明。
func TestExecuteUploadAssetsCarriesReusedFlag(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.assets.upload.sync": {
			[]any{map[string]any{"assetId": "abc", "ext": "png", "kind": "image", "name": "图", "marker": "{{asset:abc.png}}", "reused": false}},
			[]any{map[string]any{"assetId": "abc", "ext": "png", "kind": "image", "name": "图", "marker": "{{asset:abc.png}}", "reused": true}},
		},
	})
	f.setRepos(twoReposJSON(f.server.URL))
	arguments := map[string]any{
		"action": "upload_assets",
		"files":  []any{map[string]any{"path": `C:\tmp\图.png`}},
	}

	first := execute(t, f.input(arguments))
	requireSuccess(t, first)
	for _, items := range []any{first.Metadata["items"], first.Metadata["data"].(map[string]any)["items"]} {
		list, _ := items.([]map[string]any)
		if len(list) != 1 || list[0]["reused"] != false {
			t.Fatalf("first upload items = %#v", items)
		}
	}
	for _, value := range []any{first.Metadata["reusedCount"], first.Metadata["data"].(map[string]any)["reusedCount"]} {
		if value != 0 {
			t.Fatalf("first upload reusedCount = %#v", value)
		}
	}

	second := execute(t, f.input(arguments))
	requireSuccess(t, second)
	for _, items := range []any{second.Metadata["items"], second.Metadata["data"].(map[string]any)["items"]} {
		list, _ := items.([]map[string]any)
		if len(list) != 1 || list[0]["reused"] != true {
			t.Fatalf("duplicate upload items = %#v", items)
		}
	}
	for _, value := range []any{second.Metadata["reusedCount"], second.Metadata["data"].(map[string]any)["reusedCount"]} {
		if value != 1 {
			t.Fatalf("duplicate upload reusedCount = %#v", value)
		}
	}
	if !strings.Contains(second.Content, "（内容已存在，复用已有附件）") {
		t.Fatalf("duplicate upload content = %q", second.Content)
	}
	if strings.Contains(first.Content, "（内容已存在，复用已有附件）") {
		t.Fatalf("first upload must not claim reuse: %q", first.Content)
	}
}

func TestExecuteUploadAssetsRejectsMissingPath(t *testing.T) {
	f := newFixture(t, nil)
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action": "upload_assets",
		"files":  []any{map[string]any{"displayName": "无路径"}},
	}))

	requireFailure(t, result, "path")
}

func TestExecuteUpdateAssetMetadata(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.assets.updateMetadata": {map[string]any{
			"assetId": "abc", "ext": "png", "name": "abc.png", "displayName": "新名字", "tags": []any{"甲"}, "updatedAtMs": 1700,
		}},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action":      "update_asset_metadata",
		"assetId":     "abc",
		"ext":         "png",
		"displayName": "新名字",
		"tags":        []any{"甲"},
	}))

	requireSuccess(t, result)
	params := f.callList()[0].Params
	metadata, _ := params["metadata"].(map[string]any)
	if metadata["displayName"] != "新名字" || params["ext"] != "png" {
		t.Fatalf("params = %#v", params)
	}
	if remark, ok := metadata["remark"]; !ok || remark != "" {
		t.Fatalf("remark must be submitted as empty string: %#v", metadata)
	}
	if tags, ok := metadata["tags"]; !ok || tags == nil {
		t.Fatalf("tags must be submitted (possibly empty): %#v", metadata)
	}
	if !strings.Contains(result.Content, "新名字") {
		t.Fatalf("content = %q", result.Content)
	}
}

func TestExecuteCreateFavoriteFolder(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.favorites.createFolder": {map[string]any{
			"version": 3000, "folderId": "f_new", "parentId": "root",
		}},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action":            "create_favorite_folder",
		"title":             "新夹",
		"folderDescription": "说明",
		"expectedVersion":   float64(2900),
	}))

	requireSuccess(t, result)
	params := f.callList()[0].Params
	if params["title"] != "新夹" || params["description"] != "说明" || params["expectedVersion"] != float64(2900) {
		t.Fatalf("params = %#v", params)
	}
	if _, ok := params["parentId"]; ok {
		t.Fatalf("empty parent must not be sent: %#v", params)
	}
	if !strings.Contains(result.Content, "folderId=f_new") {
		t.Fatalf("content = %q", result.Content)
	}
}

func TestExecuteUpdateFavoriteFolder(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.favorites.updateFolder": {map[string]any{"version": 3100, "folderId": "f_1", "changed": false}},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action":   "update_favorite_folder",
		"folderId": "f_1",
		"title":    "改名",
	}))

	requireSuccess(t, result)
	patch, _ := f.callList()[0].Params["patch"].(map[string]any)
	if len(patch) != 1 || patch["title"] != "改名" {
		t.Fatalf("patch = %#v", patch)
	}
	if !strings.Contains(result.Content, "changed=false") {
		t.Fatalf("content = %q", result.Content)
	}

	empty := execute(t, f.input(map[string]any{"action": "update_favorite_folder", "folderId": "f_1"}))
	requireFailure(t, empty, "at least one")
}

func TestExecuteAddRemoveMoveFavoriteItem(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.favorites.addItem":    {map[string]any{"version": 3200, "refId": "ref_1", "folderId": "f_1"}},
		"hypercortex.favorites.removeItem": {map[string]any{"version": 3300, "folderId": "f_1"}},
		"hypercortex.favorites.moveItem":   {map[string]any{"version": 3400, "refId": "ref_2", "fromFolderId": "f_1", "toFolderId": "f_2"}},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	add := execute(t, f.input(map[string]any{
		"action":   "add_favorite_item",
		"folderId": "f_1",
		"kind":     "note",
		"targetId": "note-1",
	}))
	requireSuccess(t, add)
	addParams := f.callList()[0].Params
	if addParams["kind"] != "note" || addParams["targetId"] != "note-1" {
		t.Fatalf("add params = %#v", addParams)
	}

	remove := execute(t, f.input(map[string]any{
		"action":   "remove_favorite_item",
		"folderId": "f_1",
		"kind":     "asset",
		"targetId": "abc.png",
	}))
	requireSuccess(t, remove)

	move := execute(t, f.input(map[string]any{
		"action":       "move_favorite_item",
		"fromFolderId": "f_1",
		"toFolderId":   "f_2",
		"kind":         "folder",
		"targetId":     "f_3",
	}))
	requireSuccess(t, move)
	moveParams := f.callList()[2].Params
	if moveParams["fromFolderId"] != "f_1" || moveParams["toFolderId"] != "f_2" {
		t.Fatalf("move params = %#v", moveParams)
	}

	bad := execute(t, f.input(map[string]any{
		"action":   "add_favorite_item",
		"folderId": "f_1",
		"kind":     "weird",
		"targetId": "x",
	}))
	requireFailure(t, bad, "kind")
}

// 收藏写入的 resolvedTargetId 可观测性：附件裸 hash 提交时，
// 后端返回的规范标识 <hash>.<ext> 同时出现在 facts（targetId）、metadata 与人读正文中。
func TestExecuteFavoriteAssetWritesEchoResolvedTargetID(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.favorites.addItem": {
			map[string]any{"version": 3200, "refId": "ref_1", "folderId": "f_1", "resolvedTargetId": "abc123.png"},
			map[string]any{"version": 3500, "refId": "ref_3", "folderId": "f_1"},
		},
		"hypercortex.favorites.removeItem": {map[string]any{"version": 3300, "folderId": "f_1", "resolvedTargetId": "abc123.png"}},
		"hypercortex.favorites.moveItem":   {map[string]any{"version": 3400, "refId": "ref_2", "fromFolderId": "f_1", "toFolderId": "f_2", "resolvedTargetId": "abc123.png"}},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	cases := []struct {
		name      string
		arguments map[string]any
	}{
		{"add", map[string]any{"action": "add_favorite_item", "folderId": "f_1", "kind": "asset", "targetId": "abc123"}},
		{"remove", map[string]any{"action": "remove_favorite_item", "folderId": "f_1", "kind": "asset", "targetId": "abc123"}},
		{"move", map[string]any{"action": "move_favorite_item", "fromFolderId": "f_1", "toFolderId": "f_2", "kind": "asset", "targetId": "abc123"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := execute(t, f.input(tc.arguments))
			requireSuccess(t, result)
			metadata := result.Metadata
			if metadata["resolvedTargetId"] != "abc123.png" {
				t.Fatalf("metadata = %#v", metadata)
			}
			if metadata["targetId"] != "abc123.png" {
				t.Fatalf("targetId must echo resolved id: %#v", metadata)
			}
			if !strings.Contains(result.Content, "条目：asset abc123.png") {
				t.Fatalf("content = %q", result.Content)
			}
			if !strings.Contains(result.Content, "提交标识：abc123（已归一为 abc123.png，与入库身份一致）") {
				t.Fatalf("content = %q", result.Content)
			}
			list := f.callList()
			last := list[len(list)-1].Params
			if last["targetId"] != "abc123" {
				t.Fatalf("request must keep submitted bare hash: %#v", last)
			}
		})
	}

	// 非附件条目即使后端不返回 resolvedTargetId 也照常展示提交值（完全向后兼容）。
	noteAdd := execute(t, f.input(map[string]any{
		"action": "add_favorite_item", "folderId": "f_1", "kind": "note", "targetId": "note-1",
	}))
	requireSuccess(t, noteAdd)
	if _, has := noteAdd.Metadata["resolvedTargetId"]; has {
		t.Fatalf("note kind must not carry resolvedTargetId: %#v", noteAdd.Metadata)
	}
	if !strings.Contains(noteAdd.Content, "条目：note note-1") {
		t.Fatalf("content = %q", noteAdd.Content)
	}
}

func TestExecuteWriterRejectsUnknownArguments(t *testing.T) {
	f := newFixture(t, nil)
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{"action": "update_note_metadata", "dir": "d", "summary": "未知参数"}))

	requireFailure(t, result, "unknown argument")
	if calls := f.callList(); len(calls) != 0 {
		t.Fatalf("calls = %#v", calls)
	}
}

func TestExecuteAcceptsDescriptionConvention(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.updateMetadata": {map[string]any{"version": 2300, "changed": true}},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action":      "update_note_metadata",
		"dir":         "d",
		"title":       "新标题",
		"description": "用户要求更新标题",
	}))

	requireSuccess(t, result)
	if result.Metadata["description"] != "用户要求更新标题" {
		t.Fatalf("metadata = %#v", result.Metadata)
	}
}

func TestExecuteSaveFaceSettingsEchoesSavedSettings(t *testing.T) {
	payload := noteSavePayload("note-1", "d", 2100)
	payload["manifest"].(map[string]any)["faces"].(map[string]any)["html"] = map[string]any{
		"id": "html", "kind": "html", "title": "HTML", "file": "html-view.html",
		"settings": map[string]any{"displayMode": "natural", "fixedScale": 0.8},
	}
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.saveFaceSettings": {payload},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{
		"action":   "save_face_settings",
		"dir":      "d",
		"faceId":   "html",
		"settings": map[string]any{"displayMode": "natural", "fixedScale": 0.8},
	}))

	requireSuccess(t, result)
	for _, fragment := range []string{"当前设置：displayMode=natural，fixedScale=0.8", "settings=displayMode=natural"} {
		if !strings.Contains(result.Content, fragment) {
			t.Fatalf("content %q missing %q", result.Content, fragment)
		}
	}
}

func TestExecuteWriterFailureCarriesEnvelope(t *testing.T) {
	f := newFixture(t, map[string][]any{
		"hypercortex.notes.tryReadManifest": {noteSavePayload("note-1", "Notes/2026-09/note-1", 2)["manifest"]},
	})
	f.setRepos(twoReposJSON(f.server.URL))
	f.mu.Lock()
	f.failures["hypercortex.notes.saveFaces"] = "笔记版本不匹配：期望版本 1，当前版本 2"
	f.failureCodes["hypercortex.notes.saveFaces"] = "VERSION_CONFLICT"
	f.mu.Unlock()

	result := execute(t, f.input(map[string]any{
		"action": "write_note",
		"dir":    "Notes/2026-09/note-1",
		"noteId": "note-1",
		"faces":  []any{map[string]any{"kind": "markdown", "content": "正文"}},
	}))

	requireFailure(t, result, "版本不匹配")
	for _, fragment := range []string{"[hyp]", "action=write_note", "repo=notes", "dir=Notes/2026-09/note-1", "code=VERSION_CONFLICT"} {
		if !strings.Contains(result.Content, fragment) {
			t.Fatalf("content %q missing %q", result.Content, fragment)
		}
	}
}

func TestExecuteSurfacesBackendErrors(t *testing.T) {
	f := newFixture(t, nil)
	f.setRepos(twoReposJSON(f.server.URL))
	f.mu.Lock()
	f.failures["hypercortex.notes.create"] = "笔记版本不匹配：期望版本 1，当前版本 2"
	f.mu.Unlock()

	result := execute(t, f.input(map[string]any{"action": "create_note", "title": "t"}))

	requireFailure(t, result, "版本不匹配")
}

func TestAllActionsCountMatchesMergedReaderAndWriter(t *testing.T) {
	actions := AllActions()
	if len(actions) != 29 {
		t.Fatalf("expected 29 merged actions (12 read + 17 write), got %d: %v", len(actions), actions)
	}
	for _, action := range []string{ActionListFaces, ActionDiffVersions, ActionAppendNote} {
		found := false
		for _, candidate := range actions {
			if candidate == action {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("AllActions() missing %q: %v", action, actions)
		}
	}
}

func TestActionParamNamesExposesDeclaredArguments(t *testing.T) {
	names, ok := ActionParamNames("APPEND_NOTE")
	if !ok {
		t.Fatal("append_note must be a known action")
	}
	joined := strings.Join(names, ",")
	for _, want := range []string{"dir", "noteId", "faceId", "content", "expectedVersion"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("append_note params %v missing %q", names, want)
		}
	}
	// 返回副本，调用方修改不得污染注册表。
	names[0] = "mutated"
	again, _ := ActionParamNames("append_note")
	if again[0] == "mutated" {
		t.Fatal("ActionParamNames must return a copy")
	}
	if _, ok := ActionParamNames("bogus_action"); ok {
		t.Fatal("unknown action must report false")
	}
	if names, ok := ActionParamNames("list_favorites"); !ok || strings.Join(names, ",") != "folderId,depth,foldersOnly,fields,tags" {
		t.Fatalf("list_favorites params = %v, %v", names, ok)
	}
}
