package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 收藏夹语义入口：建夹返回标识与父夹，写入后文档版本递增。
func TestCreateFavoriteFolderCreatesFolderAndRef(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	result, err := svc.createFavoriteFolder(scope, "", "读书笔记", "读书记录", "", nil)
	if err != nil {
		t.Fatalf("createFavoriteFolder failed: %v", err)
	}
	payload := result.(map[string]any)
	folderID := payload["folderId"].(string)
	if folderID == "" || payload["parentId"] != "root" {
		t.Fatalf("payload = %#v", payload)
	}
	if version := payload["version"].(float64); version <= 0 {
		t.Fatalf("version = %v", version)
	}
	doc, _, err := svc.tryLoadFavorites(scope)
	if err != nil {
		t.Fatal(err)
	}
	folder, ok := doc.Folders[folderID]
	if !ok || folder.Title != "读书笔记" || folder.Description != "读书记录" {
		t.Fatalf("folder = %#v", folder)
	}
	refs := doc.RefsByFolderID["root"]
	if len(refs) != 1 || refs[0].Kind != "folder" || refs[0].TargetID != folderID {
		t.Fatalf("root refs = %#v", refs)
	}
}

// 建夹：标题为空与父夹不存在时快速失败。
func TestCreateFavoriteFolderRejectsInvalidInput(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	if _, err := svc.createFavoriteFolder(scope, "", "   ", "", "", nil); err == nil || !strings.Contains(err.Error(), "标题不能为空") {
		t.Fatalf("empty title err = %v", err)
	}
	if _, err := svc.createFavoriteFolder(scope, "ghost", "子夹", "", "", nil); err == nil || !strings.Contains(err.Error(), "收藏夹不存在") {
		t.Fatalf("missing parent err = %v", err)
	}
}

// 改夹：只提交的字段生效，未提交字段沿用旧值；无实际变化时不落盘。
func TestUpdateFavoriteFolderPatchesFields(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	created, err := svc.createFavoriteFolder(scope, "", "旧标题", "旧说明", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	folderID := created.(map[string]any)["folderId"].(string)

	result, err := svc.updateFavoriteFolder(scope, folderID, json.RawMessage(`{"title":"新标题"}`), nil)
	if err != nil {
		t.Fatalf("updateFavoriteFolder failed: %v", err)
	}
	if result.(map[string]any)["changed"] != true {
		t.Fatalf("changed = %#v", result)
	}
	doc, _, err := svc.tryLoadFavorites(scope)
	if err != nil {
		t.Fatal(err)
	}
	folder := doc.Folders[folderID]
	if folder.Title != "新标题" || folder.Description != "旧说明" {
		t.Fatalf("folder = %#v", folder)
	}

	unchanged, err := svc.updateFavoriteFolder(scope, folderID, json.RawMessage(`{"title":"新标题"}`), nil)
	if err != nil {
		t.Fatalf("idempotent update failed: %v", err)
	}
	if unchanged.(map[string]any)["changed"] != false {
		t.Fatalf("unchanged = %#v", unchanged)
	}
	if _, err := svc.updateFavoriteFolder(scope, folderID, json.RawMessage(`{}`), nil); err == nil || !strings.Contains(err.Error(), "至少提供") {
		t.Fatalf("empty patch err = %v", err)
	}
}

// 放入：笔记/附件/子收藏夹三类目标校验真实存在，重复放入被拒。
func TestAddFavoriteItemValidatesTargetsAndDuplicates(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	created, err := svc.createNote(scope, mustJSONRaw(t, map[string]any{"title": "被收藏的笔记"}))
	if err != nil {
		t.Fatal(err)
	}
	noteID := created.(map[string]any)["meta"].(noteMeta).ID

	if _, err := svc.addFavoriteItem(scope, "", "note", noteID, nil); err != nil {
		t.Fatalf("add note failed: %v", err)
	}
	if _, err := svc.addFavoriteItem(scope, "", "note", noteID, nil); err == nil || !strings.Contains(err.Error(), "已存在") {
		t.Fatalf("duplicate add err = %v", err)
	}
	if _, err := svc.addFavoriteItem(scope, "", "note", "ghost-note", nil); err == nil || !strings.Contains(err.Error(), "笔记不存在") {
		t.Fatalf("missing note err = %v", err)
	}
	if _, err := svc.addFavoriteItem(scope, "", "asset", "ghost.txt", nil); err == nil || !strings.Contains(err.Error(), "附件不存在") {
		t.Fatalf("missing asset err = %v", err)
	}
	if _, err := svc.addFavoriteItem(scope, "", "folder", "root", nil); err == nil || !strings.Contains(err.Error(), "自身") {
		t.Fatalf("self folder err = %v", err)
	}
	if _, err := svc.addFavoriteItem(scope, "", "weird", "x", nil); err == nil || !strings.Contains(err.Error(), "未知收藏条目类型") {
		t.Fatalf("unknown kind err = %v", err)
	}
}

// 移出：只摘引用；目标不存在时快速失败。
func TestRemoveFavoriteItemDetachesRefOnly(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	created, err := svc.createNote(scope, mustJSONRaw(t, map[string]any{"title": "笔记"}))
	if err != nil {
		t.Fatal(err)
	}
	noteID := created.(map[string]any)["meta"].(noteMeta).ID
	if _, err := svc.addFavoriteItem(scope, "", "note", noteID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.removeFavoriteItem(scope, "", "note", noteID, nil); err != nil {
		t.Fatalf("removeFavoriteItem failed: %v", err)
	}
	doc, _, err := svc.tryLoadFavorites(scope)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.RefsByFolderID["root"]) != 0 {
		t.Fatalf("refs = %#v", doc.RefsByFolderID["root"])
	}
	// 笔记本身仍存在（只摘引用，不动对象）。
	if _, err := svc.loadNoteManifest(scope, created.(map[string]any)["meta"].(noteMeta).Dir); err != nil {
		t.Fatalf("note removed unexpectedly: %v", err)
	}
	if _, err := svc.removeFavoriteItem(scope, "", "note", noteID, nil); err == nil || !strings.Contains(err.Error(), "没有该条目") {
		t.Fatalf("missing ref err = %v", err)
	}
}

// 挪夹：源夹移除、目标夹新增，条目身份保留；目标已有同条目时拒绝。
func TestMoveFavoriteItemTransfersBetweenFolders(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	createdFolder, err := svc.createFavoriteFolder(scope, "", "目标夹", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	targetFolder := createdFolder.(map[string]any)["folderId"].(string)
	createdNote, err := svc.createNote(scope, mustJSONRaw(t, map[string]any{"title": "笔记"}))
	if err != nil {
		t.Fatal(err)
	}
	noteID := createdNote.(map[string]any)["meta"].(noteMeta).ID
	if _, err := svc.addFavoriteItem(scope, "root", "note", noteID, nil); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.moveFavoriteItem(scope, "root", targetFolder, "note", noteID, nil); err != nil {
		t.Fatalf("moveFavoriteItem failed: %v", err)
	}
	doc, _, err := svc.tryLoadFavorites(scope)
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range doc.RefsByFolderID["root"] {
		if ref.Kind == "note" {
			t.Fatalf("source still holds note ref: %#v", ref)
		}
	}
	refs := doc.RefsByFolderID[targetFolder]
	if len(refs) != 1 || refs[0].TargetID != noteID {
		t.Fatalf("target refs = %#v", refs)
	}
	if _, err := svc.moveFavoriteItem(scope, targetFolder, "root", "note", noteID, nil); err != nil {
		t.Fatalf("move back failed: %v", err)
	}
	if _, err := svc.moveFavoriteItem(scope, "root", "root", "note", noteID, nil); err == nil || !strings.Contains(err.Error(), "相同") {
		t.Fatalf("same folder err = %v", err)
	}
}

// 收藏夹环：把夹移进自己的子夹必须被拒绝。
func TestAddFavoriteFolderRejectsCycle(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	parent, err := svc.createFavoriteFolder(scope, "root", "父夹", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	parentID := parent.(map[string]any)["folderId"].(string)
	child, err := svc.createFavoriteFolder(scope, parentID, "子夹", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	childID := child.(map[string]any)["folderId"].(string)
	// 把父夹放进子夹：形成环，必须拒绝。
	if _, err := svc.addFavoriteItem(scope, childID, "folder", parentID, nil); err == nil || !strings.Contains(err.Error(), "环") {
		t.Fatalf("cycle err = %v", err)
	}
}

// 排序：按身份清单重排条目；清单未列出的条目保留在末尾，不丢失。
func TestReorderFavoriteItemsByRefOrder(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	first, err := svc.createNote(scope, mustJSONRaw(t, map[string]any{"title": "甲"}))
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.createNote(scope, mustJSONRaw(t, map[string]any{"title": "乙"}))
	if err != nil {
		t.Fatal(err)
	}
	third, err := svc.createNote(scope, mustJSONRaw(t, map[string]any{"title": "丙"}))
	if err != nil {
		t.Fatal(err)
	}
	idA := first.(map[string]any)["meta"].(noteMeta).ID
	idB := second.(map[string]any)["meta"].(noteMeta).ID
	idC := third.(map[string]any)["meta"].(noteMeta).ID
	for _, id := range []string{idA, idB, idC} {
		if _, err := svc.addFavoriteItem(scope, "root", "note", id, nil); err != nil {
			t.Fatal(err)
		}
	}

	result, err := svc.reorderFavoriteItems(scope, "root", []favoriteRefIdentity{
		{Kind: "note", TargetID: idC},
		{Kind: "note", TargetID: idA},
		{Kind: "note", TargetID: idB},
	}, nil)
	if err != nil {
		t.Fatalf("reorderFavoriteItems failed: %v", err)
	}
	if result.(map[string]any)["changed"] != true {
		t.Fatalf("changed = %#v", result)
	}
	doc, _, err := svc.tryLoadFavorites(scope)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, ref := range doc.RefsByFolderID["root"] {
		got = append(got, ref.TargetID)
	}
	want := []string{idC, idA, idB}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("order = %v, want %v", got, want)
	}

	// 清单只列部分条目：未列出的保留在末尾。
	partial, err := svc.reorderFavoriteItems(scope, "root", []favoriteRefIdentity{
		{Kind: "note", TargetID: idB},
	}, nil)
	if err != nil {
		t.Fatalf("partial reorder failed: %v", err)
	}
	if partial.(map[string]any)["changed"] != true {
		t.Fatalf("partial changed = %#v", partial)
	}
	doc, _, err = svc.tryLoadFavorites(scope)
	if err != nil {
		t.Fatal(err)
	}
	got = got[:0]
	for _, ref := range doc.RefsByFolderID["root"] {
		got = append(got, ref.TargetID)
	}
	if got[0] != idB || len(got) != 3 {
		t.Fatalf("partial order = %v", got)
	}
}

// 布局：按身份定位条目并更新栅格摆放；目标缺失时快速失败。
func TestUpdateFavoriteItemLayoutByIdentity(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	created, err := svc.createNote(scope, mustJSONRaw(t, map[string]any{"title": "笔记"}))
	if err != nil {
		t.Fatal(err)
	}
	noteID := created.(map[string]any)["meta"].(noteMeta).ID
	if _, err := svc.addFavoriteItem(scope, "root", "note", noteID, nil); err != nil {
		t.Fatal(err)
	}
	layout := favoriteGridLayout{X: 3, Y: 1, W: 2, H: 4}
	if _, err := svc.updateFavoriteItemLayout(scope, "root", "note", noteID, layout, nil); err != nil {
		t.Fatalf("updateFavoriteItemLayout failed: %v", err)
	}
	doc, _, err := svc.tryLoadFavorites(scope)
	if err != nil {
		t.Fatal(err)
	}
	refs := doc.RefsByFolderID["root"]
	if len(refs) != 1 || refs[0].Layout != layout {
		t.Fatalf("layout = %#v", refs)
	}
	if _, err := svc.updateFavoriteItemLayout(scope, "root", "note", "ghost", layout, nil); err == nil || !strings.Contains(err.Error(), "没有该条目") {
		t.Fatalf("missing ref err = %v", err)
	}
}

// 删除：移除收藏夹本体与其页面条目清单；根收藏夹不可删除。
func TestDeleteFavoriteFolderRemovesEntity(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	created, err := svc.createFavoriteFolder(scope, "", "待删夹", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	folderID := created.(map[string]any)["folderId"].(string)
	note, err := svc.createNote(scope, mustJSONRaw(t, map[string]any{"title": "夹内笔记"}))
	if err != nil {
		t.Fatal(err)
	}
	noteID := note.(map[string]any)["meta"].(noteMeta).ID
	if _, err := svc.addFavoriteItem(scope, folderID, "note", noteID, nil); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.deleteFavoriteFolder(scope, folderID, nil); err != nil {
		t.Fatalf("deleteFavoriteFolder failed: %v", err)
	}
	doc, _, err := svc.tryLoadFavorites(scope)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := doc.Folders[folderID]; ok {
		t.Fatalf("folder still present: %#v", doc.Folders)
	}
	if _, ok := doc.RefsByFolderID[folderID]; ok {
		t.Fatalf("folder refs still present: %#v", doc.RefsByFolderID)
	}
	if _, err := svc.deleteFavoriteFolder(scope, "root", nil); err == nil || !strings.Contains(err.Error(), "根收藏夹不能删除") {
		t.Fatalf("root delete err = %v", err)
	}
	if _, err := svc.deleteFavoriteFolder(scope, "ghost", nil); err == nil || !strings.Contains(err.Error(), "收藏夹不存在") {
		t.Fatalf("missing folder err = %v", err)
	}
}

// 建夹、放入、移出、挪夹全部经唯一写入点刷新版本。
func TestFavoriteOpsBumpVersionEachWrite(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	note, err := svc.createNote(scope, mustJSONRaw(t, map[string]any{"title": "笔记"}))
	if err != nil {
		t.Fatal(err)
	}
	noteID := note.(map[string]any)["meta"].(noteMeta).ID

	first, err := svc.createFavoriteFolder(scope, "", "夹", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	folderID := first.(map[string]any)["folderId"].(string)
	version1 := first.(map[string]any)["version"].(float64)

	second, err := svc.addFavoriteItem(scope, folderID, "note", noteID, nil)
	if err != nil {
		t.Fatalf("add failed: %v", err)
	}
	version2 := second.(map[string]any)["version"].(float64)
	if version2 == version1 {
		t.Fatalf("version not bumped: %v", version2)
	}

	third, err := svc.moveFavoriteItem(scope, folderID, "root", "note", noteID, nil)
	if err != nil {
		t.Fatalf("move failed: %v", err)
	}
	version3 := third.(map[string]any)["version"].(float64)
	if version3 == version2 {
		t.Fatalf("version not bumped on move: %v", version3)
	}
}

// 笔记元数据增量入口：只改提交字段、缺失沿用旧值、版本保险丝生效。
func TestUpdateNoteMetadataPatchesFieldsAndGuardsVersion(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	created, err := svc.createNote(scope, mustJSONRaw(t, map[string]any{
		"title":       "旧标题",
		"description": "旧简介",
		"tags":        []string{"旧标签"},
	}))
	if err != nil {
		t.Fatal(err)
	}
	dir := created.(map[string]any)["meta"].(noteMeta).Dir
	version := created.(map[string]any)["manifest"].(noteManifest).UpdatedAtMs

	// 只改标题：简介与标签保留。
	result, err := svc.updateNoteMetadata(scope, dir, json.RawMessage(`{"title":"新标题"}`), versionPtr(version))
	if err != nil {
		t.Fatalf("updateNoteMetadata failed: %v", err)
	}
	if result.(map[string]any)["changed"] != true {
		t.Fatalf("changed = %#v", result)
	}
	manifest, err := svc.loadNoteManifest(scope, dir)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Title != "新标题" || manifest.Description != "旧简介" || len(manifest.Tags) != 1 || manifest.Tags[0] != "旧标签" {
		t.Fatalf("manifest = %#v", manifest)
	}
	newVersion := result.(map[string]any)["version"].(float64)
	if newVersion == version {
		t.Fatalf("version not bumped: %v", newVersion)
	}

	// 显式空简介：清空生效。
	if _, err := svc.updateNoteMetadata(scope, dir, json.RawMessage(`{"description":""}`), versionPtr(newVersion)); err != nil {
		t.Fatalf("clear description failed: %v", err)
	}
	manifest, err = svc.loadNoteManifest(scope, dir)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Description != "" {
		t.Fatalf("description not cleared: %q", manifest.Description)
	}

	// 旧版本写入：拒绝并回报当前版本。
	if _, err := svc.updateNoteMetadata(scope, dir, json.RawMessage(`{"title":"越权"}`), versionPtr(version)); err == nil || !strings.Contains(err.Error(), "版本不匹配") {
		t.Fatalf("stale write err = %v", err)
	}
	if _, err := svc.updateNoteMetadata(scope, dir, json.RawMessage(`{}`), nil); err == nil || !strings.Contains(err.Error(), "至少提供") {
		t.Fatalf("empty patch err = %v", err)
	}
	if _, err := svc.updateNoteMetadata(scope, dir, json.RawMessage(`{"tags":"not-a-list"}`), nil); err == nil || !strings.Contains(err.Error(), "数组") {
		t.Fatalf("bad tags err = %v", err)
	}
}

// 面顺序与面设置保险丝：版本不匹配拒绝写入，成功回传新版本标记。
func TestFaceOrderAndSettingsRespectExpectedVersion(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	created, err := svc.saveNoteFaces(scope, mustJSONRaw(t, map[string]any{
		"id":        "face-guard-1",
		"title":     "保险丝",
		"faceKinds": []string{"markdown", "html"},
	}), nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := created.(map[string]any)["meta"].(noteMeta).Dir
	version := created.(map[string]any)["version"].(float64)
	if version <= 0 {
		t.Fatalf("save result must carry version, got %v", version)
	}

	saved, err := svc.saveNoteFaceOrder(scope, dir, []string{"html", "text"}, versionPtr(version))
	if err != nil {
		t.Fatalf("saveNoteFaceOrder failed: %v", err)
	}
	if saved.(map[string]any)["version"].(float64) == version {
		t.Fatalf("face order version not bumped")
	}
	if _, err := svc.saveNoteFaceOrder(scope, dir, []string{"text"}, versionPtr(version)); err == nil || !strings.Contains(err.Error(), "版本不匹配") {
		t.Fatalf("stale face order err = %v", err)
	}

	current, err := svc.loadNoteManifest(scope, dir)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := svc.saveNoteFaceSettings(scope, dir, "html", json.RawMessage(`{"displayMode":"natural"}`), versionPtr(current.UpdatedAtMs))
	if err != nil {
		t.Fatalf("saveNoteFaceSettings failed: %v", err)
	}
	if settings.(map[string]any)["version"].(float64) == current.UpdatedAtMs {
		t.Fatalf("face settings version not bumped")
	}
	if _, err := svc.saveNoteFaceSettings(scope, dir, "html", json.RawMessage(`{"displayMode":"fit-window"}`), versionPtr(current.UpdatedAtMs)); err == nil || !strings.Contains(err.Error(), "版本不匹配") {
		t.Fatalf("stale face settings err = %v", err)
	}
}

// 同步上传的 reused 可观测性：首次上传 reused=false；同内容重复上传 reused=true，
// 且返回的仍是同一条附件档案（内容去重命中）。
func TestUploadAssetsSyncReportsReusedFlag(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	source := filepath.Join(t.TempDir(), "dup.txt")
	if err := os.WriteFile(source, []byte("duplicate upload body"), 0o644); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal([]assetUploadFileInput{{Path: source}})
	if err != nil {
		t.Fatal(err)
	}

	first, err := svc.uploadAssetsSync(scope, raw)
	if err != nil {
		t.Fatalf("first upload failed: %v", err)
	}
	if len(first) != 1 || first[0].Reused {
		t.Fatalf("first upload = %#v, want reused=false", first)
	}

	duplicate, err := svc.uploadAssetsSync(scope, raw)
	if err != nil {
		t.Fatalf("duplicate upload failed: %v", err)
	}
	if len(duplicate) != 1 || !duplicate[0].Reused {
		t.Fatalf("duplicate upload = %#v, want reused=true", duplicate)
	}
	if duplicate[0].AssetID != first[0].AssetID || duplicate[0].Ext != first[0].Ext {
		t.Fatalf("dedup must reuse existing asset: first=%#v duplicate=%#v", first[0], duplicate[0])
	}
}

// 附件同步上传：一次调用等待传完，返回附件编号与引用标记，不产生任务记录。
func TestUploadAssetsSyncReturnsResourcesAndSkipsTaskRecords(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	source := filepath.Join(t.TempDir(), "同步上传.txt")
	if err := os.WriteFile(source, []byte("sync upload body"), 0o644); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal([]assetUploadFileInput{{Path: source, DisplayName: "同步附件"}})
	if err != nil {
		t.Fatal(err)
	}

	result, err := svc.uploadAssetsSync(scope, raw)
	if err != nil {
		t.Fatalf("uploadAssetsSync failed: %v", err)
	}
	if len(result) != 1 {
		t.Fatalf("result = %#v", result)
	}
	ref := result[0]
	if ref.AssetID == "" || ref.Ext != "txt" || ref.Marker != "{{asset:"+ref.AssetID+".txt}}" {
		t.Fatalf("resource = %#v", ref)
	}
	if ref.Name != "同步附件" {
		t.Fatalf("displayName = %q", ref.Name)
	}
	if tasks := svc.listAssetUploadTasks(); len(tasks) != 0 {
		t.Fatalf("sync upload must not create task records: %#v", tasks)
	}
	if _, err := svc.uploadAssetsSync(scope, json.RawMessage(`[]`)); err == nil || !strings.Contains(err.Error(), "没有选择任何附件") {
		t.Fatalf("empty files err = %v", err)
	}
}

// 乐观锁闭环：用首次写入返回的 updatedAtMs 再次写入成功，而用上一次（旧）版本写入
// 必须被 VERSION_CONFLICT 拒绝，错误同时回报期望版本与当前版本。
// 这覆盖「同毫秒连续写入」场景：版本标记必须严格递增，旧版本不能继续通过校验。
func TestFavoriteOptimisticLockRejectsPreviousVersion(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)

	created, err := svc.createFavoriteFolder(scope, "", "锁夹", "", "", nil)
	if err != nil {
		t.Fatalf("create folder failed: %v", err)
	}
	folderID := created.(map[string]any)["folderId"].(string)
	firstVersion := created.(map[string]any)["version"].(float64)

	// 用当前 updatedAtMs 写入：成功。
	second, err := svc.updateFavoriteFolder(scope, folderID, json.RawMessage(`{"title":"第一次改名"}`), versionPtr(firstVersion))
	if err != nil {
		t.Fatalf("write with current updatedAtMs failed: %v", err)
	}
	secondVersion := second.(map[string]any)["version"].(float64)
	if secondVersion == firstVersion {
		t.Fatalf("version not advanced: %v", secondVersion)
	}

	// 用旧 updatedAtMs 再写：必须 VERSION_CONFLICT，且回报期望值与当前值。
	_, err = svc.updateFavoriteFolder(scope, folderID, json.RawMessage(`{"title":"越权改名"}`), versionPtr(firstVersion))
	if err == nil {
		t.Fatal("stale updatedAtMs must be rejected")
	}
	if code := errorCodeOf(err); code != codeVersionConflict {
		t.Fatalf("stale write code = %q, want %q (err: %v)", code, codeVersionConflict, err)
	}
	for _, fragment := range []string{formatSettingNumber(firstVersion), formatSettingNumber(secondVersion), "版本不匹配", "收藏夹顶层版本（data.updatedAtMs）"} {
		if !strings.Contains(err.Error(), fragment) {
			t.Fatalf("version conflict message missing %q: %v", fragment, err)
		}
	}
	doc, _, err := svc.tryLoadFavorites(scope)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Folders[folderID].Title != "第一次改名" {
		t.Fatalf("stale write mutated folder: %q", doc.Folders[folderID].Title)
	}
	if doc.UpdatedAtMs != secondVersion {
		t.Fatalf("document version = %v, want %v", doc.UpdatedAtMs, secondVersion)
	}

	// 连续写入的版本严格递增（同毫秒也不会重复）。
	third, err := svc.updateFavoriteFolder(scope, folderID, json.RawMessage(`{"title":"第二次改名"}`), versionPtr(secondVersion))
	if err != nil {
		t.Fatalf("second sequential write failed: %v", err)
	}
	if third.(map[string]any)["version"].(float64) <= secondVersion {
		t.Fatalf("sequential writes must strictly advance version: %v -> %v", secondVersion, third.(map[string]any)["version"])
	}
}

// 附件条目的移出与挪夹同样接受裸 hash：与放入、元数据更新共用同一解析器，
// 条目身份始终是规范索引键（<hash>.<ext>）。
func TestFavoriteRemoveAndMoveAssetAcceptsBareHash(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	assetID := "barehashmove"
	relPath := assetPathForTest(t, svc, assetID, "png")
	if err := svc.saveAssetIndex(scope, assetIndex{Version: assetIndexVersion, Assets: map[string]assetIndexEntry{
		assetKey(assetID, "png"): newAssetMetadata(assetIndexEntry{AssetID: assetID, Ext: "png", Path: relPath, Kind: "image", Size: 4}),
	}}); err != nil {
		t.Fatalf("save asset index failed: %v", err)
	}

	created, err := svc.createFavoriteFolder(scope, "", "目标夹", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	targetFolder := created.(map[string]any)["folderId"].(string)

	// 放入（裸 hash）→ 挪夹（裸 hash）→ 目标夹里能按规范键找到同一条目。
	if _, err := svc.addFavoriteItem(scope, "root", "asset", assetID, nil); err != nil {
		t.Fatalf("add asset by bare hash failed: %v", err)
	}
	if _, err := svc.moveFavoriteItem(scope, "root", targetFolder, "asset", assetID, nil); err != nil {
		t.Fatalf("move asset by bare hash failed: %v", err)
	}
	doc, _, err := svc.tryLoadFavorites(scope)
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range doc.RefsByFolderID["root"] {
		if ref.Kind == "asset" {
			t.Fatalf("source folder still holds asset ref: %#v", ref)
		}
	}
	moved := doc.RefsByFolderID[targetFolder]
	if len(moved) != 1 || moved[0].Kind != "asset" || moved[0].TargetID != assetKey(assetID, "png") {
		t.Fatalf("moved refs = %#v, want canonical asset key", moved)
	}

	// 移出（裸 hash）：规范键条目被摘除。
	if _, err := svc.removeFavoriteItem(scope, targetFolder, "asset", assetID, nil); err != nil {
		t.Fatalf("remove asset by bare hash failed: %v", err)
	}
	doc, _, err = svc.tryLoadFavorites(scope)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.RefsByFolderID[targetFolder]) != 0 {
		t.Fatalf("refs after remove = %#v", doc.RefsByFolderID[targetFolder])
	}

	// 不存在的裸 hash：移出与挪夹都给出 ASSET_NOT_FOUND，而不是泛化错误。
	if _, err := svc.removeFavoriteItem(scope, targetFolder, "asset", "missinghash", nil); err == nil || errorCodeOf(err) != codeAssetNotFound {
		t.Fatalf("remove missing bare hash err = %v, want %q", err, codeAssetNotFound)
	}
	if _, err := svc.moveFavoriteItem(scope, targetFolder, "root", "asset", "missinghash", nil); err == nil || errorCodeOf(err) != codeAssetNotFound {
		t.Fatalf("move missing bare hash err = %v, want %q", err, codeAssetNotFound)
	}
}

// 附件裸 hash 的放入 / 移出 / 挪夹响应回传 resolvedTargetId：
// 它是归一后的规范索引键（<hash>.<ext>），与实际入库的条目身份一致；
// 非附件条目原样回传提交值，行为完全向后兼容。
func TestFavoriteAssetWritesEchoResolvedTargetID(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	assetID := "resolvedtarget"
	relPath := assetPathForTest(t, svc, assetID, "png")
	if err := svc.saveAssetIndex(scope, assetIndex{Version: assetIndexVersion, Assets: map[string]assetIndexEntry{
		assetKey(assetID, "png"): newAssetMetadata(assetIndexEntry{AssetID: assetID, Ext: "png", Path: relPath, Kind: "image", Size: 4}),
	}}); err != nil {
		t.Fatalf("save asset index failed: %v", err)
	}
	created, err := svc.createFavoriteFolder(scope, "", "目标夹", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	targetFolder := created.(map[string]any)["folderId"].(string)
	canonical := assetKey(assetID, "png")

	added, err := svc.addFavoriteItem(scope, "root", "asset", assetID, nil)
	if err != nil {
		t.Fatalf("add asset by bare hash failed: %v", err)
	}
	if resolved := added.(map[string]any)["resolvedTargetId"]; resolved != canonical {
		t.Fatalf("add resolvedTargetId = %#v, want %q", resolved, canonical)
	}

	moved, err := svc.moveFavoriteItem(scope, "root", targetFolder, "asset", assetID, nil)
	if err != nil {
		t.Fatalf("move asset by bare hash failed: %v", err)
	}
	if resolved := moved.(map[string]any)["resolvedTargetId"]; resolved != canonical {
		t.Fatalf("move resolvedTargetId = %#v, want %q", resolved, canonical)
	}

	removed, err := svc.removeFavoriteItem(scope, targetFolder, "asset", assetID, nil)
	if err != nil {
		t.Fatalf("remove asset by bare hash failed: %v", err)
	}
	if resolved := removed.(map[string]any)["resolvedTargetId"]; resolved != canonical {
		t.Fatalf("remove resolvedTargetId = %#v, want %q", resolved, canonical)
	}

	// 非附件条目：resolvedTargetId 就是提交值本身（note / folder 不做归一）。
	noteCreated, err := svc.createNote(scope, mustJSONRaw(t, map[string]any{"title": "笔记"}))
	if err != nil {
		t.Fatal(err)
	}
	noteID := noteCreated.(map[string]any)["meta"].(noteMeta).ID
	noteAdded, err := svc.addFavoriteItem(scope, "root", "note", noteID, nil)
	if err != nil {
		t.Fatalf("add note failed: %v", err)
	}
	if resolved := noteAdded.(map[string]any)["resolvedTargetId"]; resolved != noteID {
		t.Fatalf("note resolvedTargetId = %#v, want %q", resolved, noteID)
	}
}

// 收藏夹语义入口对非法类型与缺失目标的组合快速失败，且不产生落盘副作用。
func TestFavoriteOpsLeaveNoSideEffectsOnFailure(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	created, err := svc.createFavoriteFolder(scope, "", "夹", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	folderID := created.(map[string]any)["folderId"].(string)
	version := created.(map[string]any)["version"].(float64)

	if _, err := svc.addFavoriteItem(scope, folderID, "note", "ghost", nil); err == nil {
		t.Fatal("expected missing note rejection")
	}
	doc, _, err := svc.tryLoadFavorites(scope)
	if err != nil {
		t.Fatal(err)
	}
	if doc.UpdatedAtMs != version {
		t.Fatalf("version changed on failed write: %v -> %v", version, doc.UpdatedAtMs)
	}
	if len(doc.RefsByFolderID[folderID]) != 0 {
		t.Fatalf("refs added on failed write: %#v", doc.RefsByFolderID[folderID])
	}
}
