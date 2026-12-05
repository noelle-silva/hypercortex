package cli

import (
	"strings"
	"testing"
)

// ---------- 1. 本地参数 / 校验错误统一退出码 2 ----------

// TestLocalValidationErrorsExitUsage 覆盖所有本地参数 / 校验路径：退出码必须是 2，
// 绝不落入 EXECUTION_FAILED（1）。
func TestLocalValidationErrorsExitUsage(t *testing.T) {
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.loadManifest": {faceSavePayload(2000)["manifest"]},
	})
	dataDir := setupPortableData(t, m.srv.URL)
	base := func(args ...string) []string {
		return append([]string{"--data-dir", dataDir, "-r", "notes"}, args...)
	}

	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "--face-id 缺 --face-kind 且无法推断",
			args: base("note", "create", "--title", "T", "--face-id", "html", "--content", "x"),
			want: "--face-kind",
		},
		{
			name: "--faces 缺 kind",
			args: base("note", "create", "--title", "T", "--faces", `[{"content":"x"}]`),
			want: "缺少 kind",
		},
		{
			name: "relations --limit 缺 --section",
			args: base("note", "relations", "--note-id", "n1", "--limit", "5"),
			want: "--limit 需要配合 --section",
		},
		{
			name: "relations --offset 缺 --section",
			args: base("note", "relations", "--note-id", "n1", "--offset", "2"),
			want: "--offset 需要配合 --section",
		},
		{
			name: "progress 非法",
			args: base("note", "write", "--dir", "d", "--expected-version", "abc"),
			want: "expected-version",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, _, errOut := runCLI(tc.args, "")
			if code != ExitUsage {
				t.Fatalf("code = %d, want %d (err=%q)", code, ExitUsage, errOut)
			}
			if !strings.Contains(errOut, "code=INVALID_ARGUMENT") && !strings.Contains(errOut, "code=DUPLICATE_FACE_KIND") {
				t.Fatalf("err = %q", errOut)
			}
			if !strings.Contains(errOut, tc.want) {
				t.Fatalf("err %q missing %q", errOut, tc.want)
			}
		})
	}
}

// 单面快捷方式：--face-kinds 恰好 1 种时自动采用。
func TestSingleFaceKindUsesSingleDeclaredKind(t *testing.T) {
	createPayload := map[string]any{
		"meta":     map[string]any{"id": "n2", "title": "新笔记", "dir": "Notes/2026-12/n2", "createdAtMs": 1000, "updatedAtMs": 1100},
		"manifest": faceSavePayload(1100)["manifest"],
	}
	writePayload := faceSavePayload(1200)
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.create":    {createPayload},
		"hypercortex.notes.saveFaces": {writePayload},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, _, errOut := runBaseCLI(t, m, dataDir, "note", "create", "--title", "新笔记", "--face-kinds", "html", "--content", "第一行")
	if code != 0 {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	face := m.calls[1].Params["input"].(map[string]any)["faces"].([]any)[0].(map[string]any)
	if face["kind"] != "html" {
		t.Fatalf("kind = %#v, want html", face["kind"])
	}
}

// note write 省略 --face-kind 时从已有笔记的面清单推断：
// --face-id 命中已有面（html 面，即使目标准备写 html 类型也要能推断出来）。
func TestNoteWriteInfersFaceKindFromExistingNote(t *testing.T) {
	manifest := faceSavePayload(2000)["manifest"]
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.tryReadManifest": {manifest},
		"hypercortex.notes.loadManifest":    {manifest},
		"hypercortex.notes.saveFaces":       {faceSavePayload(2100)},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, _, errOut := runBaseCLI(t, m, dataDir, "note", "write", "--dir", "Notes/2026-12/n1", "--face-id", "html", "--content", "<p>x</p>")
	if code != 0 {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	var saveParams map[string]any
	for _, call := range m.calls {
		if call.Method == "hypercortex.notes.saveFaces" {
			saveParams = call.Params
		}
	}
	if saveParams == nil {
		t.Fatalf("write must reach saveFaces, calls=%#v", m.calls)
	}
	face := saveParams["input"].(map[string]any)["faces"].([]any)[0].(map[string]any)
	if face["kind"] != "html" {
		t.Fatalf("inferred kind = %#v, want html", face["kind"])
	}
}

// 已有笔记只有一个面时，即使 --face-id 未命中也能推断出该面类型。
func TestNoteWriteInfersKindFromSingleFaceNote(t *testing.T) {
	manifest := map[string]any{
		"schemaVersion": 2, "id": "n1", "title": "标题",
		"faceOrder": []any{"doc"},
		"faces":     map[string]any{"doc": map[string]any{"id": "doc", "kind": "html", "title": "网页", "file": "doc.html"}},
	}
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.tryReadManifest": {manifest},
		"hypercortex.notes.loadManifest":    {manifest},
		"hypercortex.notes.saveFaces":       {faceSavePayload(2100)},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, _, errOut := runBaseCLI(t, m, dataDir, "note", "write", "--dir", "Notes/2026-12/n1", "--face-id", "ghost", "--content", "x")
	if code != 0 {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	face := m.lastCall().Params["input"].(map[string]any)["faces"].([]any)[0].(map[string]any)
	if face["kind"] != "html" {
		t.Fatalf("inferred kind = %#v, want html", face["kind"])
	}
}

// ---------- 2. note create 预校验：绝不产生孤儿笔记 ----------

func TestNoteCreatePreValidatesFacesBeforeRPC(t *testing.T) {
	cases := []struct {
		name string
		args []string
		code string
		want string
	}{
		{
			name: "缺 kind",
			args: []string{"note", "create", "--title", "T", "--faces", `[{"content":"a"}]`},
			code: "INVALID_ARGUMENT",
			want: "第 1 项缺少 kind 字段",
		},
		{
			name: "kind 为空串",
			args: []string{"note", "create", "--title", "T", "--faces", `[{"kind":"","content":"a"}]`},
			code: "INVALID_ARGUMENT",
			want: "第 1 项缺少 kind 字段",
		},
		{
			name: "同类型两个面",
			args: []string{"note", "create", "--title", "T", "--faces", `[{"kind":"markdown","content":"a"},{"kind":"markdown","content":"b"}]`},
			code: "DUPLICATE_FACE_KIND",
			want: "面类型 markdown 最多只能有一个面",
		},
		{
			name: "face-kinds 重复声明",
			args: []string{"note", "create", "--title", "T", "--face-kinds", "markdown,markdown"},
			code: "DUPLICATE_FACE_KIND",
			want: "面类型 markdown 最多只能有一个面",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newMockServer(t, nil)
			dataDir := setupPortableData(t, m.srv.URL)
			code, _, errOut := runBaseCLI(t, m, dataDir, tc.args...)
			if code != ExitUsage {
				t.Fatalf("code = %d, want %d (err=%q)", code, ExitUsage, errOut)
			}
			if !strings.Contains(errOut, "code="+tc.code) || !strings.Contains(errOut, tc.want) {
				t.Fatalf("err = %q (want code %s and %q)", errOut, tc.code, tc.want)
			}
			if len(m.calls) != 0 {
				t.Fatalf("validation must fail before any RPC, calls=%#v", m.calls)
			}
			for _, internal := range []string{"text.md", "html-view.html", "html.html"} {
				if strings.Contains(errOut, internal) {
					t.Fatalf("err must not expose internal filename %q: %q", internal, errOut)
				}
			}
		})
	}
}

// ---------- 3. --json 顶层 data 一致 / 错误去重 / patch-face 错误码 ----------

// TestWriteCommandsCarryTopLevelData 验证全部写命令在 --json 下都带干净的顶层 data。
func TestWriteCommandsCarryTopLevelData(t *testing.T) {
	save := faceSavePayload(2100)
	created := map[string]any{
		"meta":     map[string]any{"id": "n2", "title": "新笔记", "dir": "Notes/2026-12/n2", "createdAtMs": 1000, "updatedAtMs": 1100},
		"manifest": faceSavePayload(1100)["manifest"],
		"version":  1100,
	}
	favDoc := map[string]any{
		"version": 1, "rootFolderId": "root", "updatedAtMs": 3000,
		"folders":        map[string]any{"root": map[string]any{"id": "root", "title": "根"}},
		"refsByFolderId": map[string]any{},
	}

	cases := []struct {
		name        string
		args        []string
		responses   map[string][]any
		wantDataKey []string
	}{
		{
			name:        "note create",
			args:        []string{"note", "create", "--title", "新笔记", "--face-kind", "markdown", "--content", "x"},
			responses:   map[string][]any{"hypercortex.notes.create": {created}, "hypercortex.notes.saveFaces": {save}},
			wantDataKey: []string{"noteId", "dir", "version", "facesWritten"},
		},
		{
			name:        "note write",
			args:        []string{"note", "write", "--dir", "Notes/2026-12/n1", "--face-kind", "markdown", "--face-id", "text", "--content", "x"},
			responses:   map[string][]any{"hypercortex.notes.tryReadManifest": {save["manifest"]}, "hypercortex.notes.saveFaces": {save}},
			wantDataKey: []string{"noteId", "dir", "version", "facesWritten", "titleChanged"},
		},
		{
			name:        "note append",
			args:        []string{"note", "append", "--dir", "Notes/2026-12/n1", "--face-id", "text", "--content", "新行"},
			responses:   map[string][]any{"hypercortex.notes.loadManifest": {save["manifest"]}, "hypercortex.notes.loadFace": {map[string]any{"id": "text", "noteId": "n1", "face": map[string]any{"id": "text", "kind": "markdown"}, "content": "旧", "exists": true}}, "hypercortex.notes.saveFaces": {save}},
			wantDataKey: []string{"noteId", "dir", "faceId", "version"},
		},
		{
			name:        "note patch-face",
			args:        []string{"note", "patch-face", "--dir", "Notes/2026-12/n1", "--face-id", "text", "--old", "旧", "--new", "新"},
			responses:   map[string][]any{"hypercortex.notes.patchFace": {save}},
			wantDataKey: []string{"noteId", "dir", "faceId", "version"},
		},
		{
			name:        "note update-meta",
			args:        []string{"note", "update-meta", "--dir", "Notes/2026-12/n1", "--title", "新标题"},
			responses:   map[string][]any{"hypercortex.notes.updateMetadata": {map[string]any{"version": 2200, "changed": true, "meta": map[string]any{"id": "n1"}}}},
			wantDataKey: []string{"noteId", "dir", "version", "changed"},
		},
		{
			name:        "face order",
			args:        []string{"face", "order", "--dir", "Notes/2026-12/n1", "--face-order", "html,text"},
			responses:   map[string][]any{"hypercortex.notes.saveFaceOrder": {save}},
			wantDataKey: []string{"noteId", "dir", "version", "faceOrder"},
		},
		{
			name:        "face settings",
			args:        []string{"face", "settings", "--dir", "Notes/2026-12/n1", "--face-id", "html", "--settings-kv", "displayMode=natural"},
			responses:   map[string][]any{"hypercortex.notes.saveFaceSettings": {save}},
			wantDataKey: []string{"noteId", "faceId", "version", "settings"},
		},
		{
			name:        "face delete",
			args:        []string{"face", "delete", "--dir", "Notes/2026-12/n1", "--face-id", "html"},
			responses:   map[string][]any{"hypercortex.notes.deleteFace": {save}},
			wantDataKey: []string{"noteId", "dir", "faceId", "version", "remainingFaces"},
		},
		{
			name:        "version publish",
			args:        []string{"version", "publish", "--dir", "Notes/2026-12/n1", "--commit-name", "v1"},
			responses:   map[string][]any{"hypercortex.notes.versions.publish": {map[string]any{"versionId": "v1", "commitName": "v1", "createdAtMs": 3000}}},
			wantDataKey: []string{"dir", "versionId", "commitName"},
		},
		{
			name:        "fav add",
			args:        []string{"fav", "add", "--folder-id", "f1", "--kind", "note", "--target-id", "n1"},
			responses:   map[string][]any{"hypercortex.favorites.addItem": {map[string]any{"version": 3000, "folderId": "f1", "refId": "r1"}}},
			wantDataKey: []string{"folderId", "kind", "targetId", "version"},
		},
		{
			name:        "fav list",
			args:        []string{"fav", "list"},
			responses:   map[string][]any{"hypercortex.favorites.tryLoad": {favDoc}},
			wantDataKey: []string{"version", "folders", "refsByFolderId"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newMockServer(t, tc.responses)
			dataDir := setupPortableData(t, m.srv.URL)
			args := append(baseCLIArgs(dataDir), tc.args...)
			args = append(args, "--json")
			code, out, errOut := runCLI(args, "")
			if code != 0 {
				t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
			}
			data := jsonDataField(t, out)
			if data == nil {
				t.Fatalf("missing top-level data: %q", out)
			}
			for _, key := range tc.wantDataKey {
				if _, ok := data[key]; !ok {
					t.Fatalf("data missing %q: %#v", key, data)
				}
			}
		})
	}

	// asset upload 的 data 由 metadata.data 显式声明（items/total）。
	t.Run("asset upload", func(t *testing.T) {
		source := fakeAssetPath(t, "pic.png", "x")
		m := newMockServer(t, map[string][]any{
			"hypercortex.assets.upload.sync": {[]any{map[string]any{"assetId": "hash", "ext": "png", "kind": "image"}}},
		})
		dataDir := setupPortableData(t, m.srv.URL)
		code, out, _ := runCLI(append(baseCLIArgs(dataDir), "asset", "upload", "--file", source, "--json"), "")
		if code != 0 {
			t.Fatalf("code=%d", code)
		}
		data := jsonDataField(t, out)
		if data == nil || data["items"] == nil {
			t.Fatalf("asset upload data = %#v", data)
		}
	})
}

func baseCLIArgs(dataDir string) []string {
	return []string{"--data-dir", dataDir, "-r", "notes"}
}

// --json 失败响应：错误文案只出现在顶层 error，metadata 不重复整段字符串。
func TestJSONFailureDoesNotDuplicateErrorInMetadata(t *testing.T) {
	m := newMockServer(t, nil)
	m.failures["hypercortex.notes.loadManifest"] = map[string]any{"message": "笔记不存在", "code": "NOTE_NOT_FOUND"}
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, _ := runCLI(append(baseCLIArgs(dataDir), "note", "read", "--dir", "Notes/ghost", "--json"), "")
	if code != ExitNotFound {
		t.Fatalf("code = %d", code)
	}
	parsed := decodeJSONOutput(t, out)
	meta, _ := parsed["metadata"].(map[string]any)
	if _, exists := meta["error"]; exists {
		t.Fatalf("metadata.error must be removed: %#v", meta)
	}
	if parsed["error"] == "" || meta["code"] != "NOTE_NOT_FOUND" || meta["statusLine"] == "" {
		t.Fatalf("parsed = %#v", parsed)
	}
}

// patch-face 语义失败：旧文本多处命中 → PATCH_NOT_UNIQUE；不存在 → PATCH_NOT_FOUND。
func TestPatchFaceClassifiesSemanticFailures(t *testing.T) {
	cases := []struct {
		name     string
		failure  map[string]any
		wantCode string
	}{
		{
			name:     "后端结构化码",
			failure:  map[string]any{"message": "旧文本命中多处", "code": "PATCH_NOT_UNIQUE"},
			wantCode: "PATCH_NOT_UNIQUE",
		},
		{
			name:     "中文文案兜底不唯一",
			failure:  map[string]any{"message": "旧文本在面内容中不唯一（出现 2 次），请提供更多上下文或使用 replaceAll"},
			wantCode: "PATCH_NOT_UNIQUE",
		},
		{
			name:     "中文文案兜底未找到",
			failure:  map[string]any{"message": "未找到要替换的旧文本"},
			wantCode: "PATCH_NOT_FOUND",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newMockServer(t, nil)
			m.failures["hypercortex.notes.patchFace"] = tc.failure
			dataDir := setupPortableData(t, m.srv.URL)

			code, out, errOut := runCLI(append(baseCLIArgs(dataDir), "note", "patch-face", "--dir", "d", "--face-id", "text", "--old", "旧", "--new", "新", "--json"), "")
			if code != ExitUsage {
				t.Fatalf("code = %d (out=%q err=%q)", code, out, errOut)
			}
			parsed := decodeJSONOutput(t, out)
			meta, _ := parsed["metadata"].(map[string]any)
			if meta["code"] != tc.wantCode {
				t.Fatalf("code = %#v, want %s", meta["code"], tc.wantCode)
			}
		})
	}
}

// ---------- 4. did you mean ----------

func TestUnknownSubcommandSuggestsClosest(t *testing.T) {
	cases := []struct {
		group string
		bad   string
		want  string
	}{
		{"note", "searches", "search"},
		{"note", "writ", "write"},
		{"asset", "uplod", "upload"},
		{"face", "lst", "list"},
		{"version", "pubish", "publish"},
		{"fav", "craete-folder", "create-folder"},
		{"trash", "lst", "list"},
		{"repo", "lst", "list"},
		{"config", "shwo", "show"},
	}
	for _, tc := range cases {
		t.Run(tc.group+" "+tc.bad, func(t *testing.T) {
			code, _, errOut := runCLI([]string{tc.group, tc.bad}, "")
			if code != ExitUsage {
				t.Fatalf("code = %d, want %d (err=%q)", code, ExitUsage, errOut)
			}
			if !strings.Contains(errOut, "did you mean: "+tc.want) {
				t.Fatalf("err = %q, want suggestion %q", errOut, tc.want)
			}
			if !strings.Contains(errOut, "code=UNKNOWN_COMMAND") {
				t.Fatalf("err missing code: %q", errOut)
			}
		})
	}
}

func TestExecUnknownJSONKeySuggests(t *testing.T) {
	code, _, errOut := runCLI([]string{"exec", "search_notes", "--input", `{"qurey":"x"}`}, "")
	if code != ExitUsage {
		t.Fatalf("code = %d (err=%q)", code, errOut)
	}
	if !strings.Contains(errOut, "qurey (did you mean: query?)") {
		t.Fatalf("err = %q", errOut)
	}
}

func TestExecMissingRequiredArgumentsReportsAll(t *testing.T) {
	code, _, errOut := runCLI([]string{"exec", "write_note", "--input", `{}`}, "")
	if code != ExitUsage {
		t.Fatalf("code = %d (err=%q)", code, errOut)
	}
	if !strings.Contains(errOut, "missing required argument(s): dir, noteId, title, faces") {
		t.Fatalf("err = %q", errOut)
	}
}

// ---------- 5. repo add / remove 配置完整度元数据 ----------

func TestRepoMutationsReportConfigCompleteness(t *testing.T) {
	dataDir := setupPortableData(t, "http://127.0.0.1:1")

	// 移除最后一个仓库：仍以 0 退出，但给出 NO_REPOS_REGISTERED 告警。
	code, out, errOut := runCLI([]string{"--data-dir", dataDir, "--json", "repo", "remove", "--id", "notes"}, "")
	if code != 0 {
		t.Fatalf("remove notes => code=%d err=%q", code, errOut)
	}
	code, out, errOut = runCLI([]string{"--data-dir", dataDir, "--json", "repo", "remove", "--id", "work"}, "")
	if code != 0 {
		t.Fatalf("remove work => code=%d err=%q", code, errOut)
	}
	parsed := decodeJSONOutput(t, out)
	meta, _ := parsed["metadata"].(map[string]any)
	if meta["configComplete"] != false {
		t.Fatalf("configComplete = %#v", meta["configComplete"])
	}
	if !warningsContain(meta["warnings"], "NO_REPOS_REGISTERED") {
		t.Fatalf("warnings = %#v", meta["warnings"])
	}
	data, _ := parsed["data"].(map[string]any)
	if data == nil || !warningsContain(data["warnings"], "NO_REPOS_REGISTERED") || data["configComplete"] != false {
		t.Fatalf("data = %#v", data)
	}

	// 未配置 endpoint 的空配置目录里 repo add：0 退出 + ENDPOINT_MISSING。
	emptyDir := t.TempDir()
	code, out, errOut = runCLI([]string{"--data-dir", emptyDir, "--json", "repo", "add", "--id", "notes", "--key", "k"}, "")
	if code != 0 {
		t.Fatalf("add => code=%d err=%q", code, errOut)
	}
	parsed = decodeJSONOutput(t, out)
	meta, _ = parsed["metadata"].(map[string]any)
	if meta["configComplete"] != false || !warningsContain(meta["warnings"], "ENDPOINT_MISSING") {
		t.Fatalf("metadata = %#v", meta)
	}
	data, _ = parsed["data"].(map[string]any)
	if data == nil || !warningsContain(data["warnings"], "ENDPOINT_MISSING") {
		t.Fatalf("data = %#v", data)
	}
}

func warningsContain(raw any, want string) bool {
	list, _ := raw.([]any)
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

// ---------- 6. 帮助文案 ----------

func TestFavHelpExplainsVersionVsUpdatedAtMs(t *testing.T) {
	for _, args := range [][]string{
		{"help", "fav"},
		{"fav", "create-folder", "--help"},
		{"fav", "update-folder", "--help"},
		{"fav", "add", "--help"},
	} {
		code, out, errOut := runCLI(args, "")
		if code != 0 || errOut != "" {
			t.Fatalf("%v => code=%d err=%q", args, code, errOut)
		}
		if !strings.Contains(out, "updatedAtMs") || !strings.Contains(out, "data.version") {
			t.Fatalf("%v help missing version semantics: %q", args, out)
		}
	}
	_, out, _ := runCLI([]string{"help", "fav"}, "")
	if !strings.Contains(out, "读-改-写示例") {
		t.Fatalf("fav help missing read-then-write example: %q", out)
	}
}

func TestVersionPublishHelpWarnsCmdMetacharacters(t *testing.T) {
	code, out, errOut := runCLI([]string{"help", "version", "publish"}, "")
	if code != 0 || errOut != "" {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	for _, fragment := range []string{"--commit-name-file", "& | < > ^"} {
		if !strings.Contains(out, fragment) {
			t.Fatalf("version publish help missing %q: %q", fragment, out)
		}
	}
}
