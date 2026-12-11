import { registerTopic } from '../engine/registry.mjs'
import {
  addFavoriteFolder,
  addFavoriteRef,
  readFavoritesDoc,
  rebuildNoteIndexes,
  requirePrimaryRepo,
  syntheticId,
  writeFavoritesDoc,
  writeNotePackage,
} from '../engine/repo-io.mjs'

const NOTES_PER_SCALE = 6
const FOLDER_REF_LIMIT = 4

function padded(index) {
  return String(index).padStart(3, '0')
}

export const bulkKnowledgeTopic = {
  name: 'bulk-knowledge',
  category: 'synthetic',
  description: '按 --scale 线性放缩的确定性笔记、收藏夹与交叉引用集合',
  standaloneRaw: false,
  generate(context) {
    const repo = requirePrimaryRepo(context.outDir)
    const prefix = context.batchPrefix
    const scale = Math.max(1, context.scale)
    const noteCount = NOTES_PER_SCALE * scale
    const now = context.baseTimeMs

    const noteIds = []
    for (let index = 1; index <= noteCount; index += 1) {
      noteIds.push(syntheticId(context, 'bulk', index))
    }

    for (let index = 1; index <= noteCount; index += 1) {
      const noteId = noteIds[index - 1]
      const nextId = noteIds[index % noteCount]
      const groupIndex = ((index - 1) % 4) + 1
      const content = `# 压力笔记 ${prefix}-${padded(index)}

本批次第 ${index} 篇确定性合成笔记，规模参数 scale=${scale}。

- 下一篇：[[note_id=${nextId}|face=text|title=压力笔记 ${prefix}-${padded((index % noteCount) + 1)}]]

该笔记属于批量交叉引用集合，用于验证大规模知识库的读取与搜索。
`
      writeNotePackage(context, repo.id, {
        id: noteId,
        title: `压力笔记 ${prefix}-${padded(index)}`,
        description: `批量合成笔记第 ${index} 篇（scale=${scale}）。`,
        tags: ['压力', `分组-${groupIndex}`],
        createdAtMs: now,
        updatedAtMs: now,
        faces: [
          { id: 'text', kind: 'markdown', title: '文本面', file: 'text.md', content },
        ],
      })
    }

    const favorites = readFavoritesDoc(context, repo.id)
    const bulkFolderId = `fav-${prefix}-bulk`
    addFavoriteFolder(context, favorites, {
      id: bulkFolderId,
      title: `批量收藏（${prefix}）`,
      description: `演示收藏夹：按 scale=${scale} 生成的批量笔记集合。`,
    })
    addFavoriteRef(context, favorites, { folderId: 'root', kind: 'folder', targetId: bulkFolderId })
    const referenced = Math.min(FOLDER_REF_LIMIT, noteCount)
    for (let index = 0; index < referenced; index += 1) {
      addFavoriteRef(context, favorites, { folderId: bulkFolderId, kind: 'note', targetId: noteIds[index] })
    }
    writeFavoritesDoc(context, repo.id, favorites)

    const derived = rebuildNoteIndexes(context, repo.id)

    return {
      counts: {
        notes: noteCount,
        folders: 1,
        folderRefs: referenced,
        refs: noteCount,
      },
      notes: [
        `按 scale=${scale} 生成 ${noteCount} 篇批量笔记与 ${referenced} 条收藏夹引用`,
        `全仓库派生索引当前共 ${derived.notes} 篇笔记、${derived.refs} 条引用`,
      ],
    }
  },
}

registerTopic(bulkKnowledgeTopic)
