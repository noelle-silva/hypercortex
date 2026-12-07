package hypcore

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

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
