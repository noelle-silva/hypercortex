> 归属：[仓库总入口](../README.md)

# 文档总索引

本目录存放 `hypercortex` 的对外专题说明。

## 专题导航

| 文档 | 干嘛的 | 什么时候必读 |
| --- | --- | --- |
| [开发、构建与测试](development.md) | 本地启动、Go sidecar / Tauri / CLI 构建与自动化测试入口 | 准备开发调试、构建产物或验证改动时 |

## 平台内嵌指南原文

以下指南由 `backend-go/guides/catalog.go` 通过 `go:embed *.md` 编入应用二进制，随应用同版本发布；此处保留原文入口，供源码仓内直接阅读与文档可达性检查：

- [平台概览与核心概念](../backend-go/guides/01-overview.md)
- [占位符与内容语法规范](../backend-go/guides/02-syntax.md)
- [多面结构与各面写作规范](../backend-go/guides/03-faces.md)
- [读写工作流与安全协作约定](../backend-go/guides/04-writing.md)
