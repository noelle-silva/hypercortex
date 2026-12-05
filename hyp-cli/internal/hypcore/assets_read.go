package hypcore

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// codeAssetsFavInvalidArgument 是附件 / 收藏夹命令参数校验失败的标准机器可读错误码
// （与统一错误码表保持一致）。
const codeAssetsFavInvalidArgument = "INVALID_ARGUMENT"

// runSearchAssets 搜索附件：文本维度、类型、大小、更新时间范围与分页都是同一个接口的参数；
// 未提供关键词时按过滤条件列出附件（按更新时间倒序）。
func runSearchAssets(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionSearchAssets)
	if err != nil {
		return failure("open hyp session", err, ActionSearchAssets, "", nil)
	}
	query, err := stringArg(input, "query", false)
	if err != nil {
		return s.fail("parse search_assets request", err, nil)
	}
	fields, err := stringListArg(input, "fields")
	if err != nil {
		return s.fail("parse search_assets request", err, nil)
	}
	kind, err := stringArg(input, "kind", false)
	if err != nil {
		return s.fail("parse search_assets request", err, nil)
	}
	sizeFrom, err := numberArg(input, "sizeFrom")
	if err != nil {
		return s.fail("parse search_assets request", err, nil)
	}
	sizeTo, err := numberArg(input, "sizeTo")
	if err != nil {
		return s.fail("parse search_assets request", err, nil)
	}
	updatedFrom, err := numberArg(input, "updatedFromMs")
	if err != nil {
		return s.fail("parse search_assets request", err, nil)
	}
	updatedTo, err := numberArg(input, "updatedToMs")
	if err != nil {
		return s.fail("parse search_assets request", err, nil)
	}
	limit, err := intArg(input, "limit")
	if err != nil {
		return s.fail("parse search_assets request", err, nil)
	}
	if _, provided := argumentValue(input, "limit"); provided && limit <= 0 {
		return s.fail("parse search_assets request", coded(codeAssetsFavInvalidArgument, "argument \"limit\" must be greater than zero"), nil)
	}
	offset, err := intArg(input, "offset")
	if err != nil {
		return s.fail("parse search_assets request", err, nil)
	}
	if _, provided := argumentValue(input, "offset"); provided && offset < 0 {
		return s.fail("parse search_assets request", coded(codeAssetsFavInvalidArgument, "argument \"offset\" must not be negative"), nil)
	}

	params := map[string]any{}
	setString(params, "query", query)
	setStringList(params, "fields", fields)
	setString(params, "kind", kind)
	setNumber(params, "sizeFrom", sizeFrom)
	setNumber(params, "sizeTo", sizeTo)
	setNumber(params, "updatedFromMs", updatedFrom)
	setNumber(params, "updatedToMs", updatedTo)
	setInt(params, "limit", limit)
	setInt(params, "offset", offset)
	raw, err := s.client.call(ctx, "hypercortex.search.queryAssets", params)
	if err != nil {
		return s.fail("search assets", err, queryMetadata(query))
	}
	var page assetPoolPage
	if err := json.Unmarshal(raw, &page); err != nil {
		return s.fail("decode assets result", err, nil)
	}

	facts := []resultFact{intFact("count", len(page.Items)), intFact("total", page.Total)}
	metadata := assetPageMetadata(page, limit, offset, query)
	if next, ok := metadata["nextOffset"].(int); ok {
		facts = append(facts, intFact("nextOffset", next))
	}
	return s.succeed(ActionSearchAssets, renderAssetItems(page.Items, query), facts, metadata)
}

// assetPageMetadata 组装附件分页结果的元数据：count/total 恒有，limit/offset 始终回显实际生效值，
// data 给出完整结构化条目，供 --json 调用方直接消费。
func assetPageMetadata(page assetPoolPage, limit int, offset int, query string) map[string]any {
	items := make([]map[string]any, 0, len(page.Items))
	for _, item := range page.Items {
		items = append(items, assetItemData(item))
	}
	metadata := map[string]any{
		"count":  len(page.Items),
		"total":  page.Total,
		"limit":  limit,
		"offset": offset,
		"data":   map[string]any{"items": items, "total": page.Total},
	}
	if strings.TrimSpace(query) != "" {
		metadata["query"] = query
	}
	// 仍有未返回条目时给出续读位置（与是否显式指定 limit 无关，避免调用方无从续读）。
	if next := offset + len(page.Items); next < page.Total {
		metadata["nextOffset"] = next
	}
	return metadata
}

// runListAssets 查看附件清单 / 信息：按修改时间倒序列出附件池，支持 limit / offset 分页续读。
func runListAssets(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionListAssets)
	if err != nil {
		return failure("open hyp session", err, ActionListAssets, "", nil)
	}
	limit, err := intArg(input, "limit")
	if err != nil {
		return s.fail("parse list_assets request", err, nil)
	}
	if _, provided := argumentValue(input, "limit"); provided && limit <= 0 {
		return s.fail("parse list_assets request", coded(codeAssetsFavInvalidArgument, "argument \"limit\" must be greater than zero"), nil)
	}
	offset, err := intArg(input, "offset")
	if err != nil {
		return s.fail("parse list_assets request", err, nil)
	}
	if _, provided := argumentValue(input, "offset"); provided && offset < 0 {
		return s.fail("parse list_assets request", coded(codeAssetsFavInvalidArgument, "argument \"offset\" must not be negative"), nil)
	}

	params := map[string]any{}
	setInt(params, "limit", limit)
	setInt(params, "offset", offset)
	raw, err := s.client.call(ctx, "hypercortex.assets.listPage", params)
	if err != nil {
		return s.fail("list assets", err, nil)
	}
	var page assetPoolPage
	if err := json.Unmarshal(raw, &page); err != nil {
		return s.fail("decode assets result", err, nil)
	}
	facts := []resultFact{intFact("count", len(page.Items)), intFact("total", page.Total)}
	metadata := assetPageMetadata(page, limit, offset, "")
	if next, ok := metadata["nextOffset"].(int); ok {
		facts = append(facts, intFact("nextOffset", next))
	}
	return s.succeed(ActionListAssets, renderAssetItems(page.Items, ""), facts, metadata)
}

func renderAssetItems(items []assetItem, query string) string {
	var builder strings.Builder
	builder.WriteString("## 附件\n\n")
	if strings.TrimSpace(query) == "" {
		builder.WriteString("按修改时间倒序列出附件。\n\n")
	} else {
		builder.WriteString("关键词：" + oneLine(query) + "\n\n")
	}
	if len(items) == 0 {
		builder.WriteString("未找到附件。\n")
		return builder.String()
	}
	for index, item := range items {
		fmt.Fprintf(&builder, "%d. %s\n", index+1, assetDisplayName(item))
		fmt.Fprintf(&builder, "   assetId：%s ｜ 大小：%s\n", item.Name, displaySize(item.Size))
		if kindText := assetTypeText(item.Kind, item.Mime); kindText != "" {
			fmt.Fprintf(&builder, "   类型：%s\n", kindText)
		}
		if strings.TrimSpace(item.RelPath) != "" {
			fmt.Fprintf(&builder, "   路径：%s\n", item.RelPath)
		}
		if len(item.Tags) > 0 {
			fmt.Fprintf(&builder, "   标签：%s\n", strings.Join(item.Tags, "、"))
		}
		if remark := strings.TrimSpace(item.Remark); remark != "" {
			fmt.Fprintf(&builder, "   备注：%s\n", oneLine(remark))
		}
		if stamp := displayTime(item.UpdatedAtMs); stamp != "" {
			fmt.Fprintf(&builder, "   更新时间：%s（updatedAtMs=%d）\n", stamp, int64(item.UpdatedAtMs))
		}
		builder.WriteString("\n")
	}
	return builder.String()
}

// assetDisplayName 给出附件的最优先展示名：显示名 → 来源名 → 系统编号文件名。
func assetDisplayName(item assetItem) string {
	return firstNonEmpty(item.DisplayName, item.SourceName, item.Name, item.AssetID)
}
