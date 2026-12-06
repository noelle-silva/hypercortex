package hypcore

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestParseMarkdownRefsSkipsCodeAndParsesValidAndInvalid(t *testing.T) {
	doc := strings.Join([]string{
		"\ufeff# 文档标题",
		"",
		"普通注释忽略：<!-- TODO: 普通说明 --> 和 <!-- edm-dep: README.md @ abcdef -->",
		"行内反引号示例应跳过：`<!-- hyp-ref: fake @ 1 -->` 与 ``<!-- hyp-ref: fake2 @ 2 -->`` 与 ```<!-- hyp-ref: fake3 @ 3 -->```",
		"单个未闭合反引号 ` 不应吞掉后面的真实引用：<!-- hyp-ref: 开发规范仓库 @ 20261205204103396 -->",
		"",
		"```markdown",
		"<!-- hyp-ref: fenced-backtick @ 100 -->",
		"```",
		"",
		"~~~",
		"<!-- hyp-ref: fenced-tilde @ 200 -->",
		"~~~",
		"",
		"  ````markdown",
		"  ```",
		"  <!-- hyp-ref: nested-fence @ 300 -->",
		"  ```",
		"  ````",
		"",
		"<!-- hyp-ref: notes @ n1 @ 1700000001234 --> <!-- hyp-ref: work@n2 -->",
		"<!-- hyp-ref: bad-only-one-part -->",
		"<!-- hyp-ref: @ missing-repo -->",
		"<!-- hyp-ref: notes @ -->",
		"<!-- hyp-ref: notes @ has space -->",
		"<!-- hyp-ref: notes @ n3 @ not-a-number -->",
		"<!-- hyp-ref: notes @ n4 @ 0 -->",
		"<!-- hyp-ref: notes @ n5 @ 123 @ extra -->",
		"<!-- hyp-ref: notes @ unclosed",
	}, "\n")

	refs := ParseMarkdownRefs(doc)
	if len(refs) != 11 {
		t.Fatalf("parsed %d refs, want 11: %#v", len(refs), refs)
	}

	// 第 1 条：中文仓库 id，无版本号。
	if refs[0].FormatError != "" || refs[0].RepoID != "开发规范仓库" || refs[0].NoteID != "20261205204103396" || refs[0].HasVersion || refs[0].Line != 5 {
		t.Fatalf("ref[0] = %#v", refs[0])
	}
	// 第 2 条：带版本号。
	if refs[1].FormatError != "" || refs[1].RepoID != "notes" || refs[1].NoteID != "n1" || !refs[1].HasVersion || refs[1].PinnedVersion != 1700000001234 || refs[1].Line != 21 {
		t.Fatalf("ref[1] = %#v", refs[1])
	}
	// 第 3 条：同一行第二条注释（无空格紧贴 @）。
	if refs[2].FormatError != "" || refs[2].RepoID != "work" || refs[2].NoteID != "n2" || refs[2].HasVersion || refs[2].Line != 21 {
		t.Fatalf("ref[2] = %#v", refs[2])
	}
	// 第 4~11 条均为格式错误。
	for i := 3; i < len(refs); i++ {
		if refs[i].FormatError == "" {
			t.Fatalf("ref[%d] expected format error, got %#v", i, refs[i])
		}
	}
	if !strings.Contains(refs[10].FormatError, "-->") || refs[10].Line != 29 {
		t.Fatalf("unclosed ref = %#v", refs[10])
	}
}

func TestCheckRefsDirectorySkippingCachingAndStatuses(t *testing.T) {
	var mu sync.Mutex
	calls := map[string]int{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var frame struct {
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&frame); err != nil {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		auth := r.Header.Get("Authorization")
		mu.Lock()
		calls[auth+"|"+frame.Method]++
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch {
		case auth == "Bearer key-notes" && frame.Method == "hypercortex.notes.loadIndex":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"result": map[string]any{
					"version": 1,
					"notes": map[string]any{
						"n1": map[string]any{"id": "n1", "title": "总规范", "dir": "Notes/2026-12/n1", "updatedAtMs": 2000},
						"n2": map[string]any{"id": "n2", "title": "架构说明", "dir": "Notes/2026-12/n2", "updatedAtMs": 5000},
					},
				},
			})
		case auth == "Bearer key-notes" && frame.Method == "hypercortex.trash.list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"result": []map[string]any{
					{"kind": "note", "id": "n-trashed", "title": "旧文档", "originalDir": "Notes/2026-11/old"},
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":    false,
				"error": map[string]any{"message": "unexpected rpc: " + auth + " " + frame.Method},
			})
		}
	}))
	t.Cleanup(srv.Close)

	root := t.TempDir()
	// 应被跳过的目录。
	for _, skip := range []string{".git", "node_modules", "target", "dist"} {
		dir := filepath.Join(root, skip)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "ignored.md"), []byte("<!-- hyp-ref: ghost @ 999 -->\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// 非 .md 文件应跳过。
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("<!-- hyp-ref: ghost @ 999 -->\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 有效扫描文档。
	doc := strings.Join([]string{
		"# 索引",
		"<!-- hyp-ref: notes @ n1 -->",
		"<!-- hyp-ref: notes @ n1 @ 2000 -->",
		"<!-- hyp-ref: notes @ n2 @ 4000 -->",
		"<!-- hyp-ref: notes @ n-trashed -->",
		"<!-- hyp-ref: notes @ n-missing -->",
		"<!-- hyp-ref: unregistered @ x1 -->",
		"<!-- hyp-ref: broken -->",
	}, "\n")
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := PortableConfig{
		Endpoint: srv.URL,
		Repos: []RepoEntry{
			{ID: "notes", Key: "key-notes"},
		},
	}
	report, err := CheckRefs(context.Background(), RefCheckInput{
		Target: root,
		Config: &cfg,
	})
	if err != nil {
		t.Fatalf("CheckRefs error: %v", err)
	}
	if report.FilesScanned != 1 || report.TotalRefs != 7 {
		t.Fatalf("files=%d total=%d report=%#v", report.FilesScanned, report.TotalRefs, report)
	}
	if report.OKCount != 2 || report.WarningCount != 1 || report.ErrorCount != 4 {
		t.Fatalf("counts ok=%d warn=%d err=%d", report.OKCount, report.WarningCount, report.ErrorCount)
	}
	if !report.Failed() {
		t.Fatal("expected report.Failed() == true")
	}

	wantKinds := []string{
		RefKindOK,
		RefKindOK,
		RefKindOutdated,
		RefKindInTrash,
		RefKindNotFound,
		RefKindRepoNotRegistered,
		RefKindFormatError,
	}
	for i, want := range wantKinds {
		if report.Items[i].Kind != want {
			t.Fatalf("item[%d].Kind = %q, want %q (item=%#v)", i, report.Items[i].Kind, want, report.Items[i])
		}
	}

	// 同仓库多条引用必须复用索引与回收站缓存（各只请求 1 次）。
	mu.Lock()
	defer mu.Unlock()
	if calls["Bearer key-notes|hypercortex.notes.loadIndex"] != 1 {
		t.Fatalf("loadIndex calls = %d, want 1", calls["Bearer key-notes|hypercortex.notes.loadIndex"])
	}
	if calls["Bearer key-notes|hypercortex.trash.list"] != 1 {
		t.Fatalf("trash.list calls = %d, want 1", calls["Bearer key-notes|hypercortex.trash.list"])
	}
}

func TestApplyRefPinToMarkdownAppendUpdateUnchangedAndCRLF(t *testing.T) {
	// 1. 普通正文末尾追加（留一个空行分隔）。
	got, mode, changed := applyRefPinToMarkdown("# 标题\n\n正文\n", "notes", "n1", "<!-- hyp-ref: notes @ n1 -->")
	want := "# 标题\n\n正文\n\n<!-- hyp-ref: notes @ n1 -->\n"
	if got != want || mode != "append" || !changed {
		t.Fatalf("append normal => mode=%q changed=%t got=%q want=%q", mode, changed, got, want)
	}

	// 2. 紧跟已有注释锚点追加（不插多余空行）。
	got2, mode2, changed2 := applyRefPinToMarkdown(got, "notes", "n2", "<!-- hyp-ref: notes @ n2 @ 3000 -->")
	want2 := "# 标题\n\n正文\n\n<!-- hyp-ref: notes @ n1 -->\n<!-- hyp-ref: notes @ n2 @ 3000 -->\n"
	if got2 != want2 || mode2 != "append" || !changed2 {
		t.Fatalf("append after anchor => mode=%q changed=%t got=%q want=%q", mode2, changed2, got2, want2)
	}

	// 3. 原地更新且不动代码块内示例。
	withCode := "```md\n<!-- hyp-ref: notes @ n1 -->\n```\n\n正文\n\n<!-- hyp-ref: notes @ n1 -->\n"
	got3, mode3, changed3 := applyRefPinToMarkdown(withCode, "notes", "n1", "<!-- hyp-ref: notes @ n1 @ 9999 -->")
	want3 := "```md\n<!-- hyp-ref: notes @ n1 -->\n```\n\n正文\n\n<!-- hyp-ref: notes @ n1 @ 9999 -->\n"
	if got3 != want3 || mode3 != "update" || !changed3 {
		t.Fatalf("update ignoring fence => mode=%q changed=%t got=%q want=%q", mode3, changed3, got3, want3)
	}

	// 4. 内容完全一致时不改动。
	got4, mode4, changed4 := applyRefPinToMarkdown(got3, "notes", "n1", "<!-- hyp-ref: notes @ n1 @ 9999 -->")
	if got4 != got3 || mode4 != "unchanged" || changed4 {
		t.Fatalf("unchanged => mode=%q changed=%t", mode4, changed4)
	}

	// 5. 保留 CRLF 换行。
	got5, mode5, changed5 := applyRefPinToMarkdown("# 标题\r\n\r\n正文\r\n", "notes", "n1", "<!-- hyp-ref: notes @ n1 -->")
	want5 := "# 标题\r\n\r\n正文\r\n\r\n<!-- hyp-ref: notes @ n1 -->\r\n"
	if got5 != want5 || mode5 != "append" || !changed5 {
		t.Fatalf("crlf => mode=%q changed=%t got=%q want=%q", mode5, changed5, got5, want5)
	}
}
