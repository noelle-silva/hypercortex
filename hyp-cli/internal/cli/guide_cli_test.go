package cli

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"hyp-cli/internal/hypcore"
)

func newMockGuideServer(t *testing.T) *httptest.Server {
	t.Helper()
	catalog := []map[string]any{
		{
			"name":    "overview",
			"title":   "平台概览与核心概念",
			"summary": "介绍 HyperCortex 的定位与核心实体",
			"when":    "首次接触 HyperCortex 时",
		},
		{
			"name":    "syntax",
			"title":   "占位符与内容语法规范",
			"summary": "笔记引用与附件占位符写法",
			"when":    "撰写笔记正文时",
		},
	}
	docs := map[string]map[string]any{
		"overview": {
			"name":    "overview",
			"title":   "平台概览与核心概念",
			"summary": "介绍 HyperCortex 的定位与核心实体",
			"when":    "首次接触 HyperCortex 时",
			"content": "# 平台概览\n\n这里是 HyperCortex 介绍。\n",
		},
		"syntax": {
			"name":    "syntax",
			"title":   "占位符与内容语法规范",
			"summary": "笔记引用与附件占位符写法",
			"when":    "撰写笔记正文时",
			"content": "# 占位符规范\n\n- 笔记引用：`[[note_id=123]]`\n- 附件引用：`{{asset:abc.png||320}}`\n",
		},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": map[string]any{"message": "method not allowed"}})
			return
		}
		switch r.URL.Path {
		case "/guides", "/guides/":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{"guides": catalog}})
		default:
			name := strings.TrimPrefix(r.URL.Path, "/guides/")
			if doc, ok := docs[strings.ToLower(name)]; ok {
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": doc})
				return
			}
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": false,
				"error": map[string]any{
					"code":    hypcore.CodeGuideNotFound,
					"message": `未找到指南 "` + name + `"（可用主题：overview、syntax）`,
				},
			})
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// setupEndpointOnlyData 只配置 endpoint、不注册任何仓库，验证 hyp guide 免 -r 且不要求仓库配置。
func setupEndpointOnlyData(t *testing.T, endpoint string) string {
	t.Helper()
	dataDir := filepath.Join(t.TempDir(), "hyp-data")
	code, _, stderr := runCLI([]string{"config", "set", "--data-dir", dataDir, "--endpoint", endpoint}, "")
	if code != ExitOK {
		t.Fatalf("config set failed: %s", stderr)
	}
	return dataDir
}

func TestGuideHelpAndRootListing(t *testing.T) {
	code, rootOut, errOut := runCLI([]string{"--help"}, "")
	if code != ExitOK || errOut != "" {
		t.Fatalf("root --help => code=%d err=%q", code, errOut)
	}
	line := rootHelpGroupLine(t, rootOut, "guide")
	if !strings.Contains(line, "平台指南") {
		t.Fatalf("root help guide line = %q", line)
	}

	for _, args := range [][]string{
		{"guide", "--help"},
		{"help", "guide"},
		{"guide", "help"},
	} {
		code, out, stderr := runCLI(args, "")
		if code != ExitOK || stderr != "" || !strings.Contains(out, "hyp guide <主题名>") {
			t.Fatalf("args=%v => code=%d out=%q err=%q", args, code, out, stderr)
		}
	}
}

func TestGuideCLIListGetAndJSONWithoutRepo(t *testing.T) {
	srv := newMockGuideServer(t)
	dataDir := setupEndpointOnlyData(t, srv.URL)

	// 1. 不带参数列目录（纯文本 Markdown）。
	code, stdout, stderr := runCLI([]string{"guide", "--data-dir", dataDir}, "")
	if code != ExitOK || stderr != "" {
		t.Fatalf("guide list => code=%d stderr=%q", code, stderr)
	}
	for _, frag := range []string{"# HyperCortex 平台指南目录", "`overview`", "`syntax`", "hyp guide overview"} {
		if !strings.Contains(stdout, frag) {
			t.Fatalf("guide list missing %q: %q", frag, stdout)
		}
	}

	// 2. `hyp guide list --json` 输出结构化目录。
	code, stdout, stderr = runCLI([]string{"guide", "list", "--data-dir", dataDir, "--json"}, "")
	if code != ExitOK || stderr != "" {
		t.Fatalf("guide list --json => code=%d stderr=%q", code, stderr)
	}
	parsed := decodeJSONOutput(t, stdout)
	if parsed["status"] != "success" {
		t.Fatalf("status = %v", parsed["status"])
	}
	data, _ := parsed["data"].(map[string]any)
	if data["total"] != float64(2) {
		t.Fatalf("data = %#v", data)
	}

	// 3. `hyp guide syntax` 纯文本直出原始 Markdown（不夹杂 [hyp] 尾巴）。
	code, stdout, stderr = runCLI([]string{"guide", "syntax", "--data-dir", dataDir}, "")
	if code != ExitOK || stderr != "" {
		t.Fatalf("guide syntax => code=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(stdout, "[[note_id=123]]") || !strings.Contains(stdout, "{{asset:abc.png||320}}") {
		t.Fatalf("unexpected syntax output: %q", stdout)
	}
	if strings.Contains(stdout, "[hyp]") {
		t.Fatalf("raw guide text should not contain [hyp] tail: %q", stdout)
	}

	// 4. `hyp guide overview --json` 返回结构化指南对象。
	code, stdout, stderr = runCLI([]string{"guide", "overview", "--data-dir", dataDir, "--json"}, "")
	if code != ExitOK || stderr != "" {
		t.Fatalf("guide overview --json => code=%d stderr=%q", code, stderr)
	}
	parsed = decodeJSONOutput(t, stdout)
	data, _ = parsed["data"].(map[string]any)
	if data["name"] != "overview" || !strings.Contains(data["content"].(string), "HyperCortex") {
		t.Fatalf("overview data = %#v", data)
	}

	// 5. 未知主题 -> 退出码 5（GUIDE_NOT_FOUND）。
	code, stdout, stderr = runCLI([]string{"guide", "unknown-topic", "--data-dir", dataDir, "--json"}, "")
	if code != ExitNotFound || stderr != "" {
		t.Fatalf("unknown guide => code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	parsed = decodeJSONOutput(t, stdout)
	meta, _ := parsed["metadata"].(map[string]any)
	if meta["code"] != hypcore.CodeGuideNotFound {
		t.Fatalf("metadata.code = %#v", meta["code"])
	}
}

func TestGuideCLIErrorsConfigNetworkTimeoutAndLegacyServer(t *testing.T) {
	// 1. 配置文件未初始化 -> 退出码 3（CONFIG_NOT_FOUND）。
	missingDir := filepath.Join(t.TempDir(), "uninit")
	code, _, stderr := runCLI([]string{"guide", "--data-dir", missingDir}, "")
	if code != ExitConfig || !strings.Contains(stderr, "code=CONFIG_NOT_FOUND") {
		t.Fatalf("uninit => code=%d stderr=%q", code, stderr)
	}

	// 2. 多余位置参数 -> 退出码 2。
	code, _, stderr = runCLI([]string{"guide", "overview", "extra", "--data-dir", missingDir}, "")
	if code != ExitUsage || !strings.Contains(stderr, "code=INVALID_ARGUMENT") {
		t.Fatalf("extra arg => code=%d stderr=%q", code, stderr)
	}

	// 3. 旧版服务不支持 /guides（返回普通 404）-> 明确升级提示（退出码 1）。
	legacySrv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(legacySrv.Close)
	legacyDir := setupEndpointOnlyData(t, legacySrv.URL)
	code, _, stderr = runCLI([]string{"guide", "--data-dir", legacyDir}, "")
	if code != ExitGeneral || !strings.Contains(stderr, "不支持平台指南接口") {
		t.Fatalf("legacy 404 => code=%d stderr=%q", code, stderr)
	}

	// 4. 服务未运行 -> 退出码 4（CONNECTION_FAILED）。
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	refusedDir := setupEndpointOnlyData(t, "http://"+listener.Addr().String())
	listener.Close()
	code, stdout, stderr := runCLI([]string{"guide", "--data-dir", refusedDir, "--json"}, "")
	if code != ExitNetwork || stderr != "" {
		t.Fatalf("refused => code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	parsed := decodeJSONOutput(t, stdout)
	meta, _ := parsed["metadata"].(map[string]any)
	if meta["code"] != hypcore.CodeConnectionFailed {
		t.Fatalf("refused code = %#v", meta["code"])
	}

	// 5. 请求超时 -> 退出码 4（TIMEOUT）。
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	t.Cleanup(func() {
		close(release)
		slow.Close()
	})
	slowDir := setupEndpointOnlyData(t, slow.URL)
	code, stdout, stderr = runCLI([]string{"guide", "--data-dir", slowDir, "--timeout-ms", "1", "--json"}, "")
	if code != ExitNetwork || stderr != "" {
		t.Fatalf("timeout => code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	parsed = decodeJSONOutput(t, stdout)
	meta, _ = parsed["metadata"].(map[string]any)
	if meta["code"] != hypcore.CodeTimeout {
		t.Fatalf("timeout code = %#v", meta["code"])
	}
}
