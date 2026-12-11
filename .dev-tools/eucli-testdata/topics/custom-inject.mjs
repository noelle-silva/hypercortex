import { TestDataError } from '../engine/errors.mjs'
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
  writeRepoIdentity,
} from '../engine/repo-io.mjs'
import { isNonEmptyString, isPlainObject } from '../engine/validation.mjs'

const SPEC_KEYS = Object.freeze(['noteTitle', 'folderTitle', 'repoTitle'])

const SPEC_EXAMPLE = `{
  "noteTitle": "自定义注入笔记",
  "folderTitle": "自定义注入收藏夹",
  "repoTitle": "自定义仓库标记"
}`

function specError(message, cause) {
  return new TestDataError(`${message}\n示例：\n${SPEC_EXAMPLE}`, cause === undefined ? undefined : { cause })
}

// 定向注入规格：只允许三个明确的业务字段，缺省字段不产生任何写盘。
export function parseCustomSpec(raw) {
  if (!isNonEmptyString(raw)) {
    throw specError('custom-inject 需要 JSON 规格：请通过 --custom-file 或 --custom-json 提供。')
  }
  let parsed
  try {
    parsed = JSON.parse(raw)
  } catch (error) {
    const detail = error instanceof Error ? error.message : String(error)
    throw specError(`custom-inject 规格不是合法 JSON：${detail}`, error)
  }
  if (!isPlainObject(parsed)) {
    throw specError('custom-inject 规格必须是 JSON 对象。')
  }
  const unknownKeys = Object.keys(parsed).filter((key) => !SPEC_KEYS.includes(key))
  if (unknownKeys.length > 0) {
    throw specError(
      `custom-inject 规格含未知字段：${unknownKeys.join('、')}；仅允许 ${SPEC_KEYS.join('、')}。`,
    )
  }

  const spec = {}
  for (const key of SPEC_KEYS) {
    if (parsed[key] === undefined) continue
    if (!isNonEmptyString(parsed[key])) {
      throw specError(`custom-inject 规格的 ${key} 必须是非空字符串。`)
    }
    spec[key] = parsed[key].trim()
  }
  if (Object.keys(spec).length === 0) {
    throw specError(`custom-inject 规格为空：${SPEC_KEYS.join('、')} 至少需要一个非空字段。`)
  }
  return spec
}

export const customInjectTopic = {
  name: 'custom-inject',
  category: 'custom',
  description: '按 JSON 规格定向注入自定义笔记标题、收藏夹名称或仓库标记，与既有数据共存',
  standaloneRaw: false,
  generate(context) {
    const spec = parseCustomSpec(context.customSpecRaw)
    const repo = requirePrimaryRepo(context.outDir)
    const prefix = context.batchPrefix
    const now = context.baseTimeMs
    const applied = []

    let noteId = ''
    let folderId = ''
    if (spec.repoTitle !== undefined) {
      writeRepoIdentity(context.outDir, {
        id: repo.id,
        title: spec.repoTitle,
        createdAtMs: repo.createdAtMs,
      })
      applied.push('repoTitle')
    }

    if (spec.noteTitle !== undefined) {
      noteId = syntheticId(context, 'custom', 1)
      writeNotePackage(context, repo.id, {
        id: noteId,
        title: spec.noteTitle,
        description: '由 custom-inject 定向注入的合成笔记。',
        tags: ['定制'],
        createdAtMs: now,
        updatedAtMs: now,
        faces: [
          {
            id: 'text',
            kind: 'markdown',
            title: '文本面',
            file: 'text.md',
            content: `# ${spec.noteTitle}\n\n该笔记由 custom-inject 主题按批次 ${prefix} 定向注入。\n`,
          },
        ],
      })
      applied.push('noteTitle')
    }

    if (spec.folderTitle !== undefined) {
      folderId = `fav-${prefix}-custom`
      const favorites = readFavoritesDoc(context, repo.id)
      addFavoriteFolder(context, favorites, {
        id: folderId,
        title: spec.folderTitle,
        description: '由 custom-inject 定向注入的合成收藏夹。',
      })
      addFavoriteRef(context, favorites, { folderId: 'root', kind: 'folder', targetId: folderId })
      if (noteId !== '') {
        addFavoriteRef(context, favorites, { folderId, kind: 'note', targetId: noteId })
      }
      writeFavoritesDoc(context, repo.id, favorites)
      applied.push('folderTitle')
    }

    if (noteId !== '') rebuildNoteIndexes(context, repo.id)

    return {
      counts: {
        noteTitle: spec.noteTitle === undefined ? 0 : 1,
        folderTitle: spec.folderTitle === undefined ? 0 : 1,
        repoTitle: spec.repoTitle === undefined ? 0 : 1,
      },
      notes: [
        `已定向注入：${applied.join('、')}`,
        noteId === '' ? '未写入新笔记' : `注入笔记 ${noteId}`,
        folderId === '' ? '未写入新收藏夹' : `注入收藏夹 ${folderId}`,
      ],
    }
  },
}

registerTopic(customInjectTopic)
