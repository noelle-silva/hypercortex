package hypcore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// RefCheckSeverity 表示单条引用核对结果的严重级别。
type RefCheckSeverity string

const (
	RefSeverityOK      RefCheckSeverity = "ok"
	RefSeverityWarning RefCheckSeverity = "warning"
	RefSeverityError   RefCheckSeverity = "error"
)

// RefCheckKind 表示单条引用核对结果的细分类别。
const (
	RefKindOK                = "ok"
	RefKindOutdated          = "outdated"
	RefKindFormatError       = "format_error"
	RefKindRepoNotRegistered = "repo_not_registered"
	RefKindNotFound          = "not_found"
	RefKindInTrash           = "in_trash"
	RefKindRepoError         = "repo_error"
)

// RefCheckInput 是外部文档引用检查的入参。
type RefCheckInput struct {
	Target    string
	Strict    bool
	DataDir   string
	Config    *PortableConfig // 非空时优先于 DataDir（便于测试注入）
	TimeoutMs int
}

// RefCheckItem 表示文档中一条 hyp-ref 的核对结果。
type RefCheckItem struct {
	File           string           `json:"file"`
	Line           int              `json:"line"`
	Raw            string           `json:"raw"`
	Repo           string           `json:"repo,omitempty"`
	NoteID         string           `json:"noteId,omitempty"`
	PinnedVersion  int64            `json:"pinnedVersion,omitempty"`
	CurrentVersion int64            `json:"currentVersion,omitempty"`
	Title          string           `json:"title,omitempty"`
	Dir            string           `json:"dir,omitempty"`
	Severity       RefCheckSeverity `json:"severity"`
	Kind           string           `json:"kind"`
	Message        string           `json:"message"`
}

// RefCheckReport 是一次 ref check 扫描与核对的完整汇总。
type RefCheckReport struct {
	Target       string         `json:"target"`
	Strict       bool           `json:"strict"`
	FilesScanned int            `json:"filesScanned"`
	TotalRefs    int            `json:"totalRefs"`
	OKCount      int            `json:"okCount"`
	WarningCount int            `json:"warningCount"`
	ErrorCount   int            `json:"errorCount"`
	Items        []RefCheckItem `json:"items"`
}

// Failed 返回本次检查是否应判定为失败（退出码 1）：
// 出现任意 Error 必失败；开启 Strict 时出现任意 Warning 也失败。
func (r RefCheckReport) Failed() bool {
	if r.ErrorCount > 0 {
		return true
	}
	return r.Strict && r.WarningCount > 0
}

type noteIndexResponse struct {
	Version int                 `json:"version"`
	Notes   map[string]noteMeta `json:"notes"`
}

type scannedRef struct {
	file string
	ref  ParsedRef
}

type repoRefCache struct {
	loaded      bool
	notes       map[string]noteMeta
	repoErr     error
	trashLoaded bool
	trashNotes  map[string]trashItem
}

var refSkipDirNames = map[string]bool{
	".git":         true,
	"node_modules": true,
	"target":       true,
	"dist":         true,
}

// CheckRefs 扫描目标文件或目录下全部 Markdown 文档中的 hyp-ref 注释并调用 /rpc 核对。
// 传输层错误（连接失败、超时、DNS、响应非法等）立即返回带标准网络错误码的 error，
// 以便 CLI 沿用原有退出码 4；业务核对问题（格式错、未注册仓库、笔记缺失/已进回收站、版本过期）
// 收敛进 RefCheckReport.Items。
func CheckRefs(ctx context.Context, input RefCheckInput) (RefCheckReport, error) {
	if err := ctx.Err(); err != nil {
		return RefCheckReport{}, err
	}
	target := strings.TrimSpace(input.Target)
	if target == "" {
		return RefCheckReport{}, coded(CodeMissingRequiredArgument, "需要指定要检查的目录或文件")
	}

	files, err := collectMarkdownFiles(target)
	if err != nil {
		return RefCheckReport{}, err
	}

	scanned := make([]scannedRef, 0)
	needsConfig := false
	for _, filePath := range files {
		rawBytes, readErr := os.ReadFile(filePath)
		if readErr != nil {
			return RefCheckReport{}, coded(CodeExecutionFailed, "读取文档失败（%s）：%v", filepath.ToSlash(filePath), readErr)
		}
		displayPath := filepath.ToSlash(filePath)
		parsed := ParseMarkdownRefs(string(rawBytes))
		for _, ref := range parsed {
			scanned = append(scanned, scannedRef{file: displayPath, ref: ref})
			if ref.FormatError == "" {
				needsConfig = true
			}
		}
	}

	report := RefCheckReport{
		Target:       filepath.ToSlash(target),
		Strict:       input.Strict,
		FilesScanned: len(files),
		TotalRefs:    len(scanned),
		Items:        make([]RefCheckItem, 0, len(scanned)),
	}
	if len(scanned) == 0 {
		return report, nil
	}

	cfg, repoByID, err := loadRefCheckRepos(input, needsConfig)
	if err != nil {
		return RefCheckReport{}, err
	}
	state := refCheckState{
		input:    input,
		cfg:      cfg,
		repoByID: repoByID,
		caches:   map[string]*repoRefCache{},
		report:   &report,
	}
	for _, entry := range scanned {
		if err := state.checkRef(ctx, entry); err != nil {
			return RefCheckReport{}, err
		}
	}
	return report, nil
}

// loadRefCheckRepos 按需加载便携配置并建立仓库索引。
func loadRefCheckRepos(input RefCheckInput, needsConfig bool) (PortableConfig, map[string]RepoEntry, error) {
	repoByID := map[string]RepoEntry{}
	if !needsConfig {
		return PortableConfig{}, repoByID, nil
	}
	cfg, err := loadRefCheckConfig(input.Config, input.DataDir)
	if err != nil {
		return PortableConfig{}, nil, err
	}
	for _, entry := range cfg.Repos {
		id := strings.TrimSpace(entry.ID)
		if id != "" {
			repoByID[id] = RepoEntry{
				ID:          id,
				Description: strings.TrimSpace(entry.Description),
				Key:         strings.TrimSpace(entry.Key),
			}
		}
	}
	return cfg, repoByID, nil
}

// refCheckState 承载一次引用核对的可变状态：仓库索引、按仓库缓存与报告累积。
type refCheckState struct {
	input              RefCheckInput
	cfg                PortableConfig
	repoByID           map[string]RepoEntry
	caches             map[string]*repoRefCache
	report             *RefCheckReport
	endpointChecked    bool
	normalizedEndpoint string
}

func (state *refCheckState) checkRef(ctx context.Context, entry scannedRef) error {
	ref := entry.ref
	if ref.FormatError != "" {
		state.report.appendItem(formatErrorRefItem(entry))
		return nil
	}
	repoEntry, registered := state.repoByID[ref.RepoID]
	if !registered {
		state.report.appendItem(repoNotRegisteredRefItem(entry))
		return nil
	}
	if repoEntry.Key == "" {
		return coded(CodeConfigInvalid, "仓库 %q 缺少访问钥匙（key），请使用 hyp repo add 更新配置", repoEntry.ID)
	}
	endpoint, err := state.endpoint()
	if err != nil {
		return err
	}
	client := newRPCClient(endpoint, repoEntry.Key, state.input.TimeoutMs)
	cache, err := state.loadRepoRefCache(ctx, repoEntry.ID, client)
	if err != nil {
		return err
	}
	if state.reportRepoError(entry, cache) {
		return nil
	}
	return state.checkRefNote(ctx, entry, cache, client)
}

// reportRepoError 把仓库级业务错误计入报告；返回是否已就此结束该条引用。
func (state *refCheckState) reportRepoError(entry scannedRef, cache *repoRefCache) bool {
	if cache.repoErr == nil {
		return false
	}
	state.report.appendItem(repoErrorRefItem(entry, cache.repoErr))
	return true
}

// endpoint 惰性校验并缓存访问端点：只有确实命中本地注册仓库时才校验，避免无注册仓库时误报端点错。
func (state *refCheckState) endpoint() (string, error) {
	if state.endpointChecked {
		return state.normalizedEndpoint, nil
	}
	ep, err := NormalizeAccessEndpoint(state.cfg.Endpoint)
	if err != nil {
		return "", coded(CodeConfigInvalid, "%s", err.Error())
	}
	state.normalizedEndpoint = ep
	state.endpointChecked = true
	return ep, nil
}

// loadRepoRefCache 按仓库加载一次笔记索引；网络错误向上抛出，业务错误记入缓存供逐条报告。
func (state *refCheckState) loadRepoRefCache(ctx context.Context, repoID string, client *rpcClient) (*repoRefCache, error) {
	cache := state.caches[repoID]
	if cache == nil {
		cache = &repoRefCache{}
		state.caches[repoID] = cache
	}
	if cache.loaded {
		return cache, nil
	}
	notes, err := fetchRepoNoteIndex(ctx, client)
	cache.loaded = true
	if IsNetworkError(err) {
		return nil, err
	}
	if err != nil {
		cache.repoErr = err
	}
	cache.notes = notes
	return cache, nil
}

func (state *refCheckState) checkRefNote(ctx context.Context, entry scannedRef, cache *repoRefCache, client *rpcClient) error {
	ref := entry.ref
	meta, exists := cache.notes[ref.NoteID]
	if !exists {
		if err := state.loadTrashNotes(ctx, cache, client); err != nil {
			return err
		}
		if trashed, inTrash := cache.trashNotes[ref.NoteID]; inTrash {
			state.report.appendItem(inTrashRefItem(entry, trashed))
			return nil
		}
		state.report.appendItem(notFoundRefItem(entry))
		return nil
	}
	currentVersion := int64(meta.UpdatedAtMs)
	if ref.HasVersion && currentVersion != ref.PinnedVersion {
		state.report.appendItem(outdatedRefItem(entry, meta, currentVersion))
		return nil
	}
	state.report.appendItem(okRefItem(entry, meta, currentVersion))
	return nil
}

// loadTrashNotes 惰性加载仓库回收站；网络错误向上抛出，业务错误按空回收站处理。
func (state *refCheckState) loadTrashNotes(ctx context.Context, cache *repoRefCache, client *rpcClient) error {
	if cache.trashLoaded {
		return nil
	}
	trashNotes, err := fetchRepoTrashNotes(ctx, client)
	cache.trashLoaded = true
	if err != nil {
		if IsNetworkError(err) {
			return err
		}
		cache.trashNotes = map[string]trashItem{}
		return nil
	}
	cache.trashNotes = trashNotes
	return nil
}

// baseRefCheckItem 构造带文件、行号、原文与仓库信息的核对条目骨架。
func baseRefCheckItem(entry scannedRef) RefCheckItem {
	return RefCheckItem{
		File:          entry.file,
		Line:          entry.ref.Line,
		Raw:           entry.ref.Raw,
		Repo:          entry.ref.RepoID,
		NoteID:        entry.ref.NoteID,
		PinnedVersion: entry.ref.PinnedVersion,
	}
}

func formatErrorRefItem(entry scannedRef) RefCheckItem {
	item := baseRefCheckItem(entry)
	item.Severity = RefSeverityError
	item.Kind = RefKindFormatError
	item.Message = entry.ref.FormatError
	return item
}

func repoNotRegisteredRefItem(entry scannedRef) RefCheckItem {
	item := baseRefCheckItem(entry)
	item.Severity = RefSeverityError
	item.Kind = RefKindRepoNotRegistered
	item.Message = fmt.Sprintf("仓库 %q 未在本地注册（请运行 hyp repo list 查看，或使用 hyp repo add 注册）", entry.ref.RepoID)
	return item
}

func repoErrorRefItem(entry scannedRef, repoErr error) RefCheckItem {
	item := baseRefCheckItem(entry)
	item.Severity = RefSeverityError
	item.Kind = RefKindRepoError
	item.Message = fmt.Sprintf("查询仓库 %q 失败：%s", entry.ref.RepoID, repoErr.Error())
	return item
}

func inTrashRefItem(entry scannedRef, trashed trashItem) RefCheckItem {
	item := baseRefCheckItem(entry)
	item.Title = trashed.Title
	item.Dir = trashed.OriginalDir
	item.Severity = RefSeverityError
	item.Kind = RefKindInTrash
	item.Message = fmt.Sprintf("笔记 %s 已进回收站", entry.ref.NoteID)
	if title := strings.TrimSpace(trashed.Title); title != "" {
		item.Message += fmt.Sprintf("（《%s》）", title)
	}
	return item
}

func notFoundRefItem(entry scannedRef) RefCheckItem {
	item := baseRefCheckItem(entry)
	item.Severity = RefSeverityError
	item.Kind = RefKindNotFound
	item.Message = fmt.Sprintf("笔记不存在：%s（仓库 %s）", entry.ref.NoteID, entry.ref.RepoID)
	return item
}

func outdatedRefItem(entry scannedRef, meta noteMeta, currentVersion int64) RefCheckItem {
	item := baseRefCheckItem(entry)
	item.CurrentVersion = currentVersion
	item.Title = meta.Title
	item.Dir = meta.Dir
	item.Severity = RefSeverityWarning
	item.Kind = RefKindOutdated
	item.Message = fmt.Sprintf("笔记《%s》已有更新（锚定版本 %d，当前版本 %d）", firstNonEmpty(meta.Title, entry.ref.NoteID), entry.ref.PinnedVersion, currentVersion)
	return item
}

func okRefItem(entry scannedRef, meta noteMeta, currentVersion int64) RefCheckItem {
	item := baseRefCheckItem(entry)
	item.CurrentVersion = currentVersion
	item.Title = meta.Title
	item.Dir = meta.Dir
	item.Severity = RefSeverityOK
	item.Kind = RefKindOK
	item.Message = fmt.Sprintf("有效（《%s》）", firstNonEmpty(meta.Title, entry.ref.NoteID))
	if entry.ref.HasVersion {
		item.Message = fmt.Sprintf("有效且版本一致（《%s》，updatedAtMs=%d）", firstNonEmpty(meta.Title, entry.ref.NoteID), currentVersion)
	}
	return item
}

func (r *RefCheckReport) appendItem(item RefCheckItem) {
	r.Items = append(r.Items, item)
	switch item.Severity {
	case RefSeverityOK:
		r.OKCount++
	case RefSeverityWarning:
		r.WarningCount++
	case RefSeverityError:
		r.ErrorCount++
	}
}

func collectMarkdownFiles(target string) ([]string, error) {
	info, err := os.Stat(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, coded(CodeFileNotFound, "目标路径不存在：%s", target)
		}
		return nil, coded(CodeExecutionFailed, "访问目标路径失败（%s）：%v", target, err)
	}
	if !info.IsDir() {
		return []string{target}, nil
	}

	cleanRoot := filepath.Clean(target)
	files := make([]string, 0)
	err = filepath.WalkDir(cleanRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if path != cleanRoot && refSkipDirNames[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(d.Name()), ".md") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, coded(CodeExecutionFailed, "扫描目录失败（%s）：%v", target, err)
	}
	return files, nil
}

func loadRefCheckConfig(override *PortableConfig, explicitDataDir string) (PortableConfig, error) {
	if override != nil {
		return *override, nil
	}
	dataDir, err := ResolveDataDir(explicitDataDir)
	if err != nil {
		return PortableConfig{}, coded(CodeConfigInvalid, "%s", err.Error())
	}
	cfg, exists, err := LoadPortableConfigRaw(dataDir)
	if err != nil {
		return PortableConfig{}, coded(CodeConfigInvalid, "%s", err.Error())
	}
	if !exists {
		return PortableConfig{}, coded(CodeConfigNotFound, "配置文件尚未初始化（%s）：请先运行 hyp config set --endpoint <地址> 与 hyp repo add --id <仓库名> --key <访问钥匙>", ConfigPath(dataDir))
	}
	return cfg, nil
}

// fetchRepoNoteIndex 调用 hypercortex.notes.loadIndex 一次性拉取仓库的全部活跃笔记索引。
func fetchRepoNoteIndex(ctx context.Context, client *rpcClient) (map[string]noteMeta, error) {
	raw, err := client.call(ctx, "hypercortex.notes.loadIndex", map[string]any{})
	if err != nil {
		return nil, err
	}
	var idx noteIndexResponse
	if err := json.Unmarshal(raw, &idx); err != nil {
		return nil, coded(CodeInvalidResponse, "解析笔记索引响应失败：%v", err)
	}
	if idx.Notes == nil {
		return map[string]noteMeta{}, nil
	}
	return idx.Notes, nil
}

// fetchRepoTrashNotes 调用 hypercortex.trash.list 拉取回收站中的笔记条目，按 noteId 建表。
func fetchRepoTrashNotes(ctx context.Context, client *rpcClient) (map[string]trashItem, error) {
	raw, err := client.call(ctx, "hypercortex.trash.list", map[string]any{})
	if err != nil {
		return nil, err
	}
	items := []trashItem{}
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, coded(CodeInvalidResponse, "解析回收站响应失败：%v", err)
	}
	out := make(map[string]trashItem)
	for _, item := range items {
		if strings.TrimSpace(item.Kind) != "note" {
			continue
		}
		if id := strings.TrimSpace(item.ID); id != "" {
			out[id] = item
		}
		if noteID := strings.TrimSpace(item.NoteID); noteID != "" {
			out[noteID] = item
		}
	}
	return out, nil
}

// IsNetworkError 判断错误是否属于传输层 / 响应异常（对应 CLI 退出码 4）。
func IsNetworkError(err error) bool {
	switch errorCode(err) {
	case CodeTimeout, CodeConnectionFailed, CodeDNSFailed, CodeNetworkError, CodeInvalidResponse:
		return true
	default:
		return false
	}
}
