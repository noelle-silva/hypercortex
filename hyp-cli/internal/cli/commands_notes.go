package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"hyp-cli/internal/hypcore"
)

func runNoteGroup(ctx context.Context, args []string, ioStreams IO) int {
	sub, rest, err := splitSubcommand(args)
	if err != nil {
		return writeCLIError(ioStreams, "note", "", hasFlag(args, "--json", ""), err)
	}
	if sub == "" || strings.EqualFold(sub, "help") {
		printNoteHelp(ioStreams.Stdout)
		return 0
	}
	switch strings.ToLower(sub) {
	case "search":
		return runNoteSearch(ctx, rest, ioStreams)
	case "read":
		return runNoteRead(ctx, rest, ioStreams)
	case "relations":
		return runNoteRelations(ctx, rest, ioStreams)
	case "create":
		return runNoteCreate(ctx, rest, ioStreams)
	case "write":
		return runNoteWrite(ctx, rest, ioStreams)
	case "patch-face":
		return runNotePatchFace(ctx, rest, ioStreams)
	case "update-meta":
		return runNoteUpdateMeta(ctx, rest, ioStreams)
	default:
		return writeCLIError(ioStreams, "note", "", hasFlag(rest, "--json", ""), fmt.Errorf("unknown note subcommand %q", sub))
	}
}

func runNoteSearch(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "query", short: "q", kind: flagString},
		{name: "fields", kind: flagRepeatable},
		{name: "face-kinds", kind: flagRepeatable},
		{name: "folder-id", kind: flagString},
		{name: "updated-from-ms", kind: flagString},
		{name: "updated-to-ms", kind: flagString},
		{name: "limit", kind: flagString},
		{name: "offset", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionSearchNotes, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printNoteHelp(ioStreams.Stdout)
		return 0
	}
	arguments := map[string]any{}
	if pf.has("query") {
		arguments["query"] = pf.str("query")
	} else if len(pf.position) == 1 {
		arguments["query"] = pf.position[0]
	} else if len(pf.position) > 1 {
		return writeCLIError(ioStreams, hypcore.ActionSearchNotes, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[1]))
	}
	if pf.has("fields") {
		arguments["fields"] = splitRepeatableList(pf.list("fields"))
	}
	if pf.has("face-kinds") {
		arguments["faceKinds"] = splitRepeatableList(pf.list("face-kinds"))
	}
	if pf.has("folder-id") {
		arguments["folderId"] = pf.str("folder-id")
	}
	if pf.has("updated-from-ms") {
		v, err := pf.floatVal("updated-from-ms")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSearchNotes, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["updatedFromMs"] = v
	}
	if pf.has("updated-to-ms") {
		v, err := pf.floatVal("updated-to-ms")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSearchNotes, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["updatedToMs"] = v
	}
	if pf.has("limit") {
		v, err := pf.intVal("limit")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSearchNotes, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["limit"] = v
	}
	if pf.has("offset") {
		v, err := pf.intVal("offset")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionSearchNotes, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["offset"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionSearchNotes, pf, arguments)
}

func runNoteRead(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
		{name: "offset", kind: flagString},
		{name: "limit", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionReadNote, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printNoteHelp(ioStreams.Stdout)
		return 0
	}
	arguments := map[string]any{}
	if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
	} else if len(pf.position) == 1 {
		arguments["dir"] = pf.position[0]
	} else if len(pf.position) > 1 {
		return writeCLIError(ioStreams, hypcore.ActionReadNote, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[1]))
	}
	if pf.has("offset") {
		v, err := pf.intVal("offset")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionReadNote, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["offset"] = v
	}
	if pf.has("limit") {
		v, err := pf.intVal("limit")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionReadNote, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["limit"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionReadNote, pf, arguments)
}

func runNoteRelations(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "note-id", kind: flagString},
		{name: "radius", kind: flagString},
		{name: "direction", kind: flagString},
		{name: "section", kind: flagString},
		{name: "limit", kind: flagString},
		{name: "offset", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionNoteRelations, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printNoteHelp(ioStreams.Stdout)
		return 0
	}
	arguments := map[string]any{}
	if pf.has("note-id") {
		arguments["noteId"] = pf.str("note-id")
	} else if len(pf.position) == 1 {
		arguments["noteId"] = pf.position[0]
	} else if len(pf.position) > 1 {
		return writeCLIError(ioStreams, hypcore.ActionNoteRelations, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[1]))
	}
	if pf.has("radius") {
		v, err := pf.intVal("radius")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionNoteRelations, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["radius"] = v
	}
	if pf.has("direction") {
		arguments["direction"] = pf.str("direction")
	}
	if pf.has("section") {
		arguments["section"] = pf.str("section")
	}
	if pf.has("limit") {
		v, err := pf.intVal("limit")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionNoteRelations, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["limit"] = v
	}
	if pf.has("offset") {
		v, err := pf.intVal("offset")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionNoteRelations, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["offset"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionNoteRelations, pf, arguments)
}

func runNoteCreate(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "title", kind: flagString},
		{name: "note-description", kind: flagString},
		{name: "tags", kind: flagRepeatable},
		{name: "face-kinds", kind: flagRepeatable},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionCreateNote, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printNoteHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionCreateNote, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("title") {
		arguments["title"] = pf.str("title")
	}
	if pf.has("note-description") {
		arguments["noteDescription"] = pf.str("note-description")
	}
	if pf.has("tags") {
		arguments["tags"] = splitRepeatableList(pf.list("tags"))
	}
	if pf.has("face-kinds") {
		arguments["faceKinds"] = splitRepeatableList(pf.list("face-kinds"))
	}
	return executeAction(ctx, ioStreams, hypcore.ActionCreateNote, pf, arguments)
}

func runNoteWrite(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
		{name: "note-id", kind: flagString},
		{name: "title", kind: flagString},
		{name: "note-description", kind: flagString},
		{name: "tags", kind: flagRepeatable},
		{name: "face-kinds", kind: flagRepeatable},
		{name: "faces", kind: flagString},
		{name: "faces-file", kind: flagString},
		{name: "face-id", kind: flagString},
		{name: "face-kind", kind: flagString},
		{name: "content", kind: flagString},
		{name: "content-file", kind: flagString},
		{name: "expected-version", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionWriteNote, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printNoteHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionWriteNote, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
	}
	if pf.has("note-id") {
		arguments["noteId"] = pf.str("note-id")
	}
	if pf.has("title") {
		arguments["title"] = pf.str("title")
	}
	if pf.has("note-description") {
		arguments["noteDescription"] = pf.str("note-description")
	}
	if pf.has("tags") {
		arguments["tags"] = splitRepeatableList(pf.list("tags"))
	}
	if pf.has("face-kinds") {
		arguments["faceKinds"] = splitRepeatableList(pf.list("face-kinds"))
	}
	if pf.has("expected-version") {
		v, err := pf.floatVal("expected-version")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionWriteNote, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["expectedVersion"] = v
	}

	// 支持三种面内容提供方式：--faces JSON、--faces-file 路径/-，或单面快捷方式 --face-kind + --content/--content-file。
	hasBulk := pf.has("faces") || pf.has("faces-file")
	hasSingle := pf.has("face-kind") || pf.has("face-id") || pf.has("content") || pf.has("content-file")
	if pf.has("faces") && pf.has("faces-file") {
		return writeCLIError(ioStreams, hypcore.ActionWriteNote, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("cannot specify both --faces and --faces-file"))
	}
	if hasBulk && hasSingle {
		return writeCLIError(ioStreams, hypcore.ActionWriteNote, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("cannot mix --faces/--faces-file with single-face flags (--face-kind/--face-id/--content/--content-file)"))
	}
	if hasBulk {
		raw := pf.str("faces")
		if pf.has("faces-file") {
			raw, err = readTextFromFileOrStdin(pf.str("faces-file"), ioStreams.Stdin)
			if err != nil {
				return writeCLIError(ioStreams, hypcore.ActionWriteNote, pf.str("repo"), pf.flagBool("json"), err)
			}
		}
		faces, err := decodeJSONArray(raw, "--faces")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionWriteNote, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["faces"] = faces
	} else if hasSingle {
		if pf.has("content") && pf.has("content-file") {
			return writeCLIError(ioStreams, hypcore.ActionWriteNote, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("cannot specify both --content and --content-file"))
		}
		entry := map[string]any{}
		if pf.has("face-kind") {
			entry["kind"] = pf.str("face-kind")
		}
		if pf.has("face-id") {
			entry["faceId"] = pf.str("face-id")
		}
		if pf.has("content") {
			entry["content"] = pf.str("content")
		} else if pf.has("content-file") {
			text, err := readTextFromFileOrStdin(pf.str("content-file"), ioStreams.Stdin)
			if err != nil {
				return writeCLIError(ioStreams, hypcore.ActionWriteNote, pf.str("repo"), pf.flagBool("json"), err)
			}
			entry["content"] = text
		}
		arguments["faces"] = []any{entry}
	}
	return executeAction(ctx, ioStreams, hypcore.ActionWriteNote, pf, arguments)
}

func runNotePatchFace(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
		{name: "face-id", kind: flagString},
		{name: "old", kind: flagString},
		{name: "old-file", kind: flagString},
		{name: "new", kind: flagString},
		{name: "new-file", kind: flagString},
		{name: "replace-all", kind: flagBool},
		{name: "expected-version", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionPatchFace, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printNoteHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionPatchFace, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	if pf.has("old") && pf.has("old-file") {
		return writeCLIError(ioStreams, hypcore.ActionPatchFace, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("cannot specify both --old and --old-file"))
	}
	if pf.has("new") && pf.has("new-file") {
		return writeCLIError(ioStreams, hypcore.ActionPatchFace, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("cannot specify both --new and --new-file"))
	}
	arguments := map[string]any{}
	if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
	}
	if pf.has("face-id") {
		arguments["faceId"] = pf.str("face-id")
	}
	if pf.has("old") {
		arguments["oldString"] = pf.str("old")
	} else if pf.has("old-file") {
		text, err := readTextFromFileOrStdin(pf.str("old-file"), ioStreams.Stdin)
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionPatchFace, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["oldString"] = text
	}
	if pf.has("new") {
		arguments["newString"] = pf.str("new")
	} else if pf.has("new-file") {
		text, err := readTextFromFileOrStdin(pf.str("new-file"), ioStreams.Stdin)
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionPatchFace, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["newString"] = text
	}
	if pf.has("replace-all") {
		arguments["replaceAll"] = pf.flagBool("replace-all")
	}
	if pf.has("expected-version") {
		v, err := pf.floatVal("expected-version")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionPatchFace, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["expectedVersion"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionPatchFace, pf, arguments)
}

func runNoteUpdateMeta(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
		{name: "title", kind: flagString},
		{name: "note-description", kind: flagString},
		{name: "tags", kind: flagRepeatable},
		{name: "expected-version", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionUpdateNoteMetadata, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printNoteHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionUpdateNoteMetadata, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
	}
	if pf.has("title") {
		arguments["title"] = pf.str("title")
	}
	if pf.has("note-description") {
		arguments["noteDescription"] = pf.str("note-description")
	}
	if pf.has("tags") {
		arguments["tags"] = splitRepeatableList(pf.list("tags"))
	}
	if pf.has("expected-version") {
		v, err := pf.floatVal("expected-version")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionUpdateNoteMetadata, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["expectedVersion"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionUpdateNoteMetadata, pf, arguments)
}

func printNoteHelp(w io.Writer) {
	fmt.Fprint(w, `hyp note - 笔记读写与引用关系

用法:
  hyp note search [-q/--query Q] [--fields f1,f2] [--face-kinds k1,k2] [--folder-id ID]
                  [--updated-from-ms MS] [--updated-to-ms MS] [--limit N] [--offset N]
  hyp note read --dir <DIR> [--offset N] [--limit N]
  hyp note relations --note-id <ID> [--radius N] [--direction both|outgoing|incoming]
                     [--section nodes|edges] [--limit N] [--offset N]
  hyp note create [--title T] [--note-description D] [--tags t1,t2] [--face-kinds k1,k2]
  hyp note write --dir <DIR> --note-id <ID> --title <T> [--note-description D] [--tags t1,t2]
                 [--face-kinds k1,k2] [--faces JSON | --faces-file PATH]
                 [--face-kind K --face-id ID (--content TEXT | --content-file PATH)]
                 [--expected-version V]
  hyp note patch-face --dir <DIR> --face-id <ID> (--old TEXT | --old-file PATH)
                      (--new TEXT | --new-file PATH) [--replace-all] [--expected-version V]
  hyp note update-meta --dir <DIR> [--title T] [--note-description D] [--tags t1,t2]
                       [--expected-version V]
`)
}
