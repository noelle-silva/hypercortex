package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"hyp-cli/internal/hypcore"
)

func runRefGroup(ctx context.Context, args []string, ioStreams IO) int {
	sub, rest, err := splitSubcommand(args)
	if err != nil {
		return writeCLIError(ioStreams, "ref", "", hasFlag(args, "--json", ""), err)
	}
	if sub == "" || strings.EqualFold(sub, "help") {
		printRefHelp(ioStreams.Stdout)
		return ExitOK
	}
	switch strings.ToLower(sub) {
	case "check":
		return runRefCheck(ctx, rest, ioStreams)
	case "pin":
		return runRefPin(ctx, rest, ioStreams)
	default:
		return runUnknownSubcommand(ioStreams, "ref", sub, rest)
	}
}

func runRefCheck(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "strict", kind: flagBool},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, "ref_check", "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printRefCheckHelp(ioStreams.Stdout)
		return ExitOK
	}
	if len(pf.position) == 0 {
		return writeCLIError(ioStreams, "ref_check", "", pf.flagBool("json"),
			hypcore.Errorf(hypcore.CodeMissingRequiredArgument, "需要指定要检查的目录或文件（例如 hyp ref check management/）"))
	}
	if len(pf.position) > 1 {
		return writeCLIError(ioStreams, "ref_check", "", pf.flagBool("json"),
			hypcore.Errorf(hypcore.CodeInvalidArgument, "unexpected positional argument: %s", pf.position[1]))
	}
	timeoutMs, err := parseOptionalTimeoutMs(pf)
	if err != nil {
		return writeCLIError(ioStreams, "ref_check", "", pf.flagBool("json"), err)
	}

	report, err := hypcore.CheckRefs(ctx, hypcore.RefCheckInput{
		Target:    pf.position[0],
		Strict:    pf.flagBool("strict"),
		DataDir:   pf.str("data-dir"),
		TimeoutMs: timeoutMs,
	})
	if err != nil {
		return writeCLIError(ioStreams, "ref_check", "", pf.flagBool("json"), err)
	}

	content := renderRefCheckReport(report)
	meta := map[string]any{
		"action":       "ref_check",
		"target":       report.Target,
		"strict":       report.Strict,
		"filesScanned": report.FilesScanned,
		"totalRefs":    report.TotalRefs,
		"okCount":      report.OKCount,
		"warningCount": report.WarningCount,
		"errorCount":   report.ErrorCount,
		"data":         report,
	}
	if desc := strings.TrimSpace(pf.str("description")); desc != "" {
		meta["description"] = desc
	}

	output := hypcore.ExecutionOutput{
		Status:   hypcore.StatusSuccess,
		Content:  content,
		Metadata: meta,
	}
	if report.Failed() {
		output.Status = hypcore.StatusFailed
		meta["code"] = hypcore.CodeRefCheckFailed
		output.Error = refCheckFailureSummary(report)
	}
	return writeCoreOutput(ioStreams, output, pf.flagBool("json"))
}

func runRefPin(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "note-id", kind: flagString},
		{name: "with-version", kind: flagBool},
		{name: "dry-run", kind: flagBool},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, "ref_pin", "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printRefPinHelp(ioStreams.Stdout)
		return ExitOK
	}
	if len(pf.position) == 0 {
		return writeCLIError(ioStreams, "ref_pin", pf.str("repo"), pf.flagBool("json"),
			hypcore.Errorf(hypcore.CodeMissingRequiredArgument, "需要指定要写入引用的文档路径（例如 hyp ref pin docs/guide.md -r notes --note-id <ID>）"))
	}
	if len(pf.position) > 1 {
		return writeCLIError(ioStreams, "ref_pin", pf.str("repo"), pf.flagBool("json"),
			hypcore.Errorf(hypcore.CodeInvalidArgument, "unexpected positional argument: %s", pf.position[1]))
	}
	timeoutMs, err := parseOptionalTimeoutMs(pf)
	if err != nil {
		return writeCLIError(ioStreams, "ref_pin", pf.str("repo"), pf.flagBool("json"), err)
	}

	result, err := hypcore.PinRef(ctx, hypcore.RefPinInput{
		FilePath:    pf.position[0],
		Repo:        pf.str("repo"),
		NoteID:      pf.str("note-id"),
		WithVersion: pf.flagBool("with-version"),
		DryRun:      pf.flagBool("dry-run"),
		DataDir:     pf.str("data-dir"),
		TimeoutMs:   timeoutMs,
	})
	if err != nil {
		return writeCLIError(ioStreams, "ref_pin", pf.str("repo"), pf.flagBool("json"), err)
	}

	content := renderRefPinResult(result)
	meta := map[string]any{
		"action":      "ref_pin",
		"repo":        result.Repo,
		"file":        result.File,
		"noteId":      result.NoteID,
		"mode":        result.Mode,
		"changed":     result.Changed,
		"dryRun":      result.DryRun,
		"withVersion": result.WithVersion,
		"data":        result,
	}
	if result.UpdatedAtMs > 0 {
		meta["updatedAtMs"] = result.UpdatedAtMs
	}
	if desc := strings.TrimSpace(pf.str("description")); desc != "" {
		meta["description"] = desc
	}

	return writeCoreOutput(ioStreams, hypcore.ExecutionOutput{
		Status:   hypcore.StatusSuccess,
		Content:  content,
		Metadata: meta,
	}, pf.flagBool("json"))
}

func parseOptionalTimeoutMs(pf *parsedFlags) (int, error) {
	if !pf.has("timeout-ms") {
		return 0, nil
	}
	val, err := pf.intVal("timeout-ms")
	if err != nil {
		return 0, err
	}
	if val < 1 {
		return 0, hypcore.Errorf(hypcore.CodeInvalidArgument, "flag --timeout-ms must be greater than zero")
	}
	return val, nil
}

func refCheckFailureSummary(report hypcore.RefCheckReport) string {
	if report.ErrorCount > 0 && report.WarningCount > 0 {
		return fmt.Sprintf("引用检查失败：发现 %d 条错误、%d 条告警", report.ErrorCount, report.WarningCount)
	}
	if report.ErrorCount > 0 {
		return fmt.Sprintf("引用检查失败：发现 %d 条错误", report.ErrorCount)
	}
	return fmt.Sprintf("引用检查失败（--strict）：发现 %d 条版本过期告警", report.WarningCount)
}

func renderRefCheckReport(report hypcore.RefCheckReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## 外部文档引用检查：%s\n\n", report.Target)
	fmt.Fprintf(&b, "- 扫描文档：%d 个 ｜ 引用总数：%d 条（有效 %d · 告警 %d · 错误 %d）\n",
		report.FilesScanned, report.TotalRefs, report.OKCount, report.WarningCount, report.ErrorCount)

	if report.TotalRefs == 0 {
		b.WriteString("\n未发现任何 hyp-ref 注释。\n")
	} else if report.ErrorCount == 0 && report.WarningCount == 0 {
		fmt.Fprintf(&b, "\n全部 %d 条引用均有效。\n", report.OKCount)
	}

	if report.ErrorCount > 0 {
		fmt.Fprintf(&b, "\n### 错误（%d）\n", report.ErrorCount)
		for _, item := range report.Items {
			if item.Severity != hypcore.RefSeverityError {
				continue
			}
			fmt.Fprintf(&b, "- %s:%d [%s] %s\n", item.File, item.Line, item.Kind, item.Message)
		}
	}
	if report.WarningCount > 0 {
		fmt.Fprintf(&b, "\n### 告警（%d）\n", report.WarningCount)
		for _, item := range report.Items {
			if item.Severity != hypcore.RefSeverityWarning {
				continue
			}
			fmt.Fprintf(&b, "- %s:%d [%s] %s\n", item.File, item.Line, item.Kind, item.Message)
			if item.Kind == hypcore.RefKindOutdated && item.Repo != "" && item.NoteID != "" {
				fmt.Fprintf(&b, "  更新命令：hyp ref pin %s -r %s --note-id %s --with-version\n", item.File, item.Repo, item.NoteID)
			}
		}
	}

	statusLine := fmt.Sprintf("[hyp] action=ref_check files=%d refs=%d ok=%d warnings=%d errors=%d",
		report.FilesScanned, report.TotalRefs, report.OKCount, report.WarningCount, report.ErrorCount)
	if report.Strict {
		statusLine += " strict=true"
	}
	b.WriteString(statusLine)
	return b.String()
}

func renderRefPinResult(result hypcore.RefPinResult) string {
	var b strings.Builder
	actionLabel := ""
	switch result.Mode {
	case "append":
		if result.DryRun {
			actionLabel = "预演（dry-run）：将在文档末尾追加引用"
		} else {
			actionLabel = "已在文档末尾追加引用"
		}
	case "update":
		if result.DryRun {
			actionLabel = "预演（dry-run）：将原地更新已有引用"
		} else {
			actionLabel = "已原地更新文档中的引用"
		}
	default:
		if result.DryRun {
			actionLabel = "预演（dry-run）：文档中已有完全一致的引用，无需修改"
		} else {
			actionLabel = "文档中已有完全一致的引用，无需修改"
		}
	}

	fmt.Fprintf(&b, "%s：%s\n", actionLabel, result.File)
	if strings.TrimSpace(result.Title) != "" {
		fmt.Fprintf(&b, "- 目标笔记：《%s》（%s / %s）\n", result.Title, result.Repo, result.NoteID)
	} else {
		fmt.Fprintf(&b, "- 目标笔记：%s / %s\n", result.Repo, result.NoteID)
	}
	fmt.Fprintf(&b, "- 注释：%s\n", result.Comment)
	fmt.Fprintf(&b, "[hyp] action=ref_pin repo=%s noteId=%s mode=%s changed=%t dryRun=%t",
		result.Repo, result.NoteID, result.Mode, result.Changed, result.DryRun)
	return b.String()
}

func printRefHelp(w io.Writer) {
	fmt.Fprint(w, `hyp ref - 外部 Markdown 文档引用检查与锚定

用法:
  hyp ref check <目录或文件> [--strict] [--json]
  hyp ref pin <文档> -r <仓库id> --note-id <ID> [--with-version] [--dry-run] [--json]

引用格式（HTML 注释，Markdown 渲染隐身）:
  <!-- hyp-ref: <仓库id> @ <noteId> -->
  <!-- hyp-ref: <仓库id> @ <noteId> @ <updatedAtMs> -->

说明:
  - 围栏代码块与行内反引号中的示例会自动跳过。
  - 第三段 updatedAtMs 可选：不写只校验笔记是否存在，写了同时校验内容是否有更新。

子命令帮助:
  hyp ref check --help   扫描并核对文档中的全部 hyp-ref 引用（纯只读）
  hyp ref pin --help     校验笔记存在后，向文档追加或原地更新 hyp-ref 注释
`)
}

func printRefCheckHelp(w io.Writer) {
	fmt.Fprint(w, `hyp ref check - 扫描本地 Markdown 文档并核对 hyp-ref 引用（纯只读）

用法:
  hyp ref check <目录或文件> [--strict] [--timeout-ms <N>] [--data-dir <DIR>] [--json]

参数与选项:
  <目录或文件>       必填，待扫描的单个文档或目录（递归扫描全部 .md，自动跳过
                     .git / node_modules / target / dist）
  --strict           将版本过期告警（Warning）也视为失败（退出码 1）
  --timeout-ms <N>   单次 HTTP 请求超时（毫秒，全局选项）
  --data-dir <DIR>   临时覆盖便携数据目录（全局选项）
  --json             输出结构化 JSON（data 含 filesScanned / totalRefs / okCount /
                     warningCount / errorCount / items）

说明:
  每条注释自带仓库 id，因此本命令不需要传全局 -r/--repo。
  同仓库多条引用会复用单次索引查询，缺失笔记会自动对照回收站区分「不存在」与「已进回收站」。

退出码:
  0  全部有效（或仅有 Warning 且未开 --strict）
  1  存在 Error（注释格式错 / 仓库未注册 / 笔记不存在或已进回收站），或 --strict 下存在 Warning
  2  参数 / 用法错误
  3  本地便携配置未初始化或无效
  4  HyperCortex 外部访问服务连接失败或超时
  5  目标目录或文件不存在

示例:
  hyp ref check management/
  hyp ref check management/README.md --strict
  hyp ref check . --json
`)
}

func printRefPinHelp(w io.Writer) {
	fmt.Fprint(w, `hyp ref pin - 确认笔记存在后，向文档追加或原地更新 hyp-ref 注释

用法:
  hyp ref pin <文档> -r <仓库id> --note-id <ID> [--with-version] [--dry-run] [--json]

参数与选项:
  <文档>             必填，目标本地 Markdown 文档路径（文件必须已存在）
  -r, --repo <ID>    必填（全局选项），目标仓库 id
  --note-id <ID>     必填，目标笔记 noteId
  --with-version     附带当前笔记 updatedAtMs 版本号（第三段锚点）
  --dry-run          只校验与预览将写入的注释，不修改磁盘文件
  --timeout-ms <N>   单次 HTTP 请求超时（毫秒，全局选项）
  --data-dir <DIR>   临时覆盖便携数据目录（全局选项）
  --json             输出结构化 JSON（data 含 file / repo / noteId / title /
                     updatedAtMs / mode / changed / dryRun / comment）

说明:
  - 若文档中已存在同仓库、同 noteId 的 hyp-ref 注释（代码块与行内代码外），原地更新；
  - 否则追加到文档末尾；已有完全一致注释时不做修改（mode=unchanged）。
  - 笔记不存在或已进回收站时拒绝写入并返回退出码 5。

示例:
  hyp ref pin management/README.md -r 开发规范仓库 --note-id 20261205204103396
  hyp ref pin management/README.md -r 开发规范仓库 --note-id 20261205204103396 --with-version
  hyp ref pin docs/design.md -r notes --note-id 20261205204103396 --with-version --dry-run
`)
}
