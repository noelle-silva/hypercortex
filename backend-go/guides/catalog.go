// Package guides 托管随 HyperCortex 应用同版本发布的平台指南（Markdown 原文经 go:embed 编入二进制）。
// 外部工具（如 hyp-cli）通过应用接口按目录按需拉取，避免 CLI 硬编码过时规范。
package guides

import (
	"embed"
	"strings"
)

//go:embed *.md
var guideFiles embed.FS

// Entry 描述目录中的一篇可用指南（不含正文，用于目录浏览与按需选择）。
type Entry struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	When    string `json:"when"`
}

// Document 是一篇完整指南（元数据 + Markdown 原文）。
type Document struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	When    string `json:"when"`
	Content string `json:"content"`
}

// ListResult 是目录查询的返回结构。
type ListResult struct {
	Guides []Entry `json:"guides"`
}

type catalogItem struct {
	entry Entry
	file  string
}

// catalog 是平台指南的有序注册表：后续新增指南只需在目录放入 .md 并在此登记一项，
// CLI 侧零改动即可自动发现。
var catalog = []catalogItem{
	{
		entry: Entry{
			Name:    "overview",
			Title:   "平台概览与核心概念",
			Summary: "讲清 HyperCortex 是什么，以及仓库、笔记、多面、附件池、收藏夹、版本快照、关系图与回收站等核心概念",
			When:    "首次接触 HyperCortex，或需要理解平台数据模型与边界时",
		},
		file: "01-overview.md",
	},
	{
		entry: Entry{
			Name:    "syntax",
			Title:   "占位符与内容语法规范",
			Summary: "笔记互引 [[note_id=...]]、附件引用 {{asset:...}}、Markdown 扩展（Mermaid / 数学公式）与外部文档 hyp-ref 的完整写法",
			When:    "撰写或编辑笔记正文、插入图片/视频/文档附件、建立笔记引用或外部引用时必读",
		},
		file: "02-syntax.md",
	},
	{
		entry: Entry{
			Name:    "faces",
			Title:   "多面结构与各面写作规范",
			Summary: "一篇笔记如何组织多个面，以及 markdown、html、mindmap 三种面的内容格式、唯一性约束与设置项说明",
			When:    "创建多面笔记、编写 HTML 展示页、生成思维导图 JSON 或调整面显示设置时",
		},
		file: "03-faces.md",
	},
	{
		entry: Entry{
			Name:    "writing",
			Title:   "读写工作流与安全协作约定",
			Summary: "通过 CLI 或外部 RPC 安全读写笔记与附件的推荐流程，含寻址、乐观锁、局部改字、分段续读与快照发布",
			When:    "准备用 CLI 或自动化脚本高频/批量读写 HyperCortex 知识库时",
		},
		file: "04-writing.md",
	},
}

// List 返回全部可用指南的有序目录（副本）。
func List() []Entry {
	out := make([]Entry, 0, len(catalog))
	for _, item := range catalog {
		out = append(out, item.entry)
	}
	return out
}

// Names 返回全部合法指南名称（有序）。
func Names() []string {
	out := make([]string, 0, len(catalog))
	for _, item := range catalog {
		out = append(out, item.entry.Name)
	}
	return out
}

// Get 按名称（大小写不敏感）返回指定指南的完整元数据与 Markdown 原文。
func Get(name string) (Document, bool) {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		return Document{}, false
	}
	for _, item := range catalog {
		if strings.ToLower(item.entry.Name) != key {
			continue
		}
		raw, err := guideFiles.ReadFile(item.file)
		if err != nil {
			return Document{}, false
		}
		content := strings.ReplaceAll(string(raw), "\r\n", "\n")
		return Document{
			Name:    item.entry.Name,
			Title:   item.entry.Title,
			Summary: item.entry.Summary,
			When:    item.entry.When,
			Content: content,
		}, true
	}
	return Document{}, false
}
