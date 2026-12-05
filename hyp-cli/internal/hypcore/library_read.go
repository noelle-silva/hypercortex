package hypcore

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// runListFavorites 查看收藏夹结构与其内容。
func runListFavorites(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionListFavorites)
	if err != nil {
		return failure("open hyp session", err, ActionListFavorites, "", nil)
	}
	raw, err := s.client.call(ctx, "hypercortex.favorites.tryLoad", map[string]any{})
	if err != nil {
		return s.fail("list favorites", err, nil)
	}
	var doc favoritesDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return s.fail("decode favorites result", err, nil)
	}
	payload, folderCount, itemCount := renderFavorites(doc)
	facts := []resultFact{intFact("folders", folderCount), intFact("items", itemCount)}
	metadata := map[string]any{
		"folderCount": folderCount,
		"itemCount":   itemCount,
		"data":        favoritesDocData(doc),
	}
	if doc.UpdatedAtMs > 0 {
		metadata["updatedAtMs"] = int64(doc.UpdatedAtMs)
	}
	return s.succeed(ActionListFavorites, payload, facts, metadata)
}

// favoritesDocData 把收藏夹文档转换为结构化数据：完整层级（folders + refsByFolderId）
// 原样交给 --json 调用方，不再依赖正文缩进推断层级。
func favoritesDocData(doc favoritesDoc) map[string]any {
	folders := make(map[string]any, len(doc.Folders))
	for id, folder := range doc.Folders {
		folders[id] = map[string]any{
			"id":          folder.ID,
			"title":       folder.Title,
			"description": folder.Description,
			"createdAtMs": int64(folder.CreatedAtMs),
			"updatedAtMs": int64(folder.UpdatedAtMs),
		}
	}
	refsByFolderID := make(map[string]any, len(doc.RefsByFolderID))
	for folderID, refs := range doc.RefsByFolderID {
		items := make([]map[string]any, 0, len(refs))
		for _, ref := range refs {
			items = append(items, map[string]any{
				"id":          ref.ID,
				"folderId":    ref.FolderID,
				"kind":        ref.Kind,
				"targetId":    ref.TargetID,
				"createdAtMs": int64(ref.CreatedAtMs),
				"updatedAtMs": int64(ref.UpdatedAtMs),
			})
		}
		refsByFolderID[folderID] = items
	}
	return map[string]any{
		"version":        doc.Version,
		"rootFolderId":   doc.RootFolderID,
		"updatedAtMs":    int64(doc.UpdatedAtMs),
		"folders":        folders,
		"refsByFolderId": refsByFolderID,
	}
}

// runListTrash 查看回收站（只读）。
func runListTrash(ctx context.Context, input ExecutionInput) ExecutionOutput {
	s, err := openSession(input, ActionListTrash)
	if err != nil {
		return failure("open hyp session", err, ActionListTrash, "", nil)
	}
	raw, err := s.client.call(ctx, "hypercortex.trash.list", map[string]any{})
	if err != nil {
		return s.fail("list trash", err, nil)
	}
	items := []trashItem{}
	if err := json.Unmarshal(raw, &items); err != nil {
		return s.fail("decode trash result", err, nil)
	}
	facts := []resultFact{intFact("count", len(items))}
	metadata := map[string]any{
		"count": len(items),
		"data":  map[string]any{"items": trashItemsData(items), "total": len(items)},
	}
	return s.succeed(ActionListTrash, renderTrash(items), facts, metadata)
}

// trashItemsData 把回收站条目转换为结构化数组（字段与后端接口同名）。
func trashItemsData(items []trashItem) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, map[string]any{
			"kind":        item.Kind,
			"id":          item.ID,
			"title":       item.Title,
			"dir":         item.Dir,
			"assetId":     item.AssetID,
			"ext":         item.Ext,
			"noteId":      item.NoteID,
			"faceId":      item.FaceID,
			"createdAtMs": int64(item.CreatedAtMs),
			"updatedAtMs": int64(item.UpdatedAtMs),
			"deletedAtMs": int64(item.DeletedAtMs),
			"originalDir": item.OriginalDir,
		})
	}
	return out
}

// runListRepos 查看仓库清单：只列出本地配置里注册的条目（仓库 id 与描述），不展示钥匙；
// 该动作不访问 HyperCortex，不依赖它是否在运行。
func runListRepos(input ExecutionInput) ExecutionOutput {
	cfg, err := loadValidatedConfig(input)
	if err != nil {
		return failure("load repository configuration", err, ActionListRepos, "local", nil)
	}
	maxOutput, err := effectiveMaxOutputChars(input, cfg)
	if err != nil {
		return failure("load hyp config", err, ActionListRepos, "local", nil)
	}
	facts := []resultFact{intFact("count", len(cfg.Repos))}
	content, truncated := composeContent(renderRepos(cfg), ActionListRepos, "local", facts, maxOutput)
	repos := make([]map[string]any, 0, len(cfg.Repos))
	for _, entry := range cfg.Repos {
		repos = append(repos, map[string]any{
			"id":          entry.ID,
			"description": entry.Description,
			"hasKey":      strings.TrimSpace(entry.Key) != "",
		})
	}
	metadata := map[string]any{
		"action": ActionListRepos,
		"count":  len(cfg.Repos),
		"data":   map[string]any{"items": repos, "total": len(repos)},
	}
	if description, err := stringArg(input, "description", false); err == nil && description != "" {
		metadata["description"] = description
	}
	if truncated {
		metadata["truncated"] = true
	}
	return ExecutionOutput{
		Status:   StatusSuccess,
		Content:  content,
		Metadata: metadata,
	}
}

// renderRepos 渲染已注册仓库条目：只有 id 与描述，钥匙永不进入输出。
func renderRepos(cfg PortableConfig) string {
	var builder strings.Builder
	builder.WriteString("## 已注册仓库\n\n")
	for _, entry := range cfg.Repos {
		if entry.Description != "" {
			fmt.Fprintf(&builder, "- %s：%s\n", entry.ID, entry.Description)
			continue
		}
		fmt.Fprintf(&builder, "- %s\n", entry.ID)
	}
	return builder.String()
}

// renderFavorites 以深度优先方式渲染收藏夹树，并返回收藏夹数与内容条目数。
// 缩进规则：根标题是 `### 标题`，根的直接子条目（子收藏夹、笔记、附件）不缩进；
// 深度 d>=1 的收藏夹节点缩进 2*(d-1) 个空格，其全部直接子条目严格多缩进一层
// （childIndent = indent + "  "），保证任意条目的层级只由缩进唯一确定。
func renderFavorites(doc favoritesDoc) (string, int, int) {
	var builder strings.Builder
	builder.WriteString("## 收藏夹\n\n")
	if doc.RootFolderID == "" && len(doc.Folders) == 0 {
		builder.WriteString("该仓库尚未初始化收藏夹。\n")
		return builder.String(), 0, 0
	}
	if doc.UpdatedAtMs > 0 {
		fmt.Fprintf(&builder, "版本（updatedAtMs）：%d\n\n", int64(doc.UpdatedAtMs))
	}
	rootID := firstNonEmpty(doc.RootFolderID, "root")
	folderCount := 0
	itemCount := 0
	visited := map[string]bool{}
	var walk func(folderID string, depth int)
	walk = func(folderID string, depth int) {
		indent := ""
		childIndent := ""
		if depth > 0 {
			indent = strings.Repeat("  ", depth-1)
			childIndent = indent + "  "
		}
		folder, ok := doc.Folders[folderID]
		if !ok {
			fmt.Fprintf(&builder, "%s- 收藏夹：%s（未找到）\n", indent, folderID)
			return
		}
		if visited[folderID] {
			fmt.Fprintf(&builder, "%s- 收藏夹：%s（已在前文列出）\n", indent, folderID)
			return
		}
		visited[folderID] = true
		folderCount++
		title := firstNonEmpty(folder.Title, folderID)
		if depth == 0 {
			fmt.Fprintf(&builder, "### %s（%s）\n\n", title, folderID)
		} else {
			fmt.Fprintf(&builder, "%s- 收藏夹：%s（%s）\n", indent, title, folderID)
		}
		if description := strings.TrimSpace(folder.Description); description != "" {
			fmt.Fprintf(&builder, "%s说明：%s\n", childIndent, oneLine(description))
		}
		for _, ref := range doc.RefsByFolderID[folderID] {
			switch strings.TrimSpace(ref.Kind) {
			case "folder":
				walk(ref.TargetID, depth+1)
			case "note":
				itemCount++
				fmt.Fprintf(&builder, "%s- 笔记：%s\n", childIndent, ref.TargetID)
			case "asset":
				itemCount++
				fmt.Fprintf(&builder, "%s- 附件：%s\n", childIndent, ref.TargetID)
			default:
				itemCount++
				fmt.Fprintf(&builder, "%s- %s：%s\n", childIndent, ref.Kind, ref.TargetID)
			}
		}
		if depth == 0 {
			builder.WriteString("\n")
		}
	}
	walk(rootID, 0)
	return builder.String(), folderCount, itemCount
}

// renderTrash 渲染回收站条目（只读，恢复需在 HyperCortex 界面侧操作）。
func renderTrash(items []trashItem) string {
	var builder strings.Builder
	builder.WriteString("## 回收站\n\n")
	if len(items) == 0 {
		builder.WriteString("回收站为空。\n")
		return builder.String()
	}
	for index, item := range items {
		fmt.Fprintf(&builder, "%d. [%s] %s\n", index+1, trashKindLabel(item.Kind), firstNonEmpty(item.Title, item.ID))
		fmt.Fprintf(&builder, "   id：%s\n", item.ID)
		if stamp := displayTime(item.DeletedAtMs); stamp != "" {
			fmt.Fprintf(&builder, "   删除时间：%s\n", stamp)
		}
		if strings.TrimSpace(item.OriginalDir) != "" {
			fmt.Fprintf(&builder, "   原位置：%s\n", item.OriginalDir)
		}
		builder.WriteString("\n")
	}
	return builder.String()
}

func trashKindLabel(kind string) string {
	switch strings.TrimSpace(kind) {
	case "note":
		return "笔记"
	case "asset":
		return "附件"
	case "face":
		return "面"
	default:
		return kind
	}
}
