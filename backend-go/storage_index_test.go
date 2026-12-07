package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// createNoteWithTags 建一篇带标签的笔记，返回其索引元数据与包目录。
func createNoteWithTags(t *testing.T, svc *service, id string, tags []string) (noteMeta, string) {
	t.Helper()
	scope := testRepoID(t, svc)
	result, err := svc.createNote(scope, mustJSONRaw(t, map[string]any{
		"id":        id,
		"title":     "带标签笔记",
		"tags":      tags,
		"faceKinds": []string{"markdown"},
	}))
	if err != nil {
		t.Fatalf("createNote failed: %v", err)
	}
	meta := result.(map[string]any)["meta"].(noteMeta)
	return meta, meta.Dir
}

// 新建笔记后索引元数据必须携带与清单一致的 tags。
func TestNoteIndexCarriesTagsAfterCreate(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	meta, _ := createNoteWithTags(t, svc, "index-tags-create", []string{"甲", "乙"})
	scope := testRepoID(t, svc)
	idx, err := svc.loadNoteIndex(scope)
	if err != nil {
		t.Fatalf("loadNoteIndex failed: %v", err)
	}
	got, ok := idx.Notes[meta.ID]
	if !ok {
		t.Fatalf("note missing from index: %#v", idx.Notes)
	}
	if strings.Join(got.Tags, ",") != "甲,乙" {
		t.Fatalf("tags = %v, want [甲 乙]", got.Tags)
	}
	if idx.Version != noteIndexVersion {
		t.Fatalf("index version = %d, want %d", idx.Version, noteIndexVersion)
	}
}

// 更新元数据改 tags 后，索引元数据必须同步刷新。
func TestNoteIndexCarriesTagsAfterMetadataUpdate(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	meta, dir := createNoteWithTags(t, svc, "index-tags-update", []string{"旧标签"})
	scope := testRepoID(t, svc)
	if _, err := svc.updateNoteMetadata(scope, dir, mustJSONRaw(t, map[string]any{"tags": []string{"新标签", "追加"}}), nil); err != nil {
		t.Fatalf("updateNoteMetadata failed: %v", err)
	}
	idx, err := svc.loadNoteIndex(scope)
	if err != nil {
		t.Fatalf("loadNoteIndex failed: %v", err)
	}
	if got := strings.Join(idx.Notes[meta.ID].Tags, ","); got != "新标签,追加" {
		t.Fatalf("tags = %q, want 新标签,追加", got)
	}
}

// 重建索引时 tags 从笔记清单同步回索引。
func TestRebuildNoteIndexCarriesTags(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	meta, _ := createNoteWithTags(t, svc, "index-tags-rebuild", []string{"重建"})
	scope := testRepoID(t, svc)
	idx, err := svc.rebuildNoteIndex(scope)
	if err != nil {
		t.Fatalf("rebuildNoteIndex failed: %v", err)
	}
	if got := strings.Join(idx.Notes[meta.ID].Tags, ","); got != "重建" {
		t.Fatalf("tags = %q, want 重建", got)
	}
}

// 旧版索引（version 1、缺少 tags 字段）加载时自动重建：
// 返回的 tags 与笔记清单一致，并回写为带 tags 的新版索引。
func TestLoadNoteIndexRebuildsLegacyIndexWithoutTags(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	meta, _ := createNoteWithTags(t, svc, "index-tags-legacy", []string{"旧版", "兼容"})
	scope := testRepoID(t, svc)
	// 覆盖磁盘索引为旧版结构：version 1，noteMeta 没有 tags 字段（并与真实目录一致）。
	legacy := `{"version":1,"notes":{"` + meta.ID + `":{"id":"` + meta.ID + `","title":"带标签笔记","description":"","dir":"` + meta.Dir + `","createdAtMs":1,"updatedAtMs":2}}}`
	mustWriteFile(t, filepath.Join(testRepoRoot(t, svc), indexFile), legacy)

	idx, err := svc.loadNoteIndex(scope)
	if err != nil {
		t.Fatalf("loadNoteIndex failed: %v", err)
	}
	if idx.Version != noteIndexVersion {
		t.Fatalf("index version = %d, want %d", idx.Version, noteIndexVersion)
	}
	got, ok := idx.Notes[meta.ID]
	if !ok {
		t.Fatalf("note missing after rebuild: %#v", idx.Notes)
	}
	if strings.Join(got.Tags, ",") != "旧版,兼容" {
		t.Fatalf("tags = %v, want [旧版 兼容]", got.Tags)
	}

	// 回写后的索引同样携带 tags，且版本已提升。
	var persisted noteIndex
	if err := readJSONFile(filepath.Join(testRepoRoot(t, svc), indexFile), &persisted); err != nil {
		t.Fatalf("read rewritten index failed: %v", err)
	}
	if persisted.Version != noteIndexVersion {
		t.Fatalf("persisted version = %d, want %d", persisted.Version, noteIndexVersion)
	}
	if persisted.Notes[meta.ID].Tags == nil || strings.Join(persisted.Notes[meta.ID].Tags, ",") != "旧版,兼容" {
		t.Fatalf("persisted tags = %#v", persisted.Notes[meta.ID].Tags)
	}
}

// 即使索引版本号已是新版，只要存在缺少 tags 的条目也必须重建补齐。
func TestLoadNoteIndexRebuildsPartiallyTaggedIndex(t *testing.T) {
	svc := newTestService(t)
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	meta, _ := createNoteWithTags(t, svc, "index-tags-partial", []string{"补齐"})
	scope := testRepoID(t, svc)
	partial := `{"version":2,"notes":{"` + meta.ID + `":{"id":"` + meta.ID + `","title":"带标签笔记","description":"","dir":"` + meta.Dir + `","createdAtMs":1,"updatedAtMs":2}}}`
	mustWriteFile(t, filepath.Join(testRepoRoot(t, svc), indexFile), partial)

	idx, err := svc.loadNoteIndex(scope)
	if err != nil {
		t.Fatalf("loadNoteIndex failed: %v", err)
	}
	if got := strings.Join(idx.Notes[meta.ID].Tags, ","); got != "补齐" {
		t.Fatalf("tags = %q, want 补齐", got)
	}
}

// noteMeta 序列化时 tags 永远为数组而非 null。
func TestNoteMetaSerializesNilTagsAsEmptyArray(t *testing.T) {
	raw, err := json.Marshal(noteMeta{ID: "n-1", Title: "标题"})
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	if strings.Contains(string(raw), `"tags":null`) {
		t.Fatalf("tags must never serialize as null: %s", raw)
	}
	if !strings.Contains(string(raw), `"tags":[]`) {
		t.Fatalf("tags = %s, want []", raw)
	}
}
