package cli

import (
	"strings"
	"testing"
)

// TestSplitRepeatableListAcceptsFullWidthSeparators 验证列表标志的分隔符同时接受
// 半角逗号与中文输入法直接输入的全角顿号 / 全角逗号。
func TestSplitRepeatableListAcceptsFullWidthSeparators(t *testing.T) {
	cases := []struct {
		name string
		raw  []string
		want []string
	}{
		{name: "半角逗号", raw: []string{"html,text"}, want: []string{"html", "text"}},
		{name: "全角顿号", raw: []string{"html、text"}, want: []string{"html", "text"}},
		{name: "全角逗号", raw: []string{"html，text"}, want: []string{"html", "text"}},
		{name: "混合分隔符", raw: []string{"a、b,c，d"}, want: []string{"a", "b", "c", "d"}},
		{name: "重复标志", raw: []string{"html", "text"}, want: []string{"html", "text"}},
		{name: "空白项被丢弃", raw: []string{" html 、 、 text "}, want: []string{"html", "text"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := splitRepeatableList(tc.raw)
			if strings.Join(got, "|") != strings.Join(tc.want, "|") {
				t.Fatalf("splitRepeatableList(%#v) = %#v, want %#v", tc.raw, got, tc.want)
			}
		})
	}
}

// TestFaceOrderAcceptsFullWidthSeparators 端到端验证 `--face-order 'html、text'`
// 会被拆成两个面 id 发送给引擎，而不是当成一个非法 faceId。
func TestFaceOrderAcceptsFullWidthSeparators(t *testing.T) {
	save := faceSavePayload(2100)
	cases := []struct {
		name string
		args []string
	}{
		{name: "全角顿号", args: []string{"--face-order", "html、text"}},
		{name: "全角逗号", args: []string{"--face-order", "html，text"}},
		{name: "半角逗号", args: []string{"--face-order", "html,text"}},
		{name: "重复标志", args: []string{"--face-order", "html", "--face-order", "text"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newMockServer(t, map[string][]any{
				"hypercortex.notes.saveFaceOrder": {save},
			})
			dataDir := setupPortableData(t, m.srv.URL)
			args := append([]string{"--data-dir", dataDir, "-r", "notes", "face", "order", "--dir", "Notes/2026-12/n1"}, tc.args...)
			code, out, errOut := runCLI(args, "")
			if code != 0 {
				t.Fatalf("code=%d out=%q err=%q", code, out, errOut)
			}
			faceOrder := sentFaceOrder(t, m)
			if strings.Join(faceOrder, "|") != "html|text" {
				t.Fatalf("faceOrder = %#v, want [html text]", faceOrder)
			}
		})
	}
}

// sentFaceOrder 取出 mock 收到的 saveFaceOrder 请求中的 faceOrder 参数。
func sentFaceOrder(t *testing.T, m *mockServer) []string {
	t.Helper()
	for _, call := range m.calls {
		if call.Method != "hypercortex.notes.saveFaceOrder" {
			continue
		}
		input := call.Params
		raw, _ := input["faceOrder"].([]any)
		out := make([]string, 0, len(raw))
		for _, item := range raw {
			if text, ok := item.(string); ok {
				out = append(out, text)
			}
		}
		return out
	}
	t.Fatalf("saveFaceOrder was never called: %#v", m.calls)
	return nil
}

// TestFaceOrderHelpDocumentsSeparatorsAndRepeatedFlags 验证 face order 帮助说明
// 半角 / 全角分隔符与重复标志两种写法。
func TestFaceOrderHelpDocumentsSeparatorsAndRepeatedFlags(t *testing.T) {
	code, out, errOut := runCLI([]string{"help", "face", "order"}, "")
	if code != 0 || errOut != "" {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	for _, fragment := range []string{"--face-order <id1,id2>", "半角", "全角", "重复传 --face-order", "html、text"} {
		if !strings.Contains(out, fragment) {
			t.Fatalf("face order help missing %q: %q", fragment, out)
		}
	}
}

// rootHelpGroupLine 从根帮助中取出指定命令组的描述行，避免把 "list" 误匹配到其它命令组。
func rootHelpGroupLine(t *testing.T, help string, group string) string {
	t.Helper()
	for _, line := range strings.Split(help, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, group+" ") {
			return trimmed
		}
	}
	t.Fatalf("root help missing command group %q: %q", group, help)
	return ""
}

// TestRootHelpListsEverySubcommandGroupEntry 验证 `hyp --help` 的命令组总览
// 补齐了 append / face list / version diff，不再漏列已有子命令。
func TestRootHelpListsEverySubcommandGroupEntry(t *testing.T) {
	code, out, errOut := runCLI([]string{"--help"}, "")
	if code != 0 || errOut != "" {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	checks := []struct {
		group    string
		fragment string
	}{
		{group: "note", fragment: "append"},
		{group: "face", fragment: "list"},
		{group: "version", fragment: "diff"},
	}
	for _, check := range checks {
		if line := rootHelpGroupLine(t, out, check.group); !strings.Contains(line, check.fragment) {
			t.Fatalf("root help %q line missing %q: %q", check.group, check.fragment, line)
		}
	}
	// `hyp help <组>` 的命令组级帮助同样必须列全已有子命令。
	groupChecks := []struct {
		topic    []string
		fragment string
	}{
		{topic: []string{"help", "note"}, fragment: "append"},
		{topic: []string{"help", "face"}, fragment: "list"},
		{topic: []string{"help", "version"}, fragment: "diff"},
	}
	for _, check := range groupChecks {
		code, out, errOut := runCLI(check.topic, "")
		if code != 0 || errOut != "" || !strings.Contains(out, check.fragment) {
			t.Fatalf("%v => code=%d err=%q missing %q", check.topic, code, errOut, check.fragment)
		}
	}
}

// TestNoteSearchHelpDocumentsFaceKindModes 验证搜索帮助说明 --face-kinds 的两种模式
// 与 0 命中属于正常成功。
func TestNoteSearchHelpDocumentsFaceKindModes(t *testing.T) {
	code, out, errOut := runCLI([]string{"help", "note", "search"}, "")
	if code != 0 || errOut != "" {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	for _, fragment := range []string{"带关键词", "不带关键词", "UNKNOWN_FACE_KIND", "exit 0", "count=0"} {
		if !strings.Contains(out, fragment) {
			t.Fatalf("note search help missing %q: %q", fragment, out)
		}
	}
}

// TestNoteAppendHelpDocumentsFaceIDAutoSelection 验证 append 帮助说明省略 --face-id
// 时的自动选面规则。
func TestNoteAppendHelpDocumentsFaceIDAutoSelection(t *testing.T) {
	code, out, errOut := runCLI([]string{"help", "note", "append"}, "")
	if code != 0 || errOut != "" {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	for _, fragment := range []string{"单面笔记", "多面笔记", "回退 text"} {
		if !strings.Contains(out, fragment) {
			t.Fatalf("note append help missing %q: %q", fragment, out)
		}
	}
}

// TestNoteReadHelpDocumentsVersionToken 验证 read 帮助说明 data.version 与
// data.updatedAtMs 都是乐观锁版本令牌。
func TestNoteReadHelpDocumentsVersionToken(t *testing.T) {
	code, out, errOut := runCLI([]string{"help", "note", "read"}, "")
	if code != 0 || errOut != "" {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	for _, fragment := range []string{"data.version", "data.updatedAtMs", "--expected-version"} {
		if !strings.Contains(out, fragment) {
			t.Fatalf("note read help missing %q: %q", fragment, out)
		}
	}
}

// TestFavHelpPinsTopLevelUpdatedAtMs 验证 fav 命令组与全部写子命令帮助都明确：
// --expected-version 必须取顶层 data.updatedAtMs，而不是单文件夹的 updatedAtMs。
func TestFavHelpPinsTopLevelUpdatedAtMs(t *testing.T) {
	topics := [][]string{
		{"help", "fav"},
		{"fav", "create-folder", "--help"},
		{"fav", "update-folder", "--help"},
		{"fav", "add", "--help"},
		{"fav", "remove", "--help"},
		{"fav", "move", "--help"},
	}
	for _, args := range topics {
		code, out, errOut := runCLI(args, "")
		if code != 0 || errOut != "" {
			t.Fatalf("%v => code=%d err=%q", args, code, errOut)
		}
		for _, fragment := range []string{"顶层 data.updatedAtMs", "data.folders[].updatedAtMs"} {
			if !strings.Contains(out, fragment) {
				t.Fatalf("%v help missing %q: %q", args, fragment, out)
			}
		}
	}
	// 命令组帮助给出可直接复制的两行读-改-写示例。
	_, out, _ := runCLI([]string{"help", "fav"}, "")
	for _, fragment := range []string{"读-改-写示例", "hyp fav list -r notes --json", "hyp fav create-folder"} {
		if !strings.Contains(out, fragment) {
			t.Fatalf("fav group help missing example fragment %q: %q", fragment, out)
		}
	}
}

// TestExecListActionsHeaderNotesRepoFlag 验证 --list-actions 的输出头部提示
// 所有远端动作都必须携带 -r/--repo。
func TestExecListActionsHeaderNotesRepoFlag(t *testing.T) {
	code, out, errOut := runCLI([]string{"exec", "--list-actions"}, "")
	if code != 0 || errOut != "" {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
	header, _, _ := strings.Cut(out, "\n\n")
	if !strings.Contains(header, "-r/--repo") {
		t.Fatalf("--list-actions header must mention -r/--repo: %q", out)
	}
}
