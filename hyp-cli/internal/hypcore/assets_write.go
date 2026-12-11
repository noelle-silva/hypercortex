package hypcore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 本模块专用的机器可读错误码：错误码表由协议层统一维护，这里只声明附件相关码。
const (
	codeFileNotFound  = "FILE_NOT_FOUND"
	codeAssetNotFound = "ASSET_NOT_FOUND"
)

// assetLookupPageSize 是定位单个附件时逐页扫描附件池的页大小。
const assetLookupPageSize = 100

// runUploadAssets 上传附件：提交本机文件路径清单，等待全部传完，
// 返回每个附件的完整编号（带扩展名）与可直接写入笔记正文的引用标记。
func runUploadAssets(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionUploadAssets)
	if err != nil {
		return failure("open hyp session", err, ActionUploadAssets, "", nil)
	}
	files, err := assetUploadFilesArg(input)
	if err != nil {
		return s.fail("parse upload_assets request", err, nil)
	}
	if len(files) == 0 {
		return s.fail("parse upload_assets request", fmt.Errorf("argument \"files\" must list at least one file"), nil)
	}
	// 本地先探测源文件：解析后的绝对路径是调用方最需要的诊断信息。
	// 不提前失败（上传的最终裁决权属于后端），只在上传因源文件缺失而失败时
	// 用本地探测到的绝对路径给出可行动的错误；其他失败原样透传，绝不误判。
	missingSources, err := missingUploadSources(files)
	if err != nil {
		return s.fail("upload assets", err, nil)
	}
	raw, err := s.client.call(ctx, "hypercortex.assets.upload.sync", map[string]any{"files": files})
	if err != nil {
		if len(missingSources) > 0 && isMissingSourceError(err) {
			return s.fail("upload assets", coded(codeFileNotFound, "源文件不存在：%s（请检查上传的本地文件路径是否正确）", strings.Join(missingSources, "、")), map[string]any{"missingFiles": missingSources})
		}
		return s.fail("upload assets", err, nil)
	}
	resources := []resourceRef{}
	if err := json.Unmarshal(raw, &resources); err != nil {
		return s.fail("decode upload assets result", err, nil)
	}
	items := uploadAssetItems(resources)
	assetIDs := make([]string, 0, len(items))
	reusedCount := 0
	for _, item := range items {
		if id, _ := item["assetId"].(string); id != "" {
			assetIDs = append(assetIDs, id)
		}
		if reused, _ := item["reused"].(bool); reused {
			reusedCount++
		}
	}
	facts := []resultFact{intFact("count", len(resources)), intFact("reusedCount", reusedCount)}
	metadata := map[string]any{
		"count":       len(resources),
		"reusedCount": reusedCount,
		"items":       items,
		"data":        map[string]any{"items": items, "total": len(items), "reusedCount": reusedCount},
	}
	if len(assetIDs) > 0 {
		metadata["assetIds"] = assetIDs
	}
	return s.succeed(ActionUploadAssets, renderUploadAssets(resources), facts, metadata)
}

// isMissingSourceError 判断上传失败是否确由源文件缺失引起：
// 后端错误码或文案命中「源文件不存在」时才算，避免把其他失败误诊为文件缺失。
func isMissingSourceError(err error) bool {
	if errorCode(err) == codeFileNotFound {
		return true
	}
	return strings.Contains(err.Error(), "源文件不存在")
}

// uploadAssetItems 把上传结果整理为结构化条目：assetId 为可直接复用的完整带扩展名编号；
// reused 标记该附件是否命中内容去重（复用仓库中已有的附件档案）。
func uploadAssetItems(resources []resourceRef) []map[string]any {
	items := make([]map[string]any, 0, len(resources))
	for _, resource := range resources {
		items = append(items, map[string]any{
			"assetId":    assetFullID(resource.AssetID, resource.Ext),
			"rawAssetId": strings.TrimSpace(resource.AssetID),
			"name":       resource.Name,
			"ext":        resource.Ext,
			"kind":       resource.Kind,
			"mime":       resource.Mime,
			"marker":     resource.Marker,
			"reused":     resource.Reused,
		})
	}
	return items
}

// assetFullID 组合附件的完整编号「编号.扩展名」：编号已带同一扩展名时原样返回。
func assetFullID(assetID string, ext string) string {
	id := strings.TrimSpace(assetID)
	suffix := normalizeAssetExt(ext)
	if id == "" {
		return ""
	}
	if suffix == "" || strings.HasSuffix(strings.ToLower(id), "."+suffix) {
		return id
	}
	return id + "." + suffix
}

// normalizeAssetExt 归一扩展名：去空白、去前导点、统一小写。
func normalizeAssetExt(ext string) string {
	return strings.Trim(strings.ToLower(strings.TrimSpace(ext)), ".")
}

// stripAssetExtSuffix 剥掉编号尾部与扩展名重复的「.ext」，避免提交「abc.png.png」。
func stripAssetExtSuffix(assetID string, ext string) string {
	id := strings.TrimSpace(assetID)
	suffix := normalizeAssetExt(ext)
	if suffix == "" || !strings.HasSuffix(strings.ToLower(id), "."+suffix) {
		return id
	}
	return strings.TrimSpace(id[:len(id)-len(suffix)-1])
}

// runUpdateAssetMetadata 改附件信息：安全的增量补丁语义——
// 只提交显式传入的字段，其余字段先查询当前元数据后保留原值；
// 显式传入空串按清空处理；三个可编辑字段全部未提供时直接快速失败。
func runUpdateAssetMetadata(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionUpdateAssetMetadata)
	if err != nil {
		return failure("open hyp session", err, ActionUpdateAssetMetadata, "", nil)
	}
	assetID, err := stringArg(input, "assetId", true)
	if err != nil {
		return s.fail("parse update_asset_metadata request", err, nil)
	}
	ext, err := stringArg(input, "ext", false)
	if err != nil {
		return s.fail("parse update_asset_metadata request", err, nil)
	}
	ext = normalizeAssetExt(ext)
	_, hasDisplayName := argumentValue(input, "displayName")
	_, hasRemark := argumentValue(input, "remark")
	_, hasTags := argumentValue(input, "tags")
	if !hasDisplayName && !hasRemark && !hasTags {
		return s.fail("parse update_asset_metadata request", coded(codeAssetsFavInvalidArgument, "at least one of displayName, remark, tags is required"), nil)
	}

	// 寻址：显式传入扩展名时直接使用；否则先定位附件（按完整编号或裸编号），
	// 顺带取得当前元数据用于增量保留。
	var existing *assetItem
	if ext != "" {
		assetID = stripAssetExtSuffix(assetID, ext)
	} else {
		item, err := resolveAssetForMeta(ctx, s, assetID)
		if err != nil {
			return s.fail("update asset metadata", err, map[string]any{"assetId": assetID})
		}
		existing = &item
		ext = normalizeAssetExt(item.Ext)
		assetID = stripAssetExtSuffix(firstNonEmpty(item.AssetID, assetID), ext)
	}

	displayName, err := stringArg(input, "displayName", false)
	if err != nil {
		return s.fail("parse update_asset_metadata request", err, nil)
	}
	remark, err := stringArg(input, "remark", false)
	if err != nil {
		return s.fail("parse update_asset_metadata request", err, nil)
	}
	tags, err := stringListArg(input, "tags")
	if err != nil {
		return s.fail("parse update_asset_metadata request", err, nil)
	}
	if tags == nil {
		tags = []string{}
	}

	// 增量保留：查询到当前附件时，未显式传入的字段沿用原值。
	merged := existing != nil
	var unpreserved []string
	if existing != nil {
		displayName = preserveAssetString(displayName, existing.DisplayName, hasDisplayName)
		remark = preserveAssetString(remark, existing.Remark, hasRemark)
		if !hasTags {
			tags = append([]string{}, existing.Tags...)
		}
	} else {
		unpreserved = unpreservedAssetMetadataFields(hasDisplayName, hasRemark, hasTags)
	}

	params := map[string]any{
		"assetId": assetID,
		"metadata": map[string]any{
			"displayName": displayName,
			"remark":      remark,
			"tags":        tags,
		},
	}
	setString(params, "ext", ext)
	raw, err := s.client.call(ctx, "hypercortex.assets.updateMetadata", params)
	if err != nil {
		return s.fail("update asset metadata", err, map[string]any{"assetId": assetID})
	}
	var item assetItem
	if err := json.Unmarshal(raw, &item); err != nil {
		return s.fail("decode update asset metadata result", err, nil)
	}
	fullID := firstNonEmpty(assetFullID(item.AssetID, item.Ext), assetID)
	facts := []resultFact{textFact("assetId", fullID), textFact("name", item.Name)}
	metadata := map[string]any{
		"assetId":        fullID,
		"rawAssetId":     item.AssetID,
		"name":           item.Name,
		"asset":          assetItemData(item),
		"mergedExisting": merged,
	}
	if len(unpreserved) > 0 {
		metadata["unpreservedFields"] = unpreserved
	}
	return s.succeed(ActionUpdateAssetMetadata, renderAssetItem("修改附件信息", item, unpreserved), facts, metadata)
}

// missingUploadSources 用解析后的绝对路径检查源文件：返回不存在（或不可读取）的路径清单。
// preserveAssetString 在调用方未显式提交时沿用既有字段值。
func preserveAssetString(value string, existing string, provided bool) string {
	if provided {
		return value
	}
	return existing
}

// unpreservedAssetMetadataFields 列出无既有档案时无法保留的元数据字段。
func unpreservedAssetMetadataFields(hasDisplayName bool, hasRemark bool, hasTags bool) []string {
	fields := make([]string, 0, 3)
	if !hasDisplayName {
		fields = append(fields, "displayName")
	}
	if !hasRemark {
		fields = append(fields, "remark")
	}
	if !hasTags {
		fields = append(fields, "tags")
	}
	return fields
}

func missingUploadSources(files []map[string]any) ([]string, error) {
	missing := make([]string, 0, len(files))
	for index, entry := range files {
		path, _ := entry["path"].(string)
		if strings.TrimSpace(path) == "" {
			continue
		}
		info, err := os.Stat(path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				missing = append(missing, path)
				continue
			}
			return nil, coded(codeFileNotFound, "无法读取源文件：%s：%v", path, err)
		}
		if info.IsDir() {
			return nil, coded(codeAssetsFavInvalidArgument, "argument \"files\" item %d 指向文件夹而不是文件：%s", index+1, path)
		}
	}
	return missing, nil
}

// resolveAssetForMeta 定位 update-meta 的目标附件：先按提交的完整编号精确匹配，
// 未命中时再按去掉「.扩展名」的裸编号匹配；命中多个扩展名时要求显式传入 ext。
func resolveAssetForMeta(ctx context.Context, s session, rawID string) (assetItem, error) {
	id := strings.TrimSpace(rawID)
	items, err := listAssetPool(ctx, s)
	if err != nil {
		return assetItem{}, err
	}
	candidates := []string{id}
	if dot := strings.LastIndex(id, "."); dot > 0 {
		candidates = append(candidates, strings.TrimSpace(id[:dot]))
	}
	for _, candidate := range candidates {
		item, state := matchAsset(items, candidate)
		switch state {
		case assetMatchSingle:
			return item, nil
		case assetMatchAmbiguous:
			return assetItem{}, item.ambiguousErr(candidate)
		}
	}
	return assetItem{}, coded(codeAssetNotFound, "附件不存在：%s（未在附件池中找到该编号，请先用 hyp asset list 确认编号）", id)
}

// assetMatchState 是附件编号匹配的三种结果：唯一命中 / 未命中 / 同编号多个扩展名。
type assetMatchState int

const (
	assetMatchNone assetMatchState = iota
	assetMatchSingle
	assetMatchAmbiguous
)

// ambiguousErr 把歧义匹配收敛为带可行动提示的参数错误：
// item.Ext 承载匹配到的全部扩展名（以顿号分隔），避免额外构造并行切片。
func (item assetItem) ambiguousErr(assetID string) error {
	return coded(codeAssetsFavInvalidArgument, "附件编号 %s 匹配到多个扩展名（%s），请显式传入 ext 以唯一确定目标", assetID, item.Ext)
}

// matchAsset 按编号精确匹配附件池条目（编号比较忽略大小写与两端空白）：
// 命中的唯一条目直接返回，多个不同扩展名则返回歧义状态。
func matchAsset(items []assetItem, assetID string) (assetItem, assetMatchState) {
	id := strings.TrimSpace(assetID)
	if id == "" {
		return assetItem{}, assetMatchNone
	}
	matches := make([]assetItem, 0, 2)
	for _, item := range items {
		if strings.EqualFold(strings.TrimSpace(item.AssetID), id) {
			matches = append(matches, item)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], assetMatchSingle
	case 0:
		return assetItem{}, assetMatchNone
	default:
		exts := make([]string, 0, len(matches))
		for _, match := range matches {
			exts = append(exts, normalizeAssetExt(match.Ext))
		}
		return assetItem{Ext: strings.Join(exts, "、")}, assetMatchAmbiguous
	}
}

// listAssetPool 扫描分页接口，取得附件池的全部条目。
func listAssetPool(ctx context.Context, s session) ([]assetItem, error) {
	items := make([]assetItem, 0, assetLookupPageSize)
	offset := 0
	for {
		params := map[string]any{"limit": assetLookupPageSize}
		setInt(params, "offset", offset)
		raw, err := s.client.call(ctx, "hypercortex.assets.listPage", params)
		if err != nil {
			return nil, err
		}
		var page assetPoolPage
		if err := json.Unmarshal(raw, &page); err != nil {
			return nil, fmt.Errorf("解析附件清单失败：%w", err)
		}
		items = append(items, page.Items...)
		offset += len(page.Items)
		if len(page.Items) == 0 || offset >= page.Total {
			return items, nil
		}
	}
}

// assetUploadFilesArg 解析上传提交的文件清单：条目字段只允许 path / displayName，
// path 必须显式提供且非空，并在发送前统一解析为绝对路径。
func assetUploadFilesArg(input ExecutionInput) ([]map[string]any, error) {
	items, err := objectListArg(input, "files")
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(items))
	for index, item := range items {
		entry := map[string]any{}
		for key := range item {
			switch key {
			case "path", "displayName":
			default:
				return nil, fmt.Errorf("argument \"files\" item %d has unknown field %q", index+1, key)
			}
		}
		path, ok := item["path"].(string)
		if !ok || strings.TrimSpace(path) == "" {
			return nil, fmt.Errorf("argument \"files\" item %d requires a non-empty \"path\"", index+1)
		}
		absolute, err := filepath.Abs(strings.TrimSpace(path))
		if err != nil {
			return nil, fmt.Errorf("argument \"files\" item %d path cannot be resolved to an absolute path: %w", index+1, err)
		}
		entry["path"] = absolute
		if displayName, ok := item["displayName"]; ok {
			text, ok := displayName.(string)
			if !ok {
				return nil, fmt.Errorf("argument \"files\" item %d \"displayName\" must be a string", index+1)
			}
			if trimmed := strings.TrimSpace(text); trimmed != "" {
				entry["displayName"] = trimmed
			}
		}
		out = append(out, entry)
	}
	return out, nil
}

// renderUploadAssets 渲染上传结果：完整附件编号、原始编号与引用标记逐条列出。
func renderUploadAssets(resources []resourceRef) string {
	var builder strings.Builder
	builder.WriteString("## 上传附件\n\n")
	if len(resources) == 0 {
		builder.WriteString("没有上传任何附件。\n")
		return builder.String()
	}
	for index, resource := range resources {
		fullID := assetFullID(resource.AssetID, resource.Ext)
		fmt.Fprintf(&builder, "%d. %s\n", index+1, firstNonEmpty(resource.Name, fullID))
		fmt.Fprintf(&builder, "   assetId：%s\n", firstNonEmpty(fullID, resource.AssetID))
		if rawID := strings.TrimSpace(resource.AssetID); rawID != "" && rawID != fullID {
			fmt.Fprintf(&builder, "   原始编号：%s\n", rawID)
		}
		if kindText := assetTypeText(resource.Kind, resource.Mime); kindText != "" {
			fmt.Fprintf(&builder, "   类型：%s\n", kindText)
		}
		if resource.Marker != "" {
			fmt.Fprintf(&builder, "   引用标记：%s\n", resource.Marker)
		}
		if resource.Reused {
			builder.WriteString("   （内容已存在，复用已有附件）\n")
		}
		builder.WriteString("\n")
	}
	builder.WriteString("将引用标记写入笔记正文即可引用对应附件；assetId 为完整带扩展名编号，可直接用于 hyp asset update-meta。\n")
	return builder.String()
}

// renderAssetItem 渲染单个附件信息；unpreserved 非空时追加醒目提示（未传 ext 时不会出现）。
func renderAssetItem(heading string, item assetItem, unpreserved []string) string {
	var builder strings.Builder
	builder.WriteString("## " + heading + "\n\n")
	fmt.Fprintf(&builder, "- assetId：%s\n", firstNonEmpty(assetFullID(item.AssetID, item.Ext), item.Name))
	if name := firstNonEmpty(item.DisplayName, item.SourceName, item.Name); name != "" {
		fmt.Fprintf(&builder, "- 显示名：%s\n", name)
	}
	if kindText := assetTypeText(item.Kind, item.Mime); kindText != "" {
		fmt.Fprintf(&builder, "- 类型：%s\n", kindText)
	}
	if item.Size > 0 {
		fmt.Fprintf(&builder, "- 大小：%s\n", displaySize(item.Size))
	}
	if len(item.Tags) > 0 {
		fmt.Fprintf(&builder, "- 标签：%s\n", strings.Join(item.Tags, "、"))
	}
	if remark := strings.TrimSpace(item.Remark); remark != "" {
		fmt.Fprintf(&builder, "- 备注：%s\n", oneLine(remark))
	}
	if stamp := displayTime(item.UpdatedAtMs); stamp != "" {
		fmt.Fprintf(&builder, "- 更新时间：%s\n", stamp)
	}
	if len(unpreserved) > 0 {
		fmt.Fprintf(&builder, "\n⚠ 本次显式传入了 ext，未查询现有元数据：未提供的 %s 将被按空值写入。建议改用完整附件编号（如 abc.png）且不传 --ext，工具会自动保留未修改字段。\n", strings.Join(unpreserved, "、"))
	}
	return builder.String()
}

// assetItemData 把单个附件条目转换为结构化对象（字段与后端接口同名）。
func assetItemData(item assetItem) map[string]any {
	return map[string]any{
		"relPath":      item.RelPath,
		"name":         item.Name,
		"assetId":      item.AssetID,
		"ext":          item.Ext,
		"kind":         item.Kind,
		"mime":         item.Mime,
		"sourceName":   item.SourceName,
		"displayName":  item.DisplayName,
		"remark":       item.Remark,
		"tags":         append([]string{}, item.Tags...),
		"size":         item.Size,
		"createdAtMs":  int64(item.CreatedAtMs),
		"uploadedAtMs": int64(item.UploadedAtMs),
		"updatedAtMs":  int64(item.UpdatedAtMs),
		"modifiedMs":   int64(item.ModifiedMs),
	}
}
