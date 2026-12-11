package main

import (
	"sort"
	"strings"
)

// assetSearchQuery 是一次附件搜索请求的全部条件：文本维度、类型、大小、时间范围与分段。
type assetSearchQuery struct {
	Scope         string
	Query         string
	Fields        []string
	Kind          string
	SizeFrom      float64
	SizeTo        float64
	UpdatedFromMs float64
	UpdatedToMs   float64
	Limit         int
	Offset        int
}

// queryAssetSearch 在附件元信息上搜索附件：
// fields 选择参与文本匹配的维度（name/remark/tags 可自由组合；缺省为全部三项，name 覆盖显示名/来源名）；
// kind/sizeFrom/sizeTo/updatedFromMs/updatedToMs 为过滤条件；
// 未提供关键词时按过滤条件列出附件（按更新时间倒序），提供关键词时按命中维度计分排序。
// 返回结果同时给出过滤命中总数（与窗口无关），供调用方判断是否还有下一页。
func (svc *service) queryAssetSearch(query assetSearchQuery) (assetPoolPage, error) {
	limit, offset := normalizeSearchWindow(query.Limit, query.Offset)
	fieldSet, err := normalizeSearchFields(query.Fields, assetSearchFields)
	if err != nil {
		return assetPoolPage{}, err
	}
	matcher := newAssetSearchMatcher(query.Query, fieldSet)
	kind := strings.TrimSpace(query.Kind)

	items, err := svc.listAssets(query.Scope)
	if err != nil {
		return assetPoolPage{}, err
	}

	hits := []assetSearchHit{}
	for _, item := range items {
		if !assetSearchMatches(item, query, kind) {
			continue
		}
		score, matched := matcher.score(item)
		if !matched {
			continue
		}
		hits = append(hits, assetSearchHit{item: item, score: score})
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		if hits[i].item.UpdatedAtMs != hits[j].item.UpdatedAtMs {
			return hits[i].item.UpdatedAtMs > hits[j].item.UpdatedAtMs
		}
		return hits[i].item.AssetID < hits[j].item.AssetID
	})
	total := len(hits)
	if offset >= total {
		return assetPoolPage{Items: []assetPoolItem{}, Total: total}, nil
	}
	hits = hits[offset:]
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]assetPoolItem, 0, len(hits))
	for _, hit := range hits {
		out = append(out, hit.item)
	}
	return assetPoolPage{Items: out, Total: total}, nil
}

// assetSearchHit 是附件搜索的中间命中：保留条目本身与文本得分，供排序后截窗。
type assetSearchHit struct {
	item  assetPoolItem
	score int
}

// assetSearchMatcher 汇总一次搜索的关键词与文本维度开关，避免在循环里重复解析。
type assetSearchMatcher struct {
	tokens      []string
	matchName   bool
	matchRemark bool
	matchTags   bool
}

func newAssetSearchMatcher(rawQuery string, fieldSet map[string]bool) assetSearchMatcher {
	explicitFields := len(fieldSet) > 0
	return assetSearchMatcher{
		tokens:      normalizeSearchTokens(rawQuery),
		matchName:   !explicitFields || fieldSet["name"],
		matchRemark: !explicitFields || fieldSet["remark"],
		matchTags:   !explicitFields || fieldSet["tags"],
	}
}

// score 返回附件命中得分；无关键词时全部命中且得分为 0。
func (matcher assetSearchMatcher) score(item assetPoolItem) (int, bool) {
	if len(matcher.tokens) == 0 {
		return 0, true
	}
	score := 0
	if matcher.matchName && textMatchesTokens(assetSearchNameText(item), matcher.tokens) {
		score += 12
	}
	if matcher.matchRemark && textMatchesTokens(item.Remark, matcher.tokens) {
		score += 6
	}
	if matcher.matchTags && len(item.Tags) > 0 && textMatchesTokens(strings.Join(item.Tags, " "), matcher.tokens) {
		score += 6
	}
	if score == 0 {
		return 0, false
	}
	return score, true
}

// assetSearchMatches 判断附件是否满足类型、大小与时间范围过滤。
func assetSearchMatches(item assetPoolItem, query assetSearchQuery, kind string) bool {
	if kind != "" && item.Kind != kind {
		return false
	}
	if query.SizeFrom > 0 && float64(item.Size) < query.SizeFrom {
		return false
	}
	if query.SizeTo > 0 && float64(item.Size) > query.SizeTo {
		return false
	}
	if query.UpdatedFromMs > 0 && item.UpdatedAtMs < query.UpdatedFromMs {
		return false
	}
	if query.UpdatedToMs > 0 && item.UpdatedAtMs > query.UpdatedToMs {
		return false
	}
	return true
}

// assetSearchNameText 汇总附件的「名字」文本：显示名 / 来源名（不含系统编号）。
func assetSearchNameText(item assetPoolItem) string {
	parts := make([]string, 0, 2)
	for _, part := range []string{item.DisplayName, item.SourceName} {
		if text := strings.TrimSpace(part); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, " ")
}
