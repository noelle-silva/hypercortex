package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	markdown "fast-window-hypercortex-backend/faceplugins/markdown"
)

func TestMarkdownSearchTextKeepsCodeAndReplacesPlaceholders(t *testing.T) {
	content := "# 标题\n\n正文提到 **项目A** 和 [[note_id=target-b|face=html|title=项目B]]。\n\n`[[note_id=inline-code]]` 不应被替换。\n\n```js\n[[note_id=in-fence]]\n```\n\n末尾 {{asset:abc.png||300}}\n"
	got := markdown.SearchText(content)
	want := "# 标题\n\n正文提到 **项目A** 和 项目B。\n\n`[[note_id=inline-code]]` 不应被替换。\n\n```js\n[[note_id=in-fence]]\n```\n\n末尾  \n"
	if got != want {
		t.Fatalf("searchText = %q\nwant %q", got, want)
	}
}

func TestMarkdownSearchTextFallbackToRemarksAndRemovesEmptyRefs(t *testing.T) {
	content := "[[note_id=a|title=|remarks=笔记甲]] [[note_id=b]] [[note_id=c|face=text|title=]]"
	got := markdown.SearchText(content)
	want := "笔记甲  "
	if got != want {
		t.Fatalf("searchText = %q, want %q", got, want)
	}
}

func TestSearchIndexCollectedForSearchableFacesOnly(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	noteDir := filepath.Join(testRepoRoot(t, svc), notesDir, "2026-09", "search-note-1")
	manifest := normalizeManifest(noteManifest{
		ID:        "search-note-1",
		Title:     "搜索目标",
		FaceOrder: []string{"text", "html"},
		Faces: map[string]noteFaceManifest{
			"text": {ID: "text", Kind: "markdown", Title: "文本", File: "text.md"},
			"html": {ID: "html", Kind: "html", Title: "HTML", File: "html-view.html"},
		},
	})
	if err := writeJSONFile(filepath.Join(noteDir, manifestFile), manifest); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(noteDir, "text.md"), "第一面内容提到 量子纠缠 与 [[note_id=other|title=关联笔记]]。")
	mustWriteFile(t, filepath.Join(noteDir, "html-view.html"), "<div>量子纠缠 只在 HTML 面出现</div>")

	if _, err := svc.refreshDerivedIndexesForNote(testRepoID(t, svc), filepath.ToSlash(filepath.Join(notesDir, "2026-09", "search-note-1")), manifest); err != nil {
		t.Fatal(err)
	}

	// 面内容命中：返回该笔记 + 文本面命中 + 摘要
	res, err := svc.queryNoteSearch(noteSearchQuery{Scope: testRepoID(t, svc), Query: "量子纠缠"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].NoteID != "search-note-1" {
		t.Fatalf("items = %#v", res.Items)
	}
	hit := res.Items[0]
	if len(hit.FaceHits) != 1 {
		t.Fatalf("faceHits = %#v", hit.FaceHits)
	}
	if hit.FaceHits[0].FaceID != "text" || hit.FaceHits[0].Kind != "markdown" {
		t.Fatalf("face hit = %#v", hit.FaceHits[0])
	}
	if hit.FaceHits[0].Snippet == "" {
		t.Fatalf("snippet empty: %#v", hit.FaceHits[0])
	}
	// 标题单独命中时标记 title
	byTitle, err := svc.queryNoteSearch(noteSearchQuery{Scope: testRepoID(t, svc), Query: "搜索目标"})
	if err != nil {
		t.Fatal(err)
	}
	if len(byTitle.Items) != 1 || !containsString(byTitle.Items[0].NoteFields, "title") || len(byTitle.Items[0].FaceHits) != 0 {
		t.Fatalf("title items = %#v", byTitle.Items)
	}
}

func TestSearchQueryTitleHitForEmptyTextFace(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	noteDir := filepath.Join(testRepoRoot(t, svc), notesDir, "2026-09", "search-note-2")
	manifest := normalizeManifest(noteManifest{
		ID:        "search-note-2",
		Title:     "空内容笔记",
		FaceOrder: []string{"text"},
		Faces: map[string]noteFaceManifest{
			"text": {ID: "text", Kind: "markdown", Title: "文本", File: "text.md"},
		},
	})
	if err := writeJSONFile(filepath.Join(noteDir, manifestFile), manifest); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(noteDir, "text.md"), "")
	if _, err := svc.refreshDerivedIndexesForNote(testRepoID(t, svc), filepath.ToSlash(filepath.Join(notesDir, "2026-09", "search-note-2")), manifest); err != nil {
		t.Fatal(err)
	}
	res, err := svc.queryNoteSearch(noteSearchQuery{Scope: testRepoID(t, svc), Query: "空内容"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || !containsString(res.Items[0].NoteFields, "title") || len(res.Items[0].FaceHits) != 0 {
		t.Fatalf("items = %#v", res.Items)
	}
}

func TestSearchQueryFaceKindFilter(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	noteDir := filepath.Join(testRepoRoot(t, svc), notesDir, "2026-09", "search-note-3")
	manifest := normalizeManifest(noteManifest{
		ID:        "search-note-3",
		Title:     "过滤目标",
		FaceOrder: []string{"text"},
		Faces: map[string]noteFaceManifest{
			"text": {ID: "text", Kind: "markdown", Title: "文本", File: "text.md"},
		},
	})
	if err := writeJSONFile(filepath.Join(noteDir, manifestFile), manifest); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(noteDir, "text.md"), "正文段落里没有任何目标词\n")
	if _, err := svc.refreshDerivedIndexesForNote(testRepoID(t, svc), filepath.ToSlash(filepath.Join(notesDir, "2026-09", "search-note-3")), manifest); err != nil {
		t.Fatal(err)
	}
	// 匹配维度仅正文 + 面类型限定：标题字段不参与，本笔记应被过滤掉
	res, err := svc.queryNoteSearch(noteSearchQuery{Scope: testRepoID(t, svc), Query: "过滤目标", Fields: []string{"content"}, FaceKinds: []string{"markdown"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 0 {
		t.Fatalf("filtered items = %#v", res.Items)
	}
	// 未限定匹配维度（全量）+ 面类型限定：标题仍参与匹配，本笔记命中
	all, err := svc.queryNoteSearch(noteSearchQuery{Scope: testRepoID(t, svc), Query: "过滤目标", FaceKinds: []string{"markdown"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Items) != 1 {
		t.Fatalf("unfiltered items = %#v", all.Items)
	}
}

// 非法面类型筛选快速失败：绝不静默返回全量结果，错误码可机器区分并列出可用面类型。
func TestSearchQueryRejectsUnknownFaceKinds(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	idx := noteSearchIndex{Version: noteSearchIndexVersion, Notes: map[string]noteSearchEntry{
		"kind-filter-note": {Title: "目标", Faces: []noteSearchFaceEntry{{FaceID: "text", Kind: "markdown", Title: "文本", Text: "目标"}}},
	}}
	if err := svc.saveNoteSearchIndex(scope, idx); err != nil {
		t.Fatal(err)
	}

	res, err := svc.queryNoteSearch(noteSearchQuery{Scope: scope, Query: "目标", FaceKinds: []string{"notakind"}})
	if err == nil {
		t.Fatalf("unknown faceKinds must be rejected, got result %#v", res)
	}
	if code := errorCodeOf(err); code != codeUnknownFaceKind {
		t.Fatalf("code = %q, want %q (err: %v)", code, codeUnknownFaceKind, err)
	}
	for _, fragment := range []string{"notakind", "html", "markdown", "mindmap"} {
		if !strings.Contains(err.Error(), fragment) {
			t.Fatalf("error missing %q: %v", fragment, err)
		}
	}
	// 合法面类型正常生效，并回填 appliedFaceKinds。
	ok, err := svc.queryNoteSearch(noteSearchQuery{Scope: scope, Query: "目标", FaceKinds: []string{"markdown"}})
	if err != nil {
		t.Fatalf("valid faceKinds failed: %v", err)
	}
	if len(ok.Items) != 1 || !reflect.DeepEqual(ok.AppliedFaceKinds, []string{"markdown"}) {
		t.Fatalf("valid filter result = %#v, applied = %#v", ok.Items, ok.AppliedFaceKinds)
	}
}

// 面类型筛选在「无关键词列表模式」同样是笔记级硬过滤：
// 只返回含有至少一个所请求面类型的笔记，绝不因无关键词而退化为全量列表。
func TestSearchListModeFiltersByFaceKinds(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	idx := noteSearchIndex{Version: noteSearchIndexVersion, Notes: map[string]noteSearchEntry{
		"list-markdown": {Title: "文本笔记", UpdatedAtMs: 300, Faces: []noteSearchFaceEntry{{FaceID: "text", Kind: "markdown", Title: "文本", Text: "正文"}}},
		"list-html":     {Title: "网页笔记", UpdatedAtMs: 200, Faces: []noteSearchFaceEntry{{FaceID: "html", Kind: "html", Title: "HTML", Text: ""}}},
		"list-empty":    {Title: "无面笔记", UpdatedAtMs: 100},
	}}
	if err := svc.saveNoteSearchIndex(scope, idx); err != nil {
		t.Fatal(err)
	}

	res, err := svc.queryNoteSearch(noteSearchQuery{Scope: scope, FaceKinds: []string{"markdown"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || len(res.Items) != 1 || res.Items[0].NoteID != "list-markdown" {
		t.Fatalf("markdown list items = %#v (total %d), want only list-markdown", res.Items, res.Total)
	}
	if !reflect.DeepEqual(res.AppliedFaceKinds, []string{"markdown"}) {
		t.Fatalf("appliedFaceKinds = %#v, want [markdown]", res.AppliedFaceKinds)
	}

	// 多面类型并集：markdown 与 html 两面各自命中。
	union, err := svc.queryNoteSearch(noteSearchQuery{Scope: scope, FaceKinds: []string{"html", "markdown"}})
	if err != nil {
		t.Fatal(err)
	}
	if union.Total != 2 || len(union.Items) != 2 {
		t.Fatalf("union list items = %#v, want 2", union.Items)
	}
	// 无匹配面类型的笔记在列表模式同样被过滤为空。
	none, err := svc.queryNoteSearch(noteSearchQuery{Scope: scope, FaceKinds: []string{"mindmap"}})
	if err != nil {
		t.Fatal(err)
	}
	if none.Total != 0 || len(none.Items) != 0 {
		t.Fatalf("mindmap list items = %#v, want empty", none.Items)
	}
}

// 面类型筛选在「有关键词搜索模式」也是笔记级硬过滤：
// 标题命中但笔记不含所请求面类型时不得返回（筛选不能只作用于面命中）。
func TestSearchQueryModeFiltersTitleHitsByFaceKinds(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	idx := noteSearchIndex{Version: noteSearchIndexVersion, Notes: map[string]noteSearchEntry{
		"query-html":     {Title: "面类型目标", UpdatedAtMs: 200, Faces: []noteSearchFaceEntry{{FaceID: "html", Kind: "html", Title: "HTML", Text: "无关正文"}}},
		"query-markdown": {Title: "面类型目标", UpdatedAtMs: 100, Faces: []noteSearchFaceEntry{{FaceID: "text", Kind: "markdown", Title: "文本", Text: "无关正文"}}},
	}}
	if err := svc.saveNoteSearchIndex(scope, idx); err != nil {
		t.Fatal(err)
	}

	res, err := svc.queryNoteSearch(noteSearchQuery{Scope: scope, Query: "面类型目标", FaceKinds: []string{"markdown"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || len(res.Items) != 1 || res.Items[0].NoteID != "query-markdown" {
		t.Fatalf("markdown query items = %#v (total %d), want only query-markdown", res.Items, res.Total)
	}
}

// 不可搜面（如 html）同样计入笔记的面清单：面类型筛选按「笔记含该类型的面」判定，
// 即使该面不交出搜索文本，列表模式也必须能筛到它。
func TestSearchListModeIncludesNonSearchableFaceKinds(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	created, err := svc.saveNoteFaces(scope, mustJSONRaw(t, map[string]any{
		"id":        "face-kind-list-html-1",
		"title":     "网页笔记",
		"faceKinds": []string{"markdown", "html"},
		"faces": []map[string]any{
			{"faceId": "html", "kind": "html", "content": "<div>隐藏正文X</div>"},
		},
	}), nil)
	if err != nil {
		t.Fatalf("create note failed: %v", err)
	}
	dir := created.(map[string]any)["meta"].(noteMeta).Dir
	manifest, err := svc.loadNoteManifest(scope, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.refreshDerivedIndexesForNote(scope, dir, manifest); err != nil {
		t.Fatal(err)
	}

	res, err := svc.queryNoteSearch(noteSearchQuery{Scope: scope, FaceKinds: []string{"html"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || len(res.Items) != 1 || res.Items[0].NoteID != "face-kind-list-html-1" {
		t.Fatalf("html face kind list items = %#v, want the html note", res.Items)
	}
	// html 面不可搜：只存在于 html 正文里的关键词不会命中（面清单里保留它只为类型筛选）。
	contentOnly, err := svc.queryNoteSearch(noteSearchQuery{Scope: scope, Query: "隐藏正文X", Fields: []string{"content"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(contentOnly.Items) != 0 {
		t.Fatalf("html face must not match content search: %#v", contentOnly.Items)
	}
}

// 未知搜索维度快速失败：错误码 UNKNOWN_SEARCH_FIELD 且列出可用维度，绝不静默忽略。
func TestSearchRejectsUnknownFieldsWithStructuredCode(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	_, err := svc.queryNoteSearch(noteSearchQuery{Scope: scope, Query: "x", Fields: []string{"bogus"}})
	if err == nil {
		t.Fatal("unknown note search field must be rejected")
	}
	if code := errorCodeOf(err); code != codeUnknownSearchField {
		t.Fatalf("note search field code = %q, want %q (err: %v)", code, codeUnknownSearchField, err)
	}
	for _, fragment := range []string{"bogus", "title", "content"} {
		if !strings.Contains(err.Error(), fragment) {
			t.Fatalf("note search field error missing %q: %v", fragment, err)
		}
	}
	_, err = svc.queryAssetSearch(assetSearchQuery{Scope: scope, Query: "x", Fields: []string{"bogus"}})
	if err == nil {
		t.Fatal("unknown asset search field must be rejected")
	}
	if code := errorCodeOf(err); code != codeUnknownSearchField {
		t.Fatalf("asset search field code = %q, want %q (err: %v)", code, codeUnknownSearchField, err)
	}
	for _, fragment := range []string{"bogus", "name", "remark"} {
		if !strings.Contains(err.Error(), fragment) {
			t.Fatalf("asset search field error missing %q: %v", fragment, err)
		}
	}
}

func TestSearchKindsListsOnlySearchableFaces(t *testing.T) {
	kinds := listSearchableFaceKinds()
	want := []noteSearchFaceKindInfo{{Kind: "markdown", Label: "文本"}, {Kind: "mindmap", Label: "思维导图"}}
	if !reflect.DeepEqual(kinds, want) {
		t.Fatalf("kinds = %#v, want %#v", kinds, want)
	}
}

func TestSearchIndexRebuildIsIdempotent(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	noteDir := filepath.Join(testRepoRoot(t, svc), notesDir, "2026-09", "search-note-4")
	manifest := normalizeManifest(noteManifest{
		ID:        "search-note-4",
		Title:     "重建笔记",
		FaceOrder: []string{"text"},
		Faces: map[string]noteFaceManifest{
			"text": {ID: "text", Kind: "markdown", Title: "文本", File: "text.md"},
		},
	})
	if err := writeJSONFile(filepath.Join(noteDir, manifestFile), manifest); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(noteDir, "text.md"), "稳定内容内容内容")
	if err := svc.rebuildSearchIndex(testRepoID(t, svc)); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(testRepoRoot(t, svc), searchIndexFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.rebuildSearchIndex(testRepoID(t, svc)); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(filepath.Join(testRepoRoot(t, svc), searchIndexFile))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("rebuild not idempotent:\nbefore: %s\nafter: %s", before, after)
	}
}

func TestSearchSnippetContainsKeyword(t *testing.T) {
	snippet := makeSearchSnippet("这是很长的一段前置文本，"+strings.Repeat("关键字X", 20)+"，后面还有很长的尾巴内容", []string{"关键字X"})
	if snippet == "" {
		t.Fatalf("snippet empty")
	}
	if !textMatchesTokens(snippet, []string{"关键字X"}) {
		t.Fatalf("snippet lost keyword: %q", snippet)
	}
}

// TestSearchSnippetDoesNotSplitMultibyteChars 关键词字节偏移使得截断窗口落在多字节字符中间时，
// 摘要仍必须在字符边界截断，不得产生无效 UTF-8 或替换字符。
func TestSearchSnippetDoesNotSplitMultibyteChars(t *testing.T) {
	// 60 个"啊"(180字节) + "x"(1字节) => 关键词字节偏移 181，
	// 关键词前 48 字节处落在"啊"的中间字节，验证截断按字符边界进行。
	text := strings.Repeat("啊", 60) + "x" + "目标X" + strings.Repeat("哦", 20)
	snippet := makeSearchSnippet(text, []string{"目标X"})
	if snippet == "" {
		t.Fatalf("snippet empty")
	}
	if !textMatchesTokens(snippet, []string{"目标X"}) {
		t.Fatalf("snippet lost keyword: %q", snippet)
	}
	if !utf8.ValidString(snippet) {
		t.Fatalf("snippet is not valid utf8: %q", snippet)
	}
	if strings.ContainsRune(snippet, utf8.RuneError) {
		t.Fatalf("snippet contains replacement rune: %q", snippet)
	}
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// TestRestoreTrashNoteRebuildsSearchIndex 从回收站恢复笔记后，
// 搜索索引必须随统一刷新机制重建，恢复后的内容可再次被搜索命中。
func TestRestoreTrashNoteRebuildsSearchIndex(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	noteID := "restore-search-note-1"
	noteDir := filepath.Join(testRepoRoot(t, svc), notesDir, "2026-09", noteID)
	rel := filepath.ToSlash(filepath.Join(notesDir, "2026-09", noteID))
	manifest := normalizeManifest(noteManifest{
		ID:        noteID,
		Title:     "恢复搜索目标",
		FaceOrder: []string{"text"},
		Faces: map[string]noteFaceManifest{
			"text": {ID: "text", Kind: "markdown", Title: "文本", File: "text.md"},
		},
	})
	if err := writeJSONFile(filepath.Join(noteDir, manifestFile), manifest); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(noteDir, "text.md"), "正文段落里提到 恢复关键词X。")

	if _, err := svc.refreshDerivedIndexesForNote(testRepoID(t, svc), rel, manifest); err != nil {
		t.Fatal(err)
	}
	before, err := svc.queryNoteSearch(noteSearchQuery{Scope: testRepoID(t, svc), Query: "恢复关键词X"})
	if err != nil {
		t.Fatal(err)
	}
	if len(before.Items) != 1 || before.Items[0].NoteID != noteID {
		t.Fatalf("before trash items = %#v", before.Items)
	}

	// 移入回收站：搜索索引应被清理
	if _, err := svc.moveNoteToTrash(testRepoID(t, svc), mustJSONRaw(t, noteMeta{ID: noteID, Dir: rel}), nil); err != nil {
		t.Fatal(err)
	}
	trashed, err := svc.queryNoteSearch(noteSearchQuery{Scope: testRepoID(t, svc), Query: "恢复关键词X"})
	if err != nil {
		t.Fatal(err)
	}
	if len(trashed.Items) != 0 {
		t.Fatalf("after trash items = %#v", trashed.Items)
	}

	// 从回收站恢复：搜索索引应重建，恢复后再次可命中
	items, err := svc.listTrash(testRepoID(t, svc))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("trash items = %#v", items)
	}
	if _, err := svc.restoreTrashItem(testRepoID(t, svc), mustJSONRaw(t, items[0])); err != nil {
		t.Fatal(err)
	}
	restored, err := svc.queryNoteSearch(noteSearchQuery{Scope: testRepoID(t, svc), Query: "恢复关键词X"})
	if err != nil {
		t.Fatal(err)
	}
	if len(restored.Items) != 1 || restored.Items[0].NoteID != noteID {
		t.Fatalf("after restore items = %#v", restored.Items)
	}
}

func TestSearchMethodsDispatch(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	params, err := json.Marshal(map[string]any{"scope": testRepoID(t, svc), "query": "不存在的内容xyz", "faceKinds": []string{}})
	if err != nil {
		t.Fatal(err)
	}
	out, err := svc.dispatch("hypercortex.search.query", params)
	if err != nil {
		t.Fatalf("dispatch query failed: %v", err)
	}
	res, ok := out.(noteSearchResult)
	if !ok {
		t.Fatalf("query result type = %T", out)
	}
	if len(res.Items) != 0 {
		t.Fatalf("query items = %#v", res.Items)
	}
	if !reflect.DeepEqual(res.Kinds, []noteSearchFaceKindInfo{{Kind: "markdown", Label: "文本"}, {Kind: "mindmap", Label: "思维导图"}}) {
		t.Fatalf("kinds = %#v", res.Kinds)
	}
}

func TestSearchQueryHonorsLimitAndOffset(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	// 建 5 篇标题都含「分页目标」的笔记：分页切片时排序稳定、命中数量明确。
	for i := 0; i < 5; i++ {
		id := fmt.Sprintf("paging-note-%d", i)
		noteDir := filepath.Join(testRepoRoot(t, svc), notesDir, "2026-09", id)
		manifest := normalizeManifest(noteManifest{
			ID:        id,
			Title:     fmt.Sprintf("分页目标 %d", i),
			FaceOrder: []string{"text"},
			Faces: map[string]noteFaceManifest{
				"text": {ID: "text", Kind: "markdown", Title: "文本", File: "text.md"},
			},
		})
		if err := writeJSONFile(filepath.Join(noteDir, manifestFile), manifest); err != nil {
			t.Fatal(err)
		}
		mustWriteFile(t, filepath.Join(noteDir, "text.md"), "分页目标 正文内容\n")
		if _, err := svc.refreshDerivedIndexesForNote(testRepoID(t, svc), filepath.ToSlash(filepath.Join(notesDir, "2026-09", id)), manifest); err != nil {
			t.Fatal(err)
		}
	}

	first, err := svc.queryNoteSearch(noteSearchQuery{Scope: testRepoID(t, svc), Query: "分页目标", Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Items) != 2 {
		t.Fatalf("first page items = %d, want 2", len(first.Items))
	}
	second, err := svc.queryNoteSearch(noteSearchQuery{Scope: testRepoID(t, svc), Query: "分页目标", Limit: 2, Offset: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Items) != 2 {
		t.Fatalf("second page items = %d, want 2", len(second.Items))
	}
	seen := map[string]bool{}
	for _, hit := range first.Items {
		seen[hit.NoteID] = true
	}
	for _, hit := range second.Items {
		if seen[hit.NoteID] {
			t.Fatalf("pages overlap on %s: first=%#v second=%#v", hit.NoteID, first.Items, second.Items)
		}
	}
	third, err := svc.queryNoteSearch(noteSearchQuery{Scope: testRepoID(t, svc), Query: "分页目标", Limit: 2, Offset: 4})
	if err != nil {
		t.Fatal(err)
	}
	if len(third.Items) != 1 {
		t.Fatalf("third page items = %d, want 1", len(third.Items))
	}
	beyond, err := svc.queryNoteSearch(noteSearchQuery{Scope: testRepoID(t, svc), Query: "分页目标", Limit: 2, Offset: 99})
	if err != nil {
		t.Fatal(err)
	}
	if len(beyond.Items) != 0 {
		t.Fatalf("beyond items = %#v, want empty", beyond.Items)
	}
	all, err := svc.queryNoteSearch(noteSearchQuery{Scope: testRepoID(t, svc), Query: "分页目标"})
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Items) != 5 {
		t.Fatalf("default items = %d, want 5", len(all.Items))
	}
	// total 是过滤命中总数，与分页窗口无关：每页都报同一个总数。
	for name, page := range map[string]noteSearchResult{"first": first, "second": second, "third": third, "beyond": beyond, "all": all} {
		if page.Total != 5 {
			t.Fatalf("%s total = %d, want 5", name, page.Total)
		}
	}
}

func TestSearchQueryWithoutKeywordsListsNotesByUpdatedTime(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	// 直接构造搜索索引：无关键词时按更新时间倒序列出全部笔记（与附件搜索同语义）。
	idx := noteSearchIndex{Version: noteSearchIndexVersion, Notes: map[string]noteSearchEntry{
		"note-old": {Title: "旧笔记", UpdatedAtMs: 1000},
		"note-new": {Title: "新笔记", UpdatedAtMs: 3000},
		"note-mid": {Title: "中间笔记", UpdatedAtMs: 2000},
	}}
	if err := svc.saveNoteSearchIndex(testRepoID(t, svc), idx); err != nil {
		t.Fatal(err)
	}

	listed, err := svc.queryNoteSearch(noteSearchQuery{Scope: testRepoID(t, svc)})
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.Items) != 3 {
		t.Fatalf("listed items = %#v", listed.Items)
	}
	order := []string{listed.Items[0].NoteID, listed.Items[1].NoteID, listed.Items[2].NoteID}
	if order[0] != "note-new" || order[1] != "note-mid" || order[2] != "note-old" {
		t.Fatalf("order = %v, want [note-new note-mid note-old]", order)
	}

	page, err := svc.queryNoteSearch(noteSearchQuery{Scope: testRepoID(t, svc), Limit: 1, Offset: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].NoteID != "note-mid" {
		t.Fatalf("page items = %#v", page.Items)
	}

	filtered, err := svc.queryNoteSearch(noteSearchQuery{Scope: testRepoID(t, svc), UpdatedFromMs: 1500})
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered.Items) != 2 || filtered.Items[0].NoteID != "note-new" || filtered.Items[1].NoteID != "note-mid" {
		t.Fatalf("filtered items = %#v", filtered.Items)
	}
}

func TestSearchQueryDefaultLimitIs100AndCustomLimitIsFree(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	// 直接构造搜索索引（101 条命中项）：验证「不指定时默认上限 100」与「可自由指定上限」。
	idx := noteSearchIndex{Version: noteSearchIndexVersion, Notes: map[string]noteSearchEntry{}}
	for i := 0; i < 101; i++ {
		id := fmt.Sprintf("limit-note-%03d", i)
		idx.Notes[id] = noteSearchEntry{Title: fmt.Sprintf("上限目标 %d", i), Faces: []noteSearchFaceEntry{}}
	}
	if err := svc.saveNoteSearchIndex(testRepoID(t, svc), idx); err != nil {
		t.Fatal(err)
	}

	def, err := svc.queryNoteSearch(noteSearchQuery{Scope: testRepoID(t, svc), Query: "上限目标"})
	if err != nil {
		t.Fatal(err)
	}
	if len(def.Items) != 100 {
		t.Fatalf("default items = %d, want 100", len(def.Items))
	}
	free, err := svc.queryNoteSearch(noteSearchQuery{Scope: testRepoID(t, svc), Query: "上限目标", Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	if len(free.Items) != 101 {
		t.Fatalf("custom limit items = %d, want 101", len(free.Items))
	}
}

func TestSearchQueryCombinesFieldsAndFilters(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	// 预置搜索索引：标题/标签/正文各自命中的三条笔记，更新时间递增。
	idx := noteSearchIndex{Version: noteSearchIndexVersion, Notes: map[string]noteSearchEntry{
		"combo-title":   {Title: "组合冒烟", UpdatedAtMs: 100},
		"combo-tags":    {Title: "其他", Tags: []string{"组合冒烟"}, UpdatedAtMs: 200},
		"combo-content": {Title: "其他", UpdatedAtMs: 300, Faces: []noteSearchFaceEntry{{FaceID: "text", Kind: "markdown", Title: "文本", Text: "组合冒烟"}}},
	}}
	if err := svc.saveNoteSearchIndex(testRepoID(t, svc), idx); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)

	count := func(query noteSearchQuery) int {
		query.Scope = scope
		res, err := svc.queryNoteSearch(query)
		if err != nil {
			t.Fatalf("query %#v failed: %v", query, err)
		}
		return len(res.Items)
	}

	// 单独入口：仅标题 / 仅标签 / 仅正文
	if got := count(noteSearchQuery{Query: "组合冒烟", Fields: []string{"title"}}); got != 1 {
		t.Fatalf("title-only = %d, want 1", got)
	}
	if got := count(noteSearchQuery{Query: "组合冒烟", Fields: []string{"tags"}}); got != 1 {
		t.Fatalf("tags-only = %d, want 1", got)
	}
	if got := count(noteSearchQuery{Query: "组合冒烟", Fields: []string{"content"}}); got != 1 {
		t.Fatalf("content-only = %d, want 1", got)
	}
	// 自由组合：标题 + 标签
	if got := count(noteSearchQuery{Query: "组合冒烟", Fields: []string{"title", "tags"}}); got != 2 {
		t.Fatalf("title+tags = %d, want 2", got)
	}
	// 缺省维度：全量（标题/标签/正文均参与）
	if got := count(noteSearchQuery{Query: "组合冒烟"}); got != 3 {
		t.Fatalf("default fields = %d, want 3", got)
	}
	// 面类型限定：正文命中的是 markdown，限定 html 应为 0
	if got := count(noteSearchQuery{Query: "组合冒烟", Fields: []string{"content"}, FaceKinds: []string{"html"}}); got != 0 {
		t.Fatalf("content+html = %d, want 0", got)
	}
	// 更新时间范围
	if got := count(noteSearchQuery{Query: "组合冒烟", UpdatedFromMs: 250}); got != 1 {
		t.Fatalf("updatedFrom = %d, want 1", got)
	}
	if got := count(noteSearchQuery{Query: "组合冒烟", UpdatedToMs: 150}); got != 1 {
		t.Fatalf("updatedTo = %d, want 1", got)
	}
	// 未知维度快速失败
	if _, err := svc.queryNoteSearch(noteSearchQuery{Scope: scope, Query: "组合冒烟", Fields: []string{"unknown"}}); err == nil {
		t.Fatal("unknown field must be rejected")
	}
}

func TestSearchQueryScopesToFavoriteFolder(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	// 搜索索引：4 篇都命中关键词。
	idx := noteSearchIndex{Version: noteSearchIndexVersion, Notes: map[string]noteSearchEntry{
		"note-a": {Title: "范围目标 A"},
		"note-b": {Title: "范围目标 B"},
		"note-c": {Title: "范围目标 C"},
		"note-d": {Title: "范围目标 D"},
	}}
	if err := svc.saveNoteSearchIndex(scope, idx); err != nil {
		t.Fatal(err)
	}
	// 收藏夹：甲直接收藏 A、B，并嵌套乙；乙收藏 C；D 不在任何收藏夹。
	// 甲还收藏了一个附件与一个指向乙的子收藏夹引用，验证非笔记条目不影响结果。
	doc := favoritesDoc{
		Version:      1,
		RootFolderID: "root",
		Folders: map[string]favoriteFolder{
			"root": {ID: "root", Title: "根目录"},
			"jia":  {ID: "jia", Title: "甲"},
			"yi":   {ID: "yi", Title: "乙"},
		},
		RefsByFolderID: map[string][]favoriteItemRef{
			"root": {},
			"jia": {
				{ID: "r1", FolderID: "jia", Kind: "note", TargetID: "note-a"},
				{ID: "r2", FolderID: "jia", Kind: "note", TargetID: "note-b"},
				{ID: "r3", FolderID: "jia", Kind: "folder", TargetID: "yi"},
				{ID: "r4", FolderID: "jia", Kind: "asset", TargetID: "asset-x"},
			},
			"yi": {
				{ID: "r5", FolderID: "yi", Kind: "note", TargetID: "note-c"},
			},
		},
	}
	if _, err := svc.saveFavoritesDoc(scope, doc); err != nil {
		t.Fatal(err)
	}

	// 甲（含嵌套乙）：A、B、C 三篇。
	res, err := svc.queryNoteSearch(noteSearchQuery{Scope: scope, Query: "范围目标", FolderID: "jia"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 3 {
		t.Fatalf("folder jia items = %d, want 3", len(res.Items))
	}
	// 乙：仅 C。
	res, err = svc.queryNoteSearch(noteSearchQuery{Scope: scope, Query: "范围目标", FolderID: "yi"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].NoteID != "note-c" {
		t.Fatalf("folder yi items = %#v, want note-c", res.Items)
	}
	// 不传收藏夹：全量 4 篇。
	res, err = svc.queryNoteSearch(noteSearchQuery{Scope: scope, Query: "范围目标"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 4 {
		t.Fatalf("no folder items = %d, want 4", len(res.Items))
	}
	// 不存在的收藏夹快速失败。
	if _, err := svc.queryNoteSearch(noteSearchQuery{Scope: scope, Query: "范围目标", FolderID: "missing"}); err == nil {
		t.Fatal("missing folder must be rejected")
	}
}
