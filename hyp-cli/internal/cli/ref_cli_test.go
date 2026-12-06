package cli

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hyp-cli/internal/hypcore"
)

func TestRefHelpAndUnknownSubcommand(t *testing.T) {
	// 根帮助必须列出 ref 命令组。
	code, rootOut, errOut := runCLI([]string{"--help"}, "")
	if code != ExitOK || errOut != "" {
		t.Fatalf("root --help => code=%d err=%q", code, errOut)
	}
	line := rootHelpGroupLine(t, rootOut, "ref")
	for _, frag := range []string{"check", "pin"} {
		if !strings.Contains(line, frag) {
			t.Fatalf("root help ref line missing %q: %q", frag, line)
		}
	}

	// 各级帮助均可正常输出且 `hyp help ref <subcommand>` 与 `hyp ref <subcommand> --help` 等价。
	for _, args := range [][]string{
		{"ref", "--help"},
		{"help", "ref"},
		{"ref", "check", "--help"},
		{"help", "ref", "check"},
		{"ref", "pin", "--help"},
		{"help", "ref", "pin"},
	} {
		code, out, stderr := runCLI(args, "")
		if code != ExitOK || stderr != "" || strings.TrimSpace(out) == "" {
			t.Fatalf("args=%v => code=%d out=%q err=%q", args, code, out, stderr)
		}
	}
	_, h1, _ := runCLI([]string{"help", "ref", "check"}, "")
	_, h2, _ := runCLI([]string{"ref", "check", "--help"}, "")
	if h1 != h2 {
		t.Fatalf("help ref check != ref check --help")
	}

	// 未知子命令给出编辑距离提示与退出码 2。
	code, _, stderr := runCLI([]string{"ref", "chek"}, "")
	if code != ExitUsage || !strings.Contains(stderr, "did you mean: check") || !strings.Contains(stderr, "code=UNKNOWN_COMMAND") {
		t.Fatalf("unknown subcommand => code=%d stderr=%q", code, stderr)
	}
}

func TestRefCheckCLIAllOKWarningStrictAndErrors(t *testing.T) {
	indexPayload := map[string]any{
		"version": 1,
		"notes": map[string]any{
			"n1": map[string]any{"id": "n1", "title": "总规范", "dir": "Notes/2026-12/n1", "updatedAtMs": 1700000005000},
		},
	}

	// 1. 全部有效（不传全局 -r）。
	t.Run("all-ok-and-json", func(t *testing.T) {
		m := newMockServer(t, map[string][]any{
			"hypercortex.notes.loadIndex": {indexPayload},
		})
		dataDir := setupPortableData(t, m.srv.URL)
		dir := t.TempDir()
		docPath := filepath.Join(dir, "README.md")
		content := "# 测试\n\n<!-- hyp-ref: notes @ n1 -->\n<!-- hyp-ref: notes @ n1 @ 1700000005000 -->\n"
		if err := os.WriteFile(docPath, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}

		code, stdout, stderr := runCLI([]string{"ref", "check", dir, "--data-dir", dataDir, "--json"}, "")
		if code != ExitOK || stderr != "" {
			t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		parsed := decodeJSONOutput(t, stdout)
		if parsed["status"] != "success" {
			t.Fatalf("status = %v", parsed["status"])
		}
		data, _ := parsed["data"].(map[string]any)
		if data["okCount"] != float64(2) || data["warningCount"] != float64(0) || data["errorCount"] != float64(0) {
			t.Fatalf("data = %#v", data)
		}
	})

	// 2. 仅有版本过期告警：默认退出码 0；加 --strict 变退出码 1。
	t.Run("warning-default-and-strict", func(t *testing.T) {
		m := newMockServer(t, map[string][]any{
			"hypercortex.notes.loadIndex": {indexPayload, indexPayload},
		})
		dataDir := setupPortableData(t, m.srv.URL)
		docPath := filepath.Join(t.TempDir(), "guide.md")
		if err := os.WriteFile(docPath, []byte("<!-- hyp-ref: notes @ n1 @ 1700000001000 -->\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		code, stdout, stderr := runCLI([]string{"ref", "check", docPath, "--data-dir", dataDir}, "")
		if code != ExitOK || stderr != "" || !strings.Contains(stdout, "[outdated]") {
			t.Fatalf("default warning => code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}

		code, stdout, stderr = runCLI([]string{"ref", "check", docPath, "--strict", "--data-dir", dataDir, "--json"}, "")
		if code != ExitGeneral || stderr != "" {
			t.Fatalf("strict warning => code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		parsed := decodeJSONOutput(t, stdout)
		if parsed["status"] != "failed" {
			t.Fatalf("strict status = %v", parsed["status"])
		}
		meta, _ := parsed["metadata"].(map[string]any)
		if meta["code"] != hypcore.CodeRefCheckFailed {
			t.Fatalf("metadata.code = %#v", meta["code"])
		}
	})

	// 3. Error 项（格式错 / 未注册仓库 / 回收站 / 不存在）退出码 1。
	t.Run("errors-exit-1", func(t *testing.T) {
		m := newMockServer(t, map[string][]any{
			"hypercortex.notes.loadIndex": {indexPayload},
			"hypercortex.trash.list": {[]map[string]any{
				{"kind": "note", "id": "n-trash", "title": "已删笔记"},
			}},
		})
		dataDir := setupPortableData(t, m.srv.URL)
		docPath := filepath.Join(t.TempDir(), "broken.md")
		doc := strings.Join([]string{
			"<!-- hyp-ref: bad-format -->",
			"<!-- hyp-ref: unknown-repo @ n1 -->",
			"<!-- hyp-ref: notes @ n-trash -->",
			"<!-- hyp-ref: notes @ n-ghost -->",
		}, "\n")
		if err := os.WriteFile(docPath, []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}

		code, stdout, stderr := runCLI([]string{"ref", "check", docPath, "--data-dir", dataDir, "--json"}, "")
		if code != ExitGeneral || stderr != "" {
			t.Fatalf("errors => code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
		parsed := decodeJSONOutput(t, stdout)
		data, _ := parsed["data"].(map[string]any)
		if data["errorCount"] != float64(4) {
			t.Fatalf("errorCount = %#v", data["errorCount"])
		}
		items, _ := data["items"].([]any)
		wantKinds := []string{hypcore.RefKindFormatError, hypcore.RefKindRepoNotRegistered, hypcore.RefKindInTrash, hypcore.RefKindNotFound}
		for i, want := range wantKinds {
			item, _ := items[i].(map[string]any)
			if item["kind"] != want {
				t.Fatalf("item[%d].kind = %#v, want %q", i, item["kind"], want)
			}
		}
	})

	// 4. 0 条引用且尚未初始化配置时直接成功返回 0。
	t.Run("zero-refs-without-config", func(t *testing.T) {
		emptyDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(emptyDir, "plain.md"), []byte("# 普通文档\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		missingDataDir := filepath.Join(t.TempDir(), "no-config")
		code, stdout, stderr := runCLI([]string{"ref", "check", emptyDir, "--data-dir", missingDataDir}, "")
		if code != ExitOK || stderr != "" || !strings.Contains(stdout, "未发现任何 hyp-ref") {
			t.Fatalf("zero refs => code=%d stdout=%q stderr=%q", code, stdout, stderr)
		}
	})
}

func TestRefCheckCLINetworkAndTimeoutExit4(t *testing.T) {
	docPath := filepath.Join(t.TempDir(), "doc.md")
	if err := os.WriteFile(docPath, []byte("<!-- hyp-ref: notes @ n1 -->\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 连接被拒 -> 退出码 4。
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	refusedDir := setupPortableData(t, "http://"+listener.Addr().String())
	listener.Close()

	code, stdout, stderr := runCLI([]string{"ref", "check", docPath, "--data-dir", refusedDir, "--json"}, "")
	if code != ExitNetwork || stderr != "" {
		t.Fatalf("refused => code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	parsed := decodeJSONOutput(t, stdout)
	meta, _ := parsed["metadata"].(map[string]any)
	if meta["code"] != hypcore.CodeConnectionFailed {
		t.Fatalf("refused code = %#v", meta["code"])
	}

	// 请求超时 -> 退出码 4。
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	t.Cleanup(func() {
		close(release)
		slow.Close()
	})
	slowDir := setupPortableData(t, slow.URL)

	code, stdout, stderr = runCLI([]string{"ref", "check", docPath, "--data-dir", slowDir, "--timeout-ms", "1", "--json"}, "")
	if code != ExitNetwork || stderr != "" {
		t.Fatalf("timeout => code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	parsed = decodeJSONOutput(t, stdout)
	meta, _ = parsed["metadata"].(map[string]any)
	if meta["code"] != hypcore.CodeTimeout {
		t.Fatalf("timeout code = %#v", meta["code"])
	}
}

func TestRefPinCLILifecycleDryRunAndErrors(t *testing.T) {
	indexV1 := map[string]any{
		"version": 1,
		"notes": map[string]any{
			"20261205204103396": map[string]any{
				"id":          "20261205204103396",
				"title":       "文档体系总规范",
				"dir":         "Notes/2026-12/spec",
				"updatedAtMs": 1700000001000,
			},
		},
	}
	indexV2 := map[string]any{
		"version": 1,
		"notes": map[string]any{
			"20261205204103396": map[string]any{
				"id":          "20261205204103396",
				"title":       "文档体系总规范",
				"dir":         "Notes/2026-12/spec",
				"updatedAtMs": 1700000009000,
			},
		},
	}

	m := newMockServer(t, map[string][]any{
		"hypercortex.notes.loadIndex": {indexV1, indexV1, indexV2, indexV2, indexV2},
		"hypercortex.trash.list": {[]map[string]any{
			{"kind": "note", "id": "trashed-1", "title": "回收站笔记"},
		}},
	})
	dataDir := setupPortableData(t, m.srv.URL)
	docPath := filepath.Join(t.TempDir(), "README.md")
	original := "# 治理入口\n\n示例：`<!-- hyp-ref: notes @ 20261205204103396 -->`\n"
	if err := os.WriteFile(docPath, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. --dry-run 不改写文件。
	code, stdout, stderr := runCLI([]string{
		"ref", "pin", docPath, "-r", "notes", "--note-id", "20261205204103396", "--with-version", "--dry-run", "--data-dir", dataDir, "--json",
	}, "")
	if code != ExitOK || stderr != "" {
		t.Fatalf("dry-run => code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	parsed := decodeJSONOutput(t, stdout)
	data, _ := parsed["data"].(map[string]any)
	if data["dryRun"] != true || data["mode"] != "append" || data["changed"] != true {
		t.Fatalf("dry-run data = %#v", data)
	}
	diskBytes, _ := os.ReadFile(docPath)
	if string(diskBytes) != original {
		t.Fatalf("dry-run modified file on disk: %q", string(diskBytes))
	}

	// 2. 实际追加（无版本号）。
	code, stdout, stderr = runCLI([]string{
		"ref", "pin", docPath, "-r", "notes", "--note-id", "20261205204103396", "--data-dir", dataDir,
	}, "")
	if code != ExitOK || stderr != "" || !strings.Contains(stdout, "已在文档末尾追加引用") {
		t.Fatalf("append => code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	diskBytes, _ = os.ReadFile(docPath)
	wantAfterAppend := original + "\n<!-- hyp-ref: notes @ 20261205204103396 -->\n"
	if string(diskBytes) != wantAfterAppend {
		t.Fatalf("after append = %q, want %q", string(diskBytes), wantAfterAppend)
	}

	// 3. 原地更新为带版本号（且行内反引号里的示例保持原样）。
	code, stdout, stderr = runCLI([]string{
		"ref", "pin", docPath, "-r", "notes", "--note-id", "20261205204103396", "--with-version", "--data-dir", dataDir, "--json",
	}, "")
	if code != ExitOK || stderr != "" {
		t.Fatalf("update => code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	parsed = decodeJSONOutput(t, stdout)
	data, _ = parsed["data"].(map[string]any)
	if data["mode"] != "update" || data["changed"] != true || data["comment"] != "<!-- hyp-ref: notes @ 20261205204103396 @ 1700000009000 -->" {
		t.Fatalf("update data = %#v", data)
	}
	diskBytes, _ = os.ReadFile(docPath)
	wantAfterUpdate := original + "\n<!-- hyp-ref: notes @ 20261205204103396 @ 1700000009000 -->\n"
	if string(diskBytes) != wantAfterUpdate {
		t.Fatalf("after update = %q, want %q", string(diskBytes), wantAfterUpdate)
	}

	// 4. 重复执行相同参数 -> unchanged。
	code, stdout, stderr = runCLI([]string{
		"ref", "pin", docPath, "-r", "notes", "--note-id", "20261205204103396", "--with-version", "--data-dir", dataDir, "--json",
	}, "")
	if code != ExitOK || stderr != "" {
		t.Fatalf("unchanged => code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	parsed = decodeJSONOutput(t, stdout)
	data, _ = parsed["data"].(map[string]any)
	if data["mode"] != "unchanged" || data["changed"] != false {
		t.Fatalf("unchanged data = %#v", data)
	}

	// 5. 回收站笔记无法锚定 -> 退出码 5（NOTE_NOT_FOUND）。
	code, _, stderr = runCLI([]string{
		"ref", "pin", docPath, "-r", "notes", "--note-id", "trashed-1", "--data-dir", dataDir,
	}, "")
	if code != ExitNotFound || !strings.Contains(stderr, "回收站") || !strings.Contains(stderr, "code=NOTE_NOT_FOUND") {
		t.Fatalf("trashed pin => code=%d stderr=%q", code, stderr)
	}

	// 6. 缺少 -r -> 退出码 3（REPO_REQUIRED）。
	code, _, stderr = runCLI([]string{
		"ref", "pin", docPath, "--note-id", "20261205204103396", "--data-dir", dataDir,
	}, "")
	if code != ExitConfig || !strings.Contains(stderr, "code=REPO_REQUIRED") {
		t.Fatalf("missing repo => code=%d stderr=%q", code, stderr)
	}
}
