package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunAssetUploadPipelineCommitsFileAndIndex(t *testing.T) {
	svc := newTestService(t)
	content := []byte("hello upload pipeline")
	source := filepath.Join(t.TempDir(), "hello.txt")
	if err := os.WriteFile(source, content, 0o644); err != nil {
		t.Fatal(err)
	}
	inputs := []assetUploadFileInput{{Path: source, DisplayName: "Hello Upload"}}
	task := svc.uploadTasks.create(testRepoID(t, svc), newAssetUploadTaskFiles(inputs))
	if err := task.markRunning(); err != nil {
		t.Fatalf("markRunning failed: %v", err)
	}

	result, err := svc.runAssetUploadPipeline(testRepoID(t, svc), inputs, task)
	if err != nil {
		t.Fatalf("runAssetUploadPipeline failed: %v", err)
	}
	task.markCompleted(result)

	if len(result) != 1 {
		t.Fatalf("result count = %d, want 1", len(result))
	}
	expectedID := fmt.Sprintf("%x", sha256.Sum256(content))
	if result[0].AssetID != expectedID {
		t.Fatalf("asset id = %q, want %q", result[0].AssetID, expectedID)
	}
	// 上传结果携带可直接写入笔记正文的引用标记语法。
	if result[0].Marker != "{{asset:"+expectedID+".txt}}" {
		t.Fatalf("marker = %q, want asset marker", result[0].Marker)
	}
	idx, err := svc.ensureAssetIndex(testRepoID(t, svc))
	if err != nil {
		t.Fatalf("ensureAssetIndex failed: %v", err)
	}
	entry, ok := idx.Assets[assetKey(expectedID, "txt")]
	if !ok {
		t.Fatalf("asset index missing %q", assetKey(expectedID, "txt"))
	}
	if entry.DisplayName != "Hello Upload" {
		t.Fatalf("displayName = %q, want Hello Upload", entry.DisplayName)
	}
	if entry.MetadataVersion != assetMetadataVersion || entry.AssetID != expectedID || entry.Ext != "txt" || entry.UploadedAtMs <= 0 || entry.UpdatedAtMs <= 0 {
		t.Fatalf("metadata entry = %#v, want v2 metadata with upload timestamps", entry)
	}
	target, err := svc.resolvePath(testRepoID(t, svc), entry.Path)
	if err != nil {
		t.Fatalf("resolve target failed: %v", err)
	}
	written, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read committed asset failed: %v", err)
	}
	if string(written) != string(content) {
		t.Fatalf("committed content = %q, want %q", string(written), string(content))
	}
	snap := task.snapshot()
	if snap.Status != assetUploadStatusCompleted {
		t.Fatalf("task status = %q, want completed", snap.Status)
	}
	if snap.Files[0].Status != assetUploadFileStatusCompleted || snap.Files[0].Resource == nil {
		t.Fatalf("file snapshot = status %q resource %#v, want completed resource", snap.Files[0].Status, snap.Files[0].Resource)
	}
}

func TestRunAssetUploadPipelineCommitsStagedPastedFileAndDeletesSource(t *testing.T) {
	svc := newTestService(t)
	content := []byte("hello pasted upload")
	stagingDir, err := svc.pastedAssetUploadStagingDir(testRepoID(t, svc))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(stagingDir, "pasted-source.txt")
	if err := os.WriteFile(source, content, 0o644); err != nil {
		t.Fatal(err)
	}
	inputs := []assetUploadFileInput{{Path: source, Name: "paste.txt", DisplayName: "Pasted Upload", Size: int64(len(content)), DeleteSourceAfterUpload: true}}
	task := svc.uploadTasks.create(testRepoID(t, svc), newAssetUploadTaskFiles(inputs))
	if err := task.markRunning(); err != nil {
		t.Fatalf("markRunning failed: %v", err)
	}

	result, err := svc.runAssetUploadPipeline(testRepoID(t, svc), inputs, task)
	if err != nil {
		t.Fatalf("runAssetUploadPipeline failed: %v", err)
	}
	task.markCompleted(result)
	if exists(source) {
		t.Fatalf("staged source still exists after upload: %s", source)
	}

	expectedID := fmt.Sprintf("%x", sha256.Sum256(content))
	if len(result) != 1 || result[0].AssetID != expectedID || result[0].Ext != "txt" || result[0].Name != "Pasted Upload" {
		t.Fatalf("result = %#v, want pasted txt resource", result)
	}
	idx, err := svc.ensureAssetIndex(testRepoID(t, svc))
	if err != nil {
		t.Fatalf("ensureAssetIndex failed: %v", err)
	}
	entry, ok := idx.Assets[assetKey(expectedID, "txt")]
	if !ok {
		t.Fatalf("asset index missing %q", assetKey(expectedID, "txt"))
	}
	target, err := svc.resolvePath(testRepoID(t, svc), entry.Path)
	if err != nil {
		t.Fatalf("resolve target failed: %v", err)
	}
	written, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read committed asset failed: %v", err)
	}
	if string(written) != string(content) {
		t.Fatalf("committed content = %q, want %q", string(written), string(content))
	}
}

func TestRunAssetUploadPipelineDoesNotDeleteExternalSource(t *testing.T) {
	svc := newTestService(t)
	content := []byte("external source must remain")
	source := filepath.Join(t.TempDir(), "external.txt")
	if err := os.WriteFile(source, content, 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := svc.runAssetUploadPipeline(testRepoID(t, svc), []assetUploadFileInput{{Path: source, DisplayName: "External", Size: int64(len(content)), DeleteSourceAfterUpload: true}}, nil)
	if err != nil {
		t.Fatalf("runAssetUploadPipeline failed: %v", err)
	}
	if !exists(source) {
		t.Fatalf("external source was deleted: %s", source)
	}
}

func TestRunAssetUploadPipelineSupportsMainstreamDocumentFormats(t *testing.T) {
	svc := newTestService(t)
	dir := t.TempDir()
	cases := []struct {
		name string
		ext  string
		mime string
	}{
		{name: "epub reader format", ext: "epub", mime: "application/epub+zip"},
		{name: "markdown notes", ext: "md", mime: "text/markdown"},
		{name: "open document text", ext: "odt", mime: "application/vnd.oasis.opendocument.text"},
		{name: "legacy word document", ext: "doc", mime: "application/msword"},
		{name: "structured json", ext: "json", mime: "application/json"},
	}

	for _, tc := range cases {
		t.Run(tc.ext, func(t *testing.T) {
			content := []byte("document format: " + tc.ext)
			source := filepath.Join(dir, "sample."+tc.ext)
			if err := os.WriteFile(source, content, 0o644); err != nil {
				t.Fatal(err)
			}

			result, err := svc.runAssetUploadPipeline(testRepoID(t, svc), []assetUploadFileInput{{Path: source, DisplayName: tc.name}}, nil)
			if err != nil {
				t.Fatalf("runAssetUploadPipeline failed: %v", err)
			}
			if len(result) != 1 || result[0].Ext != tc.ext || result[0].Mime != tc.mime || result[0].Kind != "document" {
				t.Fatalf("result = %#v, want %s document resource", result, tc.ext)
			}
		})
	}
}

func TestRunAssetUploadPipelineUsesStagedPastedFileExtension(t *testing.T) {
	svc := newTestService(t)
	content := []byte("epub pasted content")
	stagingDir, err := svc.pastedAssetUploadStagingDir(testRepoID(t, svc))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(stagingDir, "pasted-source.epub")
	if err := os.WriteFile(source, content, 0o644); err != nil {
		t.Fatal(err)
	}
	input := assetUploadFileInput{Path: source, DisplayName: "Pasted EPUB", Size: int64(len(content)), DeleteSourceAfterUpload: true}

	result, err := svc.runAssetUploadPipeline(testRepoID(t, svc), []assetUploadFileInput{input}, nil)
	if err != nil {
		t.Fatalf("runAssetUploadPipeline failed: %v", err)
	}
	if len(result) != 1 || result[0].Ext != "epub" || result[0].Mime != "application/epub+zip" || result[0].Kind != "document" {
		t.Fatalf("result = %#v, want pasted epub document resource", result)
	}
}

func TestEnsureAssetIndexMigratesV1ToV2Metadata(t *testing.T) {
	svc := newTestService(t)
	rel := filepath.ToSlash(filepath.Join(assetsDir, "docs", "2026-05", "asset.txt"))
	target, err := svc.resolvePath(testRepoID(t, svc), rel)
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureParent(target); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("legacy asset"), 0o644); err != nil {
		t.Fatal(err)
	}
	idxPath, err := svc.resolvePath(testRepoID(t, svc), assetsIndexFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeJSONFile(idxPath, map[string]any{"version": 1, "assets": map[string]any{"asset.txt": map[string]any{"path": rel, "kind": "document", "displayName": "Legacy Asset"}}}); err != nil {
		t.Fatal(err)
	}

	idx, err := svc.ensureAssetIndex(testRepoID(t, svc))
	if err != nil {
		t.Fatalf("ensureAssetIndex failed: %v", err)
	}
	entry := idx.Assets["asset.txt"]
	if idx.Version != assetIndexVersion || entry.MetadataVersion != assetMetadataVersion {
		t.Fatalf("idx = %#v entry = %#v, want v2 metadata", idx, entry)
	}
	if entry.AssetID != "asset" || entry.Ext != "txt" || entry.DisplayName != "Legacy Asset" || entry.UploadedAtMs <= 0 {
		t.Fatalf("entry = %#v, want migrated v1 fields", entry)
	}
}

func TestUpdateAssetUserMetadataPersistsEditableFields(t *testing.T) {
	svc := newTestService(t)
	content := []byte("editable metadata")
	source := filepath.Join(t.TempDir(), "editable.txt")
	if err := os.WriteFile(source, content, 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := svc.runAssetUploadPipeline(testRepoID(t, svc), []assetUploadFileInput{{Path: source, DisplayName: "Editable"}}, nil)
	if err != nil {
		t.Fatalf("runAssetUploadPipeline failed: %v", err)
	}
	updated, err := svc.updateAssetUserMetadata(testRepoID(t, svc), result[0].AssetID, result[0].Ext, []byte(`{"displayName":"Renamed","remark":"Important context","tags":["alpha","beta","alpha"]}`))
	if err != nil {
		t.Fatalf("updateAssetUserMetadata failed: %v", err)
	}
	if updated.DisplayName != "Renamed" || updated.Remark != "Important context" || len(updated.Tags) != 2 {
		t.Fatalf("updated = %#v, want editable metadata", updated)
	}
	idx, err := svc.ensureAssetIndex(testRepoID(t, svc))
	if err != nil {
		t.Fatal(err)
	}
	entry := idx.Assets[assetKey(result[0].AssetID, result[0].Ext)]
	if entry.DisplayName != "Renamed" || entry.Remark != "Important context" || len(entry.Tags) != 2 {
		t.Fatalf("entry = %#v, want persisted editable metadata", entry)
	}
}

// updateMetadata 只传裸 hash 且未传 ext 时，唯一命中附件池中的附件并正常更新；
// 找不到时给出 ASSET_NOT_FOUND，歧义（同 hash 多扩展名）同样拒绝。
func TestUpdateAssetUserMetadataAcceptsBareHash(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	content := []byte("bare hash metadata")
	source := filepath.Join(t.TempDir(), "bare.png")
	if err := os.WriteFile(source, content, 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := svc.runAssetUploadPipeline(scope, []assetUploadFileInput{{Path: source, DisplayName: "Bare"}}, nil)
	if err != nil {
		t.Fatalf("upload failed: %v", err)
	}
	assetID := result[0].AssetID

	updated, err := svc.updateAssetUserMetadata(scope, assetID, "", []byte(`{"displayName":"裸 Hash 改名"}`))
	if err != nil {
		t.Fatalf("update by bare hash failed: %v", err)
	}
	if updated.DisplayName != "裸 Hash 改名" || updated.Ext != "png" {
		t.Fatalf("updated = %#v, want png entry with new display name", updated)
	}

	_, err = svc.updateAssetUserMetadata(scope, "missinghash", "", []byte(`{"displayName":"x"}`))
	if err == nil || errorCodeOf(err) != codeAssetNotFound {
		t.Fatalf("missing bare hash err = %v, want %q", err, codeAssetNotFound)
	}

	// 同 hash 两个扩展名：裸 hash 有歧义，拒绝并提示携带完整扩展名。
	ambiguous := assetIndex{Version: assetIndexVersion, Assets: map[string]assetIndexEntry{}}
	for _, ext := range []string{"jpg", "webp"} {
		relPath := assetPathForTest(t, svc, "ambigmeta", ext)
		ambiguous.Assets[assetKey("ambigmeta", ext)] = newAssetMetadata(assetIndexEntry{AssetID: "ambigmeta", Ext: ext, Path: relPath, Kind: "image", Size: 4})
	}
	if err := svc.saveAssetIndex(scope, ambiguous); err != nil {
		t.Fatal(err)
	}
	_, err = svc.updateAssetUserMetadata(scope, "ambigmeta", "", []byte(`{"displayName":"x"}`))
	if err == nil || errorCodeOf(err) != codeAssetNotFound || !strings.Contains(err.Error(), "不明确") {
		t.Fatalf("ambiguous bare hash err = %v, want %q", err, codeAssetNotFound)
	}
}

// 内容去重命中已有附件时，显式提交的非空 displayName 必须生效（不静默丢弃）；
// 未显式提交时沿用已有展示名。
func TestAssetUploadDedupePreservesExplicitDisplayName(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	dir := t.TempDir()
	first := filepath.Join(dir, "first.txt")
	content := []byte("identical payload")
	if err := os.WriteFile(first, content, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.runAssetUploadPipeline(scope, []assetUploadFileInput{{Path: first}}, nil); err != nil {
		t.Fatalf("first upload failed: %v", err)
	}
	assetID := fmt.Sprintf("%x", sha256.Sum256(content))
	indexedEntry := func() assetIndexEntry {
		t.Helper()
		idx, err := svc.ensureAssetIndex(scope)
		if err != nil {
			t.Fatal(err)
		}
		return idx.Assets[assetKey(assetID, "txt")]
	}

	// 首次未显式指定展示名：展示名只有缺省回落值（源文件名），不是用户命名。
	if got := indexedEntry().DisplayName; got == "" {
		t.Fatalf("first upload displayName = %q, want fallback source name", got)
	}

	// 再次上传同一内容并显式指定展示名：必须写入。
	second := filepath.Join(dir, "second.txt")
	if err := os.WriteFile(second, content, 0o644); err != nil {
		t.Fatal(err)
	}
	refs, err := svc.runAssetUploadPipeline(scope, []assetUploadFileInput{{Path: second, DisplayName: "用户命名"}}, nil)
	if err != nil {
		t.Fatalf("second upload failed: %v", err)
	}
	if len(refs) != 1 || refs[0].Name != "用户命名" {
		t.Fatalf("refs = %#v, want explicit display name", refs)
	}
	if got := indexedEntry().DisplayName; got != "用户命名" {
		t.Fatalf("dedupe dropped explicit displayName: %q", got)
	}

	// 第三次未显式指定：沿用已有展示名，不被缺省回落值覆盖。
	if _, err := svc.runAssetUploadPipeline(scope, []assetUploadFileInput{{Path: first}}, nil); err != nil {
		t.Fatalf("third upload failed: %v", err)
	}
	if got := indexedEntry().DisplayName; got != "用户命名" {
		t.Fatalf("dedupe overwrote existing displayName: %q", got)
	}
}

// 去重上传的展示名一致性：上传返回的 name、持久化档案的 displayName、附件搜索与
// 元数据更新看到的名字必须是同一个值，后续改名也不能被去重上传悄悄覆盖。
func TestAssetUploadDedupeDisplayNameStaysConsistentWithSearch(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	dir := t.TempDir()
	source := filepath.Join(dir, "dup.txt")
	content := []byte("dedupe display name consistency")
	if err := os.WriteFile(source, content, 0o644); err != nil {
		t.Fatal(err)
	}

	// 首次上传（未显式命名）：返回名与档案名一致。
	first, err := svc.runAssetUploadPipeline(scope, []assetUploadFileInput{{Path: source}}, nil)
	if err != nil {
		t.Fatalf("first upload failed: %v", err)
	}
	entryOf := func() assetIndexEntry {
		t.Helper()
		idx, err := svc.ensureAssetIndex(scope)
		if err != nil {
			t.Fatalf("ensureAssetIndex failed: %v", err)
		}
		return idx.Assets[assetKey(first[0].AssetID, first[0].Ext)]
	}
	if got := entryOf().DisplayName; first[0].Name != got || got == "" {
		t.Fatalf("first upload name = %q, persisted = %q; want consistent", first[0].Name, got)
	}

	// 内容去重 + 显式新名字：返回值、档案、搜索结果三处一致。
	deduped, err := svc.runAssetUploadPipeline(scope, []assetUploadFileInput{{Path: source, DisplayName: "重复上传改名"}}, nil)
	if err != nil {
		t.Fatalf("dedupe upload failed: %v", err)
	}
	if len(deduped) != 1 || deduped[0].AssetID != first[0].AssetID {
		t.Fatalf("dedupe result = %#v, want same asset", deduped)
	}
	if deduped[0].Name != "重复上传改名" {
		t.Fatalf("dedupe ref name = %q, want 重复上传改名", deduped[0].Name)
	}
	if got := entryOf().DisplayName; got != "重复上传改名" {
		t.Fatalf("persisted displayName = %q, want 重复上传改名", got)
	}
	page, err := svc.queryAssetSearch(assetSearchQuery{Scope: scope, Query: "重复上传改名", Fields: []string{"name"}})
	if err != nil {
		t.Fatalf("search assets failed: %v", err)
	}
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].DisplayName != "重复上传改名" {
		t.Fatalf("search items = %#v (total %d), want the renamed asset", page.Items, page.Total)
	}
	// 档案里只保留一份展示名：搜索结果回显的就是新名字（来源名仍作为检索文本保留）。
	if got := entryOf().DisplayName; got != "重复上传改名" {
		t.Fatalf("displayName drifted: %q", got)
	}

	// 去重后未显式命名：沿用当前档案名，返回名同步为档案名。
	reused, err := svc.runAssetUploadPipeline(scope, []assetUploadFileInput{{Path: source}}, nil)
	if err != nil {
		t.Fatalf("reuse upload failed: %v", err)
	}
	if reused[0].Name != "重复上传改名" {
		t.Fatalf("reuse ref name = %q, want persisted 重复上传改名", reused[0].Name)
	}
}

func TestAssetUploadTaskFailureMarksUnfinishedFilesFailed(t *testing.T) {
	task := newAssetUploadTaskStore().create("test-repo", []assetUploadTaskFile{
		{ID: "file-1", Name: "bad.txt", Size: 10, Status: assetUploadFileStatusPending},
		{ID: "file-2", Name: "later.txt", Size: 10, Status: assetUploadFileStatusPending},
	})
	if err := task.markRunning(); err != nil {
		t.Fatalf("markRunning failed: %v", err)
	}
	if err := task.startFile(0); err != nil {
		t.Fatalf("startFile failed: %v", err)
	}
	task.failFile(0, errors.New("bad file"))
	task.markFailed(errors.New("pipeline exploded"))

	snap := task.snapshot()
	if snap.Status != assetUploadStatusFailed {
		t.Fatalf("task status = %q, want failed", snap.Status)
	}
	if snap.Files[0].Status != assetUploadFileStatusFailed || snap.Files[0].Error != "bad file" {
		t.Fatalf("first file = status %q error %q, want failed bad file", snap.Files[0].Status, snap.Files[0].Error)
	}
	if snap.Files[1].Status != assetUploadFileStatusFailed || snap.Files[1].Error != "pipeline exploded" {
		t.Fatalf("second file = status %q error %q, want failed pipeline exploded", snap.Files[1].Status, snap.Files[1].Error)
	}
}

func TestAssetUploadTaskCancelDoesNotOverrideFailedTask(t *testing.T) {
	task := newAssetUploadTaskStore().create("test-repo", []assetUploadTaskFile{{ID: "file-1", Name: "bad.txt", Size: 10, Status: assetUploadFileStatusPending}})
	task.markFailed(errors.New("boom"))

	snap := task.cancel()
	if snap.Status != assetUploadStatusFailed {
		t.Fatalf("task status = %q, want failed", snap.Status)
	}
	if snap.Error != "boom" {
		t.Fatalf("task error = %q, want boom", snap.Error)
	}
	if snap.Files[0].Status != assetUploadFileStatusFailed {
		t.Fatalf("file status = %q, want failed", snap.Files[0].Status)
	}
}

func TestAssetUploadTaskCancelBeforeRunPreventsRunningState(t *testing.T) {
	task := newAssetUploadTaskStore().create("test-repo", []assetUploadTaskFile{{ID: "file-1", Name: "cancel.txt", Size: 10, Status: assetUploadFileStatusPending}})
	snap := task.cancel()
	if snap.Status != assetUploadStatusCanceled {
		t.Fatalf("task status = %q, want canceled", snap.Status)
	}
	if snap.Files[0].Status != assetUploadFileStatusCanceled {
		t.Fatalf("file status = %q, want canceled", snap.Files[0].Status)
	}
	if err := task.markRunning(); !errors.Is(err, errAssetUploadCanceled) {
		t.Fatalf("markRunning err = %v, want errAssetUploadCanceled", err)
	}
}

func TestAssetMarkerFollowsFrontendDefaults(t *testing.T) {
	if got := assetMarker("abc", "png", "image"); got != "{{asset:abc.png||320}}" {
		t.Fatalf("image marker = %q", got)
	}
	if got := assetMarker("abc", "mp4", "video"); got != "{{asset:abc.mp4||480}}" {
		t.Fatalf("video marker = %q", got)
	}
	if got := assetMarker("abc", "pdf", "document"); got != "{{asset:abc.pdf}}" {
		t.Fatalf("document marker = %q", got)
	}
}
