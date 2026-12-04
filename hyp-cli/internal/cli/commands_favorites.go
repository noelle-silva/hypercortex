package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"hyp-cli/internal/hypcore"
)

func runFavoritesGroup(ctx context.Context, args []string, ioStreams IO) int {
	sub, rest, err := splitSubcommand(args)
	if err != nil {
		return writeCLIError(ioStreams, "fav", "", hasFlag(args, "--json", ""), err)
	}
	if sub == "" || strings.EqualFold(sub, "help") {
		printFavoritesHelp(ioStreams.Stdout)
		return 0
	}
	switch strings.ToLower(sub) {
	case "list":
		pf, err := parseFlags(rest, nil)
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionListFavorites, "", hasFlag(rest, "--json", ""), err)
		}
		if pf.flagBool("help") {
			printFavoritesHelp(ioStreams.Stdout)
			return 0
		}
		if len(pf.position) > 0 {
			return writeCLIError(ioStreams, hypcore.ActionListFavorites, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
		}
		return executeAction(ctx, ioStreams, hypcore.ActionListFavorites, pf, map[string]any{})
	case "create-folder":
		return runFavCreateFolder(ctx, rest, ioStreams)
	case "update-folder":
		return runFavUpdateFolder(ctx, rest, ioStreams)
	case "add":
		return runFavAddItem(ctx, rest, ioStreams)
	case "remove", "rm":
		return runFavRemoveItem(ctx, rest, ioStreams)
	case "move", "mv":
		return runFavMoveItem(ctx, rest, ioStreams)
	default:
		return writeCLIError(ioStreams, "fav", "", hasFlag(rest, "--json", ""), fmt.Errorf("unknown fav subcommand %q", sub))
	}
}

func runFavCreateFolder(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "title", kind: flagString},
		{name: "folder-description", kind: flagString},
		{name: "folder-id", kind: flagString},
		{name: "expected-version", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionCreateFavoriteFolder, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printFavoritesHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionCreateFavoriteFolder, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("title") {
		arguments["title"] = pf.str("title")
	}
	if pf.has("folder-description") {
		arguments["folderDescription"] = pf.str("folder-description")
	}
	if pf.has("folder-id") {
		arguments["folderId"] = pf.str("folder-id")
	}
	if pf.has("expected-version") {
		v, err := pf.floatVal("expected-version")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionCreateFavoriteFolder, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["expectedVersion"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionCreateFavoriteFolder, pf, arguments)
}

func runFavUpdateFolder(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "folder-id", kind: flagString},
		{name: "title", kind: flagString},
		{name: "folder-description", kind: flagString},
		{name: "expected-version", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionUpdateFavoriteFolder, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printFavoritesHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionUpdateFavoriteFolder, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("folder-id") {
		arguments["folderId"] = pf.str("folder-id")
	}
	if pf.has("title") {
		arguments["title"] = pf.str("title")
	}
	if pf.has("folder-description") {
		arguments["folderDescription"] = pf.str("folder-description")
	}
	if pf.has("expected-version") {
		v, err := pf.floatVal("expected-version")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionUpdateFavoriteFolder, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["expectedVersion"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionUpdateFavoriteFolder, pf, arguments)
}

func runFavAddItem(ctx context.Context, args []string, ioStreams IO) int {
	return runFavItemMutation(ctx, args, ioStreams, hypcore.ActionAddFavoriteItem)
}

func runFavRemoveItem(ctx context.Context, args []string, ioStreams IO) int {
	return runFavItemMutation(ctx, args, ioStreams, hypcore.ActionRemoveFavoriteItem)
}

func runFavItemMutation(ctx context.Context, args []string, ioStreams IO, action string) int {
	specs := []flagSpec{
		{name: "folder-id", kind: flagString},
		{name: "kind", kind: flagString},
		{name: "target-id", kind: flagString},
		{name: "expected-version", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, action, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printFavoritesHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, action, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("folder-id") {
		arguments["folderId"] = pf.str("folder-id")
	}
	if pf.has("kind") {
		arguments["kind"] = pf.str("kind")
	}
	if pf.has("target-id") {
		arguments["targetId"] = pf.str("target-id")
	}
	if pf.has("expected-version") {
		v, err := pf.floatVal("expected-version")
		if err != nil {
			return writeCLIError(ioStreams, action, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["expectedVersion"] = v
	}
	return executeAction(ctx, ioStreams, action, pf, arguments)
}

func runFavMoveItem(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "from-folder-id", kind: flagString},
		{name: "to-folder-id", kind: flagString},
		{name: "kind", kind: flagString},
		{name: "target-id", kind: flagString},
		{name: "expected-version", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionMoveFavoriteItem, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printFavoritesHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionMoveFavoriteItem, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("from-folder-id") {
		arguments["fromFolderId"] = pf.str("from-folder-id")
	}
	if pf.has("to-folder-id") {
		arguments["toFolderId"] = pf.str("to-folder-id")
	}
	if pf.has("kind") {
		arguments["kind"] = pf.str("kind")
	}
	if pf.has("target-id") {
		arguments["targetId"] = pf.str("target-id")
	}
	if pf.has("expected-version") {
		v, err := pf.floatVal("expected-version")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionMoveFavoriteItem, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["expectedVersion"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionMoveFavoriteItem, pf, arguments)
}

func printFavoritesHelp(w io.Writer) {
	fmt.Fprint(w, `hyp fav - 收藏夹与收藏条目管理（别名：favorite / favorites）

用法:
  hyp fav list
  hyp fav create-folder --title <T> [--folder-description D] [--folder-id PARENT] [--expected-version V]
  hyp fav update-folder --folder-id <ID> [--title T] [--folder-description D] [--expected-version V]
  hyp fav add --folder-id <ID> --kind note|asset|folder --target-id <TID> [--expected-version V]
  hyp fav remove --folder-id <ID> --kind note|asset|folder --target-id <TID> [--expected-version V]
  hyp fav move --from-folder-id <FROM> --to-folder-id <TO> --kind note|asset|folder --target-id <TID> [--expected-version V]
`)
}
