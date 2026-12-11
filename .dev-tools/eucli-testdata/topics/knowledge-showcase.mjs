import { registerTopic } from '../engine/registry.mjs'
import { createPngBuffer } from '../engine/png.mjs'
import {
  addFavoriteFolder,
  addFavoriteRef,
  extractFaceRefs,
  mergeAssetIndex,
  readFavoritesDoc,
  rebuildNoteIndexes,
  requirePrimaryRepo,
  syntheticId,
  writeAssetFile,
  writeFavoritesDoc,
  writeNotePackage,
  writeRepoIdentity,
  writeTrashNotePackage,
} from '../engine/repo-io.mjs'

const ASSET_COLOR = [66, 133, 244, 255]

function buildShowcaseNotes(context) {
  const prefix = context.batchPrefix
  const notePrimary = syntheticId(context, 'show', 1)
  const noteFaces = syntheticId(context, 'show', 2)
  const noteHtml = syntheticId(context, 'show', 3)

  const primaryMarkdown = `# 欢迎使用 HyperCortex

这是一篇由 eucli-testdata 生成的演示笔记（批次 ${prefix}）。

## 关联阅读

- [[note_id=${noteFaces}|face=text|title=多面能力演示]]
- [[note_id=${noteHtml}|face=text|title=HTML 与素材演示]]

> 所有路径与名称均为合成占位，不对应宿主机真实目录。
`

  const facesMarkdown = `## 文本面与思维导图面

本篇同时包含文本面与思维导图面，用于验收多面文档的读取与搜索。

- [[note_id=${notePrimary}|face=text|title=欢迎使用 HyperCortex]]

思维导图中的节点同样可以引用其他笔记。
`

  const mindmapDocument = {
    data: { text: `多面能力演示（${prefix}）` },
    children: [
      { data: { text: '文本面与导图面共存' }, children: [] },
      {
        data: { text: `引用：[[note_id=${noteHtml}|face=text|title=HTML 与素材演示]]` },
        children: [],
      },
    ],
  }

  const htmlMarkdown = `## HTML 与素材演示

本篇同时包含文本面与 HTML 面，并引用主笔记。

[[note_id=${notePrimary}|face=text|title=欢迎使用 HyperCortex]]
`

  const htmlDocument = `<!doctype html>
<html lang="zh-CN">
  <head><meta charset="utf-8"><title>HTML 面演示</title></head>
  <body>
    <article>
      <h1>HTML 面演示</h1>
      <p>批次 ${prefix}：该页面由测试数据生成器写入。</p>
      <p>关联主笔记：[[note_id=${notePrimary}|face=text|title=欢迎使用 HyperCortex]]</p>
    </article>
  </body>
</html>
`

  return { notePrimary, noteFaces, noteHtml, primaryMarkdown, facesMarkdown, mindmapDocument, htmlMarkdown, htmlDocument }
}

export const knowledgeShowcaseTopic = {
  name: 'knowledge-showcase',
  category: 'curated',
  description: '多实体完整演示态：多篇互引笔记、思维导图与 HTML 面、收藏夹、PNG 素材与可恢复回收站记录',
  standaloneRaw: false,
  generate(context) {
    const repo = requirePrimaryRepo(context.outDir)
    writeRepoIdentity(context.outDir, {
      id: repo.id,
      title: '展示知识库',
      createdAtMs: repo.createdAtMs,
    })

    const prefix = context.batchPrefix
    const notes = buildShowcaseNotes(context)
    const now = context.baseTimeMs
    const refsContribution =
      extractFaceRefs('markdown', notes.primaryMarkdown).length +
      extractFaceRefs('markdown', notes.facesMarkdown).length +
      extractFaceRefs('mindmap', JSON.stringify(notes.mindmapDocument)).length +
      extractFaceRefs('markdown', notes.htmlMarkdown).length +
      extractFaceRefs('html', notes.htmlDocument).length

    const assetId = syntheticId(context, 'asset', 1)
    const assetBuffer = createPngBuffer({ width: 1, height: 1, color: ASSET_COLOR })
    const assetEntry = writeAssetFile(context, repo.id, {
      assetId,
      ext: 'png',
      buffer: assetBuffer,
      sourceName: `展示图片-${prefix}.png`,
      displayName: `展示图片（${prefix}）`,
      tags: ['展示', '素材'],
      timestamps: now,
    })
    mergeAssetIndex(context, repo.id, [assetEntry])

    const writtenNotes = [
      writeNotePackage(context, repo.id, {
        id: notes.notePrimary,
        title: `欢迎使用 HyperCortex（${prefix}）`,
        description: '展示知识库的主笔记，演示 Markdown 引用关系。',
        tags: ['展示', '入门'],
        createdAtMs: now,
        updatedAtMs: now,
        faces: [
          { id: 'text', kind: 'markdown', title: '文本面', file: 'text.md', content: notes.primaryMarkdown },
        ],
      }),
      writeNotePackage(context, repo.id, {
        id: notes.noteFaces,
        title: `多面能力演示（${prefix}）`,
        description: '同一篇笔记内的文本面与思维导图面。',
        tags: ['展示', '多面'],
        createdAtMs: now,
        updatedAtMs: now,
        faces: [
          { id: 'text', kind: 'markdown', title: '文本面', file: 'text.md', content: notes.facesMarkdown },
          {
            id: 'mindmap',
            kind: 'mindmap',
            title: '思维导图面',
            file: 'mindmap.json',
            content: `${JSON.stringify(notes.mindmapDocument, null, 2)}\n`,
          },
        ],
      }),
      writeNotePackage(context, repo.id, {
        id: notes.noteHtml,
        title: `HTML 与素材演示（${prefix}）`,
        description: '同一篇笔记内的文本面与 HTML 面，并携带图片素材引用。',
        tags: ['展示', '素材'],
        createdAtMs: now,
        updatedAtMs: now,
        resources: [
          { assetId, ext: 'png', kind: 'image', mime: 'image/png', name: `展示图片（${prefix}）` },
        ],
        faces: [
          { id: 'text', kind: 'markdown', title: '文本面', file: 'text.md', content: notes.htmlMarkdown },
          {
            id: 'html',
            kind: 'html',
            title: 'HTML 面',
            file: 'html-view.html',
            content: notes.htmlDocument,
          },
        ],
      }),
    ]

    const favorites = readFavoritesDoc(context, repo.id)
    const featuredFolderId = `fav-${prefix}-featured`
    const readingFolderId = `fav-${prefix}-reading`
    addFavoriteFolder(context, favorites, {
      id: featuredFolderId,
      title: `精选笔记（${prefix}）`,
      description: '演示收藏夹：直接收藏的笔记与子收藏夹。',
    })
    addFavoriteFolder(context, favorites, {
      id: readingFolderId,
      title: `扩展阅读（${prefix}）`,
      description: '演示收藏夹：跨笔记的引用集合。',
    })
    addFavoriteRef(context, favorites, { folderId: 'root', kind: 'folder', targetId: featuredFolderId })
    addFavoriteRef(context, favorites, { folderId: 'root', kind: 'folder', targetId: readingFolderId })
    addFavoriteRef(context, favorites, { folderId: featuredFolderId, kind: 'note', targetId: notes.notePrimary })
    addFavoriteRef(context, favorites, { folderId: featuredFolderId, kind: 'note', targetId: notes.noteFaces })
    addFavoriteRef(context, favorites, { folderId: readingFolderId, kind: 'note', targetId: notes.noteHtml })
    addFavoriteRef(context, favorites, { folderId: readingFolderId, kind: 'note', targetId: notes.notePrimary })
    writeFavoritesDoc(context, repo.id, favorites)

    const trashNoteId = syntheticId(context, 'trash', 1)
    writeTrashNotePackage(context, repo.id, {
      id: trashNoteId,
      title: `待恢复样例（${prefix}）`,
      description: '演示回收站中的可恢复笔记条目。',
      tags: ['展示', '回收站'],
      createdAtMs: now,
      updatedAtMs: now,
      faces: [
        {
          id: 'text',
          kind: 'markdown',
          title: '文本面',
          file: 'text.md',
          content: `# 待恢复样例（${prefix}）\n\n该笔记位于回收站中，可由真实侧车恢复回笔记索引。\n`,
        },
      ],
    })

    const derived = rebuildNoteIndexes(context, repo.id)

    return {
      counts: {
        repos: 1,
        notes: writtenNotes.length,
        markdownFaces: 3,
        mindmapFaces: 1,
        htmlFaces: 1,
        folders: 2,
        folderRefs: 5,
        assets: 1,
        trashNotes: 1,
        refs: refsContribution,
      },
      notes: [
        `展示知识库 ${repo.id} 已写入 ${writtenNotes.length} 篇笔记与 1 张 1×1 PNG 素材`,
        `本批次写入 ${refsContribution} 条引用；全仓库派生索引当前共 ${derived.refs} 条引用`,
        '收藏夹与回收站条目可与既有批次共存',
      ],
    }
  },
}

registerTopic(knowledgeShowcaseTopic)
