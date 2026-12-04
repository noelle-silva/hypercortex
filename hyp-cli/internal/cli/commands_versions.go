package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	hypcli "hyp-cli"
	"hyp-cli/internal/hypcore"
)

func runVersionGroup(ctx context.Context, args []string, ioStreams IO) int {
	sub, rest, err := splitSubcommand(args)
	if err != nil {
		return writeCLIError(ioStreams, "version", "", hasFlag(args, "--json", ""), err)
	}
	if sub == "" {
		if hasFlag(rest, "--help", "-h") {
			printVersionHelp(ioStreams.Stdout)
			return 0
		}
		if hasFlag(rest, "--json", "") {
			ver := hypcli.Version()
			return writeCoreOutput(ioStreams, hypcore.ExecutionOutput{
				Status:  hypcore.StatusSuccess,
				Content: fmt.Sprintf("hyp %s", ver),
				Metadata: map[string]any{
					"name":    "hyp-cli",
					"version": ver,
				},
			}, true)
		}
		fmt.Fprintf(ioStreams.Stdout, "hyp %s\n", hypcli.Version())
		return 0
	}
	if strings.EqualFold(sub, "help") {
		printVersionHelp(ioStreams.Stdout)
		return 0
	}
	switch strings.ToLower(sub) {
	case "list":
		return runVersionList(ctx, rest, ioStreams)
	case "read":
		return runVersionRead(ctx, rest, ioStreams)
	case "publish":
		return runVersionPublish(ctx, rest, ioStreams)
	default:
		return writeCLIError(ioStreams, "version", "", hasFlag(rest, "--json", ""), fmt.Errorf("unknown version subcommand %q", sub))
	}
}

func runVersionList(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{{name: "dir", kind: flagString}}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionListVersions, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printVersionHelp(ioStreams.Stdout)
		return 0
	}
	arguments := map[string]any{}
	if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
	} else if len(pf.position) == 1 {
		arguments["dir"] = pf.position[0]
	} else if len(pf.position) > 1 {
		return writeCLIError(ioStreams, hypcore.ActionListVersions, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[1]))
	}
	return executeAction(ctx, ioStreams, hypcore.ActionListVersions, pf, arguments)
}

func runVersionRead(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
		{name: "version-id", kind: flagString},
		{name: "offset", kind: flagString},
		{name: "limit", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionReadVersion, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printVersionHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionReadVersion, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
	}
	if pf.has("version-id") {
		arguments["versionId"] = pf.str("version-id")
	}
	if pf.has("offset") {
		v, err := pf.intVal("offset")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionReadVersion, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["offset"] = v
	}
	if pf.has("limit") {
		v, err := pf.intVal("limit")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionReadVersion, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["limit"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionReadVersion, pf, arguments)
}

func runVersionPublish(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
		{name: "commit-name", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionPublishVersion, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printVersionHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionPublishVersion, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
	}
	if pf.has("commit-name") {
		arguments["commitName"] = pf.str("commit-name")
	}
	return executeAction(ctx, ioStreams, hypcore.ActionPublishVersion, pf, arguments)
}

func printVersionHelp(w io.Writer) {
	fmt.Fprint(w, `hyp version - 查看 CLI 版本或管理笔记版本快照

用法:
  hyp version
  hyp version list --dir <DIR>
  hyp version read --dir <DIR> --version-id <VID> [--offset N] [--limit N]
  hyp version publish --dir <DIR> --commit-name <NAME>
`)
}
