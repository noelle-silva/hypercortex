package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"fast-window-hypercortex-backend/faceplugin"
)

// 笔记内容搜索：搜索索引是与引用索引同级的派生数据。
// 两者统一在"笔记包变化（面内容/元数据）"的刷新点（refreshDerivedIndexesForNote）中更新。
// 查询按笔记聚合返回结果（Q1），面命中带摘要（Q3），面类型能力决定是否参与（Q4/Q5）。

// 搜索索引结构版本：面清单语义变化（如纳入不可搜面以支持类型筛选）时递增，
// 旧版本索引在读取时按当前协议整体重建（派生数据，可安全重建）。
const noteSearchIndexVersion = 2

type noteSearchFaceEntry struct {
	FaceID string `json:"faceId"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Text   string `json:"text"`
}

type noteSearchEntry struct {
	Title       string                `json:"title"`
	Description string                `json:"description"`
	Dir         string                `json:"dir"`
	Tags        []string              `json:"tags"`
	CreatedAtMs float64               `json:"createdAtMs"`
	UpdatedAtMs float64               `json:"updatedAtMs"`
	Faces       []noteSearchFaceEntry `json:"faces"`
}

type noteSearchIndex struct {
	Version int                        `json:"version"`
	Notes   map[string]noteSearchEntry `json:"notes"`
}

type noteSearchFaceKindInfo struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
}

type noteSearchFaceHit struct {
	FaceID  string `json:"faceId"`
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Snippet string `json:"snippet"`
}

type noteSearchHit struct {
	NoteID      string              `json:"noteId"`
	Title       string              `json:"title"`
	Description string              `json:"description"`
	Dir         string              `json:"dir"`
	CreatedAtMs float64             `json:"createdAtMs"`
	UpdatedAtMs float64             `json:"updatedAtMs"`
	NoteFields  []string            `json:"noteFields"`
	FaceHits    []noteSearchFaceHit `json:"faceHits"`
	score       float64
}

type noteSearchResult struct {
	Kinds []noteSearchFaceKindInfo `json:"kinds"`
	// AppliedFaceKinds 是本次实际生效的面类型筛选（规范化后的有序去重清单）；
	// 未指定筛选时为空数组。调用方可据此判断筛选是否真实生效。
	AppliedFaceKinds []string `json:"appliedFaceKinds"`
	// Total 是过滤命中的总数（与分页窗口无关），供调用方判断是否还有下一页。
	Total int             `json:"total"`
	Items []noteSearchHit `json:"items"`
}

// noteSearchQuery 是一次搜索请求的全部条件：匹配维度、面类型、收藏夹范围、更新时间范围与分段。
type noteSearchQuery struct {
	Scope         string
	Query         string
	Fields        []string
	FaceKinds     []string
	FolderID      string
	UpdatedFromMs float64
	UpdatedToMs   float64
	Limit         int
	Offset        int
}

func (svc *service) loadNoteSearchIndex(scope string) (noteSearchIndex, error) {
	path, err := svc.resolvePath(scope, searchIndexFile)
	if err != nil {
		return noteSearchIndex{}, err
	}
	idx := noteSearchIndex{Version: noteSearchIndexVersion, Notes: map[string]noteSearchEntry{}}
	if err := readJSONFile(path, &idx); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return noteSearchIndex{Version: noteSearchIndexVersion, Notes: map[string]noteSearchEntry{}}, nil
		}
		return noteSearchIndex{}, err
	}
	// 结构版本落后：按当前协议整体重建，保证筛选语义（面清单口径）对所有笔记一致生效。
	if idx.Version != noteSearchIndexVersion {
		if err := svc.rebuildSearchIndex(scope); err != nil {
			return noteSearchIndex{Version: noteSearchIndexVersion, Notes: map[string]noteSearchEntry{}}, err
		}
		return svc.loadNoteSearchIndex(scope)
	}
	if idx.Notes == nil {
		idx.Notes = map[string]noteSearchEntry{}
	}
	return idx, nil
}

func (svc *service) saveNoteSearchIndex(scope string, idx noteSearchIndex) error {
	path, err := svc.resolvePath(scope, searchIndexFile)
	if err != nil {
		return err
	}
	idx.Version = noteSearchIndexVersion
	if idx.Notes == nil {
		idx.Notes = map[string]noteSearchEntry{}
	}
	return writeJSONFile(path, idx)
}

// collectSearchEntryForNote 按面协议收集一个笔记包的可搜内容：
// 笔记级字段（标题/简介/标签，无面笔记仍可被搜到）＋ 各可搜面交出的搜索文本。
func (svc *service) collectSearchEntryForNote(scope string, packageDir string, manifest noteManifest) noteSearchEntry {
	entry := noteSearchEntry{
		Title:       manifest.Title,
		Description: manifest.Description,
		Dir:         filepath.ToSlash(packageDir),
		Tags:        manifest.Tags,
		CreatedAtMs: manifest.CreatedAtMs,
		UpdatedAtMs: manifest.UpdatedAtMs,
	}
	for _, faceID := range manifest.FaceOrder {
		face := manifest.Faces[faceID]
		// 面条目记录笔记的所有面（含不可搜面与空正文面）：面类型筛选按「笔记是否含有该类型的面」判定，
		// 不能因为面不可搜或正文为空而让笔记在筛选列表里凭空消失。
		// Text 仅由可搜面交出，不可搜面与空正文面自然不参与关键词命中。
		adapter, known := faceplugin.Get(face.Kind)
		text := ""
		if known && adapter.SearchText != nil {
			if content, err := svc.readText(scope, filepath.ToSlash(filepath.Join(packageDir, face.File))); err == nil {
				text = strings.TrimSpace(adapter.SearchText(content))
			}
		}
		title := strings.TrimSpace(face.Title)
		if title == "" {
			if known {
				title = adapter.Label
			} else {
				title = face.Kind
			}
		}
		entry.Faces = append(entry.Faces, noteSearchFaceEntry{FaceID: faceID, Kind: face.Kind, Title: title, Text: text})
	}
	return entry
}

// updateSearchEntryForNote 整体重建单个笔记的搜索索引条目（随派生数据统一刷新点被调用）。
func (svc *service) updateSearchEntryForNote(scope string, packageDir string, manifest noteManifest) error {
	idx, err := svc.loadNoteSearchIndex(scope)
	if err != nil {
		return err
	}
	entry := svc.collectSearchEntryForNote(scope, packageDir, manifest)
	idx.Notes[manifest.ID] = entry
	return svc.saveNoteSearchIndex(scope, idx)
}

func (svc *service) removeSearchEntryForNote(scope string, noteID string) error {
	idx, err := svc.loadNoteSearchIndex(scope)
	if err != nil {
		return err
	}
	delete(idx.Notes, strings.TrimSpace(noteID))
	return svc.saveNoteSearchIndex(scope, idx)
}

func (svc *service) rebuildSearchIndex(scope string) error {
	root, err := svc.resolvePath(scope, notesDir)
	if err != nil {
		return err
	}
	idx := noteSearchIndex{Version: noteSearchIndexVersion, Notes: map[string]noteSearchEntry{}}
	months, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return svc.saveNoteSearchIndex(scope, idx)
	}
	if err != nil {
		return err
	}
	for _, month := range months {
		if !month.IsDir() {
			continue
		}
		monthDir := filepath.Join(root, month.Name())
		packages, err := os.ReadDir(monthDir)
		if err != nil {
			return err
		}
		for _, pkg := range packages {
			if !pkg.IsDir() {
				continue
			}
			rel := filepath.ToSlash(filepath.Join(notesDir, month.Name(), pkg.Name()))
			manifest, err := svc.loadNoteManifest(scope, rel)
			if err != nil || manifest.ID == "" {
				continue
			}
			idx.Notes[manifest.ID] = svc.collectSearchEntryForNote(scope, rel, manifest)
		}
	}
	return svc.saveNoteSearchIndex(scope, idx)
}

func listSearchableFaceKinds() []noteSearchFaceKindInfo {
	out := []noteSearchFaceKindInfo{}
	for _, adapter := range faceplugin.List() {
		if adapter.SearchText == nil {
			continue
		}
		out = append(out, noteSearchFaceKindInfo{Kind: adapter.Kind, Label: adapter.Label})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Kind < out[j].Kind })
	return out
}

// normalizeSearchFaceKinds 校验面类型筛选：每一项都必须是已注册的面类型，
// 未知类型快速失败并列出当前可用的面类型，绝不静默回退为全量结果。
// 返回校验集合与规范化后的有序去重清单（用于回填 appliedFaceKinds）。
func normalizeSearchFaceKinds(faceKinds []string) (map[string]bool, []string, error) {
	kindSet := map[string]bool{}
	applied := []string{}
	if len(faceKinds) == 0 {
		return kindSet, applied, nil
	}
	registered := map[string]bool{}
	available := []string{}
	for _, adapter := range faceplugin.List() {
		registered[adapter.Kind] = true
		available = append(available, adapter.Kind)
	}
	sort.Strings(available)
	for _, kind := range faceKinds {
		kind = strings.TrimSpace(kind)
		if kind == "" || kindSet[kind] {
			continue
		}
		if !registered[kind] {
			return nil, nil, coded(codeUnknownFaceKind, "未知的笔记面类型：%s（可用面类型：%s）", kind, strings.Join(available, "、"))
		}
		kindSet[kind] = true
		applied = append(applied, kind)
	}
	sort.Strings(applied)
	return kindSet, applied, nil
}

// noteHasAnyFaceKind 判断搜索索引条目是否含有所请求面类型中的任意一个，
// 作为面类型筛选的笔记级判定口径（列表模式与搜索模式共用）。
func noteHasAnyFaceKind(entry noteSearchEntry, kindSet map[string]bool) bool {
	for _, face := range entry.Faces {
		if kindSet[face.Kind] {
			return true
		}
	}
	return false
}

func stringSliceField(raw []byte, key string) []string {
	payload := map[string]any{}
	_ = json.Unmarshal(raw, &payload)
	out := []string{}
	if list, ok := payload[key].([]any); ok {
		for _, item := range list {
			value := strings.TrimSpace(asString(item))
			if value != "" {
				out = append(out, value)
			}
		}
	}
	return out
}

func normalizeSearchTokens(rawQuery string) []string {
	tokens := []string{}
	for _, part := range strings.Fields(rawQuery) {
		token := strings.ToLower(strings.TrimSpace(part))
		if token != "" {
			tokens = append(tokens, token)
		}
	}
	return tokens
}

func textMatchesTokens(haystack string, tokens []string) bool {
	lower := strings.ToLower(haystack)
	for _, token := range tokens {
		if !strings.Contains(lower, strings.ToLower(token)) {
			return false
		}
	}
	return true
}

// makeSearchSnippet 在面交出的搜索文本中，以首个命中关键词为中心截取摘要片段。
// 截断在字符（rune）边界上进行，避免劈开多字节字符（中文等）。
func makeSearchSnippet(text string, tokens []string) string {
	flat := strings.Join(strings.Fields(text), " ")
	if flat == "" {
		return ""
	}
	lower := strings.ToLower(flat)
	pos := -1
	width := 0
	for _, token := range tokens {
		t := strings.ToLower(token)
		if p := strings.Index(lower, t); p >= 0 && (pos < 0 || p < pos) {
			pos = p
			width = len(t)
		}
	}
	if pos < 0 {
		pos = 0
		width = 0
	}
	runes := []rune(flat)
	posRunes := utf8.RuneCountInString(flat[:pos])
	widthRunes := utf8.RuneCountInString(flat[pos : pos+width])
	half := 48
	start := posRunes - half
	if start < 0 {
		start = 0
	}
	end := posRunes + widthRunes + half
	if end > len(runes) {
		end = len(runes)
	}
	out := ""
	if start > 0 {
		out += "…"
	}
	out += string(runes[start:end])
	if end < len(runes) {
		out += "…"
	}
	return out
}

// queryNoteSearch 按笔记聚合返回搜索结果：
// fields 选择参与匹配的维度（title/description/tags/content 可自由组合；缺省为全量：笔记字段 + ID + 面内容）；
// faceKinds 限定 content 匹配的面类型（缺省为全部可搜面）；
// updatedFromMs/updatedToMs 按笔记更新时间过滤（0 表示不限）；
// 未提供关键词时与附件搜索同语义：按过滤条件列出全部笔记（按更新时间倒序）；
// limit 为本次返回条数（<=0 时取默认上限，可自由指定），offset 为在排序结果中的起始位置（懒加载续读）。
func (svc *service) queryNoteSearch(query noteSearchQuery) (noteSearchResult, error) {
	result := noteSearchResult{Kinds: listSearchableFaceKinds(), AppliedFaceKinds: []string{}}
	limit, offset := normalizeSearchWindow(query.Limit, query.Offset)
	fieldSet, err := normalizeSearchFields(query.Fields, noteSearchFields)
	if err != nil {
		return result, err
	}
	matcher := newNoteSearchMatcher(query.Query, fieldSet)

	// 面类型筛选先校验再读索引：未知类型在产生任何检索副作用之前快速失败。
	kindSet, appliedKinds, err := normalizeSearchFaceKinds(query.FaceKinds)
	if err != nil {
		return result, err
	}
	result.AppliedFaceKinds = appliedKinds
	idx, err := svc.loadNoteSearchIndex(query.Scope)
	if err != nil {
		return result, err
	}
	folderNoteIDs, err := svc.searchFolderNoteIDs(query)
	if err != nil {
		return result, err
	}

	hits := []noteSearchHit{}
	for noteID, entry := range idx.Notes {
		if !noteSearchMatches(noteID, entry, query, folderNoteIDs, kindSet) {
			continue
		}
		hit, matched := matcher.score(noteID, entry, kindSet)
		if !matched {
			continue
		}
		hits = append(hits, hit)
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		if hits[i].UpdatedAtMs != hits[j].UpdatedAtMs {
			return hits[i].UpdatedAtMs > hits[j].UpdatedAtMs
		}
		return hits[i].NoteID < hits[j].NoteID
	})
	result.Total = len(hits)
	result.Items = paginateNoteSearchHits(hits, limit, offset)
	return result, nil
}

// noteSearchMatcher 汇总一次笔记搜索的关键词与匹配维度开关。
type noteSearchMatcher struct {
	tokens           []string
	matchTitle       bool
	matchDescription bool
	matchTags        bool
	matchContent     bool
	matchID          bool
}

func newNoteSearchMatcher(rawQuery string, fieldSet map[string]bool) noteSearchMatcher {
	explicitFields := len(fieldSet) > 0
	return noteSearchMatcher{
		tokens:           normalizeSearchTokens(rawQuery),
		matchTitle:       !explicitFields || fieldSet["title"],
		matchDescription: !explicitFields || fieldSet["description"],
		matchTags:        !explicitFields || fieldSet["tags"],
		matchContent:     !explicitFields || fieldSet["content"],
		matchID:          !explicitFields,
	}
}

// score 计算笔记命中；无关键词时全部命中且得分为 0。
func (matcher noteSearchMatcher) score(noteID string, entry noteSearchEntry, kindSet map[string]bool) (noteSearchHit, bool) {
	hit := noteSearchHit{NoteID: noteID, Title: entry.Title, Description: entry.Description, Dir: entry.Dir, CreatedAtMs: entry.CreatedAtMs, UpdatedAtMs: entry.UpdatedAtMs}
	// 无关键词：不参与文本匹配，全部列入（排序落到更新时间倒序）。
	if len(matcher.tokens) == 0 {
		return hit, true
	}
	if matcher.matchTitle && textMatchesTokens(entry.Title, matcher.tokens) {
		hit.NoteFields = append(hit.NoteFields, "title")
		hit.score += 12
	}
	if matcher.matchDescription && textMatchesTokens(entry.Description, matcher.tokens) {
		hit.NoteFields = append(hit.NoteFields, "description")
		hit.score += 6
	}
	if matcher.matchTags && len(entry.Tags) > 0 && textMatchesTokens(strings.Join(entry.Tags, " "), matcher.tokens) {
		hit.NoteFields = append(hit.NoteFields, "tags")
		hit.score += 6
	}
	if matcher.matchID && textMatchesTokens(noteID, matcher.tokens) {
		hit.NoteFields = append(hit.NoteFields, "id")
		hit.score += 4
	}
	if matcher.matchContent {
		hit.FaceHits = scoreNoteFaceHits(entry.Faces, kindSet, matcher.tokens, &hit.score)
	}
	if len(hit.NoteFields) == 0 && len(hit.FaceHits) == 0 {
		return noteSearchHit{}, false
	}
	return hit, true
}

// scoreNoteFaceHits 收集命中的面内容片段，并把面命中得分累加到笔记命中上。
func scoreNoteFaceHits(faces []noteSearchFaceEntry, kindSet map[string]bool, tokens []string, score *float64) []noteSearchFaceHit {
	hits := []noteSearchFaceHit{}
	for _, face := range faces {
		if len(kindSet) > 0 && !kindSet[face.Kind] {
			continue
		}
		if !textMatchesTokens(face.Text, tokens) {
			continue
		}
		hits = append(hits, noteSearchFaceHit{
			FaceID:  face.FaceID,
			Kind:    face.Kind,
			Title:   face.Title,
			Snippet: makeSearchSnippet(face.Text, tokens),
		})
		*score += 8
	}
	return hits
}

// noteSearchMatches 判断笔记是否满足收藏夹范围、更新时间与面类型过滤。
func noteSearchMatches(noteID string, entry noteSearchEntry, query noteSearchQuery, folderNoteIDs map[string]bool, kindSet map[string]bool) bool {
	if folderNoteIDs != nil && !folderNoteIDs[noteID] {
		return false
	}
	if query.UpdatedFromMs > 0 && entry.UpdatedAtMs < query.UpdatedFromMs {
		return false
	}
	if query.UpdatedToMs > 0 && entry.UpdatedAtMs > query.UpdatedToMs {
		return false
	}
	// 面类型筛选是笔记级硬过滤：无论有无关键词，只保留至少含一个所请求面类型的笔记。
	if len(kindSet) > 0 && !noteHasAnyFaceKind(entry, kindSet) {
		return false
	}
	return true
}

// searchFolderNoteIDs 解析收藏夹范围：非空时只在「该收藏夹（含嵌套子收藏夹）所含笔记」中搜索。
func (svc *service) searchFolderNoteIDs(query noteSearchQuery) (map[string]bool, error) {
	folderID := strings.TrimSpace(query.FolderID)
	if folderID == "" {
		return nil, nil
	}
	doc, _, err := svc.tryLoadFavorites(query.Scope)
	if err != nil {
		return nil, err
	}
	return collectFavoriteNoteIDs(doc, folderID)
}

// paginateNoteSearchHits 按窗口截取命中结果。
func paginateNoteSearchHits(hits []noteSearchHit, limit int, offset int) []noteSearchHit {
	if offset >= len(hits) {
		return []noteSearchHit{}
	}
	hits = hits[offset:]
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

/* ------------------------------------------------------------------ */
