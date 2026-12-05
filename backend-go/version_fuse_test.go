package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// versionPtr 构造显式期望版本指针：测试中表达「调用方显式提供 expectedVersion」。
func versionPtr(value float64) *float64 { return &value }

// assetPathForTest 在测试仓库的附件池中落一个占位文件，返回仓库根相对路径。
func assetPathForTest(t *testing.T, svc *service, assetID string, ext string) string {
	t.Helper()
	relPath := filepath.ToSlash(filepath.Join(assetsDir, categoryFromKind(kindFromMime(mimeFromExt(ext))), "2026-05", assetKey(assetID, ext)))
	mustWriteFile(t, filepath.Join(testRepoRoot(t, svc), filepath.FromSlash(relPath)), "test")
	return relPath
}

// 藏品夹写入入口的版本保险丝：显式提供的期望版本与文档版本不一致（含 0 与负数）一律拒绝，
// 且拒绝时文档版本与内容保持不变；版本一致时写入成功并刷新版本。
func TestFavoriteWritesRespectExpectedVersion(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)

	created, err := svc.createFavoriteFolder(scope, "", "版本夹", "", "", nil)
	if err != nil {
		t.Fatalf("create folder failed: %v", err)
	}
	folderID := created.(map[string]any)["folderId"].(string)
	version := created.(map[string]any)["version"].(float64)

	note, err := svc.createNote(scope, mustJSONRaw(t, map[string]any{"title": "笔记"}))
	if err != nil {
		t.Fatal(err)
	}
	noteID := note.(map[string]any)["meta"].(noteMeta).ID

	cases := []struct {
		name    string
		call    func() (any, error)
		wantMsg string
	}{
		{
			name:    "createFolder stale",
			call:    func() (any, error) { return svc.createFavoriteFolder(scope, "", "子夹", "", "", versionPtr(0)) },
			wantMsg: "版本不匹配",
		},
		{
			name:    "createFolder negative",
			call:    func() (any, error) { return svc.createFavoriteFolder(scope, "", "子夹", "", "", versionPtr(-1)) },
			wantMsg: "版本不匹配",
		},
		{
			name: "updateFolder stale",
			call: func() (any, error) {
				return svc.updateFavoriteFolder(scope, folderID, mustJSONRaw(t, map[string]any{"title": "新"}), versionPtr(0))
			},
			wantMsg: "版本不匹配",
		},
		{
			name: "addItem stale",
			call: func() (any, error) {
				return svc.addFavoriteItem(scope, folderID, "note", noteID, versionPtr(version+1))
			},
			wantMsg: "版本不匹配",
		},
		{
			name:    "removeItem stale",
			call:    func() (any, error) { return svc.removeFavoriteItem(scope, folderID, "note", noteID, versionPtr(0)) },
			wantMsg: "版本不匹配",
		},
		{
			name: "moveItem stale",
			call: func() (any, error) {
				return svc.moveFavoriteItem(scope, folderID, "root", "note", noteID, versionPtr(0))
			},
			wantMsg: "版本不匹配",
		},
		{
			name:    "deleteFolder stale",
			call:    func() (any, error) { return svc.deleteFavoriteFolder(scope, folderID, versionPtr(0)) },
			wantMsg: "版本不匹配",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.call()
			if err == nil || !containsAll(err.Error(), tc.wantMsg, "期望版本") {
				t.Fatalf("err = %v, want version conflict", err)
			}
			if code := errorCodeOf(err); code != codeVersionConflict {
				t.Fatalf("code = %q, want %q", code, codeVersionConflict)
			}
		})
	}

	// 拒绝后文档版本与内容保持不变。
	doc, _, err := svc.tryLoadFavorites(scope)
	if err != nil {
		t.Fatal(err)
	}
	if doc.UpdatedAtMs != version {
		t.Fatalf("document version changed by rejected write: %v -> %v", version, doc.UpdatedAtMs)
	}
	if doc.Folders[folderID].Title != "版本夹" {
		t.Fatalf("folder mutated by rejected write: %#v", doc.Folders[folderID])
	}

	// 版本一致时写入成功并刷新版本。
	added, err := svc.addFavoriteItem(scope, folderID, "note", noteID, versionPtr(doc.UpdatedAtMs))
	if err != nil {
		t.Fatalf("add with matching version failed: %v", err)
	}
	if added.(map[string]any)["version"].(float64) == version {
		t.Fatalf("version not bumped: %v", added.(map[string]any)["version"])
	}
}

// 藏品夹附件条目允许提交裸 hash：唯一命中时补全扩展名写入身份，找不到时报 ASSET_NOT_FOUND。
func TestFavoriteAssetTargetAcceptsBareHash(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	assetID := "barehashasset"
	relPath := assetPathForTest(t, svc, assetID, "png")
	if err := svc.saveAssetIndex(scope, assetIndex{Version: assetIndexVersion, Assets: map[string]assetIndexEntry{
		assetKey(assetID, "png"): newAssetMetadata(assetIndexEntry{AssetID: assetID, Ext: "png", Path: relPath, Kind: "image", Size: 4}),
	}}); err != nil {
		t.Fatalf("save asset index failed: %v", err)
	}

	created, err := svc.createFavoriteFolder(scope, "", "附件夹", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	folderID := created.(map[string]any)["folderId"].(string)

	if _, err := svc.addFavoriteItem(scope, folderID, "asset", assetID, nil); err != nil {
		t.Fatalf("add asset by bare hash failed: %v", err)
	}
	doc, _, err := svc.tryLoadFavorites(scope)
	if err != nil {
		t.Fatal(err)
	}
	refs := doc.RefsByFolderID[folderID]
	if len(refs) != 1 || refs[0].TargetID != assetKey(assetID, "png") {
		t.Fatalf("refs = %#v, want canonical asset key", refs)
	}

	// 裸 hash 已被唯一命中：用同一裸 hash 移出也应命中同一条目。
	if _, err := svc.removeFavoriteItem(scope, folderID, "asset", assetID, nil); err != nil {
		t.Fatalf("remove asset by bare hash failed: %v", err)
	}
	// 不存在的裸 hash：明确报附件不存在，并在错误码上可区分。
	_, err = svc.addFavoriteItem(scope, folderID, "asset", "missinghash", nil)
	if err == nil || errorCodeOf(err) != codeAssetNotFound {
		t.Fatalf("missing bare hash err = %v, want %q", err, codeAssetNotFound)
	}
}

// 藏品夹附件条目在裸 hash 对应多个扩展名时必须拒绝歧义引用。
func TestFavoriteAssetTargetRejectsAmbiguousBareHash(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	assetID := "ambiguoushash"
	entries := map[string]assetIndexEntry{}
	for _, ext := range []string{"png", "jpg"} {
		relPath := assetPathForTest(t, svc, assetID, ext)
		entries[assetKey(assetID, ext)] = newAssetMetadata(assetIndexEntry{AssetID: assetID, Ext: ext, Path: relPath, Kind: "image", Size: 4})
	}
	if err := svc.saveAssetIndex(scope, assetIndex{Version: assetIndexVersion, Assets: entries}); err != nil {
		t.Fatal(err)
	}

	_, err := svc.addFavoriteItem(scope, "", "asset", assetID, nil)
	if err == nil || errorCodeOf(err) != codeAssetNotFound || !containsAll(err.Error(), "不明确", "ambiguoushash") {
		t.Fatalf("ambiguous bare hash err = %v, want %q with candidates", err, codeAssetNotFound)
	}
	// 携带完整扩展名时正常命中。
	if _, err := svc.addFavoriteItem(scope, "", "asset", assetKey(assetID, "jpg"), nil); err != nil {
		t.Fatalf("add with explicit ext failed: %v", err)
	}
}

// RPC 入口必须把收藏夹写入的 expectedVersion 交给版本保险丝：
// 显式传入 0（此前会被静默忽略）与不匹配版本都拒绝写入，不传则保持原语义。
func TestFavoriteDispatchHonorsExpectedVersion(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)

	created, err := svc.dispatch("hypercortex.favorites.createFolder", mustJSONRaw(t, map[string]any{
		"scope": scope, "parentId": "root", "title": "RPC 夹",
	}))
	if err != nil {
		t.Fatalf("create folder failed: %v", err)
	}
	version := created.(map[string]any)["version"].(float64)

	// 显式 expectedVersion: 0：拒绝而非静默放行。
	_, err = svc.dispatch("hypercortex.favorites.updateFolder", mustJSONRaw(t, map[string]any{
		"scope": scope, "folderId": "root", "patch": map[string]any{"title": "改名"}, "expectedVersion": 0,
	}))
	if err == nil || errorCodeOf(err) != codeVersionConflict {
		t.Fatalf("expectedVersion 0 via dispatch err = %v, want %q", err, codeVersionConflict)
	}
	// 不匹配版本：拒绝。
	_, err = svc.dispatch("hypercortex.favorites.addItem", mustJSONRaw(t, map[string]any{
		"scope": scope, "folderId": "root", "kind": "folder", "targetId": "missing", "expectedVersion": version + 5,
	}))
	if err == nil || errorCodeOf(err) != codeVersionConflict {
		t.Fatalf("stale expectedVersion via dispatch err = %v, want %q", err, codeVersionConflict)
	}
	// 一致版本：放行。
	if _, err := svc.dispatch("hypercortex.favorites.updateFolder", mustJSONRaw(t, map[string]any{
		"scope": scope, "folderId": "root", "patch": map[string]any{"title": "改名"}, "expectedVersion": version,
	})); err != nil {
		t.Fatalf("matching expectedVersion via dispatch failed: %v", err)
	}
}

// RPC 入口对笔记写入同样区分「未提供」与「显式 0」：显式 0 拒绝，不传照常写入。
func TestNoteDispatchDistinguishesExplicitZeroVersion(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	created, err := svc.saveNoteFaces(scope, mustJSONRaw(t, map[string]any{
		"id":    "fuse-rpc-zero-1",
		"title": "显式零版本",
		"faces": []map[string]any{
			{"faceId": "text", "kind": "markdown", "content": "初始"},
		},
	}), nil)
	if err != nil {
		t.Fatalf("create note failed: %v", err)
	}
	packageDir := created.(map[string]any)["meta"].(noteMeta).Dir

	input := map[string]any{
		"id":         "fuse-rpc-zero-1",
		"packageDir": packageDir,
		"title":      "显式零版本（改）",
		"faces": []map[string]any{
			{"faceId": "text", "kind": "markdown", "content": "被拒绝"},
		},
	}
	_, err = svc.dispatch("hypercortex.notes.saveFaces", mustJSONRaw(t, map[string]any{
		"scope": scope, "input": input, "expectedVersion": 0,
	}))
	if err == nil || errorCodeOf(err) != codeVersionConflict {
		t.Fatalf("explicit zero expectedVersion err = %v, want %q", err, codeVersionConflict)
	}
	if _, err := svc.dispatch("hypercortex.notes.saveFaces", mustJSONRaw(t, map[string]any{
		"scope": scope, "input": input,
	})); err != nil {
		t.Fatalf("saveFaces without expectedVersion failed: %v", err)
	}
}

// containsAll 判断文本是否包含全部片段。
func containsAll(text string, fragments ...string) bool {
	for _, fragment := range fragments {
		if !strings.Contains(text, fragment) {
			return false
		}
	}
	return true
}
