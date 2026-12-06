package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	hypcli "hyp-cli"
	"hyp-cli/internal/hypcore"
)

type rpcRecord struct {
	Method string
	Params map[string]any
	Auth   string
}

type mockServer struct {
	t         *testing.T
	srv       *httptest.Server
	mu        sync.Mutex
	calls     []rpcRecord
	responses map[string][]any
	failures  map[string]map[string]any
}

func newMockServer(t *testing.T, responses map[string][]any) *mockServer {
	t.Helper()
	m := &mockServer{
		t:         t,
		responses: responses,
		failures:  map[string]map[string]any{},
	}
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/rpc" {
			http.NotFound(w, r)
			return
		}
		var frame struct {
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&frame); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.calls = append(m.calls, rpcRecord{Method: frame.Method, Params: frame.Params, Auth: r.Header.Get("Authorization")})
		failObj, failed := m.failures[frame.Method]
		queue := m.responses[frame.Method]
		has := len(queue) > 0
		var res any
		if has {
			res = queue[0]
			m.responses[frame.Method] = queue[1:]
		}
		m.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		if failed {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": failObj})
			return
		}
		if !has {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": map[string]any{"message": "unexpected method " + frame.Method}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": res})
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mockServer) lastCall() rpcRecord {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.calls) == 0 {
		m.t.Fatal("expected at least one rpc call")
	}
	return m.calls[len(m.calls)-1]
}

func runCLI(args []string, stdin string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), args, IO{
		Stdin:  strings.NewReader(stdin),
		Stdout: &stdout,
		Stderr: &stderr,
	})
	return code, stdout.String(), stderr.String()
}

func setupPortableData(t *testing.T, endpoint string) string {
	t.Helper()
	dataDir := filepath.Join(t.TempDir(), "hyp-data")
	code, _, stderr := runCLI([]string{"config", "set", "--data-dir", dataDir, "--endpoint", endpoint}, "")
	if code != 0 {
		t.Fatalf("config set failed: %s", stderr)
	}
	code, _, stderr = runCLI([]string{"repo", "add", "--data-dir", dataDir, "--id", "notes", "--key", "secret-notes", "--desc", "主力知识库"}, "")
	if code != 0 {
		t.Fatalf("repo add notes failed: %s", stderr)
	}
	code, _, stderr = runCLI([]string{"repo", "add", "--data-dir", dataDir, "--id", "work", "--key", "secret-work", "--desc", "工作库"}, "")
	if code != 0 {
		t.Fatalf("repo add work failed: %s", stderr)
	}
	return dataDir
}

func TestCLIVersionAndHelp(t *testing.T) {
	wantVer := hypcli.Version()
	for _, args := range [][]string{{"--version"}, {"-v"}, {"version"}} {
		code, stdout, stderr := runCLI(args, "")
		if code != 0 || stderr != "" || !strings.Contains(stdout, "hyp "+wantVer) {
			t.Fatalf("args=%v => code=%d stdout=%q stderr=%q", args, code, stdout, stderr)
		}
	}
	code, stdout, _ := runCLI([]string{"version", "--json"}, "")
	if code != 0 || !strings.Contains(stdout, `"version": "`+wantVer+`"`) {
		t.Fatalf("version --json => code=%d stdout=%q", code, stdout)
	}
	for _, topic := range []string{"config", "repo", "note", "face", "version", "asset", "fav", "trash", "ref", "guide", "exec"} {
		code, stdout, stderr := runCLI([]string{"help", topic}, "")
		if code != 0 || stderr != "" || strings.TrimSpace(stdout) == "" {
			t.Fatalf("help %s failed: code=%d stderr=%q", topic, code, stderr)
		}
	}
}

func TestPortableConfigAndRepoLifecycleHidesKeys(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "hyp-data")

	// 未初始化前 config path 与 show 均可用。
	code, stdout, _ := runCLI([]string{"config", "path", "--data-dir", dataDir}, "")
	if code != 0 || !strings.Contains(stdout, filepath.Join(dataDir, "config.json")) {
		t.Fatalf("config path => code=%d stdout=%q", code, stdout)
	}
	code, stdout, _ = runCLI([]string{"config", "show", "--data-dir", dataDir}, "")
	if code != 0 || !strings.Contains(stdout, "尚未初始化") {
		t.Fatalf("config show uninit => code=%d stdout=%q", code, stdout)
	}

	// 初始化 endpoint、输出上限与两个仓库。
	code, _, stderr := runCLI([]string{"config", "set", "--data-dir", dataDir, "--endpoint", "http://127.0.0.1:43210/", "--max-output-chars", "20000"}, "")
	if code != 0 {
		t.Fatalf("config set failed: %s", stderr)
	}
	code, _, stderr = runCLI([]string{"repo", "add", "--data-dir", dataDir, "--id", "notes", "--key", "super-secret-1", "--desc", "主力"}, "")
	if code != 0 {
		t.Fatalf("repo add 1 failed: %s", stderr)
	}
	code, _, stderr = runCLI([]string{"repo", "add", "--data-dir", dataDir, "--id", "work", "--key", "super-secret-2", "--desc", "工作"}, "")
	if code != 0 {
		t.Fatalf("repo add work failed: %s", stderr)
	}

	// 已移除的默认仓库命令与参数必须直接报错（用法错误统一走分层退出码 2）。
	if c, _, _ := runCLI([]string{"repo", "default", "--data-dir", dataDir, "--id", "work"}, ""); c != 2 {
		t.Fatalf("repo default should be rejected, got code=%d", c)
	}
	if c, _, _ := runCLI([]string{"config", "set", "--data-dir", dataDir, "--default-repo", "work"}, ""); c != 2 {
		t.Fatalf("config set --default-repo should be rejected, got code=%d", c)
	}
	if c, _, _ := runCLI([]string{"repo", "add", "--data-dir", dataDir, "--id", "x", "--key", "k", "--default"}, ""); c != 2 {
		t.Fatalf("repo add --default should be rejected, got code=%d", c)
	}

	// config show 与 repo list 均不得泄露任何密钥，也不再包含默认仓库标记。
	code, showOut, _ := runCLI([]string{"config", "show", "--data-dir", dataDir, "--json"}, "")
	if code != 0 || strings.Contains(showOut, "super-secret-1") || strings.Contains(showOut, "super-secret-2") {
		t.Fatalf("config show leaked key or failed: code=%d out=%q", code, showOut)
	}
	if strings.Contains(showOut, "defaultRepo") || !strings.Contains(showOut, `"maxOutputChars": 20000`) {
		t.Fatalf("config show unexpected: %q", showOut)
	}

	code, listOut, _ := runCLI([]string{"repo", "list", "--data-dir", dataDir}, "")
	if code != 0 || strings.Contains(listOut, "super-secret") || strings.Contains(listOut, "默认") || !strings.Contains(listOut, "- work：工作") {
		t.Fatalf("repo list => code=%d out=%q", code, listOut)
	}

	// 删除仓库。
	code, _, stderr = runCLI([]string{"repo", "remove", "--data-dir", dataDir, "--id", "notes"}, "")
	if code != 0 {
		t.Fatalf("repo remove failed: %s", stderr)
	}
	code, listOut, _ = runCLI([]string{"repo", "list", "--data-dir", dataDir}, "")
	if code != 0 || !strings.Contains(listOut, "- work：工作") || strings.Contains(listOut, "notes") {
		t.Fatalf("after remove repo list => code=%d out=%q", code, listOut)
	}
}

func TestCLINotesFacesVersionsAssetsFavoritesTrashEndToEnd(t *testing.T) {
	savePayload := map[string]any{
		"meta": map[string]any{"id": "n1", "title": "标题", "dir": "Notes/2026-12/n1", "createdAtMs": 1000, "updatedAtMs": 2000},
		"manifest": map[string]any{
			"schemaVersion": 2, "id": "n1", "title": "标题", "createdAtMs": 1000, "updatedAtMs": 2000,
			"faceOrder": []any{"text", "html"},
			"faces": map[string]any{
				"text": map[string]any{"id": "text", "kind": "markdown", "title": "文本", "file": "text.md"},
				"html": map[string]any{"id": "html", "kind": "html", "title": "网页", "file": "html.html", "settings": map[string]any{"displayMode": "natural"}},
			},
		},
		"version": 2000,
	}

	m := newMockServer(t, map[string][]any{
		"hypercortex.search.query": {map[string]any{
			"kinds": []any{map[string]any{"kind": "markdown", "label": "文本"}},
			"total": 1,
			"items": []any{map[string]any{"noteId": "n1", "title": "标题", "dir": "Notes/2026-12/n1", "updatedAtMs": 2000}},
		}},
		"hypercortex.notes.loadManifest": {savePayload["manifest"]},
		"hypercortex.notes.loadFace": {
			map[string]any{"id": "text", "noteId": "n1", "face": map[string]any{"id": "text", "kind": "markdown", "title": "文本"}, "content": "第一行\n第二行", "exists": true},
			map[string]any{"id": "html", "noteId": "n1", "face": map[string]any{"id": "html", "kind": "html", "title": "网页"}, "content": "<p>hi</p>", "exists": true},
		},
		"hypercortex.refs.queryRelations":    {map[string]any{"nodes": []any{map[string]any{"noteId": "n1", "distance": 0}}, "edges": []any{}}},
		"hypercortex.notes.create":           {savePayload},
		"hypercortex.notes.tryReadManifest":  {savePayload["manifest"], savePayload["manifest"]},
		"hypercortex.notes.saveFaces":        {savePayload, savePayload},
		"hypercortex.notes.patchFace":        {savePayload},
		"hypercortex.notes.updateMetadata":   {map[string]any{"version": 2100, "changed": true, "meta": savePayload["meta"]}},
		"hypercortex.notes.listFacePlugins":  {[]any{map[string]any{"kind": "markdown", "label": "文本", "defaultFaceId": "text"}}},
		"hypercortex.notes.saveFaceOrder":    {savePayload},
		"hypercortex.notes.saveFaceSettings": {savePayload},
		"hypercortex.notes.deleteFace":       {savePayload},
		"hypercortex.notes.versions.list":    {[]any{map[string]any{"versionId": "v1", "commitName": "初稿", "createdAtMs": 1700}}},
		"hypercortex.notes.versions.load": {map[string]any{
			"versionId": "v1", "noteId": "n1", "packageDir": "Notes/2026-12/n1", "commitName": "初稿", "createdAtMs": 1700,
			"manifest": savePayload["manifest"],
			"faces":    map[string]any{"text": map[string]any{"manifest": map[string]any{"id": "text", "kind": "markdown", "title": "文本"}, "content": "快照正文"}},
		}},
		"hypercortex.notes.versions.publish": {map[string]any{"versionId": "v2", "commitName": "二稿", "createdAtMs": 1800}},
		"hypercortex.search.queryAssets":     {map[string]any{"items": []any{map[string]any{"name": "a.png", "assetId": "a", "ext": "png", "kind": "image", "size": 512}}, "total": 1}},
		"hypercortex.assets.listPage":        {map[string]any{"items": []any{map[string]any{"name": "a.png", "assetId": "a", "ext": "png", "kind": "image", "size": 512}}, "total": 1}},
		"hypercortex.assets.upload.sync":     {[]any{map[string]any{"assetId": "a", "ext": "png", "kind": "image", "name": "a.png", "marker": "{{asset:a.png}}"}}},
		"hypercortex.assets.updateMetadata":  {map[string]any{"assetId": "a", "ext": "png", "name": "a.png", "displayName": "封面", "tags": []any{"图"}}},
		"hypercortex.favorites.tryLoad":      {map[string]any{"version": 1, "rootFolderId": "root", "folders": map[string]any{"root": map[string]any{"id": "root", "title": "根"}}, "refsByFolderId": map[string]any{}}},
		"hypercortex.favorites.createFolder": {map[string]any{"version": 3000, "folderId": "f1", "parentId": "root"}},
		"hypercortex.favorites.updateFolder": {map[string]any{"version": 3100, "folderId": "f1", "changed": true}},
		"hypercortex.favorites.addItem":      {map[string]any{"version": 3200, "folderId": "f1", "refId": "r1"}},
		"hypercortex.favorites.removeItem":   {map[string]any{"version": 3300, "folderId": "f1"}},
		"hypercortex.favorites.moveItem":     {map[string]any{"version": 3400, "fromFolderId": "f1", "toFolderId": "f2"}},
		"hypercortex.trash.list":             {[]any{map[string]any{"kind": "note", "id": "n9", "title": "旧笔记"}}},
	})

	dataDir := setupPortableData(t, m.srv.URL)
	base := func(args ...string) []string {
		return append([]string{"--data-dir", dataDir, "-r", "notes"}, args...)
	}

	// 0. 省略 -r/--repo 访问远端命令必须直接快速失败且不发网络请求（仓库配置类错误走退出码 3）。
	code, _, errOut := runCLI([]string{"--data-dir", dataDir, "note", "search"}, "")
	if code != 3 || !strings.Contains(errOut, "code=REPO_REQUIRED") || !strings.Contains(errOut, "notes、work") {
		t.Fatalf("missing repo should fail fast: code=%d err=%q", code, errOut)
	}
	if len(m.calls) != 0 {
		t.Fatalf("no rpc call expected when repo omitted, calls=%#v", m.calls)
	}

	// 1. note search (后置 -r work 覆盖显式仓库)
	code, out, errOut := runCLI([]string{"--data-dir", dataDir, "-r", "work", "note", "search", "-q", "标题", "--fields", "title,content", "--limit", "5"}, "")
	if code != 0 || !strings.Contains(out, "Notes/2026-12/n1") || !strings.Contains(out, "repo=work") {
		t.Fatalf("note search => code=%d out=%q err=%q", code, out, errOut)
	}
	if m.lastCall().Auth != "Bearer secret-work" {
		t.Fatalf("expected work key, got %q", m.lastCall().Auth)
	}

	// 2. note read
	code, out, errOut = runCLI(base("note", "read", "--dir", "Notes/2026-12/n1", "--offset", "1", "--limit", "2"), "")
	if code != 0 || !strings.Contains(out, "第一行") || !strings.Contains(out, "nextOffset=3") {
		t.Fatalf("note read => code=%d out=%q err=%q", code, out, errOut)
	}

	// 3. note relations
	code, out, errOut = runCLI(base("note", "relations", "--note-id", "n1", "--radius", "2", "--direction", "outgoing"), "")
	if code != 0 || !strings.Contains(out, "nodes=1") {
		t.Fatalf("note relations => code=%d out=%q err=%q", code, out, errOut)
	}

	// 4. note create
	code, out, errOut = runCLI(base("note", "create", "--title", "新建", "--note-description", "简介", "--tags", "t1,t2", "--face-kinds", "markdown"), "")
	if code != 0 || !strings.Contains(out, "action=create_note") {
		t.Fatalf("note create => code=%d out=%q err=%q", code, out, errOut)
	}

	// 5a. note write (单面快捷模式 + stdin 读取正文)
	code, out, errOut = runCLI(base("note", "write", "--dir", "Notes/2026-12/n1", "--note-id", "n1", "--title", "标题", "--face-kind", "markdown", "--face-id", "text", "--content-file", "-", "--expected-version", "2000"), "多行\n正文内容")
	if code != 0 || !strings.Contains(out, "facesWritten=1") {
		t.Fatalf("note write single-face => code=%d out=%q err=%q", code, out, errOut)
	}
	writeInput := m.lastCall().Params["input"].(map[string]any)
	writtenFace := writeInput["faces"].([]any)[0].(map[string]any)
	if writtenFace["content"] != "多行\n正文内容" {
		t.Fatalf("written face content = %#v", writtenFace)
	}

	// 5b. note write (--faces JSON 模式)
	code, out, errOut = runCLI(base("note", "write", "--dir", "Notes/2026-12/n1", "--note-id", "n1", "--title", "标题", "--faces", `[{"faceId":"text","kind":"markdown","content":"json正文"}]`), "")
	if code != 0 || !strings.Contains(out, "action=write_note") {
		t.Fatalf("note write json => code=%d out=%q err=%q", code, out, errOut)
	}

	// 6. note patch-face (--new "" 明确删除且保留 --old 原始空白)
	code, out, errOut = runCLI(base("note", "patch-face", "--dir", "Notes/2026-12/n1", "--face-id", "text", "--old", "  spaced  ", "--new", "", "--replace-all"), "")
	if code != 0 || !strings.Contains(out, "action=patch_face") {
		t.Fatalf("note patch-face => code=%d out=%q err=%q", code, out, errOut)
	}
	patchParams := m.lastCall().Params
	if patchParams["oldString"] != "  spaced  " || patchParams["newString"] != "" || patchParams["replaceAll"] != true {
		t.Fatalf("patch params = %#v", patchParams)
	}

	// 7. note update-meta (支持传空串清空简介)
	code, out, errOut = runCLI(base("note", "update-meta", "--dir", "Notes/2026-12/n1", "--note-description", "", "--tags", ""), "")
	if code != 0 || !strings.Contains(out, "action=update_note_metadata") {
		t.Fatalf("note update-meta => code=%d out=%q err=%q", code, out, errOut)
	}
	metaPatch := m.lastCall().Params["metadata"].(map[string]any)
	if metaPatch["description"] != "" {
		t.Fatalf("expected empty description in patch, got %#v", metaPatch)
	}

	// 8. face kinds / order / settings / delete
	code, out, errOut = runCLI(base("face", "kinds"), "")
	if code != 0 || !strings.Contains(out, "文本（markdown）") {
		t.Fatalf("face kinds => code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runCLI(base("face", "order", "--dir", "Notes/2026-12/n1", "--face-order", "html,text"), "")
	if code != 0 || !strings.Contains(out, "action=save_face_order") {
		t.Fatalf("face order => code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runCLI(base("face", "settings", "--dir", "Notes/2026-12/n1", "--face-id", "html", "--settings", `{"displayMode":"natural","fixedScale":null}`), "")
	if code != 0 || !strings.Contains(out, "action=save_face_settings") {
		t.Fatalf("face settings => code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runCLI(base("face", "delete", "--dir", "Notes/2026-12/n1", "--face-id", "html", "--mode", "trash"), "")
	if code != 0 || !strings.Contains(out, "action=delete_face") {
		t.Fatalf("face delete => code=%d out=%q err=%q", code, out, errOut)
	}

	// 9. version list / read / publish
	code, out, errOut = runCLI(base("version", "list", "--dir", "Notes/2026-12/n1"), "")
	if code != 0 || !strings.Contains(out, "latest=v1") {
		t.Fatalf("version list => code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runCLI(base("version", "read", "--dir", "Notes/2026-12/n1", "--version-id", "v1"), "")
	if code != 0 || !strings.Contains(out, "快照正文") {
		t.Fatalf("version read => code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runCLI(base("version", "publish", "--dir", "Notes/2026-12/n1", "--commit-name", "二稿"), "")
	if code != 0 || !strings.Contains(out, "versionId=v2") {
		t.Fatalf("version publish => code=%d out=%q err=%q", code, out, errOut)
	}

	// 10. asset search / list / upload (含 Windows 盘符路径) / update-meta
	code, out, errOut = runCLI(base("asset", "search", "-q", "图", "--kind", "image", "--size-from", "100"), "")
	if code != 0 || !strings.Contains(out, "a.png") {
		t.Fatalf("asset search => code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runCLI(base("asset", "list", "--limit", "10"), "")
	if code != 0 || !strings.Contains(out, "action=list_assets") {
		t.Fatalf("asset list => code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runCLI(base("asset", "upload", "--file", `C:\tmp\图.png`, "--display-name", "封面图"), "")
	if code != 0 || !strings.Contains(out, "{{asset:a.png}}") {
		t.Fatalf("asset upload => code=%d out=%q err=%q", code, out, errOut)
	}
	uploaded := m.lastCall().Params["files"].([]any)[0].(map[string]any)
	if uploaded["path"] != `C:\tmp\图.png` || uploaded["displayName"] != "封面图" {
		t.Fatalf("uploaded entry = %#v", uploaded)
	}
	code, out, errOut = runCLI(base("asset", "update-meta", "--asset-id", "a", "--ext", "png", "--display-name", "封面", "--tags", "图"), "")
	if code != 0 || !strings.Contains(out, "action=update_asset_metadata") {
		t.Fatalf("asset update-meta => code=%d out=%q err=%q", code, out, errOut)
	}

	// 11. fav list / create-folder / update-folder / add / remove / move
	code, out, errOut = runCLI(base("fav", "list"), "")
	if code != 0 || !strings.Contains(out, "根目录") && !strings.Contains(out, "### 根（root）") {
		t.Fatalf("fav list => code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runCLI(base("fav", "create-folder", "--title", "新夹", "--folder-description", "说明"), "")
	if code != 0 || !strings.Contains(out, "folderId=f1") {
		t.Fatalf("fav create-folder => code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runCLI(base("fav", "update-folder", "--folder-id", "f1", "--title", "改名"), "")
	if code != 0 || !strings.Contains(out, "action=update_favorite_folder") {
		t.Fatalf("fav update-folder => code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runCLI(base("fav", "add", "--folder-id", "f1", "--kind", "note", "--target-id", "n1"), "")
	if code != 0 || !strings.Contains(out, "action=add_favorite_item") {
		t.Fatalf("fav add => code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runCLI(base("fav", "remove", "--folder-id", "f1", "--kind", "note", "--target-id", "n1"), "")
	if code != 0 || !strings.Contains(out, "action=remove_favorite_item") {
		t.Fatalf("fav remove => code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runCLI(base("fav", "move", "--from-folder-id", "f1", "--to-folder-id", "f2", "--kind", "note", "--target-id", "n1"), "")
	if code != 0 || !strings.Contains(out, "action=move_favorite_item") {
		t.Fatalf("fav move => code=%d out=%q err=%q", code, out, errOut)
	}

	// 12. trash list
	code, out, errOut = runCLI(base("trash", "list"), "")
	if code != 0 || !strings.Contains(out, "旧笔记") {
		t.Fatalf("trash list => code=%d out=%q err=%q", code, out, errOut)
	}
}

func TestCLIExecEscapeHatchAndJSONMode(t *testing.T) {
	m := newMockServer(t, map[string][]any{
		"hypercortex.trash.list": {[]any{}},
	})
	m.failures["hypercortex.notes.loadManifest"] = map[string]any{
		"message": "笔记不存在",
		"code":    "NOTE_NOT_FOUND",
	}
	dataDir := setupPortableData(t, m.srv.URL)

	// exec 从 stdin 读取 JSON（内含 repo）并以 --json 模式输出。
	code, stdout, stderr := runCLI([]string{"exec", "--data-dir", dataDir, "--json", "--input-file", "-"}, `{"action":"list_trash","repo":"notes"}`)
	if code != 0 || stderr != "" {
		t.Fatalf("exec stdin failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	var parsed hypcore.ExecutionOutput
	if err := json.Unmarshal([]byte(stdout), &parsed); err != nil {
		t.Fatalf("decode json output: %v (raw=%q)", err, stdout)
	}
	if parsed.Status != hypcore.StatusSuccess || parsed.Metadata["action"] != "list_trash" {
		t.Fatalf("parsed = %#v", parsed)
	}

	// exec 省略 repo 时在 --json 模式下返回 REPO_REQUIRED（退出码 3）。
	code, stdout, stderr = runCLI([]string{"exec", "list_trash", "--data-dir", dataDir, "--json"}, "")
	if code != 3 || stderr != "" || !strings.Contains(stdout, `"code": "REPO_REQUIRED"`) {
		t.Fatalf("exec missing repo => code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	// 失败在 --json 模式下走 stdout 且返回非零退出码，包含机器可读 code。
	code, stdout, stderr = runCLI([]string{"exec", "read_note", "--data-dir", dataDir, "-r", "notes", "--json", "--input", `{"dir":"Notes/ghost"}`}, "")
	if code != 5 || stderr != "" {
		t.Fatalf("expected failure exit 5 (NOTE_NOT_FOUND) with json on stdout: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	var failParsed hypcore.ExecutionOutput
	if err := json.Unmarshal([]byte(stdout), &failParsed); err != nil {
		t.Fatalf("decode failure json: %v", err)
	}
	if failParsed.Status != hypcore.StatusFailed || failParsed.Metadata["code"] != "NOTE_NOT_FOUND" {
		t.Fatalf("failParsed = %#v", failParsed)
	}

	// 未知标志快速失败（用法错误走退出码 2）。
	code, _, stderr = runCLI([]string{"note", "search", "--data-dir", dataDir, "--bogus", "1"}, "")
	if code != 2 || !strings.Contains(stderr, "unknown flag") {
		t.Fatalf("expected unknown flag error: code=%d stderr=%q", code, stderr)
	}
}

// TestFlagValuesLookingLikeHelpDoNotHijackCommand 验证标志值本身为 "--help" 时不会被误判成帮助选项。
func TestFlagValuesLookingLikeHelpDoNotHijackCommand(t *testing.T) {
	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.patchFace": {map[string]any{
			"meta":     map[string]any{"id": "n1", "dir": "d", "updatedAtMs": 2000},
			"manifest": map[string]any{"id": "n1", "updatedAtMs": 2000},
			"version":  2000,
		}},
	})
	dataDir := setupPortableData(t, m.srv.URL)

	code, out, errOut := runCLI([]string{
		"note", "patch-face", "--data-dir", dataDir, "-r", "notes",
		"--dir", "d", "--face-id", "text", "--old", "--help", "--new", "--version",
	}, "")
	if code != 0 || !strings.Contains(out, "action=patch_face") {
		t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
	}
	if m.lastCall().Params["oldString"] != "--help" || m.lastCall().Params["newString"] != "--version" {
		t.Fatalf("params = %#v", m.lastCall().Params)
	}
}

// TestPortableExecutableNextToDataDir 编译真实的 hyp 二进制放到临时目录，
// 验证默认配置直接落在 <exe旁>/hyp-data/config.json 且完整可运行。
func TestPortableExecutableNextToDataDir(t *testing.T) {
	binDir := t.TempDir()
	binName := "hyp"
	if runtime.GOOS == "windows" {
		binName = "hyp.exe"
	}
	binPath := filepath.Join(binDir, binName)

	build := exec.Command("go", "build", "-o", binPath, "../../cmd/hyp")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build failed: %v\n%s", err, string(out))
	}

	// 确保不继承任何 HYP_DATA_DIR，真正测试本体旁边的 hyp-data/。
	cleanEnv := func() []string {
		env := []string{}
		for _, kv := range os.Environ() {
			if strings.HasPrefix(strings.ToUpper(kv), "HYP_DATA_DIR=") {
				continue
			}
			env = append(env, kv)
		}
		return env
	}

	// 1. 版本探测（与 eucli-cli-release-protocol 一致）。
	verCmd := exec.Command(binPath, "--version")
	verCmd.Env = cleanEnv()
	verOut, err := verCmd.CombinedOutput()
	if err != nil || !strings.Contains(string(verOut), hypcli.Version()) {
		t.Fatalf("--version failed: err=%v out=%q", err, string(verOut))
	}

	// 2. 启动 mock HyperCortex RPC 服务，通过真实二进制写入便携配置并调用。
	m := newMockServer(t, map[string][]any{
		"hypercortex.trash.list": {[]any{map[string]any{"kind": "note", "id": "smoke-1", "title": "便携测试"}}},
	})

	runBin := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(binPath, args...)
		cmd.Env = cleanEnv()
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("hyp %v failed: %v\n%s", args, err, string(out))
		}
		return string(out)
	}

	runBin("config", "set", "--endpoint", m.srv.URL)
	runBin("repo", "add", "--id", "portable", "--key", "portable-secret", "--desc", "便携库")

	// 验证配置文件确实落在了 <exe旁>/hyp-data/config.json。
	expectedCfg := filepath.Join(binDir, "hyp-data", "config.json")
	if _, err := os.Stat(expectedCfg); err != nil {
		t.Fatalf("expected portable config at %s: %v", expectedCfg, err)
	}

	// 不传 -r 时真实二进制必须失败并提示 REPO_REQUIRED。
	noRepoCmd := exec.Command(binPath, "trash", "list")
	noRepoCmd.Env = cleanEnv()
	noRepoOut, noRepoErr := noRepoCmd.CombinedOutput()
	if noRepoErr == nil || !strings.Contains(string(noRepoOut), "code=REPO_REQUIRED") {
		t.Fatalf("expected failure without -r: err=%v out=%q", noRepoErr, string(noRepoOut))
	}

	trashOut := runBin("trash", "list", "-r", "portable")
	if !strings.Contains(trashOut, "便携测试") || !strings.Contains(trashOut, "repo=portable") {
		t.Fatalf("trash list output unexpected: %q", trashOut)
	}
	if m.lastCall().Auth != "Bearer portable-secret" {
		t.Fatalf("auth = %q", m.lastCall().Auth)
	}
}
