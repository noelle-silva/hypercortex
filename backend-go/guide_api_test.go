package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"fast-window-hypercortex-backend/guides"
)

func TestAccessServerGuidesEndpointsWithoutKey(t *testing.T) {
	svc := newTestService(t)
	port, err := svc.accessServer.listen(0)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(svc.accessServer.stop)

	base := fmt.Sprintf("http://127.0.0.1:%d", port)

	// 1. GET /guides 与 /guide 均免密钥返回完整目录。
	for _, path := range []string{"/guides", "/guides/", "/guide", "/guide/"} {
		resp, err := http.Get(base + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", path, resp.StatusCode)
		}
		var env struct {
			OK     bool              `json:"ok"`
			Result guides.ListResult `json:"result"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
		if !env.OK || len(env.Result.Guides) != len(guides.List()) {
			t.Fatalf("GET %s => ok=%t count=%d", path, env.OK, len(env.Result.Guides))
		}
	}

	// 2. GET /guides/syntax 返回完整 Markdown 正文与元数据。
	resp, err := http.Get(base + "/guides/syntax")
	if err != nil {
		t.Fatalf("GET /guides/syntax: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /guides/syntax status = %d", resp.StatusCode)
	}
	var docEnv struct {
		OK     bool            `json:"ok"`
		Result guides.Document `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&docEnv); err != nil {
		t.Fatalf("decode doc: %v", err)
	}
	if !docEnv.OK || docEnv.Result.Name != "syntax" || !strings.Contains(docEnv.Result.Content, "[[note_id=") || !strings.Contains(docEnv.Result.Content, "{{asset:") {
		t.Fatalf("unexpected syntax guide: %#v", docEnv.Result)
	}

	// 3. 未知主题返回 404 + GUIDE_NOT_FOUND 且列出可用主题。
	resp404, err := http.Get(base + "/guides/not-a-guide")
	if err != nil {
		t.Fatalf("GET unknown guide: %v", err)
	}
	defer resp404.Body.Close()
	if resp404.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown guide status = %d, want 404", resp404.StatusCode)
	}
	var errEnv struct {
		OK    bool           `json:"ok"`
		Error map[string]any `json:"error"`
	}
	if err := json.NewDecoder(resp404.Body).Decode(&errEnv); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if errEnv.OK || errEnv.Error["code"] != codeGuideNotFound {
		t.Fatalf("errEnv = %#v", errEnv)
	}
	msg, _ := errEnv.Error["message"].(string)
	if !strings.Contains(msg, "overview") {
		t.Fatalf("error message should list available guides: %q", msg)
	}

	// 4. 非 GET 方法返回 405。
	resp405, err := http.Post(base+"/guides", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatalf("POST /guides: %v", err)
	}
	defer resp405.Body.Close()
	if resp405.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST /guides status = %d, want 405", resp405.StatusCode)
	}
}

func TestDispatchGuidesRPC(t *testing.T) {
	svc := newTestService(t)

	listed, err := svc.dispatch("hypercortex.guides.list", nil)
	if err != nil {
		t.Fatalf("guides.list: %v", err)
	}
	listRes, ok := listed.(guides.ListResult)
	if !ok || len(listRes.Guides) == 0 {
		t.Fatalf("guides.list result = %#v", listed)
	}

	got, err := svc.dispatch("hypercortex.guides.get", json.RawMessage(`{"name":"overview"}`))
	if err != nil {
		t.Fatalf("guides.get: %v", err)
	}
	doc, ok := got.(guides.Document)
	if !ok || doc.Name != "overview" || doc.Content == "" {
		t.Fatalf("guides.get result = %#v", got)
	}

	_, err = svc.dispatch("hypercortex.guides.get", json.RawMessage(`{"name":"missing"}`))
	if err == nil || errorCodeOf(err) != codeGuideNotFound {
		t.Fatalf("missing guide err = %v (code=%q)", err, errorCodeOf(err))
	}
}
