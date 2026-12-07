package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hyp-cli/internal/hypcore"
)

// fakeAssetPath 在测试临时目录里造一个真实文件，返回其绝对路径与一个不存在的兄弟路径。
func fakeAssetPath(t *testing.T, name string, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write fixture file: %v", err)
	}
	return path
}

// jsonOutput 把 --json 模式的 stdout 解码为统一输出结构，并断言 metadata。
func jsonOutput(t *testing.T, stdout string) hypcore.ExecutionOutput {
	t.Helper()
	var parsed hypcore.ExecutionOutput
	if err := json.Unmarshal([]byte(stdout), &parsed); err != nil {
		t.Fatalf("decode json output: %v (raw=%q)", err, stdout)
	}
	return parsed
}

// jsonDataField 从 --json 输出中取出结构化 data：
// 优先顶层的 data（合流后的统一协议），回退 metadata.data（本分支独立协议）。
func jsonDataField(t *testing.T, stdout string) map[string]any {
	t.Helper()
	var raw map[string]any
	if err := json.Unmarshal([]byte(stdout), &raw); err != nil {
		t.Fatalf("decode json output: %v (raw=%q)", err, stdout)
	}
	if data, ok := raw["data"].(map[string]any); ok {
		return data
	}
	metadata, _ := raw["metadata"].(map[string]any)
	data, _ := metadata["data"].(map[string]any)
	return data
}

func assetPagePayload() map[string]any {
	return map[string]any{
		"items": []any{
			map[string]any{"name": "abc.png", "assetId": "abc", "ext": "png", "kind": "image", "mime": "image/png", "size": 512, "displayName": "封面", "remark": "旧备注", "tags": []any{"旧标签"}},
			map[string]any{"name": "def.pdf", "assetId": "def", "ext": "pdf", "kind": "document", "size": 1024},
		},
		"total": 2,
	}
}

// TestAssetUploadConvertsToAbsolutePaths 覆盖反馈 #17：
// 相对路径、--files JSON、--files-file 里的路径全部先转成绝对路径再发 RPC。
func TestAssetUploadConvertsToAbsolutePaths(t *testing.T) {
	// 切到源文件所在目录后使用纯文件名，保证相对路径一定可解析（无跨盘符问题）。
	source := fakeAssetPath(t, "图.png", "png-bytes")
	chdirWithCleanup(t, filepath.Dir(source))
	rel := "图.png"

	uploadResult := []any{map[string]any{"assetId": "abc", "ext": "png", "kind": "image", "name": "图", "marker": "{{asset:abc.png}}"}}
	m := newMockServer(t, map[string][]any{
		"hypercortex.assets.upload.sync": {uploadResult, uploadResult, uploadResult},
	})
	dataDir := setupPortableData(t, m.srv.URL)
	base := func(args ...string) []string {
		return append([]string{"--data-dir", dataDir, "-r", "notes"}, args...)
	}

	// 1. 相对路径的 --file。
	code, out, errOut := runCLI(base("asset", "upload", "--file", rel), "")
	if code != 0 {
		t.Fatalf("upload relative => code=%d out=%q err=%q", code, out, errOut)
	}
	entry := m.lastCall().Params["files"].([]any)[0].(map[string]any)
	if !samePath(entry["path"].(string), source) {
		t.Fatalf("path = %#v, want absolute %q", entry["path"], source)
	}

	// 2. --files JSON：相对路径同样转绝对路径，并保留 displayName。
	rawJSON := `[{"path":` + quoteJSON(t, rel) + `,"displayName":"封面"}]`
	code, _, errOut = runCLI(base("asset", "upload", "--files", rawJSON), "")
	if code != 0 {
		t.Fatalf("upload --files => code=%d err=%q", code, errOut)
	}
	entry = m.lastCall().Params["files"].([]any)[0].(map[string]any)
	if !samePath(entry["path"].(string), source) || entry["displayName"] != "封面" {
		t.Fatalf("files entry = %#v", entry)
	}

	// 3. --files-file - 从 stdin 读取。
	code, _, errOut = runCLI(base("asset", "upload", "--files-file", "-"), `[{"path":`+quoteJSON(t, rel)+`}]`)
	if code != 0 {
		t.Fatalf("upload --files-file => code=%d err=%q", code, errOut)
	}
	entry = m.lastCall().Params["files"].([]any)[0].(map[string]any)
	if !samePath(entry["path"].(string), source) {
		t.Fatalf("stdin entry path = %#v", entry["path"])
	}
}

// chdirWithCleanup 切换工作目录并在测试结束时恢复（不依赖 t.Chdir，兼容 go1.22 的 vet 检查）。
func chdirWithCleanup(t *testing.T, dir string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir %q: %v", dir, err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(old); err != nil {
			t.Fatalf("restore cwd %q: %v", old, err)
		}
	})
}

// samePath 比较两个路径是否指向同一位置：忽略清理差异与 Windows 路径大小写。
func samePath(left string, right string) bool {
	return strings.EqualFold(filepath.Clean(left), filepath.Clean(right))
}

// TestAssetUploadMissingSourceReportsAbsolutePath 覆盖反馈 #17：本地探测失败时错误码为
// FILE_NOT_FOUND，且错误文案带解析后的绝对路径。
func TestAssetUploadMissingSourceReportsAbsolutePath(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "ghost.png")

	m := newMockServer(t, map[string][]any{
		// 后端同样报告源文件缺失（真实行为），验证工具把它收敛为带绝对路径的 FILE_NOT_FOUND。
		"hypercortex.assets.upload.sync": {},
	})
	m.failures["hypercortex.assets.upload.sync"] = map[string]any{"message": "源文件不存在：请检查上传的本地文件路径是否正确", "code": "FILE_NOT_FOUND"}
	dataDir := setupPortableData(t, m.srv.URL)

	code, stdout, _ := runCLI([]string{"--data-dir", dataDir, "-r", "notes", "--json", "asset", "upload", "--file", missing}, "")
	if code == 0 {
		t.Fatalf("expected failure, got code=0 stdout=%q", stdout)
	}
	parsed := jsonOutput(t, stdout)
	if parsed.Status != hypcore.StatusFailed {
		t.Fatalf("status = %s", parsed.Status)
	}
	if parsed.Metadata["code"] != "FILE_NOT_FOUND" {
		t.Fatalf("metadata = %#v", parsed.Metadata)
	}
	if !strings.Contains(parsed.Error, missing) {
		t.Fatalf("error %q must contain absolute path %q", parsed.Error, missing)
	}
}

// TestAssetUploadDoesNotMisdiagnoseOtherFailures 覆盖反馈 #17 的边界：
// 源文件存在但上传因其他原因失败时，必须原样透传后端错误，不得误报 FILE_NOT_FOUND。
func TestAssetUploadDoesNotMisdiagnoseOtherFailures(t *testing.T) {
	source := fakeAssetPath(t, "ok.png", "x")
	m := newMockServer(t, map[string][]any{
		"hypercortex.assets.upload.sync": {},
	})
	m.failures["hypercortex.assets.upload.sync"] = map[string]any{"message": "磁盘空间不足", "code": "STORAGE_FULL"}
	dataDir := setupPortableData(t, m.srv.URL)

	code, stdout, _ := runCLI([]string{"--data-dir", dataDir, "-r", "notes", "--json", "asset", "upload", "--file", source}, "")
	if code == 0 {
		t.Fatalf("expected failure")
	}
	parsed := jsonOutput(t, stdout)
	if parsed.Metadata["code"] != "STORAGE_FULL" || !strings.Contains(parsed.Error, "磁盘空间不足") {
		t.Fatalf("metadata = %#v error = %q", parsed.Metadata, parsed.Error)
	}
}

// TestAssetUploadRequiresMatchingDisplayNames 覆盖反馈 #16：
// --display-name 数量必须与文件数完全一致，不允许部分配对。
func TestAssetUploadRequiresMatchingDisplayNames(t *testing.T) {
	first := fakeAssetPath(t, "a.png", "a")
	second := fakeAssetPath(t, "b.png", "b")

	m := newMockServer(t, map[string][]any{})
	dataDir := setupPortableData(t, m.srv.URL)
	base := func(args ...string) []string {
		return append([]string{"--data-dir", dataDir, "-r", "notes"}, args...)
	}

	// 2 个文件 + 1 个显示名：明确报错（退出码 2），且不发任何 RPC。
	code, _, errOut := runCLI(base("asset", "upload", "--file", first, "--file", second, "--display-name", "只有一个"), "")
	if code != ExitUsage || !strings.Contains(errOut, "必须与文件数量（2）完全一致") {
		t.Fatalf("mismatched names => code=%d err=%q", code, errOut)
	}
	if len(m.calls) != 0 {
		t.Fatalf("no rpc call expected, calls=%#v", m.calls)
	}

	// 2 个文件 + 2 个显示名：一一配对成功。
	m.responses["hypercortex.assets.upload.sync"] = []any{
		[]any{
			map[string]any{"assetId": "a", "ext": "png", "kind": "image", "name": "甲", "marker": "{{asset:a.png}}"},
			map[string]any{"assetId": "b", "ext": "png", "kind": "image", "name": "乙", "marker": "{{asset:b.png}}"},
		},
	}
	code, _, errOut = runCLI(base("asset", "upload", "--file", first, "--file", second, "--display-name", "甲", "--display-name", "乙"), "")
	if code != 0 {
		t.Fatalf("matched names => code=%d err=%q", code, errOut)
	}
	files := m.lastCall().Params["files"].([]any)
	if len(files) != 2 {
		t.Fatalf("files = %#v", files)
	}
	if files[0].(map[string]any)["displayName"] != "甲" || files[1].(map[string]any)["displayName"] != "乙" {
		t.Fatalf("files = %#v", files)
	}

	// 完全省略 --display-name 仍然合法。
	m.responses["hypercortex.assets.upload.sync"] = []any{
		[]any{map[string]any{"assetId": "a", "ext": "png", "kind": "image", "marker": "{{asset:a.png}}"}},
	}
	code, _, errOut = runCLI(base("asset", "upload", first), "")
	if code != 0 {
		t.Fatalf("no display names => code=%d err=%q", code, errOut)
	}
}

// TestAssetUploadEchoesFullAssetIDAndMetadata 覆盖反馈 #14：
// 上传结果回显完整带扩展名 assetId，metadata 同时给出 items 与 assetIds。
func TestAssetUploadEchoesFullAssetIDAndMetadata(t *testing.T) {
	source := fakeAssetPath(t, "pic.png", "x")
	m := newMockServer(t, map[string][]any{
		"hypercortex.assets.upload.sync": {[]any{
			map[string]any{"assetId": "hash123", "ext": "png", "kind": "image", "mime": "image/png", "name": "pic", "marker": "{{asset:hash123.png}}"},
		}},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, stdout, errOut := runCLI([]string{"--data-dir", dataDir, "-r", "notes", "--json", "asset", "upload", "--file", source}, "")
	if code != 0 {
		t.Fatalf("upload => code=%d err=%q", code, errOut)
	}
	parsed := jsonOutput(t, stdout)
	if !strings.Contains(parsed.Content, "assetId：hash123.png") || !strings.Contains(parsed.Content, "原始编号：hash123") {
		t.Fatalf("content = %q", parsed.Content)
	}
	ids, _ := parsed.Metadata["assetIds"].([]any)
	if len(ids) != 1 || ids[0] != "hash123.png" {
		t.Fatalf("assetIds = %#v", parsed.Metadata["assetIds"])
	}
	items, _ := parsed.Metadata["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("items = %#v", parsed.Metadata["items"])
	}
	item := items[0].(map[string]any)
	if item["assetId"] != "hash123.png" || item["rawAssetId"] != "hash123" || item["ext"] != "png" ||
		item["kind"] != "image" || item["mime"] != "image/png" || item["marker"] != "{{asset:hash123.png}}" {
		t.Fatalf("item = %#v", item)
	}
}

// TestAssetUploadReusedFlagObservability 验证上传去重的 reused 可观测性：
// 首次上传 reused=false，重复内容上传 reused=true；items / data / metadata 三处一致，
// 人读正文对复用条目追加说明。
func TestAssetUploadReusedFlagObservability(t *testing.T) {
	source := fakeAssetPath(t, "dup.png", "same-bytes")
	first := []any{map[string]any{"assetId": "hash999", "ext": "png", "kind": "image", "name": "dup", "marker": "{{asset:hash999.png}}", "reused": false}}
	duplicate := []any{map[string]any{"assetId": "hash999", "ext": "png", "kind": "image", "name": "dup", "marker": "{{asset:hash999.png}}", "reused": true}}
	m := newMockServer(t, map[string][]any{
		"hypercortex.assets.upload.sync": {first, duplicate, first, duplicate},
	})
	dataDir := setupPortableData(t, m.srv.URL)
	base := func(args ...string) []string {
		return append([]string{"--data-dir", dataDir, "-r", "notes"}, args...)
	}

	code, stdout, errOut := runCLI(base("--json", "asset", "upload", "--file", source), "")
	if code != 0 {
		t.Fatalf("first upload => code=%d err=%q", code, errOut)
	}
	data := jsonDataField(t, stdout)
	if data["reusedCount"] != float64(0) {
		t.Fatalf("first data = %#v", data)
	}
	item := data["items"].([]any)[0].(map[string]any)
	if item["reused"] != false {
		t.Fatalf("first item = %#v", item)
	}

	code, stdout, errOut = runCLI(base("--json", "asset", "upload", "--file", source), "")
	if code != 0 {
		t.Fatalf("duplicate upload => code=%d err=%q", code, errOut)
	}
	parsed := jsonOutput(t, stdout)
	data = jsonDataField(t, stdout)
	if data["reusedCount"] != float64(1) {
		t.Fatalf("duplicate data = %#v", data)
	}
	item = data["items"].([]any)[0].(map[string]any)
	if item["reused"] != true {
		t.Fatalf("duplicate item = %#v", item)
	}
	if parsed.Metadata["reusedCount"] != float64(1) {
		t.Fatalf("metadata = %#v", parsed.Metadata)
	}
	if !strings.Contains(parsed.Content, "（内容已存在，复用已有附件）") {
		t.Fatalf("content = %q", parsed.Content)
	}
}

// TestAssetUpdateMetaIsIncrementalPatch 覆盖反馈 #15：
// 只传部分字段时先查询现有元数据、保留未传入字段；同时支持完整 / 裸编号寻址。
func TestAssetUpdateMetaIsIncrementalPatch(t *testing.T) {
	page := assetPagePayload()
	m := newMockServer(t, map[string][]any{
		"hypercortex.assets.listPage": {page, page, page, page},
		"hypercortex.assets.updateMetadata": {
			map[string]any{"assetId": "abc", "ext": "png", "name": "abc.png", "displayName": "封面", "remark": "新备注", "tags": []any{"旧标签"}},
			map[string]any{"assetId": "abc", "ext": "png", "name": "abc.png", "displayName": "封面", "remark": "旧备注", "tags": []any{}},
		},
	})
	dataDir := setupPortableData(t, m.srv.URL)
	base := func(args ...string) []string {
		return append([]string{"--data-dir", dataDir, "-r", "notes", "--json"}, args...)
	}

	// 1. 只传 remark（裸编号）：displayName / tags 保留原值。
	code, stdout, errOut := runCLI(base("asset", "update-meta", "--asset-id", "abc", "--remark", "新备注"), "")
	if code != 0 {
		t.Fatalf("partial update => code=%d err=%q", code, errOut)
	}
	updateParams := m.calls[len(m.calls)-1].Params
	metadata := updateParams["metadata"].(map[string]any)
	if metadata["displayName"] != "封面" || metadata["remark"] != "新备注" {
		t.Fatalf("metadata = %#v", metadata)
	}
	if tags := metadata["tags"].([]any); len(tags) != 1 || tags[0] != "旧标签" {
		t.Fatalf("tags must be preserved: %#v", metadata["tags"])
	}
	if updateParams["assetId"] != "abc" || updateParams["ext"] != "png" {
		t.Fatalf("addressing params = %#v", updateParams)
	}
	parsed := jsonOutput(t, stdout)
	if parsed.Metadata["mergedExisting"] != true {
		t.Fatalf("metadata = %#v", parsed.Metadata)
	}
	asset, _ := parsed.Metadata["asset"].(map[string]any)
	if asset["assetId"] != "abc" || asset["remark"] != "新备注" {
		t.Fatalf("metadata.asset = %#v", parsed.Metadata["asset"])
	}

	// 2. 只传 tags（完整编号 abc.png）：解析到同一附件且保留 remark。
	code, stdout, errOut = runCLI(base("asset", "update-meta", "--asset-id", "abc.png", "--tags", ""), "")
	if code != 0 {
		t.Fatalf("clear tags => code=%d err=%q", code, errOut)
	}
	updateParams = m.calls[len(m.calls)-1].Params
	metadata = updateParams["metadata"].(map[string]any)
	if metadata["remark"] != "旧备注" {
		t.Fatalf("remark must be preserved: %#v", metadata)
	}
	if tags := metadata["tags"].([]any); len(tags) != 0 {
		t.Fatalf("explicit empty tags must clear: %#v", metadata["tags"])
	}
	parsed = jsonOutput(t, stdout)
	if asset, _ := parsed.Metadata["asset"].(map[string]any); asset["tags"] == nil {
		t.Fatalf("metadata.asset = %#v", parsed.Metadata["asset"])
	}
}

// TestAssetUpdateMetaRejectsEmptyPatch 覆盖反馈 #15：三个可编辑字段全部未传时快速失败。
func TestAssetUpdateMetaRejectsEmptyPatch(t *testing.T) {
	m := newMockServer(t, nil)
	dataDir := setupPortableData(t, m.srv.URL)

	code, stdout, _ := runCLI([]string{"--data-dir", dataDir, "-r", "notes", "--json", "asset", "update-meta", "--asset-id", "abc.png"}, "")
	if code == 0 {
		t.Fatalf("expected failure")
	}
	parsed := jsonOutput(t, stdout)
	if parsed.Metadata["code"] != "INVALID_ARGUMENT" {
		t.Fatalf("metadata = %#v", parsed.Metadata)
	}
	if !strings.Contains(parsed.Error, "at least one of displayName, remark, tags is required") {
		t.Fatalf("error = %q", parsed.Error)
	}
	if len(m.calls) != 0 {
		t.Fatalf("no rpc call expected, calls=%#v", m.calls)
	}
}

// TestAssetUpdateMetaBareIDNotFoundAndAmbiguous 覆盖反馈 #14：
// 裸编号找不到报 ASSET_NOT_FOUND；命中多个扩展名要求显式传 ext。
func TestAssetUpdateMetaBareIDNotFoundAndAmbiguous(t *testing.T) {
	ambiguous := map[string]any{
		"items": []any{
			map[string]any{"name": "abc.png", "assetId": "abc", "ext": "png"},
			map[string]any{"name": "abc.jpg", "assetId": "abc", "ext": "jpg"},
		},
		"total": 2,
	}
	m := newMockServer(t, map[string][]any{
		"hypercortex.assets.listPage": {ambiguous, ambiguous},
	})
	dataDir := setupPortableData(t, m.srv.URL)
	base := func(args ...string) []string {
		return append([]string{"--data-dir", dataDir, "-r", "notes", "--json"}, args...)
	}

	// 裸编号命中两个扩展名：要求显式传 ext（完整编号 abc.png 同样先命中自身再回落）。
	code, stdout, _ := runCLI(base("asset", "update-meta", "--asset-id", "abc", "--remark", "x"), "")
	if code == 0 {
		t.Fatalf("ambiguous id must fail")
	}
	parsed := jsonOutput(t, stdout)
	if parsed.Metadata["code"] != "INVALID_ARGUMENT" || !strings.Contains(parsed.Error, "请显式传入 ext") {
		t.Fatalf("metadata = %#v error = %q", parsed.Metadata, parsed.Error)
	}
	if !strings.Contains(parsed.Error, "png、jpg") {
		t.Fatalf("ambiguous error should list extensions: %q", parsed.Error)
	}

	code, stdout, _ = runCLI(base("asset", "update-meta", "--asset-id", "ghost", "--remark", "x"), "")
	if code == 0 {
		t.Fatalf("missing id must fail")
	}
	parsed = jsonOutput(t, stdout)
	if parsed.Metadata["code"] != "ASSET_NOT_FOUND" {
		t.Fatalf("metadata = %#v", parsed.Metadata)
	}
}

// TestAssetUpdateMetaExplicitExtSkipsLookup 覆盖反馈 #15：显式传 ext 时不做额外查询，
// 并对未提供字段给出醒目提示。
func TestAssetUpdateMetaExplicitExtSkipsLookup(t *testing.T) {
	m := newMockServer(t, map[string][]any{
		"hypercortex.assets.updateMetadata": {map[string]any{"assetId": "abc", "ext": "png", "name": "abc.png", "remark": "新"}},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	// 完整编号 + 显式同名 ext：剥掉重复后缀，避免 abc.png.png。
	code, stdout, errOut := runCLI([]string{"--data-dir", dataDir, "-r", "notes", "--json", "asset", "update-meta", "--asset-id", "abc.png", "--ext", "png", "--remark", "新"}, "")
	if code != 0 {
		t.Fatalf("explicit ext => code=%d err=%q", code, errOut)
	}
	if calls := m.calls; len(calls) != 1 || calls[0].Method != "hypercortex.assets.updateMetadata" {
		t.Fatalf("lookup must be skipped, calls=%#v", calls)
	}
	if m.lastCall().Params["assetId"] != "abc" {
		t.Fatalf("params = %#v", m.lastCall().Params)
	}
	parsed := jsonOutput(t, stdout)
	if parsed.Metadata["mergedExisting"] != false {
		t.Fatalf("metadata = %#v", parsed.Metadata)
	}
	if !strings.Contains(parsed.Content, "⚠") || !strings.Contains(parsed.Content, "displayName") {
		t.Fatalf("content should warn about unpreserved fields: %q", parsed.Content)
	}
}

// TestAssetPaginationValidationAndEcho 覆盖反馈 #23 / #33：
// limit <= 0、offset < 0 快速失败；metadata 始终回显实际生效的 limit / offset 与结构化 data。
func TestAssetPaginationValidationAndEcho(t *testing.T) {
	m := newMockServer(t, map[string][]any{
		"hypercortex.search.queryAssets": {assetPagePayload()},
		"hypercortex.assets.listPage":    {assetPagePayload()},
	})
	dataDir := setupPortableData(t, m.srv.URL)
	base := func(args ...string) []string {
		return append([]string{"--data-dir", dataDir, "-r", "notes", "--json"}, args...)
	}

	for _, args := range [][]string{
		{"asset", "search", "--limit", "0"},
		{"asset", "search", "--limit", "-1"},
		{"asset", "search", "--offset", "-1"},
		{"asset", "list", "--limit", "0"},
		{"asset", "list", "--offset", "-3"},
	} {
		code, stdout, _ := runCLI(base(args...), "")
		if code == 0 {
			t.Fatalf("%v must fail", args)
		}
		parsed := jsonOutput(t, stdout)
		if parsed.Metadata["code"] != "INVALID_ARGUMENT" {
			t.Fatalf("%v metadata = %#v", args, parsed.Metadata)
		}
	}
	if len(m.calls) != 0 {
		t.Fatalf("invalid pagination must not reach backend, calls=%#v", m.calls)
	}

	code, stdout, errOut := runCLI(base("asset", "search", "--limit", "1", "--offset", "0"), "")
	if code != 0 {
		t.Fatalf("search => code=%d err=%q", code, errOut)
	}
	parsed := jsonOutput(t, stdout)
	if parsed.Metadata["limit"] != float64(1) || parsed.Metadata["offset"] != float64(0) {
		t.Fatalf("metadata = %#v", parsed.Metadata)
	}
	data := jsonDataField(t, stdout)
	if data == nil || data["total"] != float64(2) {
		t.Fatalf("structured data = %#v", data)
	}
	items, _ := data["items"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["assetId"] != "abc" {
		t.Fatalf("data.items = %#v", data["items"])
	}

	// list 未显式分页时同样回显 limit=0 / offset=0。
	code, stdout, errOut = runCLI(base("asset", "list"), "")
	if code != 0 {
		t.Fatalf("list => code=%d err=%q", code, errOut)
	}
	parsed = jsonOutput(t, stdout)
	if parsed.Metadata["limit"] != float64(0) || parsed.Metadata["offset"] != float64(0) {
		t.Fatalf("list metadata = %#v", parsed.Metadata)
	}
}

// TestFavoritesTreeIndentationAndStructuredData 覆盖反馈 #13：
// 层级缩进严格递增，笔记 / 附件不再与所属收藏夹同级；metadata.data 给出完整结构化树。
func TestFavoritesTreeIndentationAndStructuredData(t *testing.T) {
	m := newMockServer(t, map[string][]any{
		"hypercortex.favorites.tryLoad": {map[string]any{
			"version":      1,
			"rootFolderId": "root",
			"updatedAtMs":  3000,
			"folders": map[string]any{
				"root": map[string]any{"id": "root", "title": "根目录"},
				"l1":   map[string]any{"id": "l1", "title": "一级", "description": "一级说明"},
				"l2":   map[string]any{"id": "l2", "title": "二级"},
			},
			"refsByFolderId": map[string]any{
				"root": []any{
					map[string]any{"id": "r1", "folderId": "root", "kind": "folder", "targetId": "l1"},
					map[string]any{"id": "r2", "folderId": "root", "kind": "note", "targetId": "note-root"},
				},
				"l1": []any{map[string]any{"id": "r3", "folderId": "l1", "kind": "folder", "targetId": "l2"}},
				"l2": []any{map[string]any{"id": "r4", "folderId": "l2", "kind": "note", "targetId": "note-l2"}},
			},
		}},
		"hypercortex.notes.loadIndex": {map[string]any{
			"version": 2,
			"notes": map[string]any{
				"note-root": map[string]any{"id": "note-root", "title": "", "dir": "Notes/2026-12/note-root", "tags": []any{}},
				"note-l2":   map[string]any{"id": "note-l2", "title": "", "dir": "Notes/2026-12/note-l2", "tags": []any{}},
			},
		}},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, stdout, errOut := runCLI([]string{"--data-dir", dataDir, "-r", "notes", "--json", "fav", "list"}, "")
	if code != 0 {
		t.Fatalf("fav list => code=%d err=%q", code, errOut)
	}
	parsed := jsonOutput(t, stdout)

	wantLines := []string{
		"### 根目录（root）",
		"- 收藏夹：一级（l1）",
		"  - 收藏夹：二级（l2）",
		"    - 笔记：note-l2",
		"- 笔记：note-root",
	}
	for _, line := range wantLines {
		if !strings.Contains(parsed.Content+"\n", line+"\n") {
			t.Fatalf("content %q missing line %q", parsed.Content, line)
		}
	}
	// 层级不得错位：L2 笔记必须比 L2 收藏夹多缩进一层，根笔记不得缩进。
	if strings.Contains(parsed.Content, "\n  - 笔记：note-root") || strings.Contains(parsed.Content, "\n  - 笔记：note-l2") {
		t.Fatalf("note indentation is wrong: %q", parsed.Content)
	}

	data := jsonDataField(t, stdout)
	if data == nil || data["rootFolderId"] != "root" || data["updatedAtMs"] != float64(3000) {
		t.Fatalf("structured data = %#v", data)
	}
	folders, _ := data["folders"].(map[string]any)
	if len(folders) != 3 {
		t.Fatalf("data.folders = %#v", folders)
	}
	refsByFolderID, _ := data["refsByFolderId"].(map[string]any)
	l2Refs, _ := refsByFolderID["l2"].([]any)
	if len(l2Refs) != 1 || l2Refs[0].(map[string]any)["targetId"] != "note-l2" {
		t.Fatalf("data.refsByFolderId = %#v", refsByFolderID)
	}
}

// TestFavoriteWritesRejectNonPositiveExpectedVersion 覆盖反馈 #33：
// 5 个收藏写动作显式传 expectedVersion <= 0 时全部快速失败、不发 RPC。
func TestFavoriteWritesRejectNonPositiveExpectedVersion(t *testing.T) {
	m := newMockServer(t, nil)
	dataDir := setupPortableData(t, m.srv.URL)
	base := func(args ...string) []string {
		return append([]string{"--data-dir", dataDir, "-r", "notes", "--json"}, args...)
	}
	cases := [][]string{
		{"fav", "create-folder", "--title", "x", "--expected-version", "0"},
		{"fav", "update-folder", "--folder-id", "f1", "--title", "x", "--expected-version", "-1"},
		{"fav", "add", "--folder-id", "f1", "--kind", "note", "--target-id", "n1", "--expected-version", "0"},
		{"fav", "remove", "--folder-id", "f1", "--kind", "note", "--target-id", "n1", "--expected-version", "-2"},
		{"fav", "move", "--from-folder-id", "f1", "--to-folder-id", "f2", "--kind", "note", "--target-id", "n1", "--expected-version", "0"},
	}
	for _, args := range cases {
		code, stdout, _ := runCLI(base(args...), "")
		if code == 0 {
			t.Fatalf("%v must fail", args)
		}
		parsed := jsonOutput(t, stdout)
		if parsed.Metadata["code"] != "INVALID_ARGUMENT" {
			t.Fatalf("%v metadata = %#v", args, parsed.Metadata)
		}
		if !strings.Contains(parsed.Error, `argument "expectedVersion" must be a positive integer`) {
			t.Fatalf("%v error = %q", args, parsed.Error)
		}
	}
	if len(m.calls) != 0 {
		t.Fatalf("invalid expectedVersion must not reach backend, calls=%#v", m.calls)
	}
}

// TestFavoriteWritesLabelRefIDAsDisplayOnly 覆盖反馈 #14：
// 条目 id 明确标注为「收藏记录 id（refId，仅展示）」并提示 remove / move 的寻址方式。
func TestFavoriteWritesLabelRefIDAsDisplayOnly(t *testing.T) {
	m := newMockServer(t, map[string][]any{
		"hypercortex.favorites.addItem":  {map[string]any{"version": 3200, "folderId": "f1", "refId": "ref_1"}},
		"hypercortex.favorites.moveItem": {map[string]any{"version": 3400, "folderId": "f2", "fromFolderId": "f1", "toFolderId": "f2", "refId": "ref_2"}},
	})
	dataDir := setupPortableData(t, m.srv.URL)
	base := func(args ...string) []string {
		return append([]string{"--data-dir", dataDir, "-r", "notes"}, args...)
	}

	code, out, errOut := runCLI(base("fav", "add", "--folder-id", "f1", "--kind", "note", "--target-id", "n1"), "")
	if code != 0 {
		t.Fatalf("fav add => code=%d err=%q", code, errOut)
	}
	for _, fragment := range []string{"收藏记录 id（refId，仅展示）：ref_1", "remove / move 请用 --kind note --target-id n1"} {
		if !strings.Contains(out, fragment) {
			t.Fatalf("content %q missing %q", out, fragment)
		}
	}

	code, out, errOut = runCLI(base("fav", "move", "--from-folder-id", "f1", "--to-folder-id", "f2", "--kind", "note", "--target-id", "n1"), "")
	if code != 0 {
		t.Fatalf("fav move => code=%d err=%q", code, errOut)
	}
	if !strings.Contains(out, "收藏记录 id（refId，仅展示）：ref_2") {
		t.Fatalf("content = %q", out)
	}
}

// TestFavoriteAssetWritesEchoResolvedTargetID 验证附件裸 hash 的 fav add/remove/move：
// 后端归一后的完整编号 <hash>.<ext> 同时出现在 --json 的 data/metadata.resolvedTargetId
// 与人读正文中（「条目」行展示入库身份，原始提交值另行标注）。
func TestFavoriteAssetWritesEchoResolvedTargetID(t *testing.T) {
	resolved := "hashabc.png"
	m := newMockServer(t, map[string][]any{
		"hypercortex.favorites.addItem":    {map[string]any{"version": 3200, "folderId": "f1", "refId": "ref_1", "resolvedTargetId": resolved}},
		"hypercortex.favorites.removeItem": {map[string]any{"version": 3300, "folderId": "f1", "resolvedTargetId": resolved}},
		"hypercortex.favorites.moveItem":   {map[string]any{"version": 3400, "fromFolderId": "f1", "toFolderId": "f2", "refId": "ref_2", "resolvedTargetId": resolved}},
	})
	dataDir := setupPortableData(t, m.srv.URL)
	base := func(args ...string) []string {
		return append([]string{"--data-dir", dataDir, "-r", "notes"}, args...)
	}

	cases := []struct {
		name string
		args []string
	}{
		{"add", []string{"--json", "fav", "add", "--folder-id", "f1", "--kind", "asset", "--target-id", "hashabc"}},
		{"remove", []string{"--json", "fav", "remove", "--folder-id", "f1", "--kind", "asset", "--target-id", "hashabc"}},
		{"move", []string{"--json", "fav", "move", "--from-folder-id", "f1", "--to-folder-id", "f2", "--kind", "asset", "--target-id", "hashabc"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, errOut := runCLI(base(tc.args...), "")
			if code != 0 {
				t.Fatalf("code=%d err=%q", code, errOut)
			}
			parsed := jsonOutput(t, stdout)
			data, _ := parsed.Data.(map[string]any)
			if data["resolvedTargetId"] != resolved || data["targetId"] != resolved {
				t.Fatalf("data = %#v", data)
			}
			if parsed.Metadata["resolvedTargetId"] != resolved {
				t.Fatalf("metadata = %#v", parsed.Metadata)
			}
			for _, fragment := range []string{"条目：asset " + resolved, "提交标识：hashabc（已归一为 " + resolved + "，与入库身份一致）"} {
				if !strings.Contains(parsed.Content, fragment) {
					t.Fatalf("content %q missing %q", parsed.Content, fragment)
				}
			}
			if m.lastCall().Params["targetId"] != "hashabc" {
				t.Fatalf("request must keep submitted bare hash: %#v", m.lastCall().Params)
			}
		})
	}
}

// TestExecuteFavNonAssetTargetIDUnchanged 验证非附件条目回落到提交值：
// 旧后端不返回 resolvedTargetId 时，note / folder 条目的 targetId 行为完全不变。
func TestExecuteFavNonAssetTargetIDUnchanged(t *testing.T) {
	m := newMockServer(t, map[string][]any{
		"hypercortex.favorites.addItem": {map[string]any{"version": 3200, "folderId": "f1", "refId": "ref_1"}},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, stdout, errOut := runCLI([]string{"--data-dir", dataDir, "-r", "notes", "--json", "fav", "add", "--folder-id", "f1", "--kind", "note", "--target-id", "note-1"}, "")
	if code != 0 {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	parsed := jsonOutput(t, stdout)
	data, _ := parsed.Data.(map[string]any)
	if data["targetId"] != "note-1" {
		t.Fatalf("data = %#v", data)
	}
	if _, has := data["resolvedTargetId"]; has {
		t.Fatalf("note kind must not carry resolvedTargetId: %#v", data)
	}
}

// TestConfigCompletenessWarnings 覆盖反馈 #24：缺少 endpoint 时 repo add / config set
// 给出醒目警告，metadata.configComplete 如实标注。
func TestConfigCompletenessWarnings(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "hyp-data")

	// 先注册仓库、尚未配置 endpoint。
	code, stdout, errOut := runCLI([]string{"repo", "add", "--data-dir", dataDir, "--id", "notes", "--key", "k", "--json"}, "")
	if code != 0 {
		t.Fatalf("repo add => code=%d err=%q", code, errOut)
	}
	parsed := jsonOutput(t, stdout)
	if parsed.Metadata["configComplete"] != false {
		t.Fatalf("metadata = %#v", parsed.Metadata)
	}
	if !strings.Contains(parsed.Content, "⚠ 尚未配置访问地址（endpoint），请运行 hyp config set --endpoint <地址> 后再使用远端命令") {
		t.Fatalf("content = %q", parsed.Content)
	}

	// 仅设置输出上限、仍缺 endpoint：config set 同样标注不完整。
	code, stdout, errOut = runCLI([]string{"config", "set", "--data-dir", dataDir, "--max-output-chars", "1000", "--json"}, "")
	if code != 0 {
		t.Fatalf("config set => code=%d err=%q", code, errOut)
	}
	parsed = jsonOutput(t, stdout)
	if parsed.Metadata["configComplete"] != false {
		t.Fatalf("metadata = %#v", parsed.Metadata)
	}
	if !strings.Contains(parsed.Content, "⚠ 尚未配置访问地址") {
		t.Fatalf("content = %q", parsed.Content)
	}

	// 补上 endpoint 后配置完整。
	code, stdout, errOut = runCLI([]string{"config", "set", "--data-dir", dataDir, "--endpoint", "http://127.0.0.1:1234", "--json"}, "")
	if code != 0 {
		t.Fatalf("config set endpoint => code=%d err=%q", code, errOut)
	}
	parsed = jsonOutput(t, stdout)
	if parsed.Metadata["configComplete"] != true || strings.Contains(parsed.Content, "⚠") {
		t.Fatalf("metadata = %#v content = %q", parsed.Metadata, parsed.Content)
	}

	// config show 完整时 configComplete=true。
	code, stdout, _ = runCLI([]string{"config", "show", "--data-dir", dataDir, "--json"}, "")
	if code != 0 {
		t.Fatalf("config show => code=%d", code)
	}
	parsed = jsonOutput(t, stdout)
	if parsed.Metadata["configComplete"] != true {
		t.Fatalf("metadata = %#v", parsed.Metadata)
	}
}

// TestSubcommandLevelHelp 覆盖反馈 #25 / #31：
// 每个子命令的 --help 输出专属帮助（标题为对应子命令），而不是整个命令组的简略摘要。
func TestSubcommandLevelHelp(t *testing.T) {
	cases := map[string][]string{
		"hyp asset search - 搜索附件":          {"asset", "search", "--help"},
		"hyp asset list - 列出附件池":           {"asset", "list", "--help"},
		"hyp asset upload - 上传本机文件到附件池":    {"asset", "upload", "--help"},
		"hyp asset update-meta - 修改附件显示名":  {"asset", "update-meta", "--help"},
		"hyp fav list - 查看收藏夹树与内容":         {"fav", "list", "--help"},
		"hyp fav create-folder - 新建收藏夹":    {"fav", "create-folder", "--help"},
		"hyp fav update-folder - 修改收藏夹标题":  {"fav", "update-folder", "--help"},
		"hyp fav add - 把笔记":                {"fav", "add", "--help"},
		"hyp fav remove - 把条目从收藏夹移出":       {"fav", "remove", "--help"},
		"hyp fav move - 把条目从一个收藏夹挪到另一个收藏夹": {"fav", "move", "--help"},
		"hyp config path - 输出数据目录":         {"config", "path", "--help"},
		"hyp config show - 查看当前便携配置":       {"config", "show", "--help"},
		"hyp config set - 修改访问地址":          {"config", "set", "--help"},
		"hyp repo list - 查看已注册仓库条目":        {"repo", "list", "--help"},
		"hyp repo add - 注册或更新一个仓库条目":       {"repo", "add", "--help"},
		"hyp repo remove - 移除一个仓库条目":       {"repo", "remove", "--help"},
		"hyp trash list - 查看回收站条目":         {"trash", "list", "--help"},
	}
	for wantTitle, args := range cases {
		code, stdout, stderr := runCLI(args, "")
		if code != 0 || stderr != "" {
			t.Fatalf("%v => code=%d stderr=%q", args, code, stderr)
		}
		if !strings.HasPrefix(stdout, wantTitle) {
			t.Fatalf("%v output should start with %q, got %q", args, wantTitle, stdout[:min(len(stdout), 120)])
		}
		if !strings.Contains(stdout, "用法") {
			t.Fatalf("%v output missing usage section: %q", args, stdout)
		}
	}
	// 不带 --help 时仍输出命令组总览。
	code, stdout, _ := runCLI([]string{"asset", "--help"}, "")
	if code != 0 || !strings.HasPrefix(stdout, "hyp asset - 附件查询") || !strings.Contains(stdout, "子命令帮助:") {
		t.Fatalf("group help => code=%d out=%q", code, stdout)
	}
}

func quoteJSON(t *testing.T, value string) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(raw)
}

// TestFavListProgressiveFlags 覆盖 fav list 的渐进式展开参数：
// --folder-id 范围、--depth 折叠、--folders-only 骨架、--fields 裁剪、--tag 交集过滤。
func TestFavListProgressiveFlags(t *testing.T) {
	favDoc := map[string]any{
		"version":      1,
		"rootFolderId": "root",
		"updatedAtMs":  3000,
		"folders": map[string]any{
			"root":   map[string]any{"id": "root", "title": "根目录"},
			"design": map[string]any{"id": "design", "title": "设计"},
			"todo":   map[string]any{"id": "todo", "title": "待办"},
		},
		"refsByFolderId": map[string]any{
			"root": []any{
				map[string]any{"id": "r1", "folderId": "root", "kind": "folder", "targetId": "design"},
				map[string]any{"id": "r2", "folderId": "root", "kind": "folder", "targetId": "todo"},
			},
			"design": []any{
				map[string]any{"id": "r3", "folderId": "design", "kind": "note", "targetId": "note-a"},
				map[string]any{"id": "r4", "folderId": "design", "kind": "asset", "targetId": "a.png"},
			},
			"todo": []any{map[string]any{"id": "r5", "folderId": "todo", "kind": "note", "targetId": "note-b"}},
		},
	}
	index := map[string]any{
		"version": 2,
		"notes": map[string]any{
			"note-a": map[string]any{"id": "note-a", "title": "设计甲", "description": "甲简介", "tags": []any{"设计"}, "dir": "Notes/2026-12/note-a"},
			"note-b": map[string]any{"id": "note-b", "title": "待办乙", "description": "乙简介", "tags": []any{"待办"}, "dir": "Notes/2026-12/note-b"},
		},
	}
	m := newMockServer(t, map[string][]any{
		"hypercortex.favorites.tryLoad": {favDoc, favDoc, favDoc, favDoc, favDoc, favDoc},
		"hypercortex.notes.loadIndex":   {index, index, index, index, index, index},
	})
	dataDir := setupPortableData(t, m.srv.URL)
	base := func(args ...string) []string {
		return append([]string{"--data-dir", dataDir, "-r", "notes", "--json", "fav", "list"}, args...)
	}

	// 1. --depth 1：直接子项展开，子夹折叠并标注计数。
	code, stdout, errOut := runCLI(base("--depth", "1"), "")
	if code != 0 {
		t.Fatalf("depth => code=%d err=%q", code, errOut)
	}
	parsed := jsonOutput(t, stdout)
	if !strings.Contains(parsed.Content, "- 收藏夹：设计（design）（已折叠：0 子夹，1 篇笔记，1 个附件）") {
		t.Fatalf("content = %q", parsed.Content)
	}
	data := jsonDataField(t, stdout)
	if data["updatedAtMs"] != float64(3000) {
		t.Fatalf("top-level updatedAtMs must stay 3000: %#v", data["updatedAtMs"])
	}
	if folded, _ := data["foldedFolders"].(map[string]any); folded["design"] == nil {
		t.Fatalf("data.foldedFolders = %#v", folded)
	}

	// 2. --folders-only：只列骨架并附直属 / 递归计数，且无标签时不拉索引。
	code, stdout, errOut = runCLI(base("--folders-only"), "")
	if code != 0 {
		t.Fatalf("folders-only => code=%d err=%q", code, errOut)
	}
	parsed = jsonOutput(t, stdout)
	for _, fragment := range []string{
		"### 根目录（root）（直属 0 篇，共 2 篇；直属 2 夹，共 2 夹）",
		"- 收藏夹：设计（design）（直属 1 篇，共 1 篇；直属 0 夹，共 0 夹）",
	} {
		if !strings.Contains(parsed.Content, fragment) {
			t.Fatalf("content missing %q: %q", fragment, parsed.Content)
		}
	}
	if strings.Contains(parsed.Content, "笔记：") || strings.Contains(parsed.Content, "附件：") {
		t.Fatalf("folders-only must hide notes/assets: %q", parsed.Content)
	}

	// 3. --fields title：极简纯标题树（无 id / 标签 / 简介 / 说明）。
	code, stdout, errOut = runCLI(base("--fields", "title"), "")
	if code != 0 {
		t.Fatalf("fields title => code=%d err=%q", code, errOut)
	}
	parsed = jsonOutput(t, stdout)
	if !strings.Contains(parsed.Content, "### 根目录\n") || strings.Contains(parsed.Content, "（root）") || strings.Contains(parsed.Content, "note-a") {
		t.Fatalf("content = %q", parsed.Content)
	}

	// 4. 非法字段：退出码 2，列出合法字段清单，且不发 RPC。
	code, stdout, _ = runCLI(base("--fields", "title,bogus"), "")
	if code != ExitUsage {
		t.Fatalf("invalid fields => code=%d stdout=%q", code, stdout)
	}
	parsed = jsonOutput(t, stdout)
	if parsed.Metadata["code"] != "INVALID_ARGUMENT" {
		t.Fatalf("metadata = %#v", parsed.Metadata)
	}
	for _, field := range []string{"title", "id", "tags", "desc", "folder-desc"} {
		if !strings.Contains(parsed.Error, field) {
			t.Fatalf("error must list legal field %q: %q", field, parsed.Error)
		}
	}

	// 5. 多个 --tag（重复传参）：AND 交集，只保留匹配笔记与祖先路径。
	code, stdout, errOut = runCLI(base("--tag", "设计", "--tag", "待办"), "")
	if code != 0 {
		t.Fatalf("tags => code=%d err=%q", code, errOut)
	}
	parsed = jsonOutput(t, stdout)
	if strings.Contains(parsed.Content, "设计甲") || strings.Contains(parsed.Content, "待办乙") {
		t.Fatalf("AND intersection requires both tags: %q", parsed.Content)
	}
	if !strings.Contains(parsed.Content, "### 根目录（root）") {
		t.Fatalf("root must stay visible: %q", parsed.Content)
	}

	// 6. 逗号分隔的 --fields 与 --tag。
	code, stdout, errOut = runCLI(base("--fields", "title,id,tags,desc,folder-desc", "--tag", "设计"), "")
	if code != 0 {
		t.Fatalf("full fields => code=%d err=%q", code, errOut)
	}
	parsed = jsonOutput(t, stdout)
	if !strings.Contains(parsed.Content, "标签：设计") || !strings.Contains(parsed.Content, "简介：甲简介") || strings.Contains(parsed.Content, "待办乙") {
		t.Fatalf("content = %q", parsed.Content)
	}
	data = jsonDataField(t, stdout)
	if notes, _ := data["notesById"].(map[string]any); len(notes) != 1 || notes["note-a"] == nil {
		t.Fatalf("notesById must only contain visible notes: %#v", notes)
	}
	if folders, _ := data["folders"].(map[string]any); len(folders) != 2 || folders["todo"] != nil {
		t.Fatalf("folders must be pruned to visible scope: %#v", folders)
	}
}

// TestFavListFolderIDAndDepthValidation 覆盖起始收藏夹与深度参数校验。
func TestFavListFolderIDAndDepthValidation(t *testing.T) {
	favDoc := map[string]any{
		"version":        1,
		"rootFolderId":   "root",
		"updatedAtMs":    3000,
		"folders":        map[string]any{"root": map[string]any{"id": "root", "title": "根目录"}},
		"refsByFolderId": map[string]any{"root": []any{}},
	}
	m := newMockServer(t, map[string][]any{
		"hypercortex.favorites.tryLoad": {favDoc, favDoc},
		"hypercortex.notes.loadIndex":   {map[string]any{"version": 2, "notes": map[string]any{}}, map[string]any{"version": 2, "notes": map[string]any{}}},
	})
	dataDir := setupPortableData(t, m.srv.URL)
	base := func(args ...string) []string {
		return append([]string{"--data-dir", dataDir, "-r", "notes", "--json", "fav", "list"}, args...)
	}

	code, stdout, _ := runCLI(base("--folder-id", "ghost"), "")
	if code != ExitNotFound {
		t.Fatalf("unknown folder => code=%d stdout=%q", code, stdout)
	}
	parsed := jsonOutput(t, stdout)
	if parsed.Metadata["code"] != "FOLDER_NOT_FOUND" {
		t.Fatalf("metadata = %#v", parsed.Metadata)
	}

	// 负深度在本地快速失败，不发任何 RPC。
	before := len(m.calls)
	code, stdout, _ = runCLI(base("--depth", "-1"), "")
	if code != ExitUsage {
		t.Fatalf("negative depth => code=%d stdout=%q", code, stdout)
	}
	parsed = jsonOutput(t, stdout)
	if parsed.Metadata["code"] != "INVALID_ARGUMENT" {
		t.Fatalf("metadata = %#v", parsed.Metadata)
	}
	if len(m.calls) != before {
		t.Fatalf("invalid depth must fail before RPC, calls=%#v", m.calls[before:])
	}
}

// TestFavListFoldersOnlyDepthCombination 验证骨架 + 深度组合：折叠摘要与计数同括号，且不含附件。
func TestFavListFoldersOnlyDepthCombination(t *testing.T) {
	favDoc := map[string]any{
		"version":      1,
		"rootFolderId": "root",
		"updatedAtMs":  3000,
		"folders": map[string]any{
			"root":   map[string]any{"id": "root", "title": "根目录"},
			"design": map[string]any{"id": "design", "title": "设计"},
		},
		"refsByFolderId": map[string]any{
			"root": []any{
				map[string]any{"id": "r1", "folderId": "root", "kind": "folder", "targetId": "design"},
				map[string]any{"id": "r2", "folderId": "root", "kind": "asset", "targetId": "a.png"},
			},
			"design": []any{map[string]any{"id": "r3", "folderId": "design", "kind": "note", "targetId": "note-a"}},
		},
	}
	m := newMockServer(t, map[string][]any{"hypercortex.favorites.tryLoad": {favDoc}})
	dataDir := setupPortableData(t, m.srv.URL)

	code, stdout, errOut := runCLI([]string{"--data-dir", dataDir, "-r", "notes", "--json", "fav", "list", "--folders-only", "--depth", "1"}, "")
	if code != 0 {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	parsed := jsonOutput(t, stdout)
	if !strings.Contains(parsed.Content, "- 收藏夹：设计（design）（直属 1 篇，共 1 篇；直属 0 夹，共 0 夹；已折叠）") {
		t.Fatalf("content = %q", parsed.Content)
	}
	for _, fragment := range []string{"个附件", "已折叠："} {
		if strings.Contains(parsed.Content, fragment) {
			t.Fatalf("content must not contain %q: %q", fragment, parsed.Content)
		}
	}
}

// TestExecListFavoritesFieldsSchemaDocumentsEnum 验证 exec 动作 schema 的 fields 说明包含 fav 字段枚举。
func TestExecListFavoritesFieldsSchemaDocumentsEnum(t *testing.T) {
	code, stdout, errOut := runCLI([]string{"exec", "list_favorites", "--help"}, "")
	if code != 0 || errOut != "" {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	for _, fragment := range []string{"list_favorites 枚举 title|id|tags|desc|folder-desc", "folderId", "depth", "foldersOnly"} {
		if !strings.Contains(stdout, fragment) {
			t.Fatalf("help missing %q: %q", fragment, stdout)
		}
	}
}
