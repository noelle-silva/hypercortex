package main

import (
	"strings"
	"testing"
)

// createPatchTarget 建立一个用于批量补丁测试的笔记，返回仓库作用域、目录与当前版本。
func createPatchTarget(t *testing.T, svc *service, title string, content string) (string, string, float64) {
	t.Helper()
	if err := svc.ensureRoots(); err != nil {
		t.Fatal(err)
	}
	scope := testRepoID(t, svc)
	created, err := svc.saveNoteFaces(scope, mustJSONRaw(t, map[string]any{
		"title": title,
		"faces": []any{map[string]any{"kind": "markdown", "content": content}},
	}), nil)
	if err != nil {
		t.Fatal(err)
	}
	record, ok := created.(map[string]any)
	if !ok {
		t.Fatalf("created = %#v", created)
	}
	meta, ok := record["meta"].(noteMeta)
	if !ok {
		t.Fatalf("created meta = %#v", created)
	}
	return scope, meta.Dir, meta.UpdatedAtMs
}

// patchFaceResultNumbers 提取改字结果中的补丁执行事实与版本。
func patchFaceResultNumbers(t *testing.T, result any) (int, int, float64) {
	t.Helper()
	record, ok := result.(map[string]any)
	if !ok {
		t.Fatalf("patch result = %#v", result)
	}
	editsApplied, ok := record["editsApplied"].(int)
	if !ok {
		t.Fatalf("patch result missing editsApplied: %#v", record)
	}
	replacements, ok := record["replacements"].(int)
	if !ok {
		t.Fatalf("patch result missing replacements: %#v", record)
	}
	version, ok := record["version"].(float64)
	if !ok {
		t.Fatalf("patch result missing version: %#v", record)
	}
	return editsApplied, replacements, version
}

// 批量补丁：多条编辑一次保存、只推进一次版本，并回报应用项数与替换处数。
func TestPatchNoteFaceEditsBatchAppliesOnce(t *testing.T) {
	svc := newTestService(t)
	scope, packageDir, version := createPatchTarget(t, svc, "批量补丁", "第一段\n第二段\n第三段")

	result, err := svc.patchNoteFaceEdits(scope, packageDir, "text", []facePatchEdit{
		{OldString: "第一段", NewString: "甲"},
		{OldString: "第三段", NewString: "丙"},
	}, nil)
	if err != nil {
		t.Fatalf("patchNoteFaceEdits failed: %v", err)
	}
	editsApplied, replacements, nextVersion := patchFaceResultNumbers(t, result)
	if editsApplied != 2 || replacements != 2 {
		t.Fatalf("editsApplied=%d replacements=%d, want 2/2", editsApplied, replacements)
	}
	if nextVersion < version {
		t.Fatalf("version moved backwards: %.0f -> %.0f", version, nextVersion)
	}
	doc, err := svc.loadNoteFace(scope, packageDir, "text")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Content != "甲\n第二段\n丙" {
		t.Fatalf("content = %q, want 甲\\n第二段\\n丙", doc.Content)
	}
	manifest, err := svc.loadNoteManifest(scope, packageDir)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.UpdatedAtMs != nextVersion {
		t.Fatalf("manifest version %.0f != reported version %.0f", manifest.UpdatedAtMs, nextVersion)
	}
	if manifest.Title != "批量补丁" {
		t.Fatalf("title = %q, want 批量补丁", manifest.Title)
	}
}

// 顺序链式生效：第 2 项补丁匹配的是第 1 项补丁产出的文本。
func TestPatchNoteFaceEditsSequentialChaining(t *testing.T) {
	svc := newTestService(t)
	scope, packageDir, _ := createPatchTarget(t, svc, "链式补丁", "起点")

	result, err := svc.patchNoteFaceEdits(scope, packageDir, "text", []facePatchEdit{
		{OldString: "起点", NewString: "中间态"},
		{OldString: "中间态", NewString: "终点"},
	}, nil)
	if err != nil {
		t.Fatalf("sequential patch failed: %v", err)
	}
	if editsApplied, replacements, _ := patchFaceResultNumbers(t, result); editsApplied != 2 || replacements != 2 {
		t.Fatalf("editsApplied=%d replacements=%d, want 2/2", editsApplied, replacements)
	}
	doc, err := svc.loadNoteFace(scope, packageDir, "text")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Content != "终点" {
		t.Fatalf("content = %q, want 终点", doc.Content)
	}
}

// 混合 replaceAll：单条补丁分别按唯一匹配与全部匹配执行，替换处数累计。
func TestPatchNoteFaceEditsMixedReplaceAll(t *testing.T) {
	svc := newTestService(t)
	scope, packageDir, _ := createPatchTarget(t, svc, "混合补丁", "标记A 保留 重复 重复 收尾")

	result, err := svc.patchNoteFaceEdits(scope, packageDir, "text", []facePatchEdit{
		{OldString: "标记A", NewString: "标记B"},
		{OldString: "重复", NewString: "唯一", ReplaceAll: true},
	}, nil)
	if err != nil {
		t.Fatalf("mixed replaceAll patch failed: %v", err)
	}
	if editsApplied, replacements, _ := patchFaceResultNumbers(t, result); editsApplied != 2 || replacements != 3 {
		t.Fatalf("editsApplied=%d replacements=%d, want 2/3", editsApplied, replacements)
	}
	doc, err := svc.loadNoteFace(scope, packageDir, "text")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Content != "标记B 保留 唯一 唯一 收尾" {
		t.Fatalf("content = %q", doc.Content)
	}
}

// 原子失败：第 1 项命中、第 2 项失败时整批中止，文件内容与版本 100% 不变。
func TestPatchNoteFaceEditsAtomicOnFailure(t *testing.T) {
	cases := []struct {
		name      string
		second    facePatchEdit
		wantCode  string
		wantCanon string
	}{
		{
			name:      "未找到",
			second:    facePatchEdit{OldString: "不存在的文本", NewString: "x"},
			wantCode:  codePatchNotFound,
			wantCanon: "未找到要替换的旧文本",
		},
		{
			name:      "不唯一",
			second:    facePatchEdit{OldString: "重复", NewString: "唯一"},
			wantCode:  codePatchNotUnique,
			wantCanon: "不唯一",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := newTestService(t)
			scope, packageDir, version := createPatchTarget(t, svc, "原子批", "开头 重复 重复 结尾")

			_, err := svc.patchNoteFaceEdits(scope, packageDir, "text", []facePatchEdit{
				{OldString: "开头", NewString: "起点"},
				tc.second,
			}, nil)
			if err == nil {
				t.Fatal("failing batch must be rejected")
			}
			if code := errorCodeOf(err); code != tc.wantCode {
				t.Fatalf("code = %q, want %q (err: %v)", code, tc.wantCode, err)
			}
			if !strings.Contains(err.Error(), "第 2 项补丁") || !strings.Contains(err.Error(), tc.wantCanon) {
				t.Fatalf("error must point at edit 2 and explain the failure: %v", err)
			}
			doc, loadErr := svc.loadNoteFace(scope, packageDir, "text")
			if loadErr != nil {
				t.Fatal(loadErr)
			}
			if doc.Content != "开头 重复 重复 结尾" {
				t.Fatalf("failed batch mutated content: %q", doc.Content)
			}
			if doc.UpdatedAtMs != version {
				t.Fatalf("failed batch bumped version: %.0f -> %.0f", version, doc.UpdatedAtMs)
			}
			manifest, manifestErr := svc.loadNoteManifest(scope, packageDir)
			if manifestErr != nil {
				t.Fatal(manifestErr)
			}
			if manifest.UpdatedAtMs != version {
				t.Fatalf("failed batch bumped manifest version: %.0f -> %.0f", version, manifest.UpdatedAtMs)
			}
		})
	}
}

// 批量补丁同样受防覆盖保险丝保护：版本不一致时拒绝写入，一致时写入成功。
func TestPatchNoteFaceEditsExpectedVersionGuard(t *testing.T) {
	svc := newTestService(t)
	scope, packageDir, version := createPatchTarget(t, svc, "批保险丝", "原始内容")

	edits := []facePatchEdit{{OldString: "原始内容", NewString: "被拒绝的修改"}}
	_, err := svc.patchNoteFaceEdits(scope, packageDir, "text", edits, versionPtr(version+1000))
	if err == nil {
		t.Fatal("mismatching expectedVersion must be rejected")
	}
	if code := errorCodeOf(err); code != codeVersionConflict {
		t.Fatalf("code = %q, want %q (err: %v)", code, codeVersionConflict, err)
	}
	doc, err := svc.loadNoteFace(scope, packageDir, "text")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Content != "原始内容" || doc.UpdatedAtMs != version {
		t.Fatalf("rejected batch must not write: content=%q version=%.0f", doc.Content, doc.UpdatedAtMs)
	}

	result, err := svc.patchNoteFaceEdits(scope, packageDir, "text", edits, versionPtr(version))
	if err != nil {
		t.Fatalf("matching expectedVersion must be accepted: %v", err)
	}
	if _, _, nextVersion := patchFaceResultNumbers(t, result); nextVersion < version {
		t.Fatalf("version moved backwards: %.0f -> %.0f", version, nextVersion)
	}
	doc, err = svc.loadNoteFace(scope, packageDir, "text")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Content != "被拒绝的修改" {
		t.Fatalf("content = %q, want 被拒绝的修改", doc.Content)
	}
}

// RPC 入口：edits 数组走批量通道并回报执行事实。
func TestPatchFaceDispatchEdits(t *testing.T) {
	svc := newTestService(t)
	scope, packageDir, version := createPatchTarget(t, svc, "RPC 批量", "甲 乙 丙")

	result, err := svc.dispatch("hypercortex.notes.patchFace", mustJSONRaw(t, map[string]any{
		"scope":      scope,
		"packageDir": packageDir,
		"faceId":     "text",
		"edits": []any{
			map[string]any{"oldString": "甲", "newString": "一"},
			map[string]any{"oldString": "丙", "newString": "三", "replaceAll": false},
		},
		"expectedVersion": version,
	}))
	if err != nil {
		t.Fatalf("dispatch edits failed: %v", err)
	}
	editsApplied, replacements, _ := patchFaceResultNumbers(t, result)
	if editsApplied != 2 || replacements != 2 {
		t.Fatalf("editsApplied=%d replacements=%d, want 2/2", editsApplied, replacements)
	}
	doc, err := svc.loadNoteFace(scope, packageDir, "text")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Content != "一 乙 三" {
		t.Fatalf("content = %q, want 一 乙 三", doc.Content)
	}
}

// 空 newString 在批量补丁中合法：删除文本。
func TestPatchFaceDispatchEditsAllowEmptyNewString(t *testing.T) {
	svc := newTestService(t)
	scope, packageDir, _ := createPatchTarget(t, svc, "删除文本", "保留 删除我 保留")

	result, err := svc.dispatch("hypercortex.notes.patchFace", mustJSONRaw(t, map[string]any{
		"scope":      scope,
		"packageDir": packageDir,
		"faceId":     "text",
		"edits":      []any{map[string]any{"oldString": " 删除我", "newString": ""}},
	}))
	if err != nil {
		t.Fatalf("empty newString edit failed: %v", err)
	}
	if editsApplied, _, _ := patchFaceResultNumbers(t, result); editsApplied != 1 {
		t.Fatalf("editsApplied = %d, want 1", editsApplied)
	}
	doc, err := svc.loadNoteFace(scope, packageDir, "text")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Content != "保留 保留" {
		t.Fatalf("content = %q, want 保留 保留", doc.Content)
	}
}

// RPC 入口：非法 edits 载荷一律在产生副作用之前快速失败。
func TestPatchFaceDispatchRejectsInvalidEdits(t *testing.T) {
	svc := newTestService(t)
	scope, packageDir, version := createPatchTarget(t, svc, "非法载荷", "内容")

	cases := []struct {
		name   string
		params map[string]any
		want   string
	}{
		{
			name: "混用单条参数",
			params: map[string]any{
				"edits":     []any{map[string]any{"oldString": "内容", "newString": "新内容"}},
				"oldString": "内容",
			},
			want: "不能与 oldString 同时提供",
		},
		{
			name:   "空数组",
			params: map[string]any{"edits": []any{}},
			want:   "不能为空数组",
		},
		{
			name:   "非数组",
			params: map[string]any{"edits": "内容"},
			want:   "必须是编辑对象组成的 JSON 数组",
		},
		{
			name:   "条目非对象",
			params: map[string]any{"edits": []any{"文本"}},
			want:   "第 1 项补丁必须是对象",
		},
		{
			name:   "缺少 oldString",
			params: map[string]any{"edits": []any{map[string]any{"newString": "新"}}},
			want:   "缺少 oldString",
		},
		{
			name:   "oldString 为空",
			params: map[string]any{"edits": []any{map[string]any{"oldString": "", "newString": "新"}}},
			want:   "oldString 不能为空",
		},
		{
			name:   "缺少 newString",
			params: map[string]any{"edits": []any{map[string]any{"oldString": "内容"}}},
			want:   "缺少 newString",
		},
		{
			name:   "newString 类型错误",
			params: map[string]any{"edits": []any{map[string]any{"oldString": "内容", "newString": 1}}},
			want:   "newString 必须是字符串",
		},
		{
			name:   "oldString 类型错误",
			params: map[string]any{"edits": []any{map[string]any{"oldString": 1, "newString": "新"}}},
			want:   "oldString 必须是字符串",
		},
		{
			name:   "replaceAll 类型错误",
			params: map[string]any{"edits": []any{map[string]any{"oldString": "内容", "newString": "新", "replaceAll": "yes"}}},
			want:   "replaceAll 必须是布尔值",
		},
		{
			name:   "未知字段",
			params: map[string]any{"edits": []any{map[string]any{"oldString": "内容", "newString": "新", "mode": "x"}}},
			want:   "未知字段 mode",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			params := map[string]any{"scope": scope, "packageDir": packageDir, "faceId": "text", "expectedVersion": version}
			for key, value := range tc.params {
				params[key] = value
			}
			if _, err := svc.dispatch("hypercortex.notes.patchFace", mustJSONRaw(t, params)); err == nil {
				t.Fatal("invalid edits payload must be rejected")
			} else if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want fragment %q", err, tc.want)
			}
			doc, err := svc.loadNoteFace(scope, packageDir, "text")
			if err != nil {
				t.Fatal(err)
			}
			if doc.Content != "内容" || doc.UpdatedAtMs != version {
				t.Fatalf("rejected payload must not write: content=%q version=%.0f", doc.Content, doc.UpdatedAtMs)
			}
		})
	}
}

// 单条替换错误文案保持原样（向后兼容的精确断言）。
func TestPatchNoteFaceSingleEditMessagesUnchanged(t *testing.T) {
	svc := newTestService(t)
	scope, packageDir, _ := createPatchTarget(t, svc, "单条文案", "唯一 重复 重复")

	_, err := svc.patchNoteFaceEdits(scope, packageDir, "text", []facePatchEdit{{OldString: "不存在", NewString: "x"}}, nil)
	if err == nil || err.Error() != "未找到要替换的旧文本：请在面内容中确认该文本存在后再修改" {
		t.Fatalf("not-found message changed: %v", err)
	}
	_, err = svc.patchNoteFaceEdits(scope, packageDir, "text", []facePatchEdit{{OldString: "重复", NewString: "x"}}, nil)
	if err == nil || err.Error() != "旧文本在面内容中不唯一（出现 2 次），请提供更多上下文或使用 replaceAll 全部替换" {
		t.Fatalf("not-unique message changed: %v", err)
	}
}
