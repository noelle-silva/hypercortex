package hypcore

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// list_favorites 的渐进式展开：范围（folderId）、深度（depth）、骨架（foldersOnly）、
// 字段裁剪（fields）与标签过滤（tags）彼此正交，每个参数只表达一个维度；
// 无任何范围 / 筛选参数时保持完整全量输出，向后兼容既有调用方。

// favoriteListFieldNames 是 --fields 的合法字段清单（也是错误提示的事实源）。
var favoriteListFieldNames = []string{"title", "id", "tags", "desc", "folder-desc"}

// favoriteListFields 是按字段裁剪后的展示开关。
type favoriteListFields struct {
	Title      bool
	ID         bool
	Tags       bool
	Desc       bool
	FolderDesc bool
}

// favoriteListFieldsDefault 返回缺省字段集：标题、标识与收藏夹说明。
func favoriteListFieldsDefault() favoriteListFields {
	return favoriteListFields{Title: true, ID: true, FolderDesc: true}
}

// favoriteListOptions 是一次 list_favorites 的全部展开参数。
type favoriteListOptions struct {
	FolderID       string
	FolderIDSet    bool
	Depth          int // 小于 0 表示不限深度
	DepthSet       bool
	FoldersOnly    bool
	FoldersOnlySet bool
	Fields         favoriteListFields
	FieldsSet      bool
	Tags           []string
}

// scoped 表示本次调用是否传入了任何范围 / 筛选参数：
// 只有传入时才把 JSON 的 folders / refsByFolderId / notesById 裁剪到可见范围。
func (opts favoriteListOptions) scoped() bool {
	return opts.FolderIDSet || opts.DepthSet || opts.FoldersOnly || len(opts.Tags) > 0
}

// parseFavoriteListOptions 解析并校验 list_favorites 的动作参数。
func parseFavoriteListOptions(input ExecutionInput) (favoriteListOptions, error) {
	opts := favoriteListOptions{Depth: -1, Fields: favoriteListFieldsDefault()}
	folderID, err := stringArg(input, "folderId", false)
	if err != nil {
		return opts, err
	}
	if folderID != "" {
		opts.FolderID = folderID
		opts.FolderIDSet = true
	}
	if _, provided := argumentValue(input, "depth"); provided {
		depth, err := intArg(input, "depth")
		if err != nil {
			return opts, err
		}
		if depth < 0 {
			return opts, coded(codeInvalidArgument, "argument \"depth\" must be zero or a positive integer")
		}
		opts.Depth = depth
		opts.DepthSet = true
	}
	foldersOnly, err := boolArg(input, "foldersOnly")
	if err != nil {
		return opts, err
	}
	if _, provided := argumentValue(input, "foldersOnly"); provided {
		opts.FoldersOnly = foldersOnly
		opts.FoldersOnlySet = true
	}
	rawFields, err := stringListArg(input, "fields")
	if err != nil {
		return opts, err
	}
	fields, fieldsSet, err := parseFavoriteListFields(rawFields)
	if err != nil {
		return opts, err
	}
	opts.Fields = fields
	opts.FieldsSet = fieldsSet
	rawTags, err := stringListArg(input, "tags")
	if err != nil {
		return opts, err
	}
	opts.Tags = uniqueFavoriteListValues(rawTags)
	return opts, nil
}

// parseFavoriteListFields 校验 --fields 字段名：非法字段快速失败并列出合法清单。
func parseFavoriteListFields(values []string) (favoriteListFields, bool, error) {
	items := uniqueFavoriteListValues(values)
	if len(items) == 0 {
		return favoriteListFieldsDefault(), false, nil
	}
	fields := favoriteListFields{}
	for _, name := range items {
		switch name {
		case "title":
			fields.Title = true
		case "id":
			fields.ID = true
		case "tags":
			fields.Tags = true
		case "desc":
			fields.Desc = true
		case "folder-desc":
			fields.FolderDesc = true
		default:
			return favoriteListFields{}, true, coded(codeInvalidArgument,
				"未知字段：%q；合法字段：%s", name, strings.Join(favoriteListFieldNames, "、"))
		}
	}
	return fields, true, nil
}

// favoriteListFieldNamesEnabled 按稳定顺序给出已启用字段名，用于 JSON 回显。
func favoriteListFieldNamesEnabled(fields favoriteListFields) []string {
	names := make([]string, 0, len(favoriteListFieldNames))
	if fields.Title {
		names = append(names, "title")
	}
	if fields.ID {
		names = append(names, "id")
	}
	if fields.Tags {
		names = append(names, "tags")
	}
	if fields.Desc {
		names = append(names, "desc")
	}
	if fields.FolderDesc {
		names = append(names, "folder-desc")
	}
	return names
}

// expandFavoriteListValues 展开列表值：数组元素内的半角逗号 / 全角逗号 / 顿号同样视为分隔符。
// CLI 的重复传参由 splitRepeatableList 先行展开，这里保证动作直连时口径一致。
func expandFavoriteListValues(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		for _, part := range strings.FieldsFunc(value, isFavoriteListSeparator) {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				out = append(out, trimmed)
			}
		}
	}
	return out
}

// isFavoriteListSeparator 判定列表值分隔符：半角逗号、全角逗号与顿号。
func isFavoriteListSeparator(r rune) bool {
	return r == ',' || r == '，' || r == '、'
}

// uniqueFavoriteListValues 展开并去重（保持首次出现顺序）。
func uniqueFavoriteListValues(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, item := range expandFavoriteListValues(values) {
		if seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

// favoriteCounts 是一个收藏夹的直属 / 递归计数。
type favoriteCounts struct {
	DirectNotes   int
	DirectFolders int
	DirectAssets  int
	TotalNotes    int
	TotalFolders  int
	TotalAssets   int
}

// favoriteListNode 是本次实际可见的收藏夹节点。
// Folded 表示节点自身可见、但其整棵子树被 --depth 折叠（内容不进入正文与 JSON）。
type favoriteListNode struct {
	FolderID string
	Found    bool
	Folded   bool
	Fold     favoriteCounts
	// Refs 是展开节点按文档顺序保留的可见条目；折叠节点不展开内容。
	Refs []favoriteItemRef
}

// favoriteListView 承载一次 list_favorites 的过滤上下文：
// 标签交集条件、按需拉取的笔记索引与子树计数缓存。
type favoriteListView struct {
	doc           favoritesDoc
	notes         map[string]noteMeta
	indexLoaded   bool
	tags          []string
	assetsVisible bool

	nodes        map[string]*favoriteListNode
	repeatRefIDs map[string]bool
	countCache   map[string]favoriteCounts
	countStack   map[string]bool
	matchCache   map[string]bool
	matchStack   map[string]bool
}

func newFavoriteListView(doc favoritesDoc, opts favoriteListOptions) *favoriteListView {
	return &favoriteListView{
		doc:  doc,
		tags: opts.Tags,
		// 骨架模式不列附件，统计口径同样不把附件计入折叠摘要。
		assetsVisible: len(opts.Tags) == 0 && !opts.FoldersOnly,
		nodes:         map[string]*favoriteListNode{},
		repeatRefIDs:  map[string]bool{},
		countCache:    map[string]favoriteCounts{},
		countStack:    map[string]bool{},
		matchCache:    map[string]bool{},
		matchStack:    map[string]bool{},
	}
}

// noteState 返回一篇被收藏笔记的索引元数据、存在性以及是否通过标签过滤。
func (v *favoriteListView) noteState(noteID string) (noteMeta, bool, bool) {
	meta, ok := v.notes[noteID]
	if !ok {
		// 无索引数据（如 folders-only 不拉索引）时按「未加载」处理：存在性未知，
		// 标签过滤必然不匹配；无标签过滤时条目照常可见。
		return noteMeta{ID: noteID}, false, len(v.tags) == 0
	}
	if len(v.tags) == 0 {
		return meta, true, true
	}
	return meta, true, noteHasAllTags(meta.Tags, v.tags)
}

// noteHasAllTags 判断笔记标签是否包含全部指定标签（AND 交集）。
func noteHasAllTags(tags []string, required []string) bool {
	if len(required) == 0 {
		return true
	}
	for _, want := range required {
		found := false
		for _, tag := range tags {
			if strings.TrimSpace(tag) == want {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// folderHasMatchingNote 判断收藏夹子树中是否存在匹配标签的笔记：
// 标签过滤据此剪除没有任何匹配笔记的空分支。
func (v *favoriteListView) folderHasMatchingNote(folderID string) bool {
	if len(v.tags) == 0 {
		return true
	}
	if matched, ok := v.matchCache[folderID]; ok {
		return matched
	}
	if v.matchStack[folderID] {
		// 环引用防护：同一路径上的重复访问不贡献新匹配。
		return false
	}
	v.matchStack[folderID] = true
	matched := false
	for _, ref := range v.doc.RefsByFolderID[folderID] {
		switch strings.TrimSpace(ref.Kind) {
		case "note":
			if _, _, visible := v.noteState(ref.TargetID); visible {
				matched = true
			}
		case "folder":
			target := strings.TrimSpace(ref.TargetID)
			if _, ok := v.doc.Folders[target]; !ok {
				continue
			}
			if v.folderHasMatchingNote(target) {
				matched = true
			}
		}
		if matched {
			break
		}
	}
	delete(v.matchStack, folderID)
	v.matchCache[folderID] = matched
	return matched
}

// folderVisible 判断收藏夹本身是否进入可见树：标签过滤下只保留有匹配笔记的分支。
func (v *favoriteListView) folderVisible(folderID string) bool {
	return v.folderHasMatchingNote(folderID)
}

// counts 返回收藏夹的直属 / 递归计数（不含收藏夹自身）；标签过滤下只统计匹配的笔记
// 与仍有匹配笔记的分支。带环引用防护与缓存，避免重复遍历。
func (v *favoriteListView) counts(folderID string) favoriteCounts {
	if cached, ok := v.countCache[folderID]; ok {
		return cached
	}
	if v.countStack[folderID] {
		return favoriteCounts{}
	}
	v.countStack[folderID] = true
	counts := favoriteCounts{}
	for _, ref := range v.doc.RefsByFolderID[folderID] {
		switch strings.TrimSpace(ref.Kind) {
		case "note":
			_, exists, visible := v.noteState(ref.TargetID)
			if !visible {
				continue
			}
			// 已加载索引时只统计真实存在的笔记：断链引用不是「篇数」。
			// 未加载索引（folders-only 无标签过滤）时无从校验存在性，按引用计数。
			if v.indexLoaded && !exists {
				continue
			}
			counts.DirectNotes++
			counts.TotalNotes++
		case "asset":
			if !v.assetsVisible {
				continue
			}
			counts.DirectAssets++
			counts.TotalAssets++
		case "folder":
			target := strings.TrimSpace(ref.TargetID)
			if _, ok := v.doc.Folders[target]; !ok {
				continue
			}
			if !v.folderVisible(target) {
				continue
			}
			child := v.counts(target)
			counts.DirectFolders++
			counts.TotalFolders += 1 + child.TotalFolders
			counts.TotalNotes += child.TotalNotes
			counts.TotalAssets += child.TotalAssets
		}
	}
	delete(v.countStack, folderID)
	v.countCache[folderID] = counts
	return counts
}

// buildVisibleTree 从起始收藏夹构建可见节点树：标签过滤剪枝、深度折叠，
// 折叠节点记录其整棵子树的统计摘要。
func (v *favoriteListView) buildVisibleTree(startID string, opts favoriteListOptions) {
	v.buildNode(startID, 0, opts)
}

func (v *favoriteListView) buildNode(folderID string, depth int, opts favoriteListOptions) *favoriteListNode {
	folder, ok := v.doc.Folders[folderID]
	if !ok {
		node := &favoriteListNode{FolderID: folderID, Found: false}
		v.nodes[folderID] = node
		return node
	}
	node := &favoriteListNode{FolderID: folder.ID, Found: true}
	v.nodes[folderID] = node
	expanded := opts.Depth < 0 || depth < opts.Depth
	if !expanded {
		node.Folded = true
		node.Fold = v.counts(folderID)
		return node
	}
	for _, ref := range v.doc.RefsByFolderID[folderID] {
		switch strings.TrimSpace(ref.Kind) {
		case "folder":
			target := strings.TrimSpace(ref.TargetID)
			if _, ok := v.doc.Folders[target]; !ok {
				// 断链的收藏夹引用照常展示占位，由渲染层标注「未找到」。
				node.Refs = append(node.Refs, ref)
				continue
			}
			if !v.folderVisible(target) {
				continue
			}
			node.Refs = append(node.Refs, ref)
			if _, placed := v.nodes[target]; placed {
				v.repeatRefIDs[ref.ID] = true
				continue
			}
			v.buildNode(target, depth+1, opts)
		case "note":
			if _, _, visible := v.noteState(ref.TargetID); !visible {
				continue
			}
			node.Refs = append(node.Refs, ref)
		case "asset":
			if !v.assetsVisible {
				continue
			}
			node.Refs = append(node.Refs, ref)
		default:
			node.Refs = append(node.Refs, ref)
		}
	}
	return node
}

// runListFavorites 查看收藏夹结构与其内容：支持范围、深度、骨架、字段与标签过滤，
// 且无参数调用保持完整全量输出。
func runListFavorites(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionListFavorites)
	if err != nil {
		return failure("open hyp session", err, ActionListFavorites, "", nil)
	}
	opts, err := parseFavoriteListOptions(input)
	if err != nil {
		return s.fail("parse list_favorites request", err, nil)
	}
	raw, err := s.client.call(ctx, "hypercortex.favorites.tryLoad", map[string]any{})
	if err != nil {
		return s.fail("list favorites", err, nil)
	}
	var doc favoritesDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return s.fail("decode favorites result", err, nil)
	}
	if doc.RootFolderID == "" && len(doc.Folders) == 0 {
		// 未初始化仓库里不存在任何收藏夹：显式指定的起点必须如实报不存在。
		if opts.FolderIDSet {
			return s.fail("list favorites", coded(CodeFolderNotFound, "收藏夹不存在：%s", opts.FolderID), map[string]any{"folderId": opts.FolderID})
		}
		return s.succeed(ActionListFavorites,
			"## 收藏夹\n\n该仓库尚未初始化收藏夹。\n",
			[]resultFact{intFact("folders", 0), intFact("items", 0)},
			map[string]any{"folderCount": 0, "itemCount": 0, "data": emptyFavoritesDocData()})
	}
	startID := firstNonEmpty(opts.FolderID, doc.RootFolderID, "root")
	if _, ok := doc.Folders[startID]; !ok {
		return s.fail("list favorites", coded(CodeFolderNotFound, "收藏夹不存在：%s", startID), map[string]any{"folderId": startID})
	}

	view := newFavoriteListView(doc, opts)
	// 只有真正需要展示 / 过滤 / 校验笔记时才拉取笔记索引：
	// folders-only 且无标签过滤时，计数完全来自收藏夹文档自身，无需额外 RPC。
	noteIDs := collectFavoriteNoteRefs(doc, startID)
	needsIndex := len(noteIDs) > 0 && (!opts.FoldersOnly || len(opts.Tags) > 0)
	if needsIndex {
		index, err := fetchRepoNoteIndex(ctx, s.client)
		if err != nil {
			return s.fail("list favorites", fmt.Errorf("加载笔记索引失败：%w", err), nil)
		}
		view.notes = index
		view.indexLoaded = true
		if opts.Fields.Tags || len(opts.Tags) > 0 {
			if err := s.fillNoteTagsFromManifests(ctx, view, noteIDs); err != nil {
				return s.fail("list favorites", err, nil)
			}
		}
	}

	view.buildVisibleTree(startID, opts)
	root := view.nodes[startID]
	payload, folderCount, itemCount := view.render(startID, opts)
	data := view.data(root, opts)
	facts := []resultFact{intFact("folders", folderCount), intFact("items", itemCount)}
	if len(opts.Tags) > 0 {
		facts = append(facts, textFact("tags", strings.Join(opts.Tags, ",")))
	}
	if opts.FoldersOnly {
		facts = append(facts, textFact("foldersOnly", "true"))
	}
	metadata := map[string]any{
		"folderCount": folderCount,
		"itemCount":   itemCount,
		"data":        data,
	}
	if doc.UpdatedAtMs > 0 {
		metadata["updatedAtMs"] = int64(doc.UpdatedAtMs)
	}
	folded := view.foldedFolderData()
	if len(folded) > 0 {
		metadata["foldedFolders"] = folded
	}
	return s.succeedWithHint(ActionListFavorites, payload, favoritesTruncationHint, facts, metadata)
}

// favoritesTruncationHint 是正文被输出预算截断时的可行动提示：引导调用方缩小范围。
const favoritesTruncationHint = "\n（输出已截断：可用 --depth <N> 限制展开层级、--folders-only 只看骨架，或 --folder-id <ID> 从子收藏夹开始）\n"

// collectFavoriteNoteRefs 收集起始收藏夹范围内引用的笔记 id（去重，防环）。
func collectFavoriteNoteRefs(doc favoritesDoc, startID string) []string {
	seenFolders := map[string]bool{}
	seenNotes := map[string]bool{}
	out := []string{}
	var walk func(folderID string)
	walk = func(folderID string) {
		if seenFolders[folderID] {
			return
		}
		seenFolders[folderID] = true
		for _, ref := range doc.RefsByFolderID[folderID] {
			switch strings.TrimSpace(ref.Kind) {
			case "note":
				if id := strings.TrimSpace(ref.TargetID); id != "" && !seenNotes[id] {
					seenNotes[id] = true
					out = append(out, id)
				}
			case "folder":
				if _, ok := doc.Folders[strings.TrimSpace(ref.TargetID)]; ok {
					walk(strings.TrimSpace(ref.TargetID))
				}
			}
		}
	}
	walk(startID)
	return out
}

// fillNoteTagsFromManifests 旧服务端兼容：索引响应没有 tags 字段（nil）时，
// 仅在本次确实需要标签（展示了 tags 字段或按标签过滤）时回退读取一次清单。
// 新版服务端始终返回非 nil 的 tags 数组，零额外 RPC；清单读取失败绝不吞掉。
func (s session) fillNoteTagsFromManifests(ctx context.Context, view *favoriteListView, noteIDs []string) error {
	for _, noteID := range noteIDs {
		meta, ok := view.notes[noteID]
		if !ok || meta.Tags != nil {
			continue
		}
		dir := strings.TrimSpace(meta.Dir)
		if dir == "" {
			return fmt.Errorf("笔记索引缺少目录，无法读取标签：%s", noteID)
		}
		manifest, err := s.loadManifest(ctx, dir)
		if err != nil {
			return fmt.Errorf("读取笔记清单失败（%s）：%w", noteID, err)
		}
		meta.Tags = nonNilStrings(manifest.Tags)
		view.notes[noteID] = meta
	}
	return nil
}

// render 渲染收藏夹树正文，并返回收藏夹数与内容条目数。
// 缩进规则保持既有语义：根标题是 `### 标题`，根的直接子条目不缩进；
// 深度 d>=1 的收藏夹节点缩进 2*(d-1) 个空格，其直接子条目再多缩进一层。
func (v *favoriteListView) render(startID string, opts favoriteListOptions) (string, int, int) {
	renderer := favoriteTreeRenderer{view: v, opts: opts}
	renderer.builder.WriteString("## 收藏夹\n\n")
	if v.doc.UpdatedAtMs > 0 {
		fmt.Fprintf(&renderer.builder, "版本（updatedAtMs）：%d\n\n", int64(v.doc.UpdatedAtMs))
	}
	root := v.nodes[startID]
	if root == nil {
		renderer.builder.WriteString("该收藏夹不存在。\n")
		return renderer.builder.String(), 0, 0
	}
	renderer.walk(root, 0)
	return renderer.builder.String(), renderer.folderCount, renderer.itemCount
}

// favoriteTreeRenderer 承载一次收藏夹树渲染的可变状态：输出缓冲、计数与渲染选项。
type favoriteTreeRenderer struct {
	view        *favoriteListView
	opts        favoriteListOptions
	builder     strings.Builder
	folderCount int
	itemCount   int
}

func (renderer *favoriteTreeRenderer) walk(node *favoriteListNode, depth int) {
	indent, childIndent := favoriteTreeIndents(depth)
	if !node.Found {
		fmt.Fprintf(&renderer.builder, "%s- 收藏夹：%s（未找到）\n", indent, node.FolderID)
		return
	}
	renderer.folderCount++
	line := renderer.folderLine(node)
	if depth == 0 {
		fmt.Fprintf(&renderer.builder, "### %s\n\n", line)
	} else {
		fmt.Fprintf(&renderer.builder, "%s- 收藏夹：%s\n", indent, line)
	}
	if renderer.opts.Fields.FolderDesc {
		if description := strings.TrimSpace(renderer.view.doc.Folders[node.FolderID].Description); description != "" {
			fmt.Fprintf(&renderer.builder, "%s说明：%s\n", childIndent, oneLine(description))
		}
	}
	if node.Folded {
		if depth == 0 {
			renderer.builder.WriteString("\n")
		}
		return
	}
	for _, ref := range node.Refs {
		renderer.renderRef(ref, childIndent, depth)
	}
	if depth == 0 {
		renderer.builder.WriteString("\n")
	}
}

// favoriteTreeIndents 返回节点行与子条目行的缩进：根节点无缩进，其余按深度递进。
func favoriteTreeIndents(depth int) (string, string) {
	if depth == 0 {
		return "", ""
	}
	indent := strings.Repeat("  ", depth-1)
	return indent, indent + "  "
}

// folderLine 渲染收藏夹标题行：字段开关与折叠摘要按骨架模式合并。
func (renderer *favoriteTreeRenderer) folderLine(node *favoriteListNode) string {
	folder := renderer.view.doc.Folders[node.FolderID]
	line := firstNonEmpty(folder.Title, node.FolderID)
	if renderer.opts.Fields.ID {
		line += "（" + node.FolderID + "）"
	}
	// 到达深度上限的节点显式标注折叠摘要；骨架模式把计数与折叠标记合并进同一个括号，
	// 避免「（直属 …）（已折叠 …）」的双重括号。
	switch {
	case renderer.opts.FoldersOnly:
		counts := renderer.view.counts(node.FolderID)
		line += fmt.Sprintf("（直属 %d 篇，共 %d 篇；直属 %d 夹，共 %d 夹%s）",
			counts.DirectNotes, counts.TotalNotes, counts.DirectFolders, counts.TotalFolders,
			favoriteFoldSuffix(node.Folded))
	case node.Folded:
		line += favoriteFoldAnnotation(node.Fold)
	}
	return line
}

func (renderer *favoriteTreeRenderer) renderRef(ref favoriteItemRef, childIndent string, depth int) {
	switch strings.TrimSpace(ref.Kind) {
	case "folder":
		renderer.renderFolderRef(ref, childIndent, depth)
	case "note":
		if renderer.opts.FoldersOnly {
			return
		}
		renderer.itemCount++
		fmt.Fprintf(&renderer.builder, "%s%s\n", childIndent, renderer.view.renderNoteLine(ref, renderer.opts.Fields))
	case "asset":
		if renderer.opts.FoldersOnly {
			return
		}
		renderer.itemCount++
		fmt.Fprintf(&renderer.builder, "%s- 附件：%s\n", childIndent, ref.TargetID)
	default:
		if renderer.opts.FoldersOnly {
			return
		}
		renderer.itemCount++
		fmt.Fprintf(&renderer.builder, "%s- %s：%s\n", childIndent, ref.Kind, ref.TargetID)
	}
}

func (renderer *favoriteTreeRenderer) renderFolderRef(ref favoriteItemRef, childIndent string, depth int) {
	target := strings.TrimSpace(ref.TargetID)
	if renderer.view.repeatRefIDs[ref.ID] {
		// 重复引用沿用同一字段口径：--fields 未选 id 时不输出收藏夹标识。
		label := target
		if child, ok := renderer.view.nodes[target]; ok && child.Found {
			label = firstNonEmpty(renderer.view.doc.Folders[target].Title, target)
		}
		if renderer.opts.Fields.ID {
			label += "（" + target + "）"
		}
		fmt.Fprintf(&renderer.builder, "%s- 收藏夹：%s（已在前文列出）\n", childIndent, label)
		return
	}
	child := renderer.view.nodes[target]
	if child == nil {
		fmt.Fprintf(&renderer.builder, "%s- 收藏夹：%s（未找到）\n", childIndent, target)
		return
	}
	renderer.walk(child, depth+1)
}

// renderNoteLine 渲染一条笔记：字段开关只控制对应字段出现，缺失笔记始终显式标注。
func (v *favoriteListView) renderNoteLine(ref favoriteItemRef, fields favoriteListFields) string {
	meta, exists, _ := v.noteState(ref.TargetID)
	if !exists {
		return "- 笔记：[缺失] " + ref.TargetID
	}
	primary := ""
	if fields.Title {
		primary = firstNonEmpty(meta.Title, ref.TargetID)
	}
	// 正文必须始终可寻址：未选标题与标识时回落到笔记 id，避免出现无身份的条目行。
	if fields.ID || (!fields.Title && !fields.ID) {
		switch {
		case primary == "":
			primary = ref.TargetID
		case primary != ref.TargetID:
			primary += "（" + ref.TargetID + "）"
		}
	}
	line := "- 笔记"
	if primary != "" {
		line += "：" + primary
	}
	if fields.Tags {
		if tags := nonEmptyStrings(meta.Tags); len(tags) > 0 {
			line += " ｜ 标签：" + strings.Join(tags, "、")
		}
	}
	if fields.Desc {
		if description := strings.TrimSpace(meta.Description); description != "" {
			line += " ｜ 简介：" + oneLine(description)
		}
	}
	return line
}

// favoriteFoldSuffix 是骨架模式下并入计数括号的折叠标记后缀。
func favoriteFoldSuffix(folded bool) string {
	if folded {
		return "；已折叠"
	}
	return ""
}

// favoriteFoldAnnotation 渲染折叠摘要：空子树显式标注「空」，其余给出子夹 / 笔记 / 附件计数。
func favoriteFoldAnnotation(counts favoriteCounts) string {
	if counts.TotalFolders+counts.TotalNotes+counts.TotalAssets == 0 {
		return "（已折叠：空）"
	}
	text := fmt.Sprintf("（已折叠：%d 子夹，%d 篇笔记", counts.TotalFolders, counts.TotalNotes)
	if counts.TotalAssets > 0 {
		text += fmt.Sprintf("，%d 个附件", counts.TotalAssets)
	}
	return text + "）"
}

// data 组装本次输出的结构化视图：folders / refsByFolderId / notesById 裁剪到可见范围，
// 顶层 updatedAtMs 永远保持整棵收藏夹树的乐观锁版本。
func (v *favoriteListView) data(root *favoriteListNode, opts favoriteListOptions) map[string]any {
	scoped := opts.scoped()
	folders, refsByFolderID, noteIDs := v.collectFavoritesData(opts, scoped)
	folderStats := v.collectFolderStats(scoped)
	data := map[string]any{
		"version":        v.doc.Version,
		"rootFolderId":   v.doc.RootFolderID,
		"updatedAtMs":    int64(v.doc.UpdatedAtMs),
		"folders":        folders,
		"refsByFolderId": refsByFolderID,
		"notesById":      v.notesById(noteIDs, opts.Fields),
		"folderStats":    folderStats,
	}
	if folded := v.foldedFolderData(); len(folded) > 0 {
		data["foldedFolders"] = folded
	}
	if options := favoriteListOptionsEcho(opts, root); options != nil {
		data["options"] = options
	}
	return data
}

// collectFavoritesData 按范围收集 folders / refsByFolderId 视图与其中出现的笔记 ID。
func (v *favoriteListView) collectFavoritesData(opts favoriteListOptions, scoped bool) (map[string]any, map[string]any, []string) {
	noteIDs := make([]string, 0)
	if !scoped {
		folders := make(map[string]any, len(v.doc.Folders))
		for id, folder := range v.doc.Folders {
			folders[id] = favoriteFolderData(folder)
		}
		refsByFolderID := make(map[string]any, len(v.doc.RefsByFolderID))
		for folderID, refs := range v.doc.RefsByFolderID {
			refsByFolderID[folderID] = favoriteRefsData(refs)
			for _, ref := range refs {
				if strings.TrimSpace(ref.Kind) == "note" {
					noteIDs = append(noteIDs, ref.TargetID)
				}
			}
		}
		return folders, refsByFolderID, noteIDs
	}
	folders := make(map[string]any, len(v.nodes))
	refsByFolderID := make(map[string]any, len(v.nodes))
	for folderID, node := range v.nodes {
		if !node.Found {
			continue
		}
		folders[folderID] = favoriteFolderData(v.doc.Folders[folderID])
		refsByFolderID[folderID] = favoriteRefsData(v.visibleRefs(node, opts))
		if node.Folded {
			continue
		}
		for _, ref := range node.Refs {
			if strings.TrimSpace(ref.Kind) == "note" && !opts.FoldersOnly {
				noteIDs = append(noteIDs, ref.TargetID)
			}
		}
	}
	return folders, refsByFolderID, noteIDs
}

// collectFolderStats 汇总可见范围内每个收藏夹的直属/总计数。
func (v *favoriteListView) collectFolderStats(scoped bool) map[string]any {
	statsTargets := map[string]bool{}
	if scoped {
		for folderID, node := range v.nodes {
			if node.Found {
				statsTargets[folderID] = true
			}
		}
	} else {
		for folderID := range v.doc.Folders {
			statsTargets[folderID] = true
		}
	}
	folderStats := map[string]any{}
	for folderID := range statsTargets {
		counts := v.counts(folderID)
		folderStats[folderID] = map[string]any{
			"directNotes":   counts.DirectNotes,
			"totalNotes":    counts.TotalNotes,
			"directFolders": counts.DirectFolders,
			"totalFolders":  counts.TotalFolders,
		}
	}
	return folderStats
}

// visibleRefs 返回 JSON 中收藏夹的可见条目：folders-only 只保留收藏夹骨架。
func (v *favoriteListView) visibleRefs(node *favoriteListNode, opts favoriteListOptions) []favoriteItemRef {
	if node == nil {
		return nil
	}
	if node.Folded {
		return []favoriteItemRef{}
	}
	if !opts.FoldersOnly {
		return node.Refs
	}
	out := make([]favoriteItemRef, 0, len(node.Refs))
	for _, ref := range node.Refs {
		if strings.TrimSpace(ref.Kind) == "folder" {
			out = append(out, ref)
		}
	}
	return out
}

// notesById 构造可见笔记的元数据视图：每项必含 exists 与 id，其余字段按 --fields 裁剪。
func (v *favoriteListView) notesById(noteIDs []string, fields favoriteListFields) map[string]any {
	out := map[string]any{}
	for _, noteID := range noteIDs {
		if _, done := out[noteID]; done {
			continue
		}
		meta, exists, _ := v.noteState(noteID)
		entry := map[string]any{"exists": exists, "id": noteID}
		if exists {
			if fields.Title {
				entry["title"] = meta.Title
			}
			if fields.Desc {
				entry["description"] = meta.Description
			}
			if fields.Tags {
				entry["tags"] = nonNilStrings(meta.Tags)
			}
		}
		out[noteID] = entry
	}
	return out
}

// foldedFolderData 汇总本次被 --depth 折叠的子树：键为折叠节点自身标识。
func (v *favoriteListView) foldedFolderData() map[string]any {
	out := map[string]any{}
	for folderID, node := range v.nodes {
		if !node.Found || !node.Folded {
			continue
		}
		out[folderID] = map[string]any{
			"folderCount": node.Fold.TotalFolders,
			"noteCount":   node.Fold.TotalNotes,
			"assetCount":  node.Fold.TotalAssets,
		}
	}
	return out
}

// favoriteListOptionsEcho 回显调用方显式指定的展开参数，便于程序化消费。
func favoriteListOptionsEcho(opts favoriteListOptions, root *favoriteListNode) map[string]any {
	echo := map[string]any{}
	if opts.FolderIDSet {
		echo["folderId"] = opts.FolderID
	}
	if opts.DepthSet {
		echo["depth"] = opts.Depth
	}
	if opts.FoldersOnlySet {
		echo["foldersOnly"] = opts.FoldersOnly
	}
	if opts.FieldsSet {
		echo["fields"] = favoriteListFieldNamesEnabled(opts.Fields)
	}
	if len(opts.Tags) > 0 {
		echo["tags"] = opts.Tags
	}
	if len(echo) == 0 {
		return nil
	}
	if root != nil && root.Found {
		echo["startFolderId"] = root.FolderID
	}
	return echo
}

// favoriteFolderData 把收藏夹转换为结构化数据（字段与后端接口同名）。
func favoriteFolderData(folder favoriteFolder) map[string]any {
	return map[string]any{
		"id":          folder.ID,
		"title":       folder.Title,
		"description": folder.Description,
		"createdAtMs": int64(folder.CreatedAtMs),
		"updatedAtMs": int64(folder.UpdatedAtMs),
	}
}

// favoriteRefsData 把收藏条目转换为结构化数组（字段与后端接口同名）。
func favoriteRefsData(refs []favoriteItemRef) []map[string]any {
	out := make([]map[string]any, 0, len(refs))
	for _, ref := range refs {
		out = append(out, map[string]any{
			"id":          ref.ID,
			"folderId":    ref.FolderID,
			"kind":        ref.Kind,
			"targetId":    ref.TargetID,
			"createdAtMs": int64(ref.CreatedAtMs),
			"updatedAtMs": int64(ref.UpdatedAtMs),
		})
	}
	return out
}

// emptyFavoritesDocData 是未初始化仓库的结构化视图：字段齐全但均为空。
func emptyFavoritesDocData() map[string]any {
	return map[string]any{
		"version":        0,
		"rootFolderId":   "",
		"updatedAtMs":    int64(0),
		"folders":        map[string]any{},
		"refsByFolderId": map[string]any{},
		"notesById":      map[string]any{},
		"folderStats":    map[string]any{},
	}
}
