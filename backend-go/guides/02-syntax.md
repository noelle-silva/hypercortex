# 占位符与内容语法规范

HyperCortex 在笔记正文中采用统一的占位符协议来表达「笔记互引」与「附件嵌入」，并在 Markdown 面支持 Mermaid 图表与数学公式扩展。

## 1. 笔记引用占位符：`[[note_id=...]]`

用于在一篇笔记中引用另一篇笔记（甚至精确指向目标笔记的某个面），并自动纳入仓库关系图（Relations）。

### 语法格式

```text
[[note_id=<noteId>]]
[[note_id=<noteId>|face=<faceId>]]
[[note_id=<noteId>|title=<自定义显示名>|remarks=<备注>]]
[[note_id=<noteId>|face=<faceId>|title=<自定义显示名>|remarks=<备注>]]
```

### 字段说明

| 字段 | 是否必填 | 说明 |
| --- | --- | --- |
| `note_id` | 必填 | 目标笔记的唯一 `noteId`（稳定不变，改标题或目录后仍有效）。 |
| `face` | 可选 | 目标笔记的 `faceId`（如 `text`、`html`、`mindmap`），点击跳转时直达对应面。 |
| `title` | 可选 | 自定义展示文字。**留空（`title=`）或省略**时，界面自动实时跟随目标笔记的当前标题。 |
| `remarks` | 可选 | 仅用于源码侧可读备注（例如记录插入时目标笔记的标题，便于纯文本阅读）。 |

### 推荐写法与约束

- **桌面界面复制格式**：`[[note_id=20261205204103396|title=|remarks=文档体系总规范]]`（不覆盖标题，同时纯文本一眼看懂指向谁）。
- **单行约束**：整个 `[[...]]` 必须在同一行内，内部不能出现换行符或多余的 `]`。
- **特殊字符转写**：若 `title` 或 `remarks` 中包含 `|` 或 `]]`，请替换为全角 `｜` 或 `］］`，避免破坏分隔。
- **跨面生效**：`markdown` 面、`html` 面、`mindmap` 节点文本中的 `[[note_id=...]]` 都会被关系图提取；位于围栏代码块、行内反引号、HTML `<script>` / `<style>` / `<code>` / `<pre>` / `<!-- ... -->` 注释内的示例不会触发解析。

## 2. 附件引用占位符：`{{asset:...}}`

用于在 Markdown 正文中嵌入仓库附件池中的图片、视频、PDF、Word、EPUB 或其他文件。

### 语法格式

```text
{{asset:<assetId>.<ext>}}
{{asset:<assetId>.<ext>||<width>}}
{{asset:<assetId>.<ext>|<显示名>|<width>}}
```

### 规则与默认宽度

- **直接复用上传返回的 `marker`**：通过 `hyp asset upload` 上传文件后，响应会自带标准 `marker`，直接粘贴即可：
  - 图片默认带宽度 `320`：`{{asset:<assetId>.png||320}}`
  - 视频默认带宽度 `480`：`{{asset:<assetId>.mp4||480}}`
  - 文档及其他附件不带宽度：`{{asset:<assetId>.pdf}}`
- **自定义显示名与宽度**：如需给文档链接或媒体指定显示名，用单竖线三段写法，例如 `{{asset:abc123.pdf|架构评审稿|320}}`；只改宽度不改名时使用双竖线 `||<像素宽>`。
- **代码块保护**：放在围栏代码块或行内反引号内的 `{{asset:...}}` 仅按纯文本展示，不会渲染为附件。

## 3. Markdown 扩展渲染

- **Mermaid 图表**：使用闭合的围栏代码块，语言标记支持 `mermaid`、`flowchart`、`graph`。
- **数学公式**：支持行内 `$...$` 与块级 `$$...$$`（代码块与行内反引号内不触发）。

## 4. 外部仓库文档引用指针（`hyp-ref`）

在 HyperCortex 之外的本地 Git 仓库 Markdown 文档（如 `management/`）中，如需声明对某篇 HyperCortex 笔记的弱指针并用 `hyp ref check` 校验有效性，可使用渲染隐身的 HTML 注释：

```markdown
<!-- hyp-ref: <仓库id> @ <noteId> -->
<!-- hyp-ref: <仓库id> @ <noteId> @ <updatedAtMs> -->
```

- 省略第三段时只校验笔记是否存活（未删除、未进回收站）；
- 带第三段 `updatedAtMs` 时同时校验目标笔记是否有更新。
