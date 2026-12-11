package hypcore

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// runSearchNotes 搜索笔记：关键词、匹配维度、面类型、收藏夹范围、更新时间范围与分页
// 都是同一个接口的参数；未提供关键词时按更新时间倒序列出笔记。
func runSearchNotes(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionSearchNotes)
	if err != nil {
		return failure("open hyp session", err, ActionSearchNotes, "", nil)
	}
	query, err := stringArg(input, "query", false)
	if err != nil {
		return s.fail("parse search_notes request", err, nil)
	}
	fields, err := stringListArg(input, "fields")
	if err != nil {
		return s.fail("parse search_notes request", err, nil)
	}
	faceKinds, err := stringListArg(input, "faceKinds")
	if err != nil {
		return s.fail("parse search_notes request", err, nil)
	}
	folderID, err := stringArg(input, "folderId", false)
	if err != nil {
		return s.fail("parse search_notes request", err, nil)
	}
	updatedFrom, err := numberArg(input, "updatedFromMs")
	if err != nil {
		return s.fail("parse search_notes request", err, nil)
	}
	updatedTo, err := numberArg(input, "updatedToMs")
	if err != nil {
		return s.fail("parse search_notes request", err, nil)
	}
	limit, err := intArg(input, "limit")
	if err != nil {
		return s.fail("parse search_notes request", err, nil)
	}
	if _, provided := argumentValue(input, "limit"); provided && limit <= 0 {
		return s.fail("parse search_notes request", coded(codeInvalidArgument, "argument \"limit\" must be a positive integer"), nil)
	}
	offset, err := intArg(input, "offset")
	if err != nil {
		return s.fail("parse search_notes request", err, nil)
	}
	if _, provided := argumentValue(input, "offset"); provided && offset < 0 {
		return s.fail("parse search_notes request", coded(codeInvalidArgument, "argument \"offset\" must be zero or a positive integer"), nil)
	}

	params := map[string]any{}
	setString(params, "query", query)
	setStringList(params, "fields", fields)
	setStringList(params, "faceKinds", faceKinds)
	setString(params, "folderId", folderID)
	setNumber(params, "updatedFromMs", updatedFrom)
	setNumber(params, "updatedToMs", updatedTo)
	setInt(params, "limit", limit)
	setInt(params, "offset", offset)
	raw, err := s.client.call(ctx, "hypercortex.search.query", params)
	if err != nil {
		return s.fail("search notes", err, queryMetadata(query))
	}
	var result noteSearchResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return s.fail("decode search result", err, nil)
	}
	if result.Items == nil {
		result.Items = []noteSearchHit{}
	}

	facts := []resultFact{intFact("count", len(result.Items)), intFact("total", result.Total)}
	// 信息条回显本次实际生效的面类型筛选；未筛选时给可选项清单，二者都是真话。
	if applied := nonEmptyStrings(result.AppliedFaceKinds); len(applied) > 0 {
		facts = append(facts, textFact("faceKinds", strings.Join(applied, ",")))
	} else if kinds := faceKindNames(result.Kinds); len(kinds) > 0 {
		facts = append(facts, textFact("searchableKinds", strings.Join(kinds, ",")))
	}
	nextOffset := 0
	if offset+len(result.Items) < result.Total {
		nextOffset = offset + len(result.Items)
		facts = append(facts, intFact("nextOffset", nextOffset))
	}
	// metadata 始终回显传入的分页参数，调用方无需自行记忆请求值。
	metadata := map[string]any{
		"count":  len(result.Items),
		"total":  result.Total,
		"limit":  limit,
		"offset": offset,
	}
	if nextOffset > 0 {
		metadata["nextOffset"] = nextOffset
	}
	if folderID != "" {
		metadata["folderId"] = folderID
	}
	data := map[string]any{
		"query":      query,
		"fields":     nonEmptyStrings(fields),
		"faceKinds":  nonEmptyStrings(result.AppliedFaceKinds),
		"folderId":   folderID,
		"total":      result.Total,
		"limit":      limit,
		"offset":     offset,
		"nextOffset": nextOffset,
		"kinds":      result.Kinds,
		"items":      result.Items,
	}
	metadata["data"] = data
	return s.succeed(ActionSearchNotes, renderNoteSearch(result, query), facts, metadata)
}

// runReadNote 读取某篇笔记：笔记自身信息与全部面的正文；
// 支持按行续读：offset 为 1 基全局行号（跨面连续），limit 为本次最多返回的行数。
// 笔记可用 dir 或 noteId 寻址；只提供 noteId 时经搜索索引精确解析出目录。
func runReadNote(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionReadNote)
	if err != nil {
		return failure("open hyp session", err, ActionReadNote, "", nil)
	}
	dir, err := s.resolveNoteDir(ctx, input)
	if err != nil {
		return s.fail("parse read_note request", err, nil)
	}
	offset, limit, err := readWindowArgs(input)
	if err != nil {
		return s.fail("parse read_note request", err, nil)
	}
	manifest, err := s.loadManifest(ctx, dir)
	if err != nil {
		return s.fail("read note", err, map[string]any{"dir": dir})
	}
	docs := make([]noteFaceDoc, 0)
	for _, faceID := range orderedFaceIDs(*manifest) {
		doc, err := s.loadFaceDoc(ctx, dir, faceID)
		if err != nil {
			return s.fail("read note face", err, map[string]any{"dir": dir, "faceId": faceID})
		}
		docs = append(docs, doc)
	}
	sections, total := buildNoteSections(docs)
	window := renderBodyWindow(noteHeaderLines(*manifest, dir, total, offset), sections, total, offset, limit, s.maxOutput, "（没有可读的正文内容）")
	if window.BudgetErr != nil {
		return s.fail("read note", window.BudgetErr, map[string]any{
			"dir":                     dir,
			"noteId":                  manifest.ID,
			"suggestedMinOutputChars": window.SuggestedBudget,
		})
	}

	facts := []resultFact{intFact("faces", len(docs)), intFact("lines", window.Returned), intFact("totalLines", total)}
	if window.NextOffset > 0 {
		facts = append(facts, intFact("nextOffset", window.NextOffset), textFact("truncated", "true"))
	}
	metadata := map[string]any{
		"noteId":     manifest.ID,
		"dir":        dir,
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
	if manifest.UpdatedAtMs > 0 {
		metadata["updatedAtMs"] = int64(manifest.UpdatedAtMs)
	}
	metadata["data"] = map[string]any{
		"noteId":      manifest.ID,
		"dir":         dir,
		"title":       manifest.Title,
		"description": manifest.Description,
		"tags":        nonNilStrings(manifest.Tags),
		// version 与 updatedAtMs 同源：让全部笔记命令暴露统一口径的 data.version。
		"version":       int64(manifest.UpdatedAtMs),
		"updatedAtMs":   int64(manifest.UpdatedAtMs),
		"totalLines":    total,
		"offset":        offset,
		"returnedLines": window.Returned,
		"nextOffset":    window.NextOffset,
		"blankOnly":     window.BlankOnly,
		"faces":         faceWindowInfos(sections),
		"rawContent":    window.RawContent,
	}
	return s.succeed(ActionReadNote, window.Body, facts, metadata)
}

// runNoteRelations 查看引用 / 被引用关系：关注笔记、半径与方向都是同一个接口的参数；
// 大图可用 section（nodes / edges）单独翻节点表或边表，配合 limit / offset 分段读取。
// 关注笔记可用 noteId 直接指定，也可用 dir 由笔记清单解析出 noteId。
func runNoteRelations(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionNoteRelations)
	if err != nil {
		return failure("open hyp session", err, ActionNoteRelations, "", nil)
	}
	noteID, err := s.resolveNoteID(ctx, input)
	if err != nil {
		return s.fail("parse note_relations request", err, nil)
	}
	radius, err := intArg(input, "radius")
	if err != nil {
		return s.fail("parse note_relations request", err, nil)
	}
	if _, provided := argumentValue(input, "radius"); provided && radius < 1 {
		return s.fail("parse note_relations request", fmt.Errorf("argument \"radius\" must be greater than zero"), nil)
	}
	direction, err := stringArg(input, "direction", false)
	if err != nil {
		return s.fail("parse note_relations request", err, nil)
	}
	direction = strings.ToLower(direction)
	if direction != "" && direction != "both" && direction != "outgoing" && direction != "incoming" {
		return s.fail("parse note_relations request", fmt.Errorf("argument \"direction\" must be one of both, outgoing, incoming"), nil)
	}
	section, err := stringArg(input, "section", false)
	if err != nil {
		return s.fail("parse note_relations request", err, nil)
	}
	section = strings.ToLower(section)
	offset, err := intArg(input, "offset")
	if err != nil {
		return s.fail("parse note_relations request", err, nil)
	}
	if _, provided := argumentValue(input, "offset"); provided && offset < 1 {
		return s.fail("parse note_relations request", fmt.Errorf("argument \"offset\" must be greater than zero"), nil)
	}
	if offset < 1 {
		offset = 1
	}
	limit, err := intArg(input, "limit")
	if err != nil {
		return s.fail("parse note_relations request", err, nil)
	}
	if _, provided := argumentValue(input, "limit"); provided && limit < 1 {
		return s.fail("parse note_relations request", fmt.Errorf("argument \"limit\" must be greater than zero"), nil)
	}
	if section != "" && section != "nodes" && section != "edges" {
		return s.fail("parse note_relations request", fmt.Errorf("argument \"section\" must be one of nodes, edges"), nil)
	}
	if section == "" {
		// 分页参数只在分段模式下有意义：不带 section 时拒绝，避免「合法值被静默吞掉」。
		if _, provided := argumentValue(input, "limit"); provided {
			return s.fail("parse note_relations request", fmt.Errorf("argument \"limit\" requires section"), nil)
		}
		if _, provided := argumentValue(input, "offset"); provided {
			return s.fail("parse note_relations request", fmt.Errorf("argument \"offset\" requires section"), nil)
		}
	}

	params := map[string]any{"noteId": noteID}
	setInt(params, "radius", radius)
	setString(params, "direction", direction)
	raw, err := s.client.call(ctx, "hypercortex.refs.queryRelations", params)
	if err != nil {
		return s.fail("query note relations", classifyRelationError(err), map[string]any{"noteId": noteID})
	}
	var result refRelationResult
	if err := json.Unmarshal(raw, &result); err != nil {
		return s.fail("decode relations result", err, map[string]any{"noteId": noteID})
	}
	if result.Nodes == nil {
		result.Nodes = []refRelationNode{}
	}
	if result.Edges == nil {
		result.Edges = []refRelationEdge{}
	}
	facts := []resultFact{intFact("nodes", len(result.Nodes)), intFact("edges", len(result.Edges))}
	metadata := map[string]any{"noteId": noteID, "nodes": len(result.Nodes), "edges": len(result.Edges)}
	data := map[string]any{
		"noteId":    noteID,
		"radius":    effectiveRelationRadius(radius),
		"direction": firstNonEmpty(direction, "both"),
		"nodes":     result.Nodes,
		"edges":     result.Edges,
	}
	metadata["data"] = data
	if section == "" {
		return s.succeed(ActionNoteRelations, renderRelations(result, noteID, radius, direction), facts, metadata)
	}
	entries, label := relationSectionEntries(result, section)
	body, returned, nextOffset, budgetErr := renderRelationSection(s.maxOutput, noteID, radius, direction, entries, label, offset, limit)
	if budgetErr != nil {
		return s.fail("query note relations", budgetErr, map[string]any{"noteId": noteID, "section": section})
	}
	data["section"] = section
	data["offset"] = offset
	data["count"] = returned
	if nextOffset > 0 {
		data["nextOffset"] = nextOffset
	}
	return relationsSectionOutput(s, metadata, facts, section, body, returned, offset, nextOffset)
}

// classifyRelationError 把后端的引用方向校验失败统一归入 INVALID_ARGUMENT（退出码 2）：
// 后端结构化码优先，稳定中文文案兜底，其余错误（网络、权限等）原样透传。
func classifyRelationError(err error) error {
	if errorCode(err) == CodeUnknownRelationDirection {
		return coded(codeInvalidArgument, "%s；argument \"direction\" must be one of both, outgoing, incoming", err.Error())
	}
	if containsAnyText(err.Error(), "不支持的引用方向", "无效的引用方向", "引用方向必须", "unknown relation direction") {
		return coded(codeInvalidArgument, "%s；argument \"direction\" must be one of both, outgoing, incoming", err.Error())
	}
	return err
}

// effectiveRelationRadius 返回实际生效的地下半径：未指定时按接口缺省 1 跳。
func effectiveRelationRadius(radius int) int {
	if radius < 1 {
		return 1
	}
	return radius
}

// relationSectionEntries 把节点表或边表渲染为条目行，并给出该部分的中文名。
func relationSectionEntries(result refRelationResult, section string) ([]string, string) {
	switch section {
	case "nodes":
		entries := make([]string, 0, len(result.Nodes))
		for _, node := range result.Nodes {
			entries = append(entries, fmt.Sprintf("- %s（距离 %d）", node.NoteID, node.Distance))
		}
		return entries, "节点"
	default:
		entries := make([]string, 0, len(result.Edges))
		for _, edge := range result.Edges {
			entries = append(entries, "- "+formatRelationEdge(edge))
		}
		return entries, "边"
	}
}

// renderRelationSection 在正文预算内渲染分段窗口；返回正文、返回条数与下一条序号（无更多为 0）。
// 预算连分段头部都装不下时返回 OUTPUT_BUDGET_TOO_SMALL，绝不返回无法推进的 nextOffset。
func renderRelationSection(budget int, noteID string, radius int, direction string, entries []string, label string, offset int, limit int) (string, int, int, error) {
	total := len(entries)
	windowEnd := total
	if limit > 0 && offset+limit-1 < windowEnd {
		windowEnd = offset + limit - 1
	}
	packer := newLinePacker(budget)
	header := relationsHeaderLines(noteID, radius, direction)
	for _, line := range header {
		if !packer.tryAppend(line) {
			required := runeCount(strings.Join(header, "\n")) + outputBudgetMargin
			return "", 0, 0, budgetTooSmallError(budget, required)
		}
	}

	returned, lastIndex, err := renderRelationWindow(packer, header, entries, label, total, windowEnd, offset, budget)
	if err != nil {
		return "", 0, 0, err
	}
	nextOffset := 0
	if returned > 0 && lastIndex < total {
		nextOffset = lastIndex + 1
	}
	return packer.text(), returned, nextOffset, nil
}

// renderRelationWindow 在预算内追加分段标题与窗口条目；一行都放不下时返回预算过小错误。
func renderRelationWindow(packer *linePacker, header []string, entries []string, label string, total int, windowEnd int, offset int, budget int) (int, int, error) {
	if offset > total {
		packer.tryAppend(fmt.Sprintf("（共 %d 条，请求的起始序号 %d 超出范围）", total, offset))
		return 0, offset - 1, nil
	}
	end := windowEnd
	if end > total {
		end = total
	}
	returned := 0
	lastIndex := offset - 1
	if packer.tryAppend(fmt.Sprintf("### %s（共 %d）", label, total)) {
		for index := offset; index <= end; index++ {
			if !packer.tryAppend(entries[index-1]) {
				break
			}
			returned++
			lastIndex = index
		}
	}
	if returned == 0 {
		required := runeCount(strings.Join(append(header, fmt.Sprintf("### %s（共 %d）", label, total), entries[offset-1]), "\n")) + outputBudgetMargin
		return 0, 0, budgetTooSmallError(budget, required)
	}
	return returned, lastIndex, nil
}

func relationsSectionOutput(s session, metadata map[string]any, facts []resultFact, section string, body string, returned int, offset int, nextOffset int) ExecutionOutput {
	facts = append(facts, textFact("section", section), intFact("count", returned))
	metadata["section"] = section
	metadata["offset"] = offset
	metadata["count"] = returned
	if nextOffset > 0 {
		facts = append(facts, intFact("nextOffset", nextOffset), textFact("truncated", "true"))
		metadata["nextOffset"] = nextOffset
		metadata["truncated"] = true
	}
	return s.succeed(ActionNoteRelations, body, facts, metadata)
}

// relationRadiusLabel 渲染半径标签：缺省标注缺省值。
func relationRadiusLabel(radius int) string {
	if radius <= 0 {
		return "1（缺省）"
	}
	return fmt.Sprintf("%d", radius)
}

// orderedFaceIDs 按面顺序给出全部面标识；顺序表缺项的面按标识排序补齐。
func orderedFaceIDs(manifest noteManifest) []string {
	ids := make([]string, 0, len(manifest.Faces))
	seen := map[string]bool{}
	for _, faceID := range manifest.FaceOrder {
		if _, ok := manifest.Faces[faceID]; !ok || seen[faceID] {
			continue
		}
		seen[faceID] = true
		ids = append(ids, faceID)
	}
	rest := make([]string, 0, len(manifest.Faces))
	for faceID := range manifest.Faces {
		if !seen[faceID] {
			rest = append(rest, faceID)
		}
	}
	sort.Strings(rest)
	return append(ids, rest...)
}

func faceKindNames(kinds []faceKindInfo) []string {
	names := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		if trimmed := strings.TrimSpace(kind.Kind); trimmed != "" {
			names = append(names, trimmed)
		}
	}
	return names
}

func renderNoteSearch(result noteSearchResult, query string) string {
	var builder strings.Builder
	builder.WriteString("## 笔记搜索\n\n")
	if strings.TrimSpace(query) == "" {
		builder.WriteString("未指定关键词：按更新时间倒序列出笔记。\n\n")
	} else {
		builder.WriteString("关键词：" + oneLine(query) + "\n\n")
	}
	if len(result.Items) == 0 {
		builder.WriteString("未找到匹配的笔记。\n")
		return builder.String()
	}
	for index, hit := range result.Items {
		fmt.Fprintf(&builder, "%d. %s\n", index+1, firstNonEmpty(hit.Title, "未命名"))
		fmt.Fprintf(&builder, "   noteId: %s\n", hit.NoteID)
		fmt.Fprintf(&builder, "   dir: %s\n", hit.Dir)
		if stamp := displayTime(hit.UpdatedAtMs); stamp != "" {
			fmt.Fprintf(&builder, "   更新时间：%s（updatedAtMs=%d）\n", stamp, int64(hit.UpdatedAtMs))
		}
		if description := strings.TrimSpace(hit.Description); description != "" {
			fmt.Fprintf(&builder, "   简介：%s\n", oneLine(description))
		}
		if len(hit.NoteFields) > 0 {
			fmt.Fprintf(&builder, "   命中维度：%s\n", joinNonEmpty(hit.NoteFields))
		}
		for _, faceHit := range hit.FaceHits {
			label := firstNonEmpty(faceHit.Title, faceHit.Kind)
			fmt.Fprintf(&builder, "   面命中：%s《%s》（faceId=%s）%s\n", faceHit.Kind, label, faceHit.FaceID, oneLine(faceHit.Snippet))
		}
		builder.WriteString("\n")
	}
	return builder.String()
}

// noteSection 是续读视图中的一个面段落：正文按行拆分后全局连续编号。
type noteSection struct {
	index     int
	doc       noteFaceDoc
	lines     []string
	startLine int
}

// buildNoteSections 把各面正文拆成连续行流：面顺序不变，行号跨面连续；返回行流与总行数。
func buildNoteSections(docs []noteFaceDoc) ([]noteSection, int) {
	sections := make([]noteSection, 0, len(docs))
	line := 1
	for index, doc := range docs {
		lines := contentLines(doc)
		sections = append(sections, noteSection{index: index + 1, doc: doc, lines: lines, startLine: line})
		line += len(lines)
	}
	return sections, line - 1
}

// contentLines 把面正文拆成行：统一换行，并去掉文件末尾换行产生的空尾行。
func contentLines(doc noteFaceDoc) []string {
	if !doc.Exists {
		return nil
	}
	return textLines(doc.Content)
}

// textLines 把正文文本拆成行：统一换行，去掉文件末尾换行产生的空尾行。
func textLines(content string) []string {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.TrimSuffix(content, "\n")
	if content == "" {
		return nil
	}
	return strings.Split(content, "\n")
}

// faceWindowInfo 是面在续读行流中的结构化位置：startLine / endLine 为 1 基闭区间。
// 空面没有正文行，其行区间显式记为 0..0，绝不与下一个非空面的起始行重叠。
type faceWindowInfo struct {
	FaceID    string         `json:"faceId"`
	Kind      string         `json:"kind"`
	Title     string         `json:"title"`
	Empty     bool           `json:"empty"`
	Settings  map[string]any `json:"settings"`
	StartLine int            `json:"startLine"`
	EndLine   int            `json:"endLine"`
}

func faceWindowInfos(sections []noteSection) []faceWindowInfo {
	out := make([]faceWindowInfo, 0, len(sections))
	for _, section := range sections {
		settings := section.doc.Face.Settings
		if settings == nil {
			settings = map[string]any{}
		}
		info := faceWindowInfo{
			FaceID:   firstNonEmpty(section.doc.Face.ID, section.doc.ID),
			Kind:     section.doc.Face.Kind,
			Title:    section.doc.Face.Title,
			Empty:    len(section.lines) == 0,
			Settings: settings,
		}
		// 空面不占正文行：行区间记为 0..0（空区间），
		// 非空面保留连续 1 基行号，二者互不重叠。
		if !info.Empty {
			info.StartLine = section.startLine
			info.EndLine = section.startLine + len(section.lines) - 1
		}
		out = append(out, info)
	}
	return out
}

// outputBudgetMargin 是「最小可读预算」之外预留的余量：让续读窗口还能再装一两行正文。
const outputBudgetMargin = 32

// bodyWindow 是一次续读窗口的渲染结果。
type bodyWindow struct {
	Body            string
	Returned        int
	NextOffset      int
	RawContent      string
	BlankOnly       bool
	BudgetErr       error
	SuggestedBudget int
	rawLines        []string
}

// renderBodyWindow 在正文预算内渲染 [offset, 窗口末] 的行窗口：
//   - 头部装不下，或合法窗口内一行正文都装不下时，返回 OUTPUT_BUDGET_TOO_SMALL，
//     绝不返回 <= offset 的 nextOffset（否则调用方会死循环）；
//   - 空面显式渲染段落头 +（空），保证渲染的面标题数与面总数一致；
//   - offset 超出正文范围时在正文中明确写出总行数。
func renderBodyWindow(headerLines []string, sections []noteSection, total int, offset int, limit int, budget int, emptyBodyText string) bodyWindow {
	packer := newLinePacker(budget)
	for _, line := range headerLines {
		if !packer.tryAppend(line) {
			return budgetWindowFailure(headerLines, sections, total, offset, limit, budget)
		}
	}

	windowEnd := total
	if limit > 0 && offset+limit-1 < windowEnd {
		windowEnd = offset + limit - 1
	}

	if total == 0 || offset > total {
		return renderEmptyBodyWindow(packer, headerLines, sections, total, offset, limit, budget, emptyBodyText)
	}

	result := bodyWindow{}
	lastLine := offset - 1
	blankOnly := true
	finalWindow := windowEnd >= total
	for _, section := range sections {
		if len(section.lines) == 0 {
			// 空面没有正文行，以下一条正文行号为其逻辑锚点：锚点落入窗口时显式渲染；
			// 读到最后（含把整篇读完的末窗口）时，末尾空面也一并渲染。
			if !emptySectionVisible(section.startLine, offset, windowEnd, total, finalWindow) {
				continue
			}
			if !packer.tryAppend(sectionHeader(section, len(sections), false)) || !packer.tryAppend("（空）") {
				break
			}
			continue
		}
		sectionEnd := section.startLine + len(section.lines) - 1
		interStart := max(offset, section.startLine)
		interEnd := min(windowEnd, sectionEnd)
		if interStart > interEnd {
			continue
		}
		if !packer.tryAppend(sectionHeader(section, len(sections), interStart > section.startLine)) {
			break
		}
		appendedLast, full := appendSectionContent(packer, section, interStart, interEnd, &result, &blankOnly)
		if appendedLast >= interStart {
			lastLine = appendedLast
		}
		if !full {
			break
		}
	}

	if result.Returned == 0 {
		return budgetWindowFailure(headerLines, sections, total, offset, limit, budget)
	}
	result.Body = packer.text()
	result.RawContent = strings.Join(result.rawLines, "\n")
	result.BlankOnly = blankOnly
	if lastLine < total {
		result.NextOffset = lastLine + 1
	}
	return result
}

// emptySectionVisible 判断空面的逻辑锚点是否落在当前窗口内：
// 末窗口额外包含紧邻正文末尾的空面，保证整篇读完时空面不被漏掉。
func emptySectionVisible(anchor int, offset int, windowEnd int, total int, finalWindow bool) bool {
	if anchor < offset {
		return false
	}
	if anchor <= windowEnd {
		return true
	}
	return finalWindow && anchor <= total+1
}

// appendSectionContent 追加一个面在窗口内的正文行；返回最后写入的全局行号与是否完整写入。
func appendSectionContent(packer *linePacker, section noteSection, interStart int, interEnd int, result *bodyWindow, blankOnly *bool) (int, bool) {
	lastLine := interStart - 1
	for global := interStart; global <= interEnd; global++ {
		line := section.lines[global-section.startLine]
		if !packer.tryAppend(line) {
			return lastLine, false
		}
		result.Returned++
		if *blankOnly && strings.TrimSpace(line) != "" {
			*blankOnly = false
		}
		result.rawLines = append(result.rawLines, line)
		lastLine = global
	}
	return lastLine, true
}

// renderEmptyBodyWindow 渲染空笔记或越界窗口：
// 空笔记仍逐个渲染空面段落头，保证面标题数与面总数一致；
// 结束语装不下说明预算连「无正文可读」都表达不了，按预算过小快速失败。
func renderEmptyBodyWindow(packer *linePacker, headerLines []string, sections []noteSection, total int, offset int, limit int, budget int, emptyBodyText string) bodyWindow {
	if total > 0 {
		if !packer.tryAppend(outOfRangeText(total, offset)) {
			return budgetWindowFailure(headerLines, sections, total, offset, limit, budget)
		}
		return bodyWindow{Body: packer.text()}
	}
	for _, section := range sections {
		if !packer.tryAppend(sectionHeader(section, len(sections), false)) || !packer.tryAppend("（空）") {
			return budgetWindowFailure(headerLines, sections, total, offset, limit, budget)
		}
	}
	if !packer.tryAppend(emptyBodyText) {
		return budgetWindowFailure(headerLines, sections, total, offset, limit, budget)
	}
	return bodyWindow{Body: packer.text()}
}

// outOfRangeText 是 offset 超出正文范围时的明确说明：写出总行数与请求起点。
func outOfRangeText(total int, offset int) string {
	return fmt.Sprintf("（共 %d 行，请求的起始行 %d 超出范围）", total, offset)
}

func budgetWindowFailure(headerLines []string, sections []noteSection, total int, offset int, limit int, budget int) bodyWindow {
	required := minimalProgressChars(headerLines, sections, total, offset, limit) + outputBudgetMargin
	return bodyWindow{BudgetErr: budgetTooSmallError(budget, required), SuggestedBudget: required}
}

// minimalProgressChars 计算「头部 + 面段落头 + 一行正文」的最小字符数：
// 低于该预算时任何续读窗口都无法推进，属于必须快速失败的预算错误。
func minimalProgressChars(headerLines []string, sections []noteSection, total int, offset int, limit int) int {
	lines := append([]string{}, headerLines...)
	if total > 0 && offset <= total {
		windowEnd := total
		if limit > 0 && offset+limit-1 < windowEnd {
			windowEnd = offset + limit - 1
		}
		for _, section := range sections {
			if len(section.lines) == 0 {
				continue
			}
			sectionEnd := section.startLine + len(section.lines) - 1
			interStart := max(offset, section.startLine)
			interEnd := min(windowEnd, sectionEnd)
			if interStart > interEnd {
				continue
			}
			lines = append(lines, sectionHeader(section, len(sections), interStart > section.startLine), section.lines[interStart-section.startLine])
			break
		}
	}
	return runeCount(strings.Join(lines, "\n"))
}

// budgetTooSmallError 构造 OUTPUT_BUDGET_TOO_SMALL：明确告知当前预算、最小可读预算与修复方式。
func budgetTooSmallError(budget int, suggested int) error {
	return coded(codeOutputBudgetTooSmall,
		"--max-output-chars 预算过小：当前预算 %d 字符，头部元信息与最小正文片段至少需要 %d 字符；请将 --max-output-chars 调整到至少 %d",
		budget, suggested-outputBudgetMargin, suggested)
}

// runeCount 统计文本的字符数（rune 数），与输出预算口径一致。
func runeCount(text string) int {
	return len([]rune(text))
}

// readWindowArgs 解析并校验续读窗口参数：offset 为 1 基行号（默认 1），limit 为本次最多行数（默认不限）。
func readWindowArgs(input ExecutionInput) (int, int, error) {
	offset, err := intArg(input, "offset")
	if err != nil {
		return 0, 0, err
	}
	if _, provided := argumentValue(input, "offset"); provided && offset < 1 {
		return 0, 0, fmt.Errorf("argument \"offset\" must be greater than zero")
	}
	if offset < 1 {
		offset = 1
	}
	limit, err := intArg(input, "limit")
	if err != nil {
		return 0, 0, err
	}
	if _, provided := argumentValue(input, "limit"); provided && limit < 1 {
		return 0, 0, fmt.Errorf("argument \"limit\" must be greater than zero")
	}
	return offset, limit, nil
}

// noteHeaderLines 给出笔记头部：从头读给完整信息；续读只给一行定位头，省正文预算。
func noteHeaderLines(manifest noteManifest, dir string, total int, offset int) []string {
	title := firstNonEmpty(manifest.Title, "未命名")
	if offset > 1 {
		return []string{fmt.Sprintf("## 笔记：%s（续读自第 %d 行，共 %d 行）", title, offset, total)}
	}
	lines := []string{fmt.Sprintf("## 笔记：%s", title), ""}
	lines = append(lines, "- id："+manifest.ID, "- dir："+dir)
	if stamp := displayTime(manifest.CreatedAtMs); stamp != "" {
		line := "- 创建：" + stamp
		if updated := displayTime(manifest.UpdatedAtMs); updated != "" {
			line += " ｜ 更新：" + updated
		}
		lines = append(lines, line)
	}
	if manifest.UpdatedAtMs > 0 {
		lines = append(lines, fmt.Sprintf("- 版本（updatedAtMs）：%d", int64(manifest.UpdatedAtMs)))
	}
	if len(manifest.Tags) > 0 {
		lines = append(lines, "- 标签："+strings.Join(manifest.Tags, "、"))
	}
	if description := strings.TrimSpace(manifest.Description); description != "" {
		lines = append(lines, "- 简介："+oneLine(description))
	}
	lines = append(lines, fmt.Sprintf("- 正文：共 %d 行", total))
	return lines
}

// sectionHeader 给出面段落头；续读窗口从面中间开始时标注「（续）」；
// 面设置非空时在同一行尾部附上设置内容，保证写入的面设置可被读回验证。
func sectionHeader(section noteSection, totalFaces int, continued bool) string {
	face := section.doc.Face
	suffix := ""
	if continued {
		suffix = "（续）"
	}
	header := fmt.Sprintf("### 面 %d/%d：%s（kind=%s，faceId=%s）%s", section.index, totalFaces, firstNonEmpty(face.Title, face.ID), face.Kind, face.ID, suffix)
	if settings := renderFaceSettingsText(face.Settings); settings != "" {
		header += " ｜ 设置：" + settings
	}
	return header
}

// relationsHeaderLines 给出引用关系的统一头部：整体返回与分段模式共用同一格式。
func relationsHeaderLines(noteID string, radius int, direction string) []string {
	return []string{
		"## 引用关系",
		fmt.Sprintf("- 关注点：%s ｜ 半径：%s ｜ 方向：%s", noteID, relationRadiusLabel(radius), firstNonEmpty(direction, "both（缺省）")),
	}
}

func renderRelations(result refRelationResult, noteID string, radius int, direction string) string {
	var builder strings.Builder
	for _, line := range relationsHeaderLines(noteID, radius, direction) {
		builder.WriteString(line)
		builder.WriteString("\n")
	}
	fmt.Fprintf(&builder, "### 节点（共 %d）\n", len(result.Nodes))
	for _, node := range result.Nodes {
		fmt.Fprintf(&builder, "- %s（距离 %d）\n", node.NoteID, node.Distance)
	}
	builder.WriteString("\n")
	fmt.Fprintf(&builder, "### 边（共 %d）\n", len(result.Edges))
	for _, edge := range result.Edges {
		fmt.Fprintf(&builder, "- %s\n", formatRelationEdge(edge))
	}
	return builder.String()
}

// formatRelationEdge 渲染一条引用边：来源面带 → 目标笔记（可选目标面）。
func formatRelationEdge(edge refRelationEdge) string {
	from := edge.FromNoteID
	if edge.FromFaceID != "" {
		from += "（faceId=" + edge.FromFaceID + "）"
	}
	to := edge.ToNoteID
	if edge.ToFaceID != "" {
		to += "（faceId=" + edge.ToFaceID + "）"
	}
	return from + " → " + to
}

// resolveNoteDir 统一 dir / noteId 寻址：dir 优先；只给 noteId 时经搜索索引精确解析目录。
func (s session) resolveNoteDir(ctx context.Context, input ExecutionInput) (string, error) {
	dir, err := stringArg(input, "dir", false)
	if err != nil {
		return "", err
	}
	if dir != "" {
		return dir, nil
	}
	noteID, err := stringArg(input, "noteId", false)
	if err != nil {
		return "", err
	}
	if noteID == "" {
		return "", fmt.Errorf("argument \"dir\" is required（也可改用 --note-id 由搜索索引精确解析目录）")
	}
	return s.resolveDirByNoteID(ctx, noteID)
}

// resolveNoteID 统一 noteId / dir 寻址：noteId 优先；只给 dir 时读取笔记清单取 noteId。
func (s session) resolveNoteID(ctx context.Context, input ExecutionInput) (string, error) {
	noteID, err := stringArg(input, "noteId", false)
	if err != nil {
		return "", err
	}
	if noteID != "" {
		return noteID, nil
	}
	dir, err := stringArg(input, "dir", false)
	if err != nil {
		return "", err
	}
	if dir == "" {
		return "", fmt.Errorf("argument \"noteId\" is required（也可改用 --dir 由笔记清单解析 noteId）")
	}
	manifest, err := s.loadManifest(ctx, dir)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(manifest.ID) == "" {
		return "", fmt.Errorf("笔记清单缺少 id：%s", dir)
	}
	return manifest.ID, nil
}

// resolveDirByNoteID 通过搜索索引按笔记 id 精确解析目录；找不到时报 NOTE_NOT_FOUND。
func (s session) resolveDirByNoteID(ctx context.Context, noteID string) (string, error) {
	const pageSize = 100
	offset := 0
	for {
		raw, err := s.client.call(ctx, "hypercortex.search.query", map[string]any{
			"query":  noteID,
			"limit":  pageSize,
			"offset": offset,
		})
		if err != nil {
			return "", err
		}
		var result noteSearchResult
		if err := json.Unmarshal(raw, &result); err != nil {
			return "", fmt.Errorf("解析搜索索引结果失败：%w", err)
		}
		for _, item := range result.Items {
			if item.NoteID == noteID {
				return item.Dir, nil
			}
		}
		offset += len(result.Items)
		if len(result.Items) == 0 || offset >= result.Total {
			break
		}
	}
	return "", coded(codeNoteNotFound, "笔记不存在：%s（已按笔记 id 在搜索索引中精确查找）", noteID)
}

// loadManifest 读取笔记清单（不存在时由后端报错）：只读，不产生任何写入副作用。
func (s session) loadManifest(ctx context.Context, dir string) (*noteManifest, error) {
	raw, err := s.client.call(ctx, "hypercortex.notes.loadManifest", map[string]any{"packageDir": dir})
	if err != nil {
		return nil, err
	}
	var manifest noteManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, err
	}
	return &manifest, nil
}

// loadFaceDoc 读取单个面的文档（清单 + 正文）。
func (s session) loadFaceDoc(ctx context.Context, dir string, faceID string) (noteFaceDoc, error) {
	raw, err := s.client.call(ctx, "hypercortex.notes.loadFace", map[string]any{"packageDir": dir, "faceId": faceID})
	if err != nil {
		return noteFaceDoc{}, err
	}
	var doc noteFaceDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return noteFaceDoc{}, err
	}
	return doc, nil
}

// nonNilStrings 把 nil 字符串切片归一为空切片：JSON 输出中保持 [] 而非 null。
func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
