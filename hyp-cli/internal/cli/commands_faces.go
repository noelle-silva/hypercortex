package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"hyp-cli/internal/hypcore"
)

func runFaceGroup(ctx context.Context, args []string, ioStreams IO) int {
	sub, rest, err := splitSubcommand(args)
	if err != nil {
		return writeCLIError(ioStreams, "face", "", hasFlag(args, "--json", ""), err)
	}
	if sub == "" || strings.EqualFold(sub, "help") {
		printFaceHelp(ioStreams.Stdout)
		return 0
	}
	switch strings.ToLower(sub) {
	case "kinds":
		pf, err := parseFlags(rest, nil)
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionListFaceKinds, "", hasFlag(rest, "--json", ""), err)
		}
		if pf.flagBool("help") {
			printFaceHelp(ioStreams.Stdout)
			return 0
		}
		if len(pf.position) > 0 {
			return writeCLIError(ioStreams, hypcore.ActionListFaceKinds, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
		}
		return executeAction(ctx, ioStreams, hypcore.ActionListFaceKinds, pf, map[string]any{})
	case "order":
		return runFaceOrder(ctx, rest, ioStreams)
	case "settings":
		return runFaceSettings(ctx, rest, ioStreams)
	case "delete":
		return runFaceDelete(ctx, rest, ioStreams)
	default:
		return writeCLIError(ioStreams, "face", "", hasFlag(rest, "--json", ""), fmt.Errorf("unknown face subcommand %q", sub))
	}
}

func runFaceOrder(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
		{name: "face-order", kind: flagRepeatable},
		{name: "expected-version", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionSaveFaceOrder, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printFaceHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionSaveFaceOrder, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
	}
	if pf.has("face-order") {
		arguments["faceOrder"] = splitRepeatableList(pf.list("face-order"))
	}
	if pf.has("expected-version") {
		v, err := pf.floatVal("expected-version")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSaveFaceOrder, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["expectedVersion"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionSaveFaceOrder, pf, arguments)
}

func runFaceSettings(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
		{name: "face-id", kind: flagString},
		{name: "settings", kind: flagString},
		{name: "settings-file", kind: flagString},
		{name: "expected-version", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionSaveFaceSettings, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printFaceHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionSaveFaceSettings, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	if pf.has("settings") && pf.has("settings-file") {
		return writeCLIError(ioStreams, hypcore.ActionSaveFaceSettings, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("cannot specify both --settings and --settings-file"))
	}
	arguments := map[string]any{}
	if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
	}
	if pf.has("face-id") {
		arguments["faceId"] = pf.str("face-id")
	}
	if pf.has("settings") || pf.has("settings-file") {
		raw := pf.str("settings")
		if pf.has("settings-file") {
			raw, err = readTextFromFileOrStdin(pf.str("settings-file"), ioStreams.Stdin)
			if err != nil {
				return writeCLIError(ioStreams, hypcore.ActionSaveFaceSettings, pf.str("repo"), pf.flagBool("json"), err)
			}
		}
		settingsObj, err := decodeJSONObject(raw, "--settings")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSaveFaceSettings, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["settings"] = settingsObj
	}
	if pf.has("expected-version") {
		v, err := pf.floatVal("expected-version")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSaveFaceSettings, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["expectedVersion"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionSaveFaceSettings, pf, arguments)
}

func runFaceDelete(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
		{name: "face-id", kind: flagString},
		{name: "mode", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionDeleteFace, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printFaceHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionDeleteFace, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
	}
	if pf.has("face-id") {
		arguments["faceId"] = pf.str("face-id")
	}
	if pf.has("mode") {
		arguments["mode"] = pf.str("mode")
	}
	return executeAction(ctx, ioStreams, hypcore.ActionDeleteFace, pf, arguments)
}

func printFaceHelp(w io.Writer) {
	fmt.Fprint(w, `hyp face - 面类型查询、排序、设置与删除

用法:
  hyp face kinds
  hyp face order --dir <DIR> --face-order id1,id2 [--expected-version V]
  hyp face settings --dir <DIR> --face-id <ID> (--settings JSON | --settings-file PATH) [--expected-version V]
  hyp face delete --dir <DIR> --face-id <ID> [--mode trash|permanent]
`)
}
