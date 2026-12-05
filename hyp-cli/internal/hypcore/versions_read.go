package hypcore

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// runListVersions 列出某篇笔记的版本快照（按发布时间倒序）：版本 id、提交名与发布时间。
// 支持可选 limit 截取最近 N 个版本；调用方按 noteId 寻址时在 metadata 中回显该 noteId
// （版本清单接口的响应本身不含 noteId，不为回显额外补发只读请求）。
func runListVersions(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionListVersions)
	if err != nil {
		return failure("open hyp session", err, ActionListVersions, "", nil)
	}
	dir, err := s.resolveNoteDir(ctx, input)
	if err != nil {
		return s.fail("parse list_versions request", err, nil)
	}
	limit, err := intArg(input, "limit")
	if err != nil {
		return s.fail("parse list_versions request", err, nil)
	}
	if _, provided := argumentValue(input, "limit"); provided && limit <= 0 {
		return s.fail("parse list_versions request", coded(codeInvalidArgument, "argument \"limit\" must be a positive integer"), nil)
	}
	// 版本清单接口与响应都不含 noteId：调用方按 noteId 寻址时直接回显入参；
	// 仅按 dir 寻址时不额外发起一次只读请求来补 noteId。
	noteID, err := stringArg(input, "noteId", false)
	if err != nil {
		return s.fail("parse list_versions request", err, nil)
	}
	raw, err := s.client.call(ctx, "hypercortex.notes.versions.list", map[string]any{"packageDir": dir})
	if err != nil {
		return s.fail("list versions", err, map[string]any{"dir": dir})
	}
	all := []noteVersionSummary{}
	if err := json.Unmarshal(raw, &all); err != nil {
		return s.fail("decode versions result", err, map[string]any{"dir": dir})
	}
	versions := all
	if limit > 0 && len(versions) > limit {
		versions = versions[:limit]
	}
	facts := []resultFact{intFact("count", len(versions)), intFact("total", len(all))}
	if len(versions) > 0 {
		facts = append(facts, textFact("latest", versions[0].VersionID))
	}
	metadata := map[string]any{
		"dir":   dir,
		"count": len(versions),
		"total": len(all),
		"data": map[string]any{
			"noteId":   noteID,
			"dir":      dir,
			"total":    len(all),
			"limit":    limit,
			"versions": versions,
		},
	}
	if noteID != "" {
		metadata["noteId"] = noteID
	}
	if len(versions) > 0 {
		metadata["latestVersionId"] = versions[0].VersionID
	}
	if limit > 0 {
		metadata["limit"] = limit
	}
	return s.succeed(ActionListVersions, renderVersionList(dir, versions, len(all)), facts, metadata)
}

// runReadVersion 读取某个版本快照的正文：与 read_note 同一套行流、续读与预算机制，
// 版本快照的面顺序、面设置与各面内容都按快照时刻原样呈现。
func runReadVersion(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionReadVersion)
	if err != nil {
		return failure("open hyp session", err, ActionReadVersion, "", nil)
	}
	dir, err := s.resolveNoteDir(ctx, input)
	if err != nil {
		return s.fail("parse read_version request", err, nil)
	}
	versionID, err := stringArg(input, "versionId", true)
	if err != nil {
		return s.fail("parse read_version request", err, nil)
	}
	offset, limit, err := readWindowArgs(input)
	if err != nil {
		return s.fail("parse read_version request", err, nil)
	}
	raw, err := s.client.call(ctx, "hypercortex.notes.versions.load", map[string]any{"packageDir": dir, "versionId": versionID})
	if err != nil {
		return s.fail("read version", err, map[string]any{"dir": dir, "versionId": versionID})
	}
	var snapshot noteVersionSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return s.fail("decode version result", err, map[string]any{"dir": dir, "versionId": versionID})
	}
	docs := snapshotFaceDocs(snapshot)
	sections, total := buildNoteSections(docs)
	window := renderBodyWindow(versionHeaderLines(snapshot, dir, versionID, total, offset), sections, total, offset, limit, s.maxOutput, "（该版本没有可读的正文内容）")
	if window.BudgetErr != nil {
		return s.fail("read version", window.BudgetErr, map[string]any{
			"dir":                     dir,
			"versionId":               versionID,
			"suggestedMinOutputChars": window.SuggestedBudget,
		})
	}

	facts := []resultFact{intFact("faces", len(docs)), intFact("lines", window.Returned), intFact("totalLines", total)}
	if window.NextOffset > 0 {
		facts = append(facts, intFact("nextOffset", window.NextOffset), textFact("truncated", "true"))
	}
	metadata := map[string]any{
		"dir":        dir,
		"versionId":  versionID,
		"faceCount":  len(docs),
		"lines":      window.Returned,
		"totalLines": total,
		"offset":     offset,
		"faces":      faceWindowInfos(sections),
	}
	if limit > 0 {
		metadata["limit"] = limit
	}
	if window.NextOffset > 0 {
		metadata["nextOffset"] = window.NextOffset
		metadata["truncated"] = true
	}
	if window.BlankOnly {
		metadata["blankOnly"] = true
	}
	if snapshot.Manifest.ID != "" {
		metadata["noteId"] = snapshot.Manifest.ID
	}
	if snapshot.CreatedAtMs > 0 {
		metadata["createdAtMs"] = int64(snapshot.CreatedAtMs)
	}
	metadata["data"] = map[string]any{
		"noteId":        snapshot.Manifest.ID,
		"dir":           dir,
		"versionId":     versionID,
		"commitName":    snapshot.CommitName,
		"title":         snapshot.Manifest.Title,
		"description":   snapshot.Manifest.Description,
		"tags":          nonNilStrings(snapshot.Manifest.Tags),
		"updatedAtMs":   int64(snapshot.Manifest.UpdatedAtMs),
		"createdAtMs":   int64(snapshot.CreatedAtMs),
		"totalLines":    total,
		"offset":        offset,
		"returnedLines": window.Returned,
		"nextOffset":    window.NextOffset,
		"blankOnly":     window.BlankOnly,
		"faces":         faceWindowInfos(sections),
		"rawContent":    window.RawContent,
	}
	return s.succeed(ActionReadVersion, window.Body, facts, metadata)
}

// runDiffVersions 对比两个版本快照：按面逐行输出 unified 风格差异，并给出增 / 删行数摘要。
// 版本内容缺失的一侧按空内容处理（该面视为全部新增或全部删除）。
func runDiffVersions(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionDiffVersions)
	if err != nil {
		return failure("open hyp session", err, ActionDiffVersions, "", nil)
	}
	dir, err := s.resolveNoteDir(ctx, input)
	if err != nil {
		return s.fail("parse diff_versions request", err, nil)
	}
	fromID, err := stringArg(input, "from", true)
	if err != nil {
		return s.fail("parse diff_versions request", err, nil)
	}
	toID, err := stringArg(input, "to", true)
	if err != nil {
		return s.fail("parse diff_versions request", err, nil)
	}
	fromSnapshot, err := s.loadVersionSnapshot(ctx, dir, fromID)
	if err != nil {
		return s.fail("diff versions", err, map[string]any{"dir": dir, "versionId": fromID, "side": "from"})
	}
	toSnapshot, err := s.loadVersionSnapshot(ctx, dir, toID)
	if err != nil {
		return s.fail("diff versions", err, map[string]any{"dir": dir, "versionId": toID, "side": "to"})
	}

	faceDiffs := diffVersionFaces(fromSnapshot, toSnapshot)
	added, removed := 0, 0
	for _, faceDiff := range faceDiffs {
		added += faceDiff.AddedLines
		removed += faceDiff.RemovedLines
	}
	changedFaces := make([]any, 0, len(faceDiffs))
	for _, faceDiff := range faceDiffs {
		changedFaces = append(changedFaces, map[string]any{
			"faceId":       faceDiff.FaceID,
			"kind":         faceDiff.Kind,
			"title":        faceDiff.Title,
			"addedLines":   faceDiff.AddedLines,
			"removedLines": faceDiff.RemovedLines,
		})
	}
	facts := []resultFact{
		textFact("from", fromID),
		textFact("to", toID),
		intFact("changedFaces", len(faceDiffs)),
		intFact("addedLines", added),
		intFact("removedLines", removed),
	}
	metadata := map[string]any{
		"dir":              dir,
		"from":             fromID,
		"to":               toID,
		"changedFaceCount": len(faceDiffs),
		"addedLines":       added,
		"removedLines":     removed,
		"data": map[string]any{
			"noteId":         firstNonEmpty(toSnapshot.Manifest.ID, fromSnapshot.Manifest.ID),
			"dir":            dir,
			"from":           fromID,
			"to":             toID,
			"fromCommitName": fromSnapshot.CommitName,
			"toCommitName":   toSnapshot.CommitName,
			"addedLines":     added,
			"removedLines":   removed,
			"changedFaces":   changedFaces,
			"diff":           renderVersionDiff(fromID, toID, faceDiffs),
		},
	}
	return s.succeed(ActionDiffVersions, renderVersionDiff(fromID, toID, faceDiffs), facts, metadata)
}

// loadVersionSnapshot 读取一个版本快照原文。
func (s session) loadVersionSnapshot(ctx context.Context, dir string, versionID string) (noteVersionSnapshot, error) {
	raw, err := s.client.call(ctx, "hypercortex.notes.versions.load", map[string]any{"packageDir": dir, "versionId": versionID})
	if err != nil {
		return noteVersionSnapshot{}, err
	}
	var snapshot noteVersionSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return noteVersionSnapshot{}, err
	}
	return snapshot, nil
}

// faceDiff 是单个面在两个版本之间的逐行差异。
type faceDiff struct {
	FaceID       string
	Kind         string
	Title        string
	AddedLines   int
	RemovedLines int
	Lines        []diffLine
}

// diffLine 是一条差异行：op 为 " "（上下文）、"-"（删除）或 "+"（新增），text 为行原文。
type diffLine struct {
	op   string
	text string
}

// diffVersionFaces 按面对比两个快照：面集合取并集并按「目标版本面顺序 + 旧版本独有面」排列；
// 仅输出有差异的面，内容完全一致的面直接跳过。
func diffVersionFaces(from noteVersionSnapshot, to noteVersionSnapshot) []faceDiff {
	order := orderedSnapshotFaceIDs(to)
	seen := map[string]bool{}
	for _, id := range order {
		seen[id] = true
	}
	for _, id := range orderedSnapshotFaceIDs(from) {
		if !seen[id] {
			seen[id] = true
			order = append(order, id)
		}
	}
	out := make([]faceDiff, 0)
	for _, faceID := range order {
		fromSaved, fromOK := from.Faces[faceID]
		toSaved, toOK := to.Faces[faceID]
		fromLines := textLines(fromSaved.Content)
		toLines := textLines(toSaved.Content)
		if !fromOK {
			fromLines = nil
		}
		if !toOK {
			toLines = nil
		}
		lines := diffLineWindow(fromLines, toLines)
		added, removed := 0, 0
		hasChange := false
		for _, line := range lines {
			switch line.op {
			case "+":
				added++
				hasChange = true
			case "-":
				removed++
				hasChange = true
			}
		}
		if !hasChange {
			continue
		}
		face := toSaved.Manifest
		if !toOK {
			face = fromSaved.Manifest
		}
		out = append(out, faceDiff{
			FaceID:       faceID,
			Kind:         face.Kind,
			Title:        firstNonEmpty(face.Title, faceID),
			AddedLines:   added,
			RemovedLines: removed,
			Lines:        lines,
		})
	}
	return out
}

// orderedSnapshotFaceIDs 按快照清单的面顺序给出面标识，缺项按标识排序补齐。
func orderedSnapshotFaceIDs(snapshot noteVersionSnapshot) []string {
	ids := make([]string, 0, len(snapshot.Faces))
	seen := map[string]bool{}
	for _, id := range snapshot.Manifest.FaceOrder {
		if _, ok := snapshot.Faces[id]; !ok || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	rest := make([]string, 0, len(snapshot.Faces))
	for id := range snapshot.Faces {
		if !seen[id] {
			rest = append(rest, id)
		}
	}
	sort.Strings(rest)
	return append(ids, rest...)
}

// diffLineWindow 用最长公共子序列求两行流的最小差异序列：
// 相同前缀与后缀直接作为上下文，中间段做 LCS 回溯，输出标准的 -/+ 行。
func diffLineWindow(fromLines []string, toLines []string) []diffLine {
	common := 0
	for common < len(fromLines) && common < len(toLines) && fromLines[common] == toLines[common] {
		common++
	}
	suffix := 0
	for suffix < len(fromLines)-common && suffix < len(toLines)-common && fromLines[len(fromLines)-1-suffix] == toLines[len(toLines)-1-suffix] {
		suffix++
	}
	out := make([]diffLine, 0, len(fromLines)+len(toLines))
	for _, line := range fromLines[:common] {
		out = append(out, diffLine{op: " ", text: line})
	}
	out = append(out, diffLineMiddle(fromLines[common:len(fromLines)-suffix], toLines[common:len(toLines)-suffix])...)
	for _, line := range fromLines[len(fromLines)-suffix:] {
		out = append(out, diffLine{op: " ", text: line})
	}
	return out
}

// diffLineMiddle 对中间段做 LCS 回溯：长度以实际变更区为准，长文本按行数自适应。
func diffLineMiddle(fromLines []string, toLines []string) []diffLine {
	out := make([]diffLine, 0, len(fromLines)+len(toLines))
	if len(fromLines) == 0 {
		for _, line := range toLines {
			out = append(out, diffLine{op: "+", text: line})
		}
		return out
	}
	if len(toLines) == 0 {
		for _, line := range fromLines {
			out = append(out, diffLine{op: "-", text: line})
		}
		return out
	}
	n, m := len(fromLines), len(toLines)
	table := make([][]int, n+1)
	for i := range table {
		table[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if fromLines[i] == toLines[j] {
				table[i][j] = table[i+1][j+1] + 1
				continue
			}
			table[i][j] = max(table[i+1][j], table[i][j+1])
		}
	}
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case fromLines[i] == toLines[j]:
			out = append(out, diffLine{op: " ", text: fromLines[i]})
			i++
			j++
		case table[i+1][j] >= table[i][j+1]:
			out = append(out, diffLine{op: "-", text: fromLines[i]})
			i++
		default:
			out = append(out, diffLine{op: "+", text: toLines[j]})
			j++
		}
	}
	for ; i < n; i++ {
		out = append(out, diffLine{op: "-", text: fromLines[i]})
	}
	for ; j < m; j++ {
		out = append(out, diffLine{op: "+", text: toLines[j]})
	}
	return out
}

// renderVersionDiff 渲染版本对比正文：整体摘要 + 逐面 unified 风格差异。
func renderVersionDiff(fromID string, toID string, faceDiffs []faceDiff) string {
	var builder strings.Builder
	builder.WriteString("## 版本对比\n\n")
	fmt.Fprintf(&builder, "- from：%s\n", fromID)
	fmt.Fprintf(&builder, "- to：%s\n", toID)
	if len(faceDiffs) == 0 {
		builder.WriteString("\n两个版本的正文内容完全一致。\n")
		return builder.String()
	}
	added, removed := 0, 0
	for _, faceDiff := range faceDiffs {
		added += faceDiff.AddedLines
		removed += faceDiff.RemovedLines
	}
	fmt.Fprintf(&builder, "- 变化面：%d 个 ｜ 新增 %d 行 ｜ 删除 %d 行\n\n", len(faceDiffs), added, removed)
	for _, faceDiff := range faceDiffs {
		fmt.Fprintf(&builder, "### 面：%s（kind=%s，faceId=%s）\n", faceDiff.Title, faceDiff.Kind, faceDiff.FaceID)
		fmt.Fprintf(&builder, "--- from/%s\n+++ to/%s\n", faceDiff.FaceID, faceDiff.FaceID)
		for _, line := range faceDiff.Lines {
			builder.WriteString(line.op)
			builder.WriteString(line.text)
			builder.WriteString("\n")
		}
		builder.WriteString("\n")
	}
	return builder.String()
}

// snapshotFaceDocs 把版本快照的面集合整理为按面顺序排列的面文档；
// 面顺序缺项按标识排序补齐，与 read_note 的面顺序口径一致。
func snapshotFaceDocs(snapshot noteVersionSnapshot) []noteFaceDoc {
	ids := orderedSnapshotFaceIDs(snapshot)
	docs := make([]noteFaceDoc, 0, len(ids))
	for _, id := range ids {
		saved := snapshot.Faces[id]
		face := saved.Manifest
		face.ID = firstNonEmpty(face.ID, id)
		docs = append(docs, noteFaceDoc{
			ID:          id,
			PackageDir:  snapshot.PackageDir,
			NoteID:      snapshot.NoteID,
			NoteTitle:   snapshot.Manifest.Title,
			Face:        face,
			Content:     saved.Content,
			Exists:      strings.TrimSpace(saved.Content) != "",
			CreatedAtMs: snapshot.CreatedAtMs,
			UpdatedAtMs: snapshot.CreatedAtMs,
		})
	}
	return docs
}

// versionHeaderLines 给出快照头部：从头读给完整版本信息；续读只给一行定位头。
func versionHeaderLines(snapshot noteVersionSnapshot, dir string, versionID string, total int, offset int) []string {
	title := firstNonEmpty(snapshot.Manifest.Title, "未命名")
	if offset > 1 {
		return []string{fmt.Sprintf("## 版本快照：%s（续读自第 %d 行，共 %d 行）", title, offset, total)}
	}
	lines := []string{fmt.Sprintf("## 版本快照：%s", title), ""}
	lines = append(lines, "- 版本 id："+versionID, "- dir："+dir)
	if snapshot.NoteID != "" {
		lines = append(lines, "- noteId："+snapshot.NoteID)
	}
	if snapshot.CommitName != "" {
		lines = append(lines, "- 提交名："+snapshot.CommitName)
	}
	if stamp := displayTime(snapshot.CreatedAtMs); stamp != "" {
		lines = append(lines, "- 发布时间："+stamp)
	}
	if description := strings.TrimSpace(snapshot.Manifest.Description); description != "" {
		lines = append(lines, "- 简介："+oneLine(description))
	}
	if len(snapshot.Manifest.Tags) > 0 {
		lines = append(lines, "- 标签："+strings.Join(snapshot.Manifest.Tags, "、"))
	}
	lines = append(lines, fmt.Sprintf("- 正文：共 %d 行", total))
	return lines
}

// renderVersionList 渲染版本清单；total 为未截断前的版本总数。
func renderVersionList(dir string, versions []noteVersionSummary, total int) string {
	var builder strings.Builder
	builder.WriteString("## 版本快照清单\n\n")
	fmt.Fprintf(&builder, "- dir：%s\n\n", dir)
	if len(versions) == 0 {
		builder.WriteString("该笔记尚未发布任何版本快照。\n")
		return builder.String()
	}
	if total > len(versions) {
		fmt.Fprintf(&builder, "共 %d 个版本，本次返回最近 %d 个。\n\n", total, len(versions))
	}
	for index, version := range versions {
		fmt.Fprintf(&builder, "%d. %s\n", index+1, version.VersionID)
		if version.CommitName != "" {
			fmt.Fprintf(&builder, "   提交名：%s\n", version.CommitName)
		}
		if stamp := displayTime(version.CreatedAtMs); stamp != "" {
			fmt.Fprintf(&builder, "   发布时间：%s（createdAtMs=%d）\n", stamp, int64(version.CreatedAtMs))
		}
		if len(version.FaceIDs) > 0 {
			fmt.Fprintf(&builder, "   面：%s\n", strings.Join(version.FaceIDs, "、"))
		}
		builder.WriteString("\n")
	}
	return builder.String()
}
