package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"hyp-cli/internal/hypcore"
)

func runGuideGroup(ctx context.Context, args []string, ioStreams IO) int {
	pf, err := parseFlags(args, nil)
	if err != nil {
		return writeCLIError(ioStreams, "guide", "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printGuideHelp(ioStreams.Stdout)
		return ExitOK
	}
	if len(pf.position) > 1 {
		return writeCLIError(ioStreams, "guide", "", pf.flagBool("json"),
			hypcore.Errorf(hypcore.CodeInvalidArgument, "unexpected positional argument: %s", pf.position[1]))
	}
	timeoutMs := 0
	if pf.has("timeout-ms") {
		val, err := pf.intVal("timeout-ms")
		if err != nil {
			return writeCLIError(ioStreams, "guide", "", pf.flagBool("json"), err)
		}
		if val < 1 {
			return writeCLIError(ioStreams, "guide", "", pf.flagBool("json"),
				hypcore.Errorf(hypcore.CodeInvalidArgument, "flag --timeout-ms must be greater than zero"))
		}
		timeoutMs = val
	}

	input := hypcore.GuideInput{
		DataDir:   pf.str("data-dir"),
		TimeoutMs: timeoutMs,
	}

	// 无位置参数或 `list`：拉取并展示可用指南目录。
	if len(pf.position) == 0 || strings.EqualFold(pf.position[0], "list") {
		res, err := hypcore.FetchGuideList(ctx, input)
		if err != nil {
			return writeCLIError(ioStreams, "guide_list", "", pf.flagBool("json"), err)
		}
		markdown := renderGuideCatalog(res.Guides)
		if !pf.flagBool("json") {
			fmt.Fprint(ioStreams.Stdout, markdown)
			return ExitOK
		}
		meta := map[string]any{
			"action": "guide_list",
			"count":  len(res.Guides),
			"data": map[string]any{
				"guides": res.Guides,
				"total":  len(res.Guides),
			},
		}
		content := strings.TrimRight(markdown, "\n") + fmt.Sprintf("\n[hyp] action=guide_list count=%d", len(res.Guides))
		return writeCoreOutput(ioStreams, hypcore.ExecutionOutput{
			Status:   hypcore.StatusSuccess,
			Content:  content,
			Metadata: meta,
		}, true)
	}

	topic := strings.TrimSpace(pf.position[0])
	if strings.EqualFold(topic, "help") {
		printGuideHelp(ioStreams.Stdout)
		return ExitOK
	}

	doc, err := hypcore.FetchGuide(ctx, input, topic)
	if err != nil {
		return writeCLIError(ioStreams, "guide_get", "", pf.flagBool("json"), err)
	}
	if !pf.flagBool("json") {
		out := doc.Content
		if out != "" && !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		fmt.Fprint(ioStreams.Stdout, out)
		return ExitOK
	}
	meta := map[string]any{
		"action": "guide_get",
		"name":   doc.Name,
		"title":  doc.Title,
		"data":   doc,
	}
	content := strings.TrimRight(doc.Content, "\n") + fmt.Sprintf("\n[hyp] action=guide_get name=%s", doc.Name)
	return writeCoreOutput(ioStreams, hypcore.ExecutionOutput{
		Status:   hypcore.StatusSuccess,
		Content:  content,
		Metadata: meta,
	}, true)
}

func renderGuideCatalog(entries []hypcore.GuideEntry) string {
	var b strings.Builder
	b.WriteString("# HyperCortex 平台指南目录\n\n")
	if len(entries) == 0 {
		b.WriteString("当前 HyperCortex 应用未发布任何平台指南。\n")
		return b.String()
	}
	for _, entry := range entries {
		fmt.Fprintf(&b, "- **`%s`**（%s）：%s\n", entry.Name, entry.Title, entry.Summary)
		if strings.TrimSpace(entry.When) != "" {
			fmt.Fprintf(&b, "  - 建议时机：%s\n", entry.When)
		}
		fmt.Fprintf(&b, "  - 获取全文：`hyp guide %s`\n", entry.Name)
	}
	return b.String()
}

func printGuideHelp(w io.Writer) {
	fmt.Fprint(w, `hyp guide - 从当前运行的 HyperCortex 应用实时获取平台指南

用法:
  hyp guide                  列出应用内置的全部可用指南目录（名称、标题与简介）
  hyp guide list             同 hyp guide
  hyp guide <主题名>          输出指定指南的原始 Markdown 正文

选项:
  --data-dir <DIR>    临时覆盖便携数据目录（全局选项）
  --timeout-ms <N>    单次 HTTP 请求超时（毫秒，全局选项）
  --json              以结构化 JSON 输出目录或完整指南对象

说明:
  - 指南文档随 HyperCortex 应用同版本托管，CLI 不内嵌静态文案；升级应用即可看到最新指南。
  - 本命令属于平台级只读查询，只需配置 endpoint（hyp config set --endpoint ...），
    不需要传 -r/--repo，也不要求本地已注册仓库。

退出码:
  0  成功
  2  参数 / 用法错误
  3  便携配置未初始化或 endpoint 无效
  4  HyperCortex 服务连接失败或超时
  5  指定指南主题不存在（GUIDE_NOT_FOUND）

示例:
  hyp guide
  hyp guide overview
  hyp guide syntax
  hyp guide --json
`)
}
