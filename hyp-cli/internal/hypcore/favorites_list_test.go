package hypcore

import (
	"strings"
	"testing"
)

// favoriteListFixtureDoc 是渐进式展开测试用的收藏夹文档：
// 根下挂设计 / 待办 / 空夹三个子夹，设计下再挂嵌套夹，并带附件与一条缺失笔记引用。
func favoriteListFixtureDoc() map[string]any {
	return map[string]any{
		"version":      1,
		"rootFolderId": "root",
		"updatedAtMs":  3000,
		"folders": map[string]any{
			"root":   map[string]any{"id": "root", "title": "根目录", "description": "根说明"},
			"design": map[string]any{"id": "design", "title": "设计", "description": "设计说明"},
			"todo":   map[string]any{"id": "todo", "title": "待办"},
			"empty":  map[string]any{"id": "empty", "title": "空夹"},
			"nested": map[string]any{"id": "nested", "title": "嵌套"},
		},
		"refsByFolderId": map[string]any{
			"root": []any{
				map[string]any{"id": "r-design", "folderId": "root", "kind": "folder", "targetId": "design"},
				map[string]any{"id": "r-todo", "folderId": "root", "kind": "folder", "targetId": "todo"},
				map[string]any{"id": "r-empty", "folderId": "root", "kind": "folder", "targetId": "empty"},
				map[string]any{"id": "r-root-note", "folderId": "root", "kind": "note", "targetId": "note-root"},
			},
			"design": []any{
				map[string]any{"id": "r-nested", "folderId": "design", "kind": "folder", "targetId": "nested"},
				map[string]any{"id": "r-note-a", "folderId": "design", "kind": "note", "targetId": "note-a"},
				map[string]any{"id": "r-note-ghost", "folderId": "design", "kind": "note", "targetId": "note-ghost"},
				map[string]any{"id": "r-asset", "folderId": "design", "kind": "asset", "targetId": "a.png"},
			},
			"nested": []any{
				map[string]any{"id": "r-note-b", "folderId": "nested", "kind": "note", "targetId": "note-b"},
			},
			"todo": []any{
				map[string]any{"id": "r-note-c", "folderId": "todo", "kind": "note", "targetId": "note-c"},
			},
			"empty": []any{},
		},
	}
}

// favoriteListFixtureNotes 是新版服务端返回的笔记索引：tags 字段始终是数组。
func favoriteListFixtureNotes() map[string]any {
	return map[string]any{
		"version": 2,
		"notes": map[string]any{
			"note-root": map[string]any{"id": "note-root", "title": "根笔记", "description": "根简介", "tags": []any{"通用"}, "dir": "Notes/2026-12/note-root"},
			"note-a":    map[string]any{"id": "note-a", "title": "设计甲", "description": "甲简介", "tags": []any{"设计", "待办"}, "dir": "Notes/2026-12/note-a"},
			"note-b":    map[string]any{"id": "note-b", "title": "嵌套乙", "description": "乙简介", "tags": []any{"设计"}, "dir": "Notes/2026-12/note-b"},
			"note-c":    map[string]any{"id": "note-c", "title": "待办丙", "description": "丙简介", "tags": []any{"待办"}, "dir": "Notes/2026-12/note-c"},
		},
	}
}

// favoriteListFixture 装配收藏夹文档与笔记索引两份 mock 响应。
func favoriteListFixture(t *testing.T) *fixture {
	f := newFixture(t, map[string][]any{
		"hypercortex.favorites.tryLoad": {favoriteListFixtureDoc()},
		"hypercortex.notes.loadIndex":   {favoriteListFixtureNotes()},
	})
	f.setRepos(twoReposJSON(f.server.URL))
	return f
}

// favoriteListData 取出结果中的结构化 data。
func favoriteListData(t *testing.T, result ExecutionOutput) map[string]any {
	t.Helper()
	requireSuccess(t, result)
	data, ok := result.Metadata["data"].(map[string]any)
	if !ok {
		t.Fatalf("missing structured data: %#v", result.Metadata)
	}
	return data
}

// favoriteListKeys 返回 map 的键集合，便于断言裁剪范围。
func favoriteListKeys(data map[string]any) map[string]bool {
	out := map[string]bool{}
	for key := range data {
		out[key] = true
	}
	return out
}

func TestListFavoritesDepthFoldsSubtrees(t *testing.T) {
	cases := []struct {
		depth     int
		fragments []string
		missing   []string
	}{
		{
			depth:     0,
			fragments: []string{"### 根目录（root）（已折叠：4 子夹，4 篇笔记，1 个附件）"},
			missing:   []string{"设计", "根笔记"},
		},
		{
			depth: 1,
			fragments: []string{
				"- 收藏夹：设计（design）（已折叠：1 子夹，2 篇笔记，1 个附件）",
				"- 收藏夹：待办（todo）（已折叠：0 子夹，1 篇笔记）",
				"- 收藏夹：空夹（empty）（已折叠：空）",
				"- 笔记：根笔记（note-root）",
			},
			missing: []string{"嵌套", "设计甲"},
		},
		{
			depth: 2,
			fragments: []string{
				"  - 收藏夹：嵌套（nested）（已折叠：0 子夹，1 篇笔记）",
				"  - 笔记：设计甲（note-a）",
			},
			missing: []string{"嵌套乙"},
		},
	}
	for _, tc := range cases {
		f := favoriteListFixture(t)
		result := execute(t, f.input(map[string]any{"action": "list_favorites", "depth": tc.depth}))
		data := favoriteListData(t, result)
		for _, fragment := range tc.fragments {
			if !strings.Contains(result.Content, fragment) {
				t.Fatalf("depth=%d content missing %q:\n%s", tc.depth, fragment, result.Content)
			}
		}
		for _, fragment := range tc.missing {
			if strings.Contains(result.Content, fragment) {
				t.Fatalf("depth=%d content must not contain %q:\n%s", tc.depth, fragment, result.Content)
			}
		}
		if tc.depth == 0 {
			folded, _ := data["foldedFolders"].(map[string]any)
			root, _ := folded["root"].(map[string]any)
			if root["folderCount"] != float64(4) && root["folderCount"] != 4 {
				t.Fatalf("foldedFolders = %#v", folded)
			}
			if root["noteCount"] != float64(4) && root["noteCount"] != 4 {
				t.Fatalf("foldedFolders = %#v", folded)
			}
			if root["assetCount"] != float64(1) && root["assetCount"] != 1 {
				t.Fatalf("foldedFolders = %#v", folded)
			}
		}
	}
}

func TestListFavoritesFolderIDScopesTree(t *testing.T) {
	f := favoriteListFixture(t)
	result := execute(t, f.input(map[string]any{"action": "list_favorites", "folderId": "design"}))
	data := favoriteListData(t, result)
	if !strings.Contains(result.Content, "### 设计（design）") || !strings.Contains(result.Content, "嵌套乙") {
		t.Fatalf("content = %q", result.Content)
	}
	if strings.Contains(result.Content, "根笔记") || strings.Contains(result.Content, "待办丙") {
		t.Fatalf("content must stay inside design subtree: %q", result.Content)
	}

	folders, _ := data["folders"].(map[string]any)
	if keys := favoriteListKeys(folders); len(keys) != 2 || !keys["design"] || !keys["nested"] {
		t.Fatalf("data.folders = %#v", folders)
	}
	refs, _ := data["refsByFolderId"].(map[string]any)
	if keys := favoriteListKeys(refs); len(keys) != 2 || !keys["design"] || !keys["nested"] {
		t.Fatalf("data.refsByFolderId = %#v", refs)
	}
	notes, _ := data["notesById"].(map[string]any)
	if keys := favoriteListKeys(notes); len(keys) != 3 || keys["note-root"] || keys["note-c"] {
		t.Fatalf("data.notesById = %#v", notes)
	}
	if data["updatedAtMs"] != float64(3000) && data["updatedAtMs"] != int64(3000) {
		t.Fatalf("top-level updatedAtMs must stay the whole tree version: %#v", data["updatedAtMs"])
	}
	options, _ := data["options"].(map[string]any)
	if options["folderId"] != "design" || options["startFolderId"] != "design" {
		t.Fatalf("options = %#v", options)
	}
}

func TestListFavoritesUnknownFolderIDReportsFolderNotFound(t *testing.T) {
	f := favoriteListFixture(t)
	result := execute(t, f.input(map[string]any{"action": "list_favorites", "folderId": "ghost"}))
	requireFailure(t, result, "收藏夹不存在：ghost")
	if result.Metadata["code"] != CodeFolderNotFound {
		t.Fatalf("metadata = %#v", result.Metadata)
	}
}

func TestListFavoritesFoldersOnlyCountsWithoutIndexRPC(t *testing.T) {
	f := favoriteListFixture(t)
	result := execute(t, f.input(map[string]any{"action": "list_favorites", "foldersOnly": true}))
	data := favoriteListData(t, result)

	for _, fragment := range []string{
		"### 根目录（root）（直属 1 篇，共 5 篇；直属 3 夹，共 4 夹）",
		"- 收藏夹：设计（design）（直属 2 篇，共 3 篇；直属 1 夹，共 1 夹）",
		"- 收藏夹：待办（todo）（直属 1 篇，共 1 篇；直属 0 夹，共 0 夹）",
	} {
		if !strings.Contains(result.Content, fragment) {
			t.Fatalf("content missing %q:\n%s", fragment, result.Content)
		}
	}
	for _, fragment := range []string{"笔记：", "附件："} {
		if strings.Contains(result.Content, fragment) {
			t.Fatalf("folders-only must hide %q: %s", fragment, result.Content)
		}
	}
	// 无标签过滤的骨架模式不拉索引：计数完全来自收藏夹文档。
	calls := f.callList()
	if len(calls) != 1 || calls[0].Method != "hypercortex.favorites.tryLoad" {
		t.Fatalf("calls = %#v", calls)
	}
	refs, _ := data["refsByFolderId"].(map[string]any)
	for folderID, raw := range refs {
		items, _ := raw.([]any)
		for _, item := range items {
			if entry, _ := item.(map[string]any); entry["kind"] == "note" || entry["kind"] == "asset" {
				t.Fatalf("refsByFolderId[%s] must only contain folders: %#v", folderID, items)
			}
		}
	}
	if notes, _ := data["notesById"].(map[string]any); len(notes) != 0 {
		t.Fatalf("notesById must be empty in folders-only mode: %#v", notes)
	}
}

func TestListFavoritesFieldsTitleIsMinimal(t *testing.T) {
	f := favoriteListFixture(t)
	result := execute(t, f.input(map[string]any{"action": "list_favorites", "fields": "title"}))
	requireSuccess(t, result)
	if !strings.Contains(result.Content, "### 根目录\n") {
		t.Fatalf("content = %q", result.Content)
	}
	for _, fragment := range []string{"（root）", "（design）", "说明：", "标签：", "简介：", "note-a"} {
		if strings.Contains(result.Content, fragment) {
			t.Fatalf("--fields title must stay minimal, found %q:\n%s", fragment, result.Content)
		}
	}
}

func TestListFavoritesFieldsFullOutput(t *testing.T) {
	f := favoriteListFixture(t)
	result := execute(t, f.input(map[string]any{"action": "list_favorites", "fields": []any{"title", "id", "tags", "desc", "folder-desc"}}))
	requireSuccess(t, result)
	for _, fragment := range []string{
		"说明：设计说明",
		"- 笔记：设计甲（note-a） ｜ 标签：设计、待办 ｜ 简介：甲简介",
		"- 笔记：[缺失] note-ghost",
	} {
		if !strings.Contains(result.Content, fragment) {
			t.Fatalf("content missing %q:\n%s", fragment, result.Content)
		}
	}
	data := favoriteListData(t, result)
	notes, _ := data["notesById"].(map[string]any)
	entry, _ := notes["note-ghost"].(map[string]any)
	if entry["exists"] != false || entry["id"] != "note-ghost" {
		t.Fatalf("missing note entry = %#v", entry)
	}
	full, _ := notes["note-a"].(map[string]any)
	if full["exists"] != true || full["title"] != "设计甲" || full["description"] != "甲简介" {
		t.Fatalf("note-a entry = %#v", full)
	}
	tags, _ := full["tags"].([]string)
	if len(tags) != 2 || tags[0] != "设计" {
		t.Fatalf("note-a tags = %#v", full["tags"])
	}
}

func TestListFavoritesRejectsInvalidFields(t *testing.T) {
	f := favoriteListFixture(t)
	result := execute(t, f.input(map[string]any{"action": "list_favorites", "fields": "title,bogus"}))
	requireFailure(t, result, "未知字段")
	if result.Metadata["code"] != codeInvalidArgument {
		t.Fatalf("metadata = %#v", result.Metadata)
	}
	for _, field := range favoriteListFieldNames {
		if !strings.Contains(result.Content, field) {
			t.Fatalf("failure must list legal field %q: %q", field, result.Content)
		}
	}
	if calls := f.callList(); len(calls) != 0 {
		t.Fatalf("invalid fields must fail before RPC: %#v", calls)
	}
}

func TestListFavoritesRejectsNegativeDepth(t *testing.T) {
	f := favoriteListFixture(t)
	result := execute(t, f.input(map[string]any{"action": "list_favorites", "depth": -1}))
	requireFailure(t, result, "depth")
	if result.Metadata["code"] != codeInvalidArgument {
		t.Fatalf("metadata = %#v", result.Metadata)
	}
	if calls := f.callList(); len(calls) != 0 {
		t.Fatalf("negative depth must fail before RPC: %#v", calls)
	}
}

func TestListFavoritesTagsUseAndIntersection(t *testing.T) {
	f := favoriteListFixture(t)
	result := execute(t, f.input(map[string]any{"action": "list_favorites", "tags": []any{"设计", "待办"}}))
	requireSuccess(t, result)

	for _, fragment := range []string{"### 根目录（root）", "- 收藏夹：设计（design）", "- 笔记：设计甲（note-a）"} {
		if !strings.Contains(result.Content, fragment) {
			t.Fatalf("content missing %q:\n%s", fragment, result.Content)
		}
	}
	for _, fragment := range []string{"待办丙", "根笔记", "嵌套乙", "附件：", "note-ghost"} {
		if strings.Contains(result.Content, fragment) {
			t.Fatalf("tag filter must prune %q:\n%s", fragment, result.Content)
		}
	}
	data := favoriteListData(t, result)
	notes, _ := data["notesById"].(map[string]any)
	if keys := favoriteListKeys(notes); len(keys) != 1 || !keys["note-a"] {
		t.Fatalf("notesById = %#v", notes)
	}
	folders, _ := data["folders"].(map[string]any)
	if keys := favoriteListKeys(folders); !keys["root"] || !keys["design"] || keys["todo"] || keys["empty"] {
		t.Fatalf("folders must keep ancestor path and prune empty branches: %#v", folders)
	}
	if options, _ := data["options"].(map[string]any); options["tags"] == nil {
		t.Fatalf("options must echo tags: %#v", data["options"])
	}
}

func TestListFavoritesTagsCountsFoldedSubtreeAfterFilter(t *testing.T) {
	f := favoriteListFixture(t)
	result := execute(t, f.input(map[string]any{"action": "list_favorites", "tags": []any{"设计"}, "depth": 1}))
	requireSuccess(t, result)
	// 过滤后设计夹只剩匹配笔记（设计甲 + 嵌套乙）：附件与缺失笔记都不计入。
	if !strings.Contains(result.Content, "- 收藏夹：设计（design）（已折叠：1 子夹，2 篇笔记）") {
		t.Fatalf("fold counts must be computed on filtered subtree:\n%s", result.Content)
	}
	if strings.Contains(result.Content, "个附件") {
		t.Fatalf("assets must be hidden under tag filter: %s", result.Content)
	}
}

func TestListFavoritesFoldersOnlyWithTags(t *testing.T) {
	f := favoriteListFixture(t)
	result := execute(t, f.input(map[string]any{"action": "list_favorites", "foldersOnly": true, "tags": []any{"设计"}}))
	requireSuccess(t, result)
	for _, fragment := range []string{
		"### 根目录（root）（直属 0 篇，共 2 篇；直属 1 夹，共 2 夹）",
		"- 收藏夹：设计（design）（直属 1 篇，共 2 篇；直属 1 夹，共 1 夹）",
	} {
		if !strings.Contains(result.Content, fragment) {
			t.Fatalf("content missing %q:\n%s", fragment, result.Content)
		}
	}
	if strings.Contains(result.Content, "待办") {
		t.Fatalf("folders-only + tags must prune non-matching branches: %s", result.Content)
	}
	calls := f.callList()
	if len(calls) != 2 || calls[1].Method != "hypercortex.notes.loadIndex" {
		t.Fatalf("tag filter requires note index: %#v", calls)
	}
}

func TestListFavoritesMissingNoteMarkedInJSON(t *testing.T) {
	f := favoriteListFixture(t)
	result := execute(t, f.input(map[string]any{"action": "list_favorites", "fields": "id"}))
	requireSuccess(t, result)
	if !strings.Contains(result.Content, "- 笔记：[缺失] note-ghost") {
		t.Fatalf("content = %q", result.Content)
	}
	data := favoriteListData(t, result)
	notes, _ := data["notesById"].(map[string]any)
	entry, _ := notes["note-ghost"].(map[string]any)
	if entry["exists"] != false {
		t.Fatalf("missing note entry = %#v", entry)
	}
	if _, hasTitle := entry["title"]; hasTitle {
		t.Fatalf("missing note must not carry title: %#v", entry)
	}
}

func TestListFavoritesOldServerFallsBackToManifestsForTags(t *testing.T) {
	// 旧服务端索引不带 tags 字段（JSON 中缺失 → nil）。
	oldIndex := map[string]any{
		"version": 1,
		"notes": map[string]any{
			"note-a": map[string]any{"id": "note-a", "title": "设计甲", "dir": "Notes/2026-12/note-a"},
			"note-b": map[string]any{"id": "note-b", "title": "嵌套乙", "dir": "Notes/2026-12/note-b"},
		},
	}
	manifestA := map[string]any{"schemaVersion": 2, "id": "note-a", "title": "设计甲", "tags": []any{"设计"}}
	f := newFixture(t, map[string][]any{
		"hypercortex.favorites.tryLoad": {map[string]any{
			"version":      1,
			"rootFolderId": "root",
			"folders": map[string]any{
				"root":   map[string]any{"id": "root", "title": "根目录"},
				"design": map[string]any{"id": "design", "title": "设计"},
			},
			"refsByFolderId": map[string]any{
				"root":   []any{map[string]any{"id": "r1", "folderId": "root", "kind": "folder", "targetId": "design"}},
				"design": []any{map[string]any{"id": "r2", "folderId": "design", "kind": "note", "targetId": "note-a"}},
			},
		}},
		"hypercortex.notes.loadIndex":    {oldIndex},
		"hypercortex.notes.loadManifest": {manifestA},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{"action": "list_favorites", "tags": []any{"设计"}}))
	requireSuccess(t, result)
	if !strings.Contains(result.Content, "设计甲") {
		t.Fatalf("content = %q", result.Content)
	}
	calls := f.callList()
	manifestCalls := 0
	for _, call := range calls {
		if call.Method == "hypercortex.notes.loadManifest" {
			manifestCalls++
		}
	}
	if manifestCalls != 1 {
		t.Fatalf("only unmatched notes need manifest fallback, calls = %#v", calls)
	}
	if calls[len(calls)-1].Params["packageDir"] != "Notes/2026-12/note-a" {
		t.Fatalf("manifest fallback params = %#v", calls[len(calls)-1].Params)
	}
}

func TestListFavoritesOldServerMissingManifestErrorSurfaces(t *testing.T) {
	oldIndex := map[string]any{
		"version": 1,
		"notes":   map[string]any{"note-a": map[string]any{"id": "note-a", "title": "设计甲", "dir": "Notes/2026-12/note-a"}},
	}
	f := newFixture(t, map[string][]any{
		"hypercortex.favorites.tryLoad": {map[string]any{
			"version":        1,
			"rootFolderId":   "root",
			"folders":        map[string]any{"root": map[string]any{"id": "root", "title": "根目录"}},
			"refsByFolderId": map[string]any{"root": []any{map[string]any{"id": "r1", "folderId": "root", "kind": "note", "targetId": "note-a"}}},
		}},
		"hypercortex.notes.loadIndex": {oldIndex},
	})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{"action": "list_favorites", "tags": []any{"设计"}}))
	requireFailure(t, result, "读取笔记清单失败")
}

func TestListFavoritesUnscopedKeepsFullDocument(t *testing.T) {
	f := favoriteListFixture(t)
	result := execute(t, f.input(map[string]any{"action": "list_favorites"}))
	data := favoriteListData(t, result)
	folders, _ := data["folders"].(map[string]any)
	if len(folders) != 5 {
		t.Fatalf("unscoped folders must stay complete: %#v", folders)
	}
	refs, _ := data["refsByFolderId"].(map[string]any)
	if len(refs) != 5 {
		t.Fatalf("unscoped refsByFolderId must stay complete: %#v", refs)
	}
	notes, _ := data["notesById"].(map[string]any)
	if len(notes) != 5 {
		t.Fatalf("notesById = %#v", notes)
	}
	if _, hasOptions := data["options"]; hasOptions {
		t.Fatalf("unscoped call must not echo options: %#v", data["options"])
	}
	if !strings.Contains(result.Content, "- 笔记：[缺失] note-ghost") {
		t.Fatalf("content = %q", result.Content)
	}
	fl := result.Metadata["folderCount"]
	if fl != 5 {
		t.Fatalf("folderCount = %#v", fl)
	}
}

func TestListFavoritesTruncationHint(t *testing.T) {
	notes := map[string]any{}
	for _, ref := range friendsForTruncation() {
		entry, _ := ref.(map[string]any)
		noteID, _ := entry["targetId"].(string)
		notes[noteID] = map[string]any{"id": noteID, "title": noteID, "dir": "Notes/2026-12/" + noteID, "tags": []any{}}
	}
	f := newFixture(t, map[string][]any{
		"hypercortex.favorites.tryLoad": {map[string]any{
			"version":        1,
			"rootFolderId":   "root",
			"updatedAtMs":    3000,
			"folders":        map[string]any{"root": map[string]any{"id": "root", "title": "根目录"}},
			"refsByFolderId": map[string]any{"root": friendsForTruncation()},
		}},
		"hypercortex.notes.loadIndex": {map[string]any{"version": 2, "notes": notes}},
	})
	f.setRepos(twoReposJSON(f.server.URL))
	f.setMaxOutputChars(240)

	result := execute(t, f.input(map[string]any{"action": "list_favorites"}))
	requireSuccess(t, result)
	if result.Metadata["truncated"] != true {
		t.Fatalf("metadata = %#v", result.Metadata)
	}
	for _, fragment := range []string{"输出已截断", "--depth", "--folders-only", "--folder-id", "truncated=true"} {
		if !strings.Contains(result.Content, fragment) {
			t.Fatalf("truncated content missing hint %q:\n%s", fragment, result.Content)
		}
	}
}

// 骨架 + 深度组合：折叠摘要与直属 / 递归计数合并进同一个括号，且不把附件计入。
func TestListFavoritesFoldersOnlyDepthSingleParenthesis(t *testing.T) {
	f := favoriteListFixture(t)
	result := execute(t, f.input(map[string]any{"action": "list_favorites", "foldersOnly": true, "depth": 1}))
	requireSuccess(t, result)
	for _, fragment := range []string{
		"- 收藏夹：设计（design）（直属 2 篇，共 3 篇；直属 1 夹，共 1 夹；已折叠）",
		"- 收藏夹：待办（todo）（直属 1 篇，共 1 篇；直属 0 夹，共 0 夹；已折叠）",
	} {
		if !strings.Contains(result.Content, fragment) {
			t.Fatalf("content missing %q:\n%s", fragment, result.Content)
		}
	}
	for _, fragment := range []string{"个附件", "已折叠："} {
		if strings.Contains(result.Content, fragment) {
			t.Fatalf("content must not contain %q:\n%s", fragment, result.Content)
		}
	}
}

// 未初始化仓库显式指定起点时如实报 FOLDER_NOT_FOUND，而不是空成功。
func TestListFavoritesUninitializedWithFolderIDReportsNotFound(t *testing.T) {
	f := newFixture(t, map[string][]any{"hypercortex.favorites.tryLoad": {nil, nil}})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{"action": "list_favorites", "folderId": "ghost"}))
	requireFailure(t, result, "收藏夹不存在：ghost")
	if result.Metadata["code"] != CodeFolderNotFound {
		t.Fatalf("metadata = %#v", result.Metadata)
	}

	// 无参调用仍保持「尚未初始化」的成功语义。
	plain := execute(t, f.input(map[string]any{"action": "list_favorites"}))
	requireSuccess(t, plain)
	if !strings.Contains(plain.Content, "尚未初始化收藏夹") {
		t.Fatalf("content = %q", plain.Content)
	}
}

// 重复引用收藏夹不仅标注「已在前文列出」，同样遵守 --fields id 的裁剪。
func TestListFavoritesRepeatedFolderRespectsFieldSelection(t *testing.T) {
	doc := map[string]any{
		"version":      1,
		"rootFolderId": "root",
		"folders": map[string]any{
			"root": map[string]any{"id": "root", "title": "根目录"},
			"a":    map[string]any{"id": "a", "title": "甲"},
			"b":    map[string]any{"id": "b", "title": "乙"},
		},
		"refsByFolderId": map[string]any{
			"root": []any{
				map[string]any{"id": "r1", "folderId": "root", "kind": "folder", "targetId": "a"},
				map[string]any{"id": "r2", "folderId": "root", "kind": "folder", "targetId": "b"},
			},
			"a": []any{map[string]any{"id": "r3", "folderId": "a", "kind": "folder", "targetId": "b"}},
			"b": []any{},
		},
	}
	f := newFixture(t, map[string][]any{"hypercortex.favorites.tryLoad": {doc}})
	f.setRepos(twoReposJSON(f.server.URL))

	result := execute(t, f.input(map[string]any{"action": "list_favorites", "fields": "title"}))
	requireSuccess(t, result)
	if !strings.Contains(result.Content, "- 收藏夹：乙（已在前文列出）") {
		t.Fatalf("content = %q", result.Content)
	}
	if strings.Contains(result.Content, "（b）（已在前文列出）") {
		t.Fatalf("--fields title must not emit folder id: %q", result.Content)
	}
}

// friendsForTruncation 生成足以触发截断的笔记条目（每条标题都很长）。
func friendsForTruncation() []any {
	refs := make([]any, 0, 40)
	for index := 0; index < 40; index++ {
		refs = append(refs, map[string]any{
			"id":       "truncate-ref-" + strings.Repeat("r", index%3),
			"folderId": "root",
			"kind":     "note",
			"targetId": "note-" + strings.Repeat("长", 4) + strings.Repeat("x", index%4),
		})
	}
	return refs
}
