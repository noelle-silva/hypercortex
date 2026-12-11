package cli

import (
	"context"
	"encoding/json"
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
	case "append":
		return runNoteAppend(ctx, rest, ioStreams)
	default:
		return runUnknownSubcommand(ioStreams, "note", sub, rest)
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
		printNoteSearchHelp(ioStreams.Stdout)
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
		{name: "note-id", kind: flagString},
		{name: "offset", kind: flagString},
		{name: "limit", kind: flagString},
		{name: "raw", kind: flagBool},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionReadNote, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printNoteReadHelp(ioStreams.Stdout)
		return 0
	}
	arguments := map[string]any{}
	if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
	} else if pf.has("note-id") {
		arguments["noteId"] = pf.str("note-id")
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
	return executeReadAction(ctx, ioStreams, hypcore.ActionReadNote, pf, arguments)
}

func runNoteRelations(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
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
		printNoteRelationsHelp(ioStreams.Stdout)
		return 0
	}
	arguments := map[string]any{}
	if pf.has("note-id") {
		arguments["noteId"] = pf.str("note-id")
	} else if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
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
	} else {
		// 分页参数只在分段模式下有意义：用 CLI 标志名快速失败，避免请求发出后才被拒绝。
		if pf.has("limit") {
			return writeCLIError(ioStreams, hypcore.ActionNoteRelations, pf.str("repo"), pf.flagBool("json"),
				hypcore.Errorf(hypcore.CodeInvalidArgument, "--limit 需要配合 --section 使用（--section nodes 或 --section edges）"))
		}
		if pf.has("offset") {
			return writeCLIError(ioStreams, hypcore.ActionNoteRelations, pf.str("repo"), pf.flagBool("json"),
				hypcore.Errorf(hypcore.CodeInvalidArgument, "--offset 需要配合 --section 使用（--section nodes 或 --section edges）"))
		}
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
		{name: "title-file", kind: flagString},
		{name: "note-description", kind: flagString},
		{name: "tags", kind: flagRepeatable},
		{name: "face-kinds", kind: flagRepeatable},
		{name: "faces", kind: flagString},
		{name: "faces-file", kind: flagString},
		{name: "face-kind", kind: flagString},
		{name: "face-id", kind: flagString},
		{name: "content", kind: flagString},
		{name: "content-file", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionCreateNote, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printNoteCreateHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionCreateNote, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	arguments := map[string]any{}
	title, err := textFlagOrFile(pf, "title", "title-file", ioStreams.Stdin)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionCreateNote, pf.str("repo"), pf.flagBool("json"), err)
	}
	if title != "" {
		arguments["title"] = title
	}
	if pf.has("note-description") {
		arguments["noteDescription"] = pf.str("note-description")
	}
	if pf.has("tags") {
		arguments["tags"] = splitRepeatableList(pf.list("tags"))
	}
	faceKinds := splitRepeatableList(pf.list("face-kinds"))
	if pf.has("face-kinds") {
		arguments["faceKinds"] = faceKinds
	}
	faces, err := collectFacesArg(pf, ioStreams.Stdin)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionCreateNote, pf.str("repo"), pf.flagBool("json"), err)
	}
	// 建笔记前必须先完整校验面清单：后端一旦建出笔记，正文写入失败就会留下孤儿笔记。
	if err := validateFacesForWrite(faces, faceKinds); err != nil {
		return writeCLIError(ioStreams, hypcore.ActionCreateNote, pf.str("repo"), pf.flagBool("json"), err)
	}
	if len(faces) > 0 {
		arguments["faces"] = faces
	}
	return executeAction(ctx, ioStreams, hypcore.ActionCreateNote, pf, arguments)
}

func runNoteWrite(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
		{name: "note-id", kind: flagString},
		{name: "title", kind: flagString},
		{name: "title-file", kind: flagString},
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
		printNoteWriteHelp(ioStreams.Stdout)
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
	// 标题可省略：省略时沿用原标题，不再需要传占位标题。
	title, err := textFlagOrFile(pf, "title", "title-file", ioStreams.Stdin)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionWriteNote, pf.str("repo"), pf.flagBool("json"), err)
	}
	if title != "" {
		arguments["title"] = title
	}
	if pf.has("note-description") {
		arguments["noteDescription"] = pf.str("note-description")
	}
	if pf.has("tags") {
		arguments["tags"] = splitRepeatableList(pf.list("tags"))
	}
	faceKinds := splitRepeatableList(pf.list("face-kinds"))
	if pf.has("face-kinds") {
		arguments["faceKinds"] = faceKinds
	}
	if pf.has("expected-version") {
		v, err := pf.floatVal("expected-version")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionWriteNote, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["expectedVersion"] = v
	}
	// 寻址校验先于面内容收集：缺 --dir / --note-id 时不必再读文件或推断面类型。
	if _, hasDir := arguments["dir"]; !hasDir {
		if _, hasNoteID := arguments["noteId"]; !hasNoteID {
			return writeCLIError(ioStreams, hypcore.ActionWriteNote, pf.str("repo"), pf.flagBool("json"),
				hypcore.Errorf(hypcore.CodeMissingRequiredArgument, "需要 --dir 或 --note-id 之一来定位要写入的笔记"))
		}
	}
	// 单面快捷方式省略 --face-kind 时，可依据已有笔记的面清单推断目标面类型。
	pf.singleFaceKindInferrer = func(faceID string) (string, error) {
		return inferExistingFaceKind(ctx, pf, arguments, faceID), nil
	}
	faces, err := collectFacesArg(pf, ioStreams.Stdin)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionWriteNote, pf.str("repo"), pf.flagBool("json"), err)
	}
	if err := validateFacesForWrite(faces, faceKinds); err != nil {
		return writeCLIError(ioStreams, hypcore.ActionWriteNote, pf.str("repo"), pf.flagBool("json"), err)
	}
	if len(faces) > 0 {
		arguments["faces"] = faces
	}
	return executeAction(ctx, ioStreams, hypcore.ActionWriteNote, pf, arguments)
}

// inferExistingFaceKind 在 note write 的单面快捷方式省略 --face-kind 时，
// 从已有笔记的面清单推断目标面类型：
//   - --face-id 命中已有面：直接沿用该面的类型；
//   - 笔记恰好只有一个面：沿用该面的类型；
//   - 其余情况返回空串，交由 singleFaceKind 的既有规则继续判断。
//
// 读取失败（笔记尚不存在、网络错误等）不阻断推断：回落既有规则，最终写盘结果以后端裁决为准。
func inferExistingFaceKind(ctx context.Context, pf *parsedFlags, arguments map[string]any, faceID string) string {
	request := map[string]any{}
	for _, key := range []string{"dir", "noteId"} {
		if value, ok := arguments[key]; ok {
			request[key] = value
		}
	}
	input, err := buildCoreInput(hypcore.ActionListFaces, pf, request)
	if err != nil {
		return ""
	}
	output := hypcore.Execute(ctx, input)
	if output.Status != hypcore.StatusSuccess {
		return ""
	}
	data, ok := output.Metadata["data"].(map[string]any)
	if !ok {
		return ""
	}
	faces, _ := data["faces"].([]hypcore.FaceInfo)
	order, _ := data["faceOrder"].([]string)
	return faceKindOf(faceID, faces, order)
}

// faceKindOf 按面标识或「笔记只有一个面」的规则挑出目标面类型；无法确定时返回空串。
func faceKindOf(faceID string, faces []hypcore.FaceInfo, order []string) string {
	kindByID := make(map[string]string, len(faces))
	for _, face := range faces {
		if strings.TrimSpace(face.FaceID) != "" && strings.TrimSpace(face.Kind) != "" {
			kindByID[face.FaceID] = face.Kind
		}
	}
	if kind, ok := kindByID[faceID]; ok {
		return kind
	}
	if len(order) == 1 {
		return kindByID[order[0]]
	}
	if len(kindByID) == 1 {
		for _, kind := range kindByID {
			return kind
		}
	}
	return ""
}

func runNotePatchFace(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
		{name: "note-id", kind: flagString},
		{name: "face-id", kind: flagString},
		{name: "old", kind: flagString},
		{name: "old-file", kind: flagString},
		{name: "new", kind: flagString},
		{name: "new-file", kind: flagString},
		{name: "replace-all", kind: flagBool},
		{name: "edits", kind: flagString},
		{name: "edits-file", kind: flagString},
		{name: "expected-version", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionPatchFace, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printNotePatchFaceHelp(ioStreams.Stdout)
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
	if pf.has("note-id") {
		arguments["noteId"] = pf.str("note-id")
	}
	if pf.has("face-id") {
		arguments["faceId"] = pf.str("face-id")
	}
	edits, err := collectPatchFaceEdits(pf, ioStreams.Stdin)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionPatchFace, pf.str("repo"), pf.flagBool("json"), err)
	}
	if edits != nil {
		arguments["edits"] = edits
	} else if err := collectClassicPatchArguments(pf, ioStreams.Stdin, arguments); err != nil {
		return writeCLIError(ioStreams, hypcore.ActionPatchFace, pf.str("repo"), pf.flagBool("json"), err)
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

// collectClassicPatchArguments 填充经典单段替换参数：--old/--old-file 与 --new/--new-file。
func collectClassicPatchArguments(pf *parsedFlags, stdin io.Reader, arguments map[string]any) error {
	if pf.has("old") {
		arguments["oldString"] = pf.str("old")
	} else if pf.has("old-file") {
		text, err := readTextFromFileOrStdin(pf.str("old-file"), stdin)
		if err != nil {
			return err
		}
		arguments["oldString"] = text
	}
	if pf.has("new") {
		arguments["newString"] = pf.str("new")
	} else if pf.has("new-file") {
		text, err := readTextFromFileOrStdin(pf.str("new-file"), stdin)
		if err != nil {
			return err
		}
		arguments["newString"] = text
	}
	if pf.has("replace-all") {
		arguments["replaceAll"] = pf.flagBool("replace-all")
	}
	return nil
}

// collectPatchFaceEdits 读取并校验批量补丁参数：--edits <JSON> 或 --edits-file <PATH|->。
// 两类参数互斥，且不得与经典单条参数（--old/--old-file/--new/--new-file/--replace-all）混用。
// 未提供批量补丁时返回 nil（走经典单条通道）；JSON 语法错误归入 INVALID_JSON，
// 补丁结构错误归入 INVALID_ARGUMENT——两者都在发请求前快速失败。
func collectPatchFaceEdits(pf *parsedFlags, stdin io.Reader) ([]map[string]any, error) {
	classicFlags := []string{"old", "old-file", "new", "new-file", "replace-all"}
	if pf.has("edits") && pf.has("edits-file") {
		return nil, hypcore.Errorf(hypcore.CodeInvalidArgument, "cannot specify both --edits and --edits-file")
	}
	hasEdits := pf.has("edits") || pf.has("edits-file")
	if !hasEdits {
		return nil, nil
	}
	for _, name := range classicFlags {
		if pf.has(name) {
			return nil, hypcore.Errorf(hypcore.CodeInvalidArgument,
				"cannot combine --edits / --edits-file with --%s：批量补丁请把全部修改写入 JSON，单条替换请改用 --old / --new", name)
		}
	}
	label := "--edits"
	raw := pf.str("edits")
	if pf.has("edits-file") {
		label = "--edits-file"
		text, err := readTextFromFileOrStdin(pf.str("edits-file"), stdin)
		if err != nil {
			return nil, err
		}
		raw = text
	}
	return decodePatchFaceEdits(raw, label)
}

// decodePatchFaceEdits 解析批量补丁 JSON：顶层可以是单个补丁对象或非空补丁对象数组；
// 语法错误归入 INVALID_JSON，结构错误（空数组、未知键、别名冲突、缺失必填项）归入 INVALID_ARGUMENT。
// 解析复用引擎的规范化逻辑（hypcore.NormalizePatchEdits），CLI 与 hyp exec 的校验口径完全一致。
func decodePatchFaceEdits(raw string, label string) ([]map[string]any, error) {
	// 容忍文件 / stdin 开头的 UTF-8 BOM（Windows 下用 PowerShell 重定向生成的文件常带 BOM）。
	trimmed := strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
	if trimmed == "" {
		return nil, hypcore.Errorf(hypcore.CodeInvalidArgument, "%s 内容为空：需要传入补丁对象或非空补丁对象数组", label)
	}
	var value any
	if err := json.Unmarshal([]byte(trimmed), &value); err != nil {
		return nil, jsonSyntaxError(label, err)
	}
	return hypcore.NormalizePatchEdits(value)
}

func runNoteUpdateMeta(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
		{name: "note-id", kind: flagString},
		{name: "title", kind: flagString},
		{name: "title-file", kind: flagString},
		{name: "note-description", kind: flagString},
		{name: "tags", kind: flagRepeatable},
		{name: "expected-version", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionUpdateNoteMetadata, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printNoteUpdateMetaHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionUpdateNoteMetadata, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	if pf.has("title") && pf.has("title-file") {
		return writeCLIError(ioStreams, hypcore.ActionUpdateNoteMetadata, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("cannot specify both --title and --title-file"))
	}
	arguments := map[string]any{}
	if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
	}
	if pf.has("note-id") {
		arguments["noteId"] = pf.str("note-id")
	}
	title, err := textFlagOrFile(pf, "title", "title-file", ioStreams.Stdin)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionUpdateNoteMetadata, pf.str("repo"), pf.flagBool("json"), err)
	}
	if pf.has("title") || pf.has("title-file") {
		arguments["title"] = title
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

func runNoteAppend(ctx context.Context, args []string, ioStreams IO) int {
	specs := []flagSpec{
		{name: "dir", kind: flagString},
		{name: "note-id", kind: flagString},
		{name: "face-id", kind: flagString},
		{name: "content", kind: flagString},
		{name: "content-file", kind: flagString},
		{name: "expected-version", kind: flagString},
	}
	pf, err := parseFlags(args, specs)
	if err != nil {
		return writeCLIError(ioStreams, hypcore.ActionAppendNote, "", hasFlag(args, "--json", ""), err)
	}
	if pf.flagBool("help") {
		printNoteAppendHelp(ioStreams.Stdout)
		return 0
	}
	if len(pf.position) > 0 {
		return writeCLIError(ioStreams, hypcore.ActionAppendNote, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("unexpected positional argument: %s", pf.position[0]))
	}
	if pf.has("content") && pf.has("content-file") {
		return writeCLIError(ioStreams, hypcore.ActionAppendNote, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("cannot specify both --content and --content-file"))
	}
	if !pf.has("content") && !pf.has("content-file") {
		return writeCLIError(ioStreams, hypcore.ActionAppendNote, pf.str("repo"), pf.flagBool("json"), fmt.Errorf("either --content or --content-file is required"))
	}
	arguments := map[string]any{}
	if pf.has("dir") {
		arguments["dir"] = pf.str("dir")
	}
	if pf.has("note-id") {
		arguments["noteId"] = pf.str("note-id")
	}
	if pf.has("face-id") {
		arguments["faceId"] = pf.str("face-id")
	}
	if pf.has("content") {
		arguments["content"] = pf.str("content")
	} else {
		text, err := readTextFromFileOrStdin(pf.str("content-file"), ioStreams.Stdin)
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionAppendNote, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["content"] = text
	}
	if pf.has("expected-version") {
		v, err := pf.floatVal("expected-version")
		if err != nil {
			return writeCLIError(ioStreams, hypcore.ActionAppendNote, pf.str("repo"), pf.flagBool("json"), err)
		}
		arguments["expectedVersion"] = v
	}
	return executeAction(ctx, ioStreams, hypcore.ActionAppendNote, pf, arguments)
}

// executeReadAction 执行读动作；--raw 且非 --json 时只输出 metadata.data.rawContent（纯净正文行），
// 便于直接管道拼接。失败或非 raw 模式沿用统一的文本 / JSON 输出。
func executeReadAction(ctx context.Context, ioStreams IO, action string, pf *parsedFlags, arguments map[string]any) int {
	input, err := buildCoreInput(action, pf, arguments)
	if err != nil {
		return writeCLIError(ioStreams, action, pf.str("repo"), pf.flagBool("json"), err)
	}
	output := hypcore.Execute(ctx, input)
	if pf.flagBool("raw") && !pf.flagBool("json") && output.Status == hypcore.StatusSuccess {
		if raw := rawContentOf(output); raw != "" {
			writeLine(ioStreams.Stdout, raw)
		}
		return 0
	}
	return writeCoreOutput(ioStreams, output, pf.flagBool("json"))
}

// rawContentOf 从读动作的 metadata.data 中取出纯净正文行；缺失时回落到空串。
func rawContentOf(output hypcore.ExecutionOutput) string {
	data, ok := output.Metadata["data"].(map[string]any)
	if !ok {
		return ""
	}
	raw, _ := data["rawContent"].(string)
	return raw
}

// textFlagOrFile 读取字符串标志，支持 --xxx-file 从文件（或 "-" 从 stdin）读入并修剪两端空白。
func textFlagOrFile(pf *parsedFlags, name string, fileName string, stdin io.Reader) (string, error) {
	if pf.has(name) && pf.has(fileName) {
		return "", fmt.Errorf("cannot specify both --%s and --%s", name, fileName)
	}
	if pf.has(fileName) {
		text, err := readTextFromFileOrStdin(pf.str(fileName), stdin)
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(text), nil
	}
	return pf.str(name), nil
}

// collectFacesArg 汇总面内容参数：--faces JSON / --faces-file，或单面快捷方式
// --face-kind + --face-id + --content / --content-file；两种方式互斥。
// 单面快捷方式省略 --face-kind 时按 singleFaceKind 的规则推断类型。
func collectFacesArg(pf *parsedFlags, stdin io.Reader) ([]any, error) {
	hasBulk := pf.has("faces") || pf.has("faces-file")
	hasSingle := pf.has("face-kind") || pf.has("face-id") || pf.has("content") || pf.has("content-file")
	if pf.has("faces") && pf.has("faces-file") {
		return nil, hypcore.Errorf(hypcore.CodeInvalidArgument, "不能同时传入 --faces 与 --faces-file")
	}
	if hasBulk && hasSingle {
		return nil, hypcore.Errorf(hypcore.CodeInvalidArgument, "不能混用 --faces/--faces-file 与单面参数（--face-kind/--face-id/--content/--content-file）")
	}
	if hasBulk {
		raw := pf.str("faces")
		label := "--faces"
		if pf.has("faces-file") {
			text, err := readTextFromFileOrStdin(pf.str("faces-file"), stdin)
			if err != nil {
				return nil, err
			}
			raw = text
			label = "--faces-file"
		}
		items, err := decodeJSONArray(raw, label)
		if err != nil {
			return nil, err
		}
		faces := make([]any, 0, len(items))
		for index, item := range items {
			entry, ok := item.(map[string]any)
			if !ok {
				return nil, hypcore.Errorf(hypcore.CodeInvalidArgument, "%s 第 %d 项必须是对象（例如 {\"kind\":\"markdown\",\"content\":\"...\"}）", label, index+1)
			}
			faces = append(faces, entry)
		}
		return faces, nil
	}
	if !hasSingle {
		return nil, nil
	}
	if pf.has("content") && pf.has("content-file") {
		return nil, hypcore.Errorf(hypcore.CodeInvalidArgument, "不能同时传入 --content 与 --content-file")
	}
	kind, err := singleFaceKind(pf)
	if err != nil {
		return nil, err
	}
	entry := map[string]any{"kind": kind}
	if pf.has("face-id") {
		entry["faceId"] = pf.str("face-id")
	}
	if pf.has("content") {
		entry["content"] = pf.str("content")
	} else if pf.has("content-file") {
		text, err := readTextFromFileOrStdin(pf.str("content-file"), stdin)
		if err != nil {
			return nil, err
		}
		entry["content"] = text
	}
	return []any{entry}, nil
}

// validateFacesForWrite 在发请求前本地校验面清单：
//   - 每项必须带非空 kind；
//   - 同一清单内同一面类型最多出现一次（--faces 里两个同类型面，或 --face-kinds 重复声明）。
//
// --faces 写入面的类型与 --face-kinds 声明的类型相同是正常用法（声明 + 一步写正文），
// 不属于重复面。快速失败可避免「后端已建笔记、正文却因校验失败写不进去」的孤儿笔记。
func validateFacesForWrite(faces []any, faceKinds []string) error {
	seen := map[string]bool{}
	for index, item := range faces {
		entry, ok := item.(map[string]any)
		if !ok {
			return hypcore.Errorf(hypcore.CodeInvalidArgument, "--faces 第 %d 项必须是对象（例如 {\"kind\":\"markdown\",\"content\":\"...\"}）", index+1)
		}
		kind, _ := entry["kind"].(string)
		kind = strings.TrimSpace(kind)
		if kind == "" {
			return hypcore.Errorf(hypcore.CodeInvalidArgument, "--faces 第 %d 项缺少 kind 字段（例如 \"kind\":\"markdown\"）", index+1)
		}
		if seen[kind] {
			return hypcore.Errorf(hypcore.CodeDuplicateFaceKind,
				"面类型 %s 最多只能有一个面（--faces 第 %d 项重复）；额外内容请合并到同一面，或使用其他面类型", kind, index+1)
		}
		seen[kind] = true
	}
	declared := map[string]bool{}
	for index, kind := range faceKinds {
		trimmed := strings.TrimSpace(kind)
		if trimmed == "" {
			continue
		}
		if declared[trimmed] {
			return hypcore.Errorf(hypcore.CodeDuplicateFaceKind,
				"面类型 %s 最多只能有一个面（--face-kinds 第 %d 项重复）；额外内容请合并到同一面，或使用其他面类型", trimmed, index+1)
		}
		declared[trimmed] = true
	}
	return nil
}

// singleFaceKind 决定单面快捷方式的面类型：显式 --face-kind 优先；
// 省略时回退 --face-kinds 清单（恰好 1 种时自动采用）；
// 再回退调用方挂载的推断器（如 note write 依据已有笔记的面清单推断）；
// 最后仅当未指定 --face-id 或 --face-id 为 text 才默认 markdown。
// 其余情况（多种 --face-kinds、或无法推断的非 text --face-id）快速失败，不做无依据猜测。
func singleFaceKind(pf *parsedFlags) (string, error) {
	if pf.has("face-kind") {
		if kind := strings.TrimSpace(pf.str("face-kind")); kind != "" {
			return kind, nil
		}
	}
	faceKinds := splitRepeatableList(pf.list("face-kinds"))
	switch len(faceKinds) {
	case 1:
		return faceKinds[0], nil
	case 0:
	default:
		return "", hypcore.Errorf(hypcore.CodeInvalidArgument,
			"--face-kinds 含多种面类型（%s）；请用 --face-kind 指明目标面类型", strings.Join(faceKinds, ","))
	}
	faceID := strings.TrimSpace(pf.str("face-id"))
	if pf.singleFaceKindInferrer != nil {
		if kind, err := pf.singleFaceKindInferrer(faceID); err != nil {
			return "", err
		} else if kind != "" {
			return kind, nil
		}
	}
	if faceID == "" || faceID == "text" {
		return "markdown", nil
	}
	return "", hypcore.Errorf(hypcore.CodeInvalidArgument,
		"--face-id %q 缺少 --face-kind（无法从已有笔记推断该面的类型）；请显式传入 --face-kind <面类型>", faceID)
}

func printNoteHelp(w io.Writer) {
	writeText(w, `hyp note - 笔记读写与引用关系

子命令:
  search       搜索笔记（也可不传关键词，按更新时间倒序列出）
  read         读取笔记正文（按行续读；支持 --raw 纯净正文）
  relations    查看引用 / 被引用关系（可按 nodes / edges 分段翻页）
  create       新建笔记（可一步写入正文）
  write        整篇写入面内容与元数据（标题可省略，沿用原标题）
  patch-face   精确改字（替换面内一段文本，支持单条或批量补丁）
  update-meta  修改笔记元数据（标题 / 简介 / 标签）
  append       在指定面末尾追加内容（自动补换行）

每个子命令都有专属帮助:
  hyp note <子命令> --help
`)
}

func printNoteSearchHelp(w io.Writer) {
	writeText(w, `hyp note search - 搜索笔记

用法:
  hyp note search [关键词] [--query/-q 关键词] [选项]

参数:
  --query, -q <TEXT>         关键词；也可作为唯一位置参数传入。省略时按更新时间倒序列出全部笔记
  --fields <f1,f2>           匹配维度，可重复或逗号分隔；可选 title/description/tags/content；缺省匹配全部维度
  --face-kinds <k1,k2>       面类型过滤，可重复或逗号分隔（半角 , 或全角 、 / ，）：
                             带关键词时，限定 content 匹配的面类型；
                             不带关键词（列表模式）时，只列出含有该类型面的笔记。
                             缺省为全部面；非法面类型报 UNKNOWN_FACE_KIND
  --folder-id <ID>           只在指定收藏夹（含嵌套子收藏夹）的笔记中搜索
  --updated-from-ms <MS>     更新时间下限（毫秒时间戳，含）
  --updated-to-ms <MS>       更新时间上限（毫秒时间戳，含）
  --limit <N>                本次返回条数，必须为正整数；缺省由服务端取默认上限
  --offset <N>               在排序结果中的起始位置，必须 >= 0；缺省 0
                             单位：条。配合 nextOffset 续读下一页

示例:
  hyp note search -q 标题 --fields title,content --limit 20
  hyp note search --face-kinds markdown --offset 20 --limit 20
  hyp note search --json

输出:
  正文列出命中笔记；[hyp] 信息条含 count/total/nextOffset。
  --json 时 metadata.data 内含 {items, kinds, total, limit, offset, nextOffset}，可直接程序化消费。
  0 条命中是正常成功（exit 0、count=0），不是错误；可按需转向其它关键词或放宽过滤条件。
`)
}

func printNoteReadHelp(w io.Writer) {
	writeText(w, `hyp note read - 读取笔记正文（按行续读）

用法:
  hyp note read (--dir <DIR> | --note-id <ID>) [--offset N] [--limit N] [--raw]

寻址:
  --dir <DIR>        笔记目录；也可作为唯一位置参数传入
  --note-id <ID>     笔记 id；未提供 --dir 时经搜索索引精确解析出目录（找不到报 NOTE_NOT_FOUND）
  --dir 与 --note-id 至少提供一个；同时提供时以 --dir 为准

参数:
  --offset <N>       起始行号，1 基，跨面连续；缺省 1。单位：行
  --limit <N>        本次最多返回的行数，正整数；缺省不限。单位：行
  --raw              纯文本模式只输出纯净正文行（不含笔记 / 面装饰标题行），便于直接管道拼接；
                     与 --json 同时使用时仍输出结构化 JSON

乐观锁版本:
  data.version 与 data.updatedAtMs 是同一个版本令牌（笔记最后更新时间，毫秒时间戳），
  两者都可直接作为写命令的 --expected-version。

输出:
  正文含笔记头部与各面段落（空面显式渲染「（空）」）；[hyp] 信息条含 faces/lines/totalLines/nextOffset。
  metadata 始终包含 totalLines 与结构化 faces 清单：
    [{faceId, kind, title, empty, settings, startLine, endLine}]
    （1 基闭区间；空面 empty=true 时固定为 startLine=0, endLine=0，不占正文行）
  本次返回全是空白行时 metadata.blankOnly=true；offset 超出范围时正文明确写出总行数。
  metadata.data 含纯净正文 rawContent 与完整结构化对象。
  成功响应中的 nextOffset 严格大于 offset；预算连头部都装不下时报 OUTPUT_BUDGET_TOO_SMALL（附建议最小预算）。

示例:
  hyp note read --dir Notes/2026-12/n1 --offset 1 --limit 100
  hyp note read --note-id n1 --raw | wc -l
  hyp note read --dir Notes/2026-12/n1 --json
`)
}

func printNoteRelationsHelp(w io.Writer) {
	writeText(w, `hyp note relations - 查看引用 / 被引用关系

用法:
  hyp note relations (--note-id <ID> | --dir <DIR>) [选项]

寻址:
  --note-id <ID>     关注笔记 id；也可作为唯一位置参数传入
  --dir <DIR>        笔记目录；未提供 --note-id 时读取笔记清单解析出 noteId

参数:
  --radius <N>       关系半径（跳数），正整数；缺省 1
  --direction <D>    outgoing / incoming / both；缺省 both
  --section <S>      只取节点表（nodes）或边表（edges）；缺省返回整体
  --limit <N>        分段模式下本次返回条数，正整数；单位：条；必须配合 --section
  --offset <N>       分段模式下起始序号，1 基，正整数；单位：条；必须配合 --section

输出:
  正文含节点表与边表；分段模式 [hyp] 信息条含 section/count/nextOffset。
  --json 时 metadata.data 含 {noteId, radius, direction, nodes, edges}（分段模式另含 section/offset/count/nextOffset）。
`)
}

func printNoteCreateHelp(w io.Writer) {
	writeText(w, `hyp note create - 新建笔记（可一步写入正文）

用法:
  hyp note create [--title <T> | --title-file <PATH|->] [选项]
                  [--faces <JSON> | --faces-file <PATH|->]
                  [--face-kind <K> --face-id <ID> (--content <TEXT> | --content-file <PATH|->)]

参数:
  --title <T>              笔记标题；省略且无面时后端会拒绝（无面笔记至少需要标题）
  --title-file <PATH|->    从文件读取标题（"-" 从 stdin），自动修剪两端空白；适合含 & | < > ^ 等特殊字符的标题
  --note-description <D>   笔记简介
  --tags <t1,t2>           标签，可重复或逗号分隔
  --face-kinds <k1,k2>     面类型清单，可重复或逗号分隔（每种面类型最多一个面）
  --faces <JSON>           面内容数组，条目形如 {"faceId":"text","kind":"markdown","content":"..."}；
                           提供后创建成功会立即写入正文，一步完成
  --faces-file <PATH|->    从文件读取 --faces JSON（"-" 从 stdin）
  --face-kind <K>          单面快捷方式：面类型；省略时回退 --face-kinds（恰好 1 种则采用），否则默认 markdown
  --face-id <ID>           单面快捷方式：面标识（缺省用该类型的默认面）
  --content <TEXT>         单面正文内容
  --content-file <PATH|->  从文件读取单面正文（"-" 从 stdin）

说明:
  --faces/--faces-file 与单面快捷方式互斥；--title 与 --title-file 互斥。
  单面快捷方式省略 --face-kind 时：--face-kinds 恰好 1 种则自动采用，未传则默认 markdown；
  --face-kinds 含多种类型时须用 --face-kind 指明目标面。
  创建成功后若提供了正文，会立即调用 saveFaces 写入；写入失败会如实报告「笔记已创建、正文未写入」。

示例:
  hyp note create --title 新笔记 --tags 甲,乙 --face-kinds markdown --content "第一行"
  hyp note create --title-file title.txt --faces-file faces.json
`)
}

func printNoteWriteHelp(w io.Writer) {
	writeText(w, `hyp note write - 整篇写入面内容与元数据

用法:
  hyp note write (--dir <DIR> | --note-id <ID>) [--title <T> | --title-file <PATH|->] [选项]

寻址:
  --dir <DIR>        笔记目录；--note-id <ID> 可在未提供 dir 时经搜索索引精确解析目录
                     两者至少提供一个；同时提供时以 --dir 为准

参数:
  --title <T>              新标题；省略时沿用笔记原标题（不会再因占位标题静默改名）
  --title-file <PATH|->    从文件读取标题（"-" 从 stdin），适合含 & | < > ^ 等特殊字符
  --note-description <D>   简介（提供即覆盖，空串表示清空）
  --tags <t1,t2>           标签（提供即覆盖）
  --face-kinds <k1,k2>     面类型清单（每种面类型最多一个面）
  --faces <JSON>           面内容数组（条目字段仅 faceId / kind / content）
  --faces-file <PATH|->    从文件读取 --faces JSON
  --face-kind <K>          单面快捷方式：面类型；省略时依次回退：
                           --face-kinds 恰好 1 种 → 已有笔记的面清单推断（--face-id 命中该面则沿用其类型；
                           笔记只有 1 个面则沿用该面类型）→ 默认 markdown
  --face-id <ID>           单面快捷方式：面标识（缺省用该类型的默认面）
  --content <TEXT>         单面正文内容
  --content-file <PATH|->  从文件读取单面正文（"-" 从 stdin）
  --expected-version <V>   乐观锁版本（正整数）；与当前版本不一致时拒绝写入

说明:
  本动作只更新已有笔记，目录不存在时快速失败（新建请用 create）。
  省略 --face-kind 且提供了 --dir/--note-id 时，会依据已有笔记的面清单推断目标面类型。
  省略 title 时沿用原标题；省略 noteId 时沿用清单中的笔记 id。输出会标明标题是否变更。
  未提交的面保持不变。

示例:
  hyp note write --dir Notes/2026-12/n1 --face-kind markdown --face-id text --content-file body.md
  hyp note write --note-id n1 --title-file title.txt --expected-version 1700
`)
}

func printNotePatchFaceHelp(w io.Writer) {
	writeText(w, `hyp note patch-face - 精确改字（替换面内一段文本，支持批量补丁）

用法:
  hyp note patch-face (--dir <DIR> | --note-id <ID>) --face-id <ID> [选项]
  批量：--edits <JSON> 或 --edits-file <PATH|->（单个补丁对象或非空补丁对象数组）

参数:
  --dir <DIR>               笔记目录；--note-id <ID> 可替代，经搜索索引解析目录
  --face-id <ID>            目标面标识（必填）
  --old <TEXT>              待替换的旧文本（保留原文空白）
  --old-file <PATH|->       从文件读取旧文本（"-" 从 stdin）；与 --old 互斥
  --new <TEXT>              替换后的新文本；传空串表示删除旧文本（与 --new-file 互斥）
  --new-file <PATH|->       从文件读取新文本（"-" 从 stdin）
  --replace-all             替换全部匹配；缺省要求唯一匹配
  --edits <JSON>            批量补丁：单个对象或非空数组，每项 {old|oldString, new|newString, replaceAll?}
  --edits-file <PATH|->     从文件读取批量补丁 JSON（"-" 从 stdin）
  --expected-version <V>    乐观锁版本（正整数）

说明:
  --edits / --edits-file 与 --old / --old-file / --new / --new-file / --replace-all 互斥。
  批量补丁按数组顺序生效（后一项作用于前一项产出的文本），后端原子执行：
  任一项失败则整批不写盘、不推进版本；全部成功才保存一次。

示例:
  hyp note patch-face --dir Notes/2026-12/n1 --face-id text --old "旧" --new "新"
  hyp note patch-face --note-id n1 --face-id text --old "旧段" --new-file - < patch.txt
  hyp note patch-face --dir Notes/2026-12/n1 --face-id text --edits '[{"old":"旧1","new":"新1"},{"old":"旧2","new":"新2","replaceAll":true}]'
  PowerShell stdin 示例:
    @'
    [{"old":"旧片段1","new":"新片段1"},{"old":"旧片段2","new":"新片段2"}]
    '@ | hyp note patch-face --note-id <ID> --face-id text --edits-file -
`)
}

func printNoteUpdateMetaHelp(w io.Writer) {
	writeText(w, `hyp note update-meta - 修改笔记元数据

用法:
  hyp note update-meta (--dir <DIR> | --note-id <ID>)
                       [--title <T> | --title-file <PATH|->]
                       [--note-description <D>] [--tags <t1,t2>] [--expected-version <V>]

参数:
  --dir <DIR>               笔记目录；--note-id <ID> 可替代，经搜索索引解析目录
  --title <T>               新标题；--title-file <PATH|-> 从文件读取，适合含特殊字符的标题
  --note-description <D>    新简介；传空串表示清空
  --tags <t1,t2>            新标签清单；传空串表示清空
  --expected-version <V>    乐观锁版本（正整数）

说明:
  title / note-description / tags 至少提供一个；只改提交的字段，其余保持原值。

示例:
  hyp note update-meta --dir Notes/2026-12/n1 --title-file title.txt --tags 甲,乙
`)
}

func printNoteAppendHelp(w io.Writer) {
	writeText(w, `hyp note append - 在面末尾追加内容

用法:
  hyp note append (--dir <DIR> | --note-id <ID>) [--face-id <ID>]
                  (--content <TEXT> | --content-file <PATH|->) [--expected-version <V>]

参数:
  --dir <DIR>               笔记目录；--note-id <ID> 可替代，经搜索索引解析目录
  --face-id <ID>            目标面标识；省略时自动选择：单面笔记取该唯一面，
                            多面笔记回退 text
  --content <TEXT>          追加内容（不会自动补换行，工具会在原内容与追加内容之间补一个换行）
  --content-file <PATH|->   从文件读取追加内容（"-" 从 stdin）；与 --content 互斥
  --expected-version <V>    乐观锁版本（正整数）

说明:
  工具先读取该面当前内容，在末尾补换行后自动拼接写回，无需整篇覆写。
  面不存在时报 FACE_NOT_FOUND 并列出该笔记的全部面。

示例:
  hyp note append --dir Notes/2026-12/n1 --content "补充一段"
  hyp note append --note-id n1 --face-id text --content-file - < more.md
`)
}
