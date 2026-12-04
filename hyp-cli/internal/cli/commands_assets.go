package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"hyp-cli/internal/hypcore"
)

func runAssetGroup(ctx context.Context, args []string, ioStreams IO) int {
	sub, rest, err := splitSubcommand(args)
	if err != nil {
		return writeCLIError(ioStreams, "asset", "", hasFlag(args, "--json", ""), err)
	}
	if sub == "" || strings.EqualFold(sub, "help") {
		printAssetHelp(ioStreams.Stdout)
		return 0
	}
	switch strings.ToLower(sub) {
	case "search":
		return runAssetSearch(ctx, rest, ioStreams)
	case "list":
		return runAssetList(ctx, rest, ioStreams)
	case "upload":
		return runAssetUpload(ctx, rest, ioStreams)
	case "update-meta":
		return runAssetUpdateMeta(ctx, rest, ioStreams)
	default:
		return writeCLIError(ioStreams, "asset", "", hasFlag(rest, "--json", ""), fmt.Errorf("unknown asset subcommand %q", sub))
	}
}

func runAssetSearch(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "query", short: "q", kind: flagString},
		{name: "fields", kind: flagRepeatable},
		{name: "kind", kind: flagString},
		{name: "size-from", kind: flagString},
		{name: "size-to", kind: flagString},
		{name: "updated-from-ms", kind: flagString},
		{name: "updated-to-ms", kind: flagString},
		{name: "limit", kind: flagString},
		{name: "offset", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionSearchAssets, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printAssetHelp(ioStreams.Stdout)
		return 0
	}
	arguments := map[string]any{}
	if pf.has("query") {
		arguments["query"] = pf.str("query")
	} else if len(pf.position) == 1 {
		arguments["query"] = pf.position[0]
	} else if len(pf.position) > 1 {
		return writeCLIError(ioStreams, hypcore.ActionSearchAssets, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[1]))
	}
	if pf.has("fields") {
		arguments["fields"] = splitRepeatableList(pf.list("fields"))
	}
	if pf.has("kind") {
		arguments["kind"] = pf.str("kind")
	}
	if pf.has("size-from") {
		v, err := pf.floatVal("size-from")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSearchAssets, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["sizeFrom"] = v
	}
	if pf.has("size-to") {
		v, err := pf.floatVal("size-to")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSearchAssets, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["sizeTo"] = v
	}
	if pf.has("updated-from-ms") {
		v, err := pf.floatVal("updated-from-ms")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSearchAssets, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["updatedFromMs"] = v
	}
	if pf.has("updated-to-ms") {
		v, err := pf.floatVal("updated-to-ms")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSearchAssets, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["updatedToMs"] = v
	}
	if pf.has("limit") {
		v, err := pf.intVal("limit")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSearchAssets, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["limit"] = v
	}
	if pf.has("offset") {
		v, err := pf.intVal("offset")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSearchAssets, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["offset"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionSearchAssets, pf, arguments)
}

func runAssetList(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "limit", kind: flagString},
		{name: "offset", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionListAssets, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printAssetHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionListAssets, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("limit") {
		v, err := pf.intVal("limit")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionListAssets, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["limit"] = v
	}
	if pf.has("offset") {
		v, err := pf.intVal("offset")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionListAssets, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["offset"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionListAssets, pf, arguments)
}

func runAssetUpload(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "file", kind: flagRepeatable},
		{name: "display-name", kind: flagRepeatable},
		{name: "files", kind: flagString},
		{name: "files-file", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionUploadAssets, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printAssetHelp(ioStreams.Stdout)
		return 0
	}
	hasBulk := pf.has("files") || pf.has("files-file")
	paths := append([]string{}, pf.list("file")...)
	paths = append(paths, pf.position...)
	displayNames := pf.list("display-name")

	if pf.has("files") && pf.has("files-file") {
		return writeCLIError(ioStreams, hypcore.ActionUploadAssets, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("cannot specify both --files and --files-file"))
	}
	if hasBulk && (len(paths) > 0 || len(displayNames) > 0) {
		return writeCLIError(ioStreams, hypcore.ActionUploadAssets, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("cannot mix --files/--files-file with --file/positional paths"))
	}

	arguments := map[string]any{}
	if hasBulk {
		raw := pf.str("files")
		if pf.has("files-file") {
			raw, err = readTextFromFileOrStdin(pf.str("files-file"), ioStreams.Stdin)
			if err != nil {
				return writeCLIError(ioStreams, hypcore.ActionUploadAssets, pf.str("repo"), pf.flagBool("json"), err)
			}
		}
		items, err := decodeJSONArray(raw, "--files")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionUploadAssets, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["files"] = items
	} else {
		if len(displayNames) > len(paths) {
			return writeCLIError(ioStreams, hypcore.ActionUploadAssets, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("--display-name count (%d) exceeds file count (%d)", len(displayNames), len(paths)))
		}
		items := make([]any, 0, len(paths))
		for i, p := range paths {
			entry := map[string]any{"path": p}
			if i < len(displayNames) && strings.TrimSpace(displayNames[i]) != "" {
				entry["displayName"] = displayNames[i]
			}
			items = append(items, entry)
		}
		arguments["files"] = items
	}
	return executeAction(ctx, ioStreams, hypcore.ActionUploadAssets, pf, arguments)
}

func runAssetUpdateMeta(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "asset-id", kind: flagString},
		{name: "ext", kind: flagString},
		{name: "display-name", kind: flagString},
		{name: "remark", kind: flagString},
		{name: "tags", kind: flagRepeatable},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionUpdateAssetMetadata, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printAssetHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionUpdateAssetMetadata, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("asset-id") {
		arguments["assetId"] = pf.str("asset-id")
	}
	if pf.has("ext") {
		arguments["ext"] = pf.str("ext")
	}
	if pf.has("display-name") {
		arguments["displayName"] = pf.str("display-name")
	}
	if pf.has("remark") {
		arguments["remark"] = pf.str("remark")
	}
	if pf.has("tags") {
		arguments["tags"] = splitRepeatableList(pf.list("tags"))
	}
	return executeAction(ctx, ioStreams, hypcore.ActionUpdateAssetMetadata, pf, arguments)
}

func printAssetHelp(w io.Writer) {
	fmt.Fprint(w, `hyp asset - 附件查询、上传与元数据更新

用法:
  hyp asset search [-q/--query Q] [--fields f1,f2] [--kind image|video|audio|document]
                   [--size-from N] [--size-to N] [--updated-from-ms MS] [--updated-to-ms MS]
                   [--limit N] [--offset N]
  hyp asset list [--limit N] [--offset N]
  hyp asset upload (--file PATH [--display-name NAME]... | PATH... | --files JSON | --files-file PATH)
  hyp asset update-meta --asset-id <ID> [--ext EXT] [--display-name NAME] [--remark TEXT] [--tags t1,t2]
`)
}
