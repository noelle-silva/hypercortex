package cli

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hyp-cli/internal/hypcore"
)

// decodeJSONOutput 解析 --json 输出为通用映射，便于断言协议字段。
func decodeJSONOutput(t *testing.T, raw string) map[string]any {
	t.Helper()
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatalf("decode json output: %v (raw=%q)", err, raw)
	}
	return parsed
}

// TestJSONModeStripsEnvelopeAndPromotesMetadataData 验证真结构化 --json 输出：
// content 不含 [hyp] 尾巴、状态行移入 metadata.statusLine、metadata.data 提升为顶层 data。
func TestJSONModeStripsEnvelopeAndPromotesMetadataData(t *testing.T) {
	payload := map[string]any{
		"data":   map[string]any{"noteId": "n1", "version": 2000},
		"action": "read_note",
		"repo":   "notes",
	}
	output := hypcore.ExecutionOutput{
		Status:   hypcore.StatusSuccess,
		Content:  "## 笔记：标题\n\n正文内容\n[hyp] action=read_note repo=notes",
		Metadata: payload,
	}
	var stdout, stderr strings.Builder
	code := writeCoreOutput(IO{Stdout: &stdout, Stderr: &stderr}, output, true)
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("code = %d, stderr = %q", code, stderr.String())
	}
	parsed := decodeJSONOutput(t, stdout.String())
	content, _ := parsed["content"].(string)
	if strings.Contains(content, "[hyp]") || strings.Contains(content, "action=read_note") {
		t.Fatalf("content must not contain status tail: %q", content)
	}
	if content != "## 笔记：标题\n\n正文内容" {
		t.Fatalf("content = %q", content)
	}
	meta, _ := parsed["metadata"].(map[string]any)
	if meta["statusLine"] != "[hyp] action=read_note repo=notes" {
		t.Fatalf("metadata.statusLine = %#v", meta["statusLine"])
	}
	if _, exists := meta["data"]; exists {
		t.Fatalf("metadata.data must be promoted and removed: %#v", meta)
	}
	data, _ := parsed["data"].(map[string]any)
	if data["noteId"] != "n1" {
		t.Fatalf("data = %#v", parsed["data"])
	}
}

// TestJSONModeFailureStripsEnvelopeAndKeepsNestedData 验证失败结果：
// content 同样不含 [hyp] 尾巴，顶层 data 保留，递归 data 不会重复出现在 metadata 中。
func TestJSONModeFailureStripsEnvelopeAndKeepsNestedData(t *testing.T) {
	output := hypcore.ExecutionOutput{
		Status:  hypcore.StatusFailed,
		Content: "笔记不存在：Notes/ghost\n[hyp] action=read_note repo=notes dir=Notes/ghost code=NOTE_NOT_FOUND",
		Error:   "笔记不存在：Notes/ghost",
		Metadata: map[string]any{
			"action": "read_note",
			"repo":   "notes",
			"code":   hypcore.CodeNoteNotFound,
			"data":   map[string]any{"dir": "Notes/ghost"},
		},
	}
	var stdout, stderr strings.Builder
	code := writeCoreOutput(IO{Stdout: &stdout, Stderr: &stderr}, output, true)
	if code != ExitNotFound {
		t.Fatalf("exit code = %d, want %d", code, ExitNotFound)
	}
	parsed := decodeJSONOutput(t, stdout.String())
	content, _ := parsed["content"].(string)
	if strings.Contains(content, "[hyp]") || content != "笔记不存在：Notes/ghost" {
		t.Fatalf("content = %q", content)
	}
	meta, _ := parsed["metadata"].(map[string]any)
	if meta["code"] != hypcore.CodeNoteNotFound {
		t.Fatalf("metadata.code = %#v", meta["code"])
	}
	if meta["statusLine"] != "[hyp] action=read_note repo=notes dir=Notes/ghost code=NOTE_NOT_FOUND" {
		t.Fatalf("metadata.statusLine = %#v", meta["statusLine"])
	}
	if _, exists := meta["data"]; exists {
		t.Fatalf("metadata.data must not be serialized twice: %#v", meta)
	}
	data, _ := parsed["data"].(map[string]any)
	if data["dir"] != "Notes/ghost" {
		t.Fatalf("data = %#v", parsed["data"])
	}
}

// TestJSONModeFailureAlwaysCarriesCode 验证底层失败缺少显式 code 时按文案兜底归类，
// 并在信息条中补上 code=...，绝不让失败响应出现空 code。
func TestJSONModeFailureAlwaysCarriesCode(t *testing.T) {
	output := hypcore.ExecutionOutput{
		Status:  hypcore.StatusFailed,
		Content: "open hyp session: 未找到配置文件（x）：请先运行 hyp config set\n[hyp] action=list_assets",
		Error:   "open hyp session: 未找到配置文件（x）：请先运行 hyp config set",
	}
	var stdout, stderr strings.Builder
	code := writeCoreOutput(IO{Stdout: &stdout, Stderr: &stderr}, output, true)
	if code != ExitConfig {
		t.Fatalf("exit code = %d, want %d", code, ExitConfig)
	}
	parsed := decodeJSONOutput(t, stdout.String())
	meta, _ := parsed["metadata"].(map[string]any)
	if meta["code"] != hypcore.CodeConfigInvalid {
		t.Fatalf("metadata.code = %#v", meta["code"])
	}
	statusLine, _ := meta["statusLine"].(string)
	if !strings.Contains(statusLine, "code=CONFIG_INVALID") {
		t.Fatalf("statusLine missing code: %q", statusLine)
	}
}

// TestTextModeKeepsEnvelope 验证人类可读模式保持原样：正文末尾继续带 [hyp] 信息条。
func TestTextModeKeepsEnvelope(t *testing.T) {
	output := hypcore.ExecutionOutput{
		Status:   hypcore.StatusSuccess,
		Content:  "## 结果\n\n正文\n[hyp] action=read_note repo=notes",
		Metadata: map[string]any{"action": "read_note", "code": ""},
	}
	var stdout, stderr strings.Builder
	code := writeCoreOutput(IO{Stdout: &stdout, Stderr: &stderr}, output, false)
	if code != 0 {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(stdout.String(), "[hyp] action=read_note repo=notes") {
		t.Fatalf("text mode must keep status line: %q", stdout.String())
	}
}

// 分层退出码映射必须与任务书的分层表逐项一致。
func TestExitCodeForErrorLayering(t *testing.T) {
	cases := map[string]int{
		"":                                        ExitGeneral,
		hypcore.CodeInternalError:                 ExitGeneral,
		hypcore.CodeExecutionFailed:               ExitGeneral,
		hypcore.CodeInvalidArgument:               ExitUsage,
		hypcore.CodeUnknownFlag:                   ExitUsage,
		hypcore.CodeUnknownCommand:                ExitUsage,
		hypcore.CodeMissingRequiredArgument:       ExitUsage,
		hypcore.CodeInvalidJSON:                   ExitUsage,
		hypcore.CodeConfirmationRequired:          ExitUsage,
		hypcore.CodeOutputBudgetTooSmall:          ExitUsage,
		hypcore.CodeUnknownFaceKind:               ExitUsage,
		hypcore.CodeUnknownFaceSetting:            ExitUsage,
		hypcore.CodeInvalidFaceSetting:            ExitUsage,
		hypcore.CodeDuplicateFaceKind:             ExitUsage,
		hypcore.CodeConfigNotFound:                ExitConfig,
		hypcore.CodeConfigInvalid:                 ExitConfig,
		hypcore.CodeConfigIncomplete:              ExitConfig,
		hypcore.CodeRepoRequired:                  ExitConfig,
		hypcore.CodeRepoNotRegistered:             ExitConfig,
		hypcore.CodeTimeout:                       ExitNetwork,
		hypcore.CodeConnectionFailed:              ExitNetwork,
		hypcore.CodeDNSFailed:                     ExitNetwork,
		hypcore.CodeNetworkError:                  ExitNetwork,
		hypcore.CodeInvalidResponse:               ExitNetwork,
		hypcore.CodeNoteNotFound:                  ExitNotFound,
		hypcore.CodeFaceNotFound:                  ExitNotFound,
		hypcore.CodeVersionNotFound:               ExitNotFound,
		hypcore.CodeFolderNotFound:                ExitNotFound,
		hypcore.CodeAssetNotFound:                 ExitNotFound,
		hypcore.CodeFileNotFound:                  ExitNotFound,
		hypcore.CodeVersionConflict:               ExitConflict,
		hypcore.CodeDuplicateFavorite:             ExitConflict,
		"UNRECOGNIZED_BACKEND_CODE":               ExitGeneral,
		strings.ToLower(hypcore.CodeNoteNotFound): ExitNotFound,
	}
	for code, want := range cases {
		if got := ExitCodeForError(code); got != want {
			t.Fatalf("ExitCodeForError(%q) = %d, want %d", code, got, want)
		}
	}
}

// TestUnknownFlagSuggestsClosestName 验证未知标志给出 did you mean 提示与 UNKNOWN_FLAG 码。
func TestUnknownFlagSuggestsClosestName(t *testing.T) {
	// 顶层拼写错误指向 --version。
	code, _, stderr := runCLI([]string{"--verison"}, "")
	if code != ExitUsage || !strings.Contains(stderr, "did you mean: --version") || !strings.Contains(stderr, "code=UNKNOWN_FLAG") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}

	// 子命令内拼写错误指向本命令真实存在的标志。
	code, _, stderr = runCLI([]string{"version", "read", "--vid", "x"}, "")
	if code != ExitUsage || !strings.Contains(stderr, "did you mean: --version-id") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}

	_, err := parseFlags([]string{"--vid", "x"}, []flagSpec{{name: "version-id", kind: flagString}})
	if err == nil || hypcore.ErrorCode(err) != hypcore.CodeUnknownFlag || !strings.Contains(err.Error(), "did you mean: --version-id") {
		t.Fatalf("err = %v", err)
	}

	// 距离超过阈值时不硬凑候选。
	_, err = parseFlags([]string{"--completely-different", "x"}, []flagSpec{{name: "dir", kind: flagString}})
	if err == nil || strings.Contains(err.Error(), "did you mean") {
		t.Fatalf("message = %q", err)
	}
}

// TestInvalidJSONFlagReportsInvalidJSON 验证非法 JSON 带 INVALID_JSON 码与引号排查建议。
func TestInvalidJSONFlagReportsInvalidJSON(t *testing.T) {
	_, err := decodeJSONObject(`{action: "list_trash"}`, "--input")
	if err == nil {
		t.Fatal("expected invalid json error")
	}
	if hypcore.ErrorCode(err) != hypcore.CodeInvalidJSON {
		t.Fatalf("code = %q", hypcore.ErrorCode(err))
	}
	for _, fragment := range []string{"不是合法 JSON", "双引号", "单引号"} {
		if !strings.Contains(err.Error(), fragment) {
			t.Fatalf("message %q missing %q", err.Error(), fragment)
		}
	}
}

// TestHelpRoutesToSubcommandHelp 验证 `hyp help <组> <子命令>` 与 `<组> <子命令> --help` 等价。
func TestHelpRoutesToSubcommandHelp(t *testing.T) {
	for _, pair := range [][]string{
		{"help", "note", "read"},
		{"note", "read", "--help"},
		{"help", "asset", "upload"},
		{"asset", "upload", "--help"},
		{"help", "exec", "read_note"},
		{"exec", "read_note", "--help"},
	} {
		code, stdout, stderr := runCLI(pair, "")
		if code != 0 || stderr != "" || strings.TrimSpace(stdout) == "" {
			t.Fatalf("args=%v => code=%d stdout=%q stderr=%q", pair, code, stdout, stderr)
		}
	}

	_, routedHelp, _ := runCLI([]string{"help", "note", "read"}, "")
	_, directHelp, _ := runCLI([]string{"note", "read", "--help"}, "")
	if routedHelp != directHelp {
		t.Fatalf("help note read should equal note read --help:\n%s\n---\n%s", routedHelp, directHelp)
	}
	if !strings.Contains(routedHelp, "hyp note") {
		t.Fatalf("help note read should render note help: %q", routedHelp)
	}
	_, actionHelp, _ := runCLI([]string{"help", "exec", "read_note"}, "")
	for _, fragment := range []string{"hyp exec read_note", "专属参数", "JSON 调用示例", "dir"} {
		if !strings.Contains(actionHelp, fragment) {
			t.Fatalf("exec action help missing %q: %q", fragment, actionHelp)
		}
	}
}

// TestRootHelpListsExitCodesAndTwoLevelHelp 验证根帮助列出分层退出码表与二级帮助用法。
func TestRootHelpListsExitCodesAndTwoLevelHelp(t *testing.T) {
	code, stdout, _ := runCLI([]string{"--help"}, "")
	if code != 0 {
		t.Fatalf("code = %d", code)
	}
	for _, fragment := range []string{"退出码", "0  成功", "2  参数", "3  配置", "4  网络", "5  资源不存在", "6  并发", "hyp help <命令组> <子命令>"} {
		if !strings.Contains(stdout, fragment) {
			t.Fatalf("root help missing %q: %q", fragment, stdout)
		}
	}
}

// TestExecListActionsJSON 验证 `hyp exec --list-actions --json` 输出全部动作的结构化清单。
func TestExecListActionsJSON(t *testing.T) {
	code, stdout, stderr := runCLI([]string{"exec", "--list-actions", "--json"}, "")
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
	parsed := decodeJSONOutput(t, stdout)
	content, _ := parsed["content"].(string)
	if strings.Contains(content, "[hyp]") {
		t.Fatalf("content must not contain status tail: %q", content)
	}
	data, _ := parsed["data"].([]any)
	if len(data) != len(hypcore.AllActions()) {
		t.Fatalf("action count = %d, want %d", len(data), len(hypcore.AllActions()))
	}
	names := map[string]bool{}
	for _, item := range data {
		entry, _ := item.(map[string]any)
		name, _ := entry["name"].(string)
		names[name] = true
		if category, _ := entry["category"].(string); category == "" {
			t.Fatalf("action %v missing category: %#v", entry["name"], entry)
		}
		if description, _ := entry["description"].(string); description == "" {
			t.Fatalf("action %v missing description: %#v", entry["name"], entry)
		}
		if _, ok := entry["requiredArguments"].([]any); !ok {
			t.Fatalf("action %v missing requiredArguments: %#v", entry["name"], entry)
		}
		if _, ok := entry["optionalArguments"].([]any); !ok {
			t.Fatalf("action %v missing optionalArguments: %#v", entry["name"], entry)
		}
		if _, ok := entry["commonArguments"].([]any); !ok {
			t.Fatalf("action %v missing commonArguments: %#v", entry["name"], entry)
		}
		parameters, ok := entry["parameters"].([]any)
		if !ok {
			t.Fatalf("action %v missing parameters: %#v", entry["name"], entry)
		}
		for _, raw := range parameters {
			parameter, _ := raw.(map[string]any)
			if parameterName, _ := parameter["name"].(string); parameterName == "" {
				t.Fatalf("action %v parameter missing name: %#v", entry["name"], parameter)
			}
			if parameterType, _ := parameter["type"].(string); parameterType == "" {
				t.Fatalf("action %v parameter missing type: %#v", entry["name"], parameter)
			}
			if _, ok := parameter["required"].(bool); !ok {
				t.Fatalf("action %v parameter missing required flag: %#v", entry["name"], parameter)
			}
		}
		if usage, _ := entry["usage"].(string); !strings.Contains(usage, name) {
			t.Fatalf("action %v usage = %q", entry["name"], usage)
		}
		if example, _ := entry["example"].(string); !strings.Contains(example, name) {
			t.Fatalf("action %v example = %q", entry["name"], example)
		}
	}
	for _, action := range hypcore.AllActions() {
		if !names[action] {
			t.Fatalf("action %q missing from --list-actions", action)
		}
	}
	// 参数清单必须来自引擎事实源：write_note 的必填参数包含 faces 且带类型枚举说明。
	for _, item := range data {
		entry, _ := item.(map[string]any)
		if entry["name"] != hypcore.ActionWriteNote {
			continue
		}
		required, _ := entry["requiredArguments"].([]any)
		if !containsString(toStrings(required), "faces") {
			t.Fatalf("write_note requiredArguments missing faces: %#v", required)
		}
		parameters, _ := entry["parameters"].([]any)
		found := false
		for _, raw := range parameters {
			parameter, _ := raw.(map[string]any)
			if parameter["name"] != "faces" {
				continue
			}
			found = true
			if parameter["required"] != true {
				t.Fatalf("write_note faces should be required: %#v", parameter)
			}
			if text, _ := parameter["type"].(string); !strings.Contains(text, "object[]") {
				t.Fatalf("write_note faces type = %q", text)
			}
		}
		if !found {
			t.Fatalf("write_note parameters missing faces: %#v", parameters)
		}
	}
}

// toStrings 把 JSON 字符串数组转成 []string，便于断言。
func toStrings(values []any) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if text, ok := value.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

// TestExecListActionsText 验证文本模式的 --list-actions 按分类渲染动作清单。
func TestExecListActionsText(t *testing.T) {
	code, stdout, stderr := runCLI([]string{"exec", "--list-actions"}, "")
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
	countLine := fmt.Sprintf("hyp exec 支持的动作（共 %d 项）", len(hypcore.AllActions()))
	for _, fragment := range []string{countLine, "## note", "read_note", "create_note", "## asset", "upload_assets", "hyp exec <action> --help"} {
		if !strings.Contains(stdout, fragment) {
			t.Fatalf("--list-actions missing %q: %q", fragment, stdout)
		}
	}
}

// TestExecActionHelpRendersSchemaAndExample 验证单动作帮助的参数说明与 JSON 调用示例。
func TestExecActionHelpRendersSchemaAndExample(t *testing.T) {
	code, stdout, stderr := runCLI([]string{"exec", "write_note", "--help"}, "")
	if code != 0 || stderr != "" {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
	for _, fragment := range []string{
		"hyp exec write_note", "dir", "必填", "faces", "公共参数", "-r/--repo",
		`"action": "write_note"`, `"title": "<title>"`,
	} {
		if !strings.Contains(stdout, fragment) {
			t.Fatalf("action help missing %q: %q", fragment, stdout)
		}
	}

	// --help <action> 与 <action> --help 等价。
	code, alternate, _ := runCLI([]string{"exec", "--help", "write_note"}, "")
	if code != 0 || alternate != stdout {
		t.Fatalf("--help <action> should equal <action> --help: code=%d", code)
	}
}

// TestExecUnknownActionSuggestsClosest 验证未知动作给出编辑距离候选与 INVALID_ARGUMENT 码。
func TestExecUnknownActionSuggestsClosest(t *testing.T) {
	code, _, stderr := runCLI([]string{"exec", "read_note2", "--input", "{}"}, "")
	if code != ExitUsage {
		t.Fatalf("code = %d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "did you mean: read_note") {
		t.Fatalf("stderr = %q", stderr)
	}
	if !strings.Contains(stderr, "code=INVALID_ARGUMENT") {
		t.Fatalf("stderr missing code: %q", stderr)
	}
}

// TestExecInvalidJSONPayloadReportsHint 验证非法 JSON 输入带 INVALID_JSON 码与引号排查建议。
func TestExecInvalidJSONPayloadReportsHint(t *testing.T) {
	code, _, stderr := runCLI([]string{"exec", "list_trash", "--input", `{action: "list_trash"}`}, "")
	if code != ExitUsage {
		t.Fatalf("code = %d, want %d", code, ExitUsage)
	}
	for _, fragment := range []string{"code=INVALID_JSON", "不是合法 JSON", "双引号"} {
		if !strings.Contains(stderr, fragment) {
			t.Fatalf("stderr %q missing %q", stderr, fragment)
		}
	}
}

// TestUnknownCommandExitCode 验证未知命令走 UnknownCommand（退出码 2）。
func TestUnknownCommandExitCode(t *testing.T) {
	code, _, stderr := runCLI([]string{"bogus-group"}, "")
	if code != ExitUsage || !strings.Contains(stderr, "code=UNKNOWN_COMMAND") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

// TestCLITimeoutDistinguishedFromConnectionFailure 验证 CLI 层端到端区分超时与连接被拒：
// 超时给 TIMEOUT + timeoutMs 且退出码 4；连接被拒给 CONNECTION_FAILED 并提示服务未运行。
func TestCLITimeoutDistinguishedFromConnectionFailure(t *testing.T) {
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	t.Cleanup(func() {
		close(release)
		slow.Close()
	})
	dataDir := setupPortableData(t, slow.URL)

	code, stdout, stderr := runCLI([]string{"trash", "list", "--data-dir", dataDir, "-r", "notes", "--timeout-ms", "1", "--json"}, "")
	if code != ExitNetwork || stderr != "" {
		t.Fatalf("timeout => code=%d stderr=%q", code, stderr)
	}
	parsed := decodeJSONOutput(t, stdout)
	meta, _ := parsed["metadata"].(map[string]any)
	if meta["code"] != hypcore.CodeTimeout {
		t.Fatalf("metadata.code = %#v", meta["code"])
	}
	content, _ := parsed["content"].(string)
	if strings.Contains(content, "[hyp]") {
		t.Fatalf("content must not contain status tail: %q", content)
	}
	for _, fragment := range []string{"请求超时", "timeoutMs=1", "--timeout-ms"} {
		if !strings.Contains(content, fragment) {
			t.Fatalf("timeout content %q missing %q", content, fragment)
		}
	}
	if strings.Contains(content, "正在运行") {
		t.Fatalf("timeout content must not blame a stopped service: %q", content)
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	refusedDir := setupPortableData(t, "http://"+listener.Addr().String())
	listener.Close()

	code, stdout, stderr = runCLI([]string{"trash", "list", "--data-dir", refusedDir, "-r", "notes", "--json"}, "")
	if code != ExitNetwork || stderr != "" {
		t.Fatalf("refused => code=%d stderr=%q", code, stderr)
	}
	parsed = decodeJSONOutput(t, stdout)
	meta, _ = parsed["metadata"].(map[string]any)
	if meta["code"] != hypcore.CodeConnectionFailed {
		t.Fatalf("metadata.code = %#v", meta["code"])
	}
	content, _ = parsed["content"].(string)
	for _, fragment := range []string{"无法连接 HyperCortex 外部访问服务", "正在运行", "开放端口"} {
		if !strings.Contains(content, fragment) {
			t.Fatalf("refused content %q missing %q", content, fragment)
		}
	}
	if strings.Contains(content, "请求超时") {
		t.Fatalf("refused content must not look like a timeout: %q", content)
	}
}
