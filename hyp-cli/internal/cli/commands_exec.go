package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"hyp-cli/internal/hypcore"
)

// runExecCommand 提供按原始动作名直接以 JSON 入参调用全部 26 项能力的直通入口，
// 方便 AI Agent 或脚本按既有 schema 无缝调用。
func runExecCommand(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "input", kind: flagString},
		{name: "input-file", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, "exec", "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") || (len(pf.position) == 0 && !pf.has("input") && !pf.has("input-file")) {
		printExecHelp(ioStreams.Stdout)
		return 0
	}
	if pf.has("input") && pf.has("input-file") {
		return writeCLIError(ioStreams, "exec", pf.str("repo"), pf.flagBool("json"), fmt.Errorf("cannot specify both --input and --input-file"))
	}
	if len(pf.position) > 1 {
		return writeCLIError(ioStreams, "exec", pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[1]))
	}

	arguments := map[string]any{}
	if pf.has("input") || pf.has("input-file") {
		raw := pf.str("input")
		if pf.has("input-file") {
			raw, err = readTextFromFileOrStdin(pf.str("input-file"), ioStreams.Stdin)
			if err != nil {
				return writeCLIError(ioStreams, "exec", pf.str("repo"), pf.flagBool("json"), err)
			}
		}
		if strings.TrimSpace(raw) != "" {
			decoded, err := decodeJSONObject(raw, "--input")
			if err != nil {
				return writeCLIError(ioStreams, "exec", pf.str("repo"), pf.flagBool("json"), err)
			}
			arguments = decoded
		}
	}

	action := ""
	if len(pf.position) == 1 {
		action = strings.TrimSpace(pf.position[0])
	}
	if action == "" {
		if fromJSON, ok := arguments["action"].(string); ok {
			action = strings.TrimSpace(fromJSON)
		}
	}
	if action == "" {
		return writeCLIError(ioStreams, "exec", pf.str("repo"), pf.flagBool("json"), fmt.Errorf("action name is required (pass as positional argument or in JSON payload)"))
	}
	return executeAction(ctx, ioStreams, action, pf, arguments)
}

func printExecHelp(w io.Writer) {
	fmt.Fprintf(w, `hyp exec - 按原始动作名以 JSON 入参直通调用全部 26 项能力

用法:
  hyp exec <action> [--input '{"key":"val"}'] [--input-file PATH|-]
  hyp exec --input '{"action":"search_notes","query":"关键词"}'

支持的动作（共 %d 项）:
  %s
`, len(hypcore.AllActions()), strings.Join(hypcore.AllActions(), ", "))
}
