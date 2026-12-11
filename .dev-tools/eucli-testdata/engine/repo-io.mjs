import fs from 'node:fs'
import path from 'node:path'
import { writeFileAtomic, writeJsonAtomic } from './atomic-file.mjs'
import { TestDataError } from './errors.mjs'
import { createHexId } from './prng.mjs'
import {
  assertNonEmptyString,
  assertSafeInteger,
  isPlainObject,
} from './validation.mjs'

// 文件名与目录语义严格对齐 backend-go/types.go 与 backend-go/repos.go。
export const MIGRATIONS_FILE = '_migrations.json'
export const STATE_DIR = 'state'
export const METADATA_FILE = 'hypercortex-metadata.json'
export const ACCESS_FILE = 'hypercortex-access.json'
export const REPOS_DIR = 'repos'
export const REPO_TRASH_DIR = 'repo-trash'
export const REPO_IDENTITY_FILE = 'hypercortex-repo.json'
export const REPO_STATE_FILE = 'hypercortex-repo-state.json'
export const FACE_PLUGINS_STATE_FILE = 'face-plugins-state.json'
export const INDEX_FILE = 'hypercortex-index.json'
export const FAVORITES_FILE = 'hypercortex-favorites.json'
export const REFS_FILE = 'hypercortex-refs.json'
export const SEARCH_FILE = 'hypercortex-search.json'
export const ASSETS_INDEX_FILE = 'hypercortex-assets-index.json'
export const NOTES_DIR = 'Notes'
export const ASSETS_DIR = 'Assets'
export const TRASH_DIR = 'Trash'
export const ASSET_CATEGORY_DIRS = Object.freeze(['images', 'videos', 'docs'])
export const MANIFEST_FILE = 'manifest.json'
export const TRASH_META_FILE = 'trash-meta.json'
export const NOTE_FACE_SCHEMA_VERSION_KEY = 'dataSchemaVersion'

export const REPO_ID_PATTERN = /^[0-9a-f]{32}$/u
const MONTH_PATTERN = /^\d{4}-(0[1-9]|1[0-2])$/u
const NOTE_ID_PREFIX_PATTERN = /^(\d{4})(0[1-9]|1[0-2])/u

// 面能力画像与 backend-go/faceplugins/{markdown,mindmap,html}/plugin.go 的声明一致。
export const FACE_CAPABILITIES = Object.freeze({
  markdown: Object.freeze({
    editable: true,
    searchable: true,
    previewable: true,
    creatable: true,
    deletable: true,
  }),
  mindmap: Object.freeze({
    editable: true,
    searchable: true,
    previewable: true,
    creatable: true,
    deletable: true,
  }),
  html: Object.freeze({
    editable: true,
    searchable: false,
    previewable: true,
    creatable: true,
    deletable: true,
  }),
})

export function assertRepoId(value, label = '仓库标识') {
  if (typeof value !== 'string' || !REPO_ID_PATTERN.test(value)) {
    throw new TestDataError(`${label}必须是 32 位小写十六进制字符串：${String(value)}`)
  }
  return value
}

// 默认仓库标识只由 seed 派生：同一 seed 的 fresh / append / reset 指向同一仓库。
export function deriveDefaultRepoId(seed) {
  assertSafeInteger(seed, 'seed')
  return createHexId(seed, 0, 'default-repo')
}

export function repoRootPath(outDir, repoId) {
  assertRepoId(repoId)
  return path.join(outDir, REPOS_DIR, repoId)
}

export function noteMonthFolder(noteId) {
  assertNonEmptyString(noteId, '笔记标识')
  const match = NOTE_ID_PREFIX_PATTERN.exec(noteId)
  if (!match) {
    throw new TestDataError(
      `笔记标识必须以 YYYYMM 日期前缀开头，保证月份目录可确定性推导：${noteId}`,
    )
  }
  return `${match[1]}-${match[2]}`
}

export function notePackageDir(noteId) {
  return path.posix.join(NOTES_DIR, noteMonthFolder(noteId), noteId)
}

// 批次内合成标识：202601 前缀保证月份目录可确定性推导，批次前缀保证多次运行互不冲突。
export function syntheticId(context, group, index) {
  assertNonEmptyString(group, '合成标识分组')
  if (!/^[A-Za-z0-9-]+$/u.test(group)) {
    throw new TestDataError(`合成标识分组只能包含字母、数字或连字符：${group}`)
  }
  if (!Number.isSafeInteger(index) || index < 1) {
    throw new TestDataError('合成标识序号必须是正整数')
  }
  return `20260101${context.batchPrefix}${group}${String(index).padStart(3, '0')}`
}

export function trashNotePackageDir(noteId) {
  return path.posix.join(TRASH_DIR, noteMonthFolder(noteId), noteId)
}

function readJsonFileStrict(filePath, label) {
  let payload
  try {
    payload = fs.readFileSync(filePath, 'utf8')
  } catch (error) {
    throw new TestDataError(`读取${label}失败：${filePath}`, { cause: error })
  }
  try {
    return JSON.parse(payload)
  } catch (error) {
    throw new TestDataError(`${label}不是合法 JSON：${filePath}`, { cause: error })
  }
}

function readJsonFileIfExists(filePath, label) {
  if (!fs.existsSync(filePath)) return null
  return readJsonFileStrict(filePath, label)
}

function writeRepoJson(repoRoot, fileName, value) {
  writeJsonAtomic(path.join(repoRoot, fileName), value)
}

function normalizeTimestamp(value, label) {
  if (!Number.isSafeInteger(value) || value <= 0) {
    throw new TestDataError(`${label} 必须是正安全整数`)
  }
  return value
}

// ---------------------------------------------------------------------------
// 仓库池身份
// ---------------------------------------------------------------------------

export function readRepoIdentity(outDir, repoId) {
  assertRepoId(repoId)
  const root = repoRootPath(outDir, repoId)
  const identity = readJsonFileStrict(path.join(root, REPO_IDENTITY_FILE), '仓库身份文件')
  if (!isPlainObject(identity)) {
    throw new TestDataError(`仓库身份文件必须是对象：${repoId}`)
  }
  if (identity.id !== repoId) {
    throw new TestDataError(`仓库身份文件 id 与目录名不一致：${String(identity.id)} ≠ ${repoId}`)
  }
  assertNonEmptyString(identity.title, '仓库名称')
  return identity
}

export function writeRepoIdentity(outDir, identity) {
  assertRepoId(identity?.id)
  assertNonEmptyString(identity.title, '仓库名称')
  normalizeTimestamp(identity.createdAtMs, '仓库创建时间')
  const payload = {
    version: 1,
    id: identity.id,
    title: identity.title.trim(),
    createdAtMs: identity.createdAtMs,
  }
  writeJsonAtomic(path.join(repoRootPath(outDir, identity.id), REPO_IDENTITY_FILE), payload)
  return payload
}

// 与 backend-go/repos.go 的 listRepos 同语义：只返回身份完整有效的仓库，按创建时间稳定排序。
export function listRepoIdentities(outDir) {
  const reposDir = path.join(outDir, REPOS_DIR)
  if (!fs.existsSync(reposDir)) return []
  const identities = []
  for (const entry of fs.readdirSync(reposDir)) {
    if (entry.startsWith('.')) continue
    const root = path.join(reposDir, entry)
    if (!fs.statSync(root).isDirectory()) continue
    try {
      const identity = readRepoIdentity(outDir, entry)
      identities.push({ version: 1, id: identity.id, title: identity.title, createdAtMs: identity.createdAtMs })
    } catch {
      // 损坏的仓库身份与真实侧车一致：跳过，不阻断其余仓库。
    }
  }
  identities.sort((left, right) => {
    if (left.createdAtMs !== right.createdAtMs) return left.createdAtMs - right.createdAtMs
    return left.id < right.id ? -1 : left.id > right.id ? 1 : 0
  })
  return identities
}

export function requirePrimaryRepo(outDir) {
  const identities = listRepoIdentities(outDir)
  if (identities.length === 0) {
    throw new TestDataError(`输出目录中没有可用仓库，请先运行 base 主题：${outDir}`)
  }
  return identities[0]
}

export function ensureRepoLayout(outDir, repoId) {
  assertRepoId(repoId)
  const root = repoRootPath(outDir, repoId)
  const dirs = [
    NOTES_DIR,
    ASSETS_DIR,
    path.join(ASSETS_DIR, 'images'),
    path.join(ASSETS_DIR, 'videos'),
    path.join(ASSETS_DIR, 'docs'),
    TRASH_DIR,
  ]
  for (const dir of dirs) {
    fs.mkdirSync(path.join(root, dir), { recursive: true })
  }
  return root
}

// ---------------------------------------------------------------------------
// 应用设置域与仓库骨架
// ---------------------------------------------------------------------------

export function writeAppMetadata(outDir) {
  writeJsonAtomic(path.join(outDir, STATE_DIR, METADATA_FILE), { version: 1 })
}

export function readAccessDoc(outDir) {
  return readJsonFileIfExists(path.join(outDir, STATE_DIR, ACCESS_FILE), '外部访问配置')
}

export function writeAccessDoc(outDir, doc) {
  if (!isPlainObject(doc)) {
    throw new TestDataError('外部访问配置必须是对象')
  }
  if (!Number.isSafeInteger(doc.port) || doc.port < 0 || doc.port > 65535) {
    throw new TestDataError('外部访问配置 port 必须是 0~65535 的整数')
  }
  if (!Array.isArray(doc.keys)) {
    throw new TestDataError('外部访问配置 keys 必须是数组')
  }
  const payload = { version: 1, port: doc.port, keys: doc.keys }
  writeJsonAtomic(path.join(outDir, STATE_DIR, ACCESS_FILE), payload)
  return payload
}

export function freshAccessDoc() {
  return { version: 1, port: 0, keys: [] }
}

export function writeMigrationsLedger(context) {
  const payload = {
    schemaVersion: 1,
    dataVersion: context.dataVersion,
    updatedAtMs: context.baseTimeMs,
    applied: [],
  }
  writeJsonAtomic(path.join(context.outDir, MIGRATIONS_FILE), payload)
  return payload
}

export function readMigrationsLedger(outDir) {
  return readJsonFileIfExists(path.join(outDir, MIGRATIONS_FILE), '数据升级账本')
}

export function writeFacePluginsState(outDir, repoId) {
  // 派生索引指纹由真实侧车在首次激活仓库时按当前插件声明重建并回写；
  // 生成器不复制插件声明，空指纹触发侧车走既有的自动重建路径。
  writeRepoJson(repoRootPath(outDir, repoId), FACE_PLUGINS_STATE_FILE, {
    version: 1,
    declarationFingerprint: '',
  })
}

export function writeEmptyNoteIndexes(context, repoId) {
  const root = repoRootPath(context.outDir, repoId)
  writeRepoJson(root, INDEX_FILE, { version: context.dataContract.noteIndexVersion, notes: {} })
  writeRepoJson(root, FAVORITES_FILE, freshFavoritesDoc(context))
  writeRepoJson(root, REFS_FILE, {})
  writeRepoJson(root, SEARCH_FILE, { version: context.dataContract.noteSearchIndexVersion, notes: {} })
  writeRepoJson(root, ASSETS_INDEX_FILE, { version: context.dataContract.assetIndexVersion, assets: {} })
  writeRepoJson(root, REPO_STATE_FILE, { version: 1 })
  writeFacePluginsState(context.outDir, repoId)
}

// base 主题的仓库骨架：默认仓库不存在时创建，存在时只核验并补全骨架。
export function ensureDefaultRepo(context) {
  const repoId = deriveDefaultRepoId(context.seed)
  const root = repoRootPath(context.outDir, repoId)
  const existed = fs.existsSync(path.join(root, REPO_IDENTITY_FILE))
  if (!existed) {
    fs.mkdirSync(root, { recursive: true })
    writeRepoIdentity(context.outDir, {
      id: repoId,
      title: '默认仓库',
      createdAtMs: context.baseTimeMs,
    })
    ensureRepoLayout(context.outDir, repoId)
    writeEmptyNoteIndexes(context, repoId)
    return { repoId, created: true }
  }

  const identity = readRepoIdentity(context.outDir, repoId)
  ensureRepoLayout(context.outDir, repoId)
  for (const [fileName, fallback] of [
    [INDEX_FILE, { version: context.dataContract.noteIndexVersion, notes: {} }],
    [FAVORITES_FILE, freshFavoritesDoc(context)],
    [REFS_FILE, {}],
    [SEARCH_FILE, { version: context.dataContract.noteSearchIndexVersion, notes: {} }],
    [ASSETS_INDEX_FILE, { version: context.dataContract.assetIndexVersion, assets: {} }],
    [REPO_STATE_FILE, { version: 1 }],
  ]) {
    const target = path.join(root, fileName)
    if (!fs.existsSync(target)) writeRepoJson(root, fileName, fallback)
  }
  if (!fs.existsSync(path.join(root, FACE_PLUGINS_STATE_FILE))) {
    writeFacePluginsState(context.outDir, repoId)
  }
  return { repoId, created: false, identity }
}

// ---------------------------------------------------------------------------
// 收藏夹
// ---------------------------------------------------------------------------

function defaultFavoriteLayout() {
  return { x: 0, y: 0, w: 2, h: 2 }
}

export function freshFavoritesDoc(context) {
  const now = context.baseTimeMs
  return {
    version: 1,
    rootFolderId: 'root',
    folders: {
      root: { id: 'root', title: '根目录', description: '', createdAtMs: now, updatedAtMs: now },
    },
    refsByFolderId: { root: [] },
    updatedAtMs: now,
  }
}

export function readFavoritesDoc(context, repoId) {
  const target = path.join(repoRootPath(context.outDir, repoId), FAVORITES_FILE)
  const doc = readJsonFileIfExists(target, '收藏夹文档')
  return doc === null ? freshFavoritesDoc(context) : doc
}

export function writeFavoritesDoc(context, repoId, doc) {
  if (!isPlainObject(doc) || !isPlainObject(doc.folders) || !isPlainObject(doc.refsByFolderId)) {
    throw new TestDataError('收藏夹文档结构非法')
  }
  if (!Number.isSafeInteger(doc.updatedAtMs)) {
    throw new TestDataError('收藏夹文档 updatedAtMs 必须是安全整数')
  }
  writeRepoJson(repoRootPath(context.outDir, repoId), FAVORITES_FILE, doc)
  return doc
}

export function addFavoriteFolder(context, doc, folder) {
  assertNonEmptyString(folder.id, '收藏夹标识')
  assertNonEmptyString(folder.title, '收藏夹名称')
  if (doc.folders[folder.id]) {
    throw new TestDataError(`收藏夹标识重复：${folder.id}`)
  }
  const now = context.baseTimeMs
  doc.folders[folder.id] = {
    id: folder.id,
    title: folder.title.trim(),
    description: folder.description ?? '',
    createdAtMs: folder.createdAtMs ?? now,
    updatedAtMs: folder.updatedAtMs ?? now,
  }
  if (!doc.refsByFolderId[folder.id]) doc.refsByFolderId[folder.id] = []
  doc.updatedAtMs = Math.max(doc.updatedAtMs, now)
  return doc
}

export function addFavoriteRef(context, doc, ref) {
  const kind = String(ref.kind ?? '').trim()
  if (!['folder', 'note', 'asset'].includes(kind)) {
    throw new TestDataError(`收藏夹引用 kind 非法：${kind}`)
  }
  assertNonEmptyString(ref.folderId, '收藏夹引用所在收藏夹')
  assertNonEmptyString(ref.targetId, '收藏夹引用目标')
  if (!doc.folders[ref.folderId]) {
    throw new TestDataError(`收藏夹不存在，无法写入引用：${ref.folderId}`)
  }
  const refs = doc.refsByFolderId[ref.folderId] ?? []
  if (refs.some((item) => item.kind === kind && item.targetId === ref.targetId)) {
    return doc
  }
  const now = context.baseTimeMs
  refs.push({
    id: ref.id ?? `ref_${ref.folderId}__${kind}__${ref.targetId}`,
    folderId: ref.folderId,
    kind,
    targetId: ref.targetId,
    layout: { ...defaultFavoriteLayout(), ...(ref.layout ?? {}) },
    createdAtMs: ref.createdAtMs ?? now,
    updatedAtMs: ref.updatedAtMs ?? now,
  })
  doc.refsByFolderId[ref.folderId] = refs
  doc.updatedAtMs = Math.max(doc.updatedAtMs, now)
  return doc
}

// ---------------------------------------------------------------------------
// 笔记包
// ---------------------------------------------------------------------------

function faceCapabilities(kind) {
  const capabilities = FACE_CAPABILITIES[kind]
  if (!capabilities) {
    throw new TestDataError(`未知笔记面类型：${kind}`)
  }
  return { ...capabilities }
}

function normalizeFaces(context, note) {
  if (!Array.isArray(note.faces) || note.faces.length === 0) {
    throw new TestDataError(`笔记「${note.id}」至少需要一个面`)
  }
  const faces = {}
  const faceOrder = []
  for (const face of note.faces) {
    assertNonEmptyString(face.id, `笔记「${note.id}」的面标识`)
    assertNonEmptyString(face.kind, `笔记面「${face.id}」的类型`)
    assertNonEmptyString(face.file, `笔记面「${face.id}」的文件名`)
    if (face.file.includes('/') || face.file.includes('\\')) {
      throw new TestDataError(`笔记面文件名不能包含目录分隔符：${face.file}`)
    }
    if (faceOrder.includes(face.id)) {
      throw new TestDataError(`笔记「${note.id}」的面标识重复：${face.id}`)
    }
    faceOrder.push(face.id)
    faces[face.id] = {
      id: face.id,
      kind: face.kind,
      title: face.title ?? '',
      file: face.file,
      settings: isPlainObject(face.settings) ? { ...face.settings } : {},
      capabilities: faceCapabilities(face.kind),
      createdAtMs: note.createdAtMs,
      updatedAtMs: note.updatedAtMs,
    }
  }
  return { faces, faceOrder }
}

function normalizeResources(note) {
  if (note.resources === undefined) return []
  if (!Array.isArray(note.resources)) {
    throw new TestDataError(`笔记「${note.id}」的 resources 必须是数组`)
  }
  return note.resources.map((item) => {
    assertNonEmptyString(item?.assetId, `笔记「${note.id}」的资源 assetId`)
    return {
      assetId: item.assetId,
      mime: item.mime ?? '',
      ext: item.ext ?? '',
      kind: item.kind ?? '',
      name: item.name ?? '',
    }
  })
}

export function buildNoteManifest(context, note) {
  assertNonEmptyString(note.id, '笔记标识')
  assertNonEmptyString(note.title, '笔记标题')
  normalizeTimestamp(note.createdAtMs ?? context.baseTimeMs, '笔记创建时间')
  normalizeTimestamp(note.updatedAtMs ?? context.baseTimeMs, '笔记更新时间')
  const { faces, faceOrder } = normalizeFaces(context, note)
  return {
    schemaVersion: context.dataSchemaVersion,
    id: note.id,
    title: note.title.trim(),
    description: note.description ?? '',
    tags: Array.isArray(note.tags) ? note.tags : [],
    createdAtMs: note.createdAtMs ?? context.baseTimeMs,
    updatedAtMs: note.updatedAtMs ?? context.baseTimeMs,
    faceOrder,
    faces,
    resources: normalizeResources(note),
  }
}

export function writeNotePackage(context, repoId, note) {
  const manifest = buildNoteManifest(context, note)
  const root = repoRootPath(context.outDir, repoId)
  ensureRepoLayout(context.outDir, repoId)
  const packageDir = notePackageDir(manifest.id)
  const absoluteDir = path.join(root, packageDir)
  fs.mkdirSync(absoluteDir, { recursive: true })
  for (const face of note.faces) {
    if (typeof face.content !== 'string') {
      throw new TestDataError(`笔记面「${face.id}」必须提供字符串 content`)
    }
    writeFileAtomic(path.join(absoluteDir, face.file), face.content)
  }
  writeJsonAtomic(path.join(absoluteDir, MANIFEST_FILE), manifest)
  return manifest
}

export function writeTrashNotePackage(context, repoId, note) {
  const manifest = buildNoteManifest(context, note)
  const root = repoRootPath(context.outDir, repoId)
  const packageDir = trashNotePackageDir(manifest.id)
  const absoluteDir = path.join(root, packageDir)
  if (fs.existsSync(absoluteDir)) {
    throw new TestDataError(`回收站条目已存在：${manifest.id}`)
  }
  fs.mkdirSync(absoluteDir, { recursive: true })
  for (const face of note.faces) {
    writeFileAtomic(path.join(absoluteDir, face.file), face.content)
  }
  writeJsonAtomic(path.join(absoluteDir, MANIFEST_FILE), manifest)
  writeJsonAtomic(path.join(absoluteDir, TRASH_META_FILE), {
    version: 1,
    kind: 'note',
    deletedAtMs: context.baseTimeMs,
    originalDir: notePackageDir(manifest.id),
  })
  return manifest
}

// ---------------------------------------------------------------------------
// 附件
// ---------------------------------------------------------------------------

export function assetCategory(kind) {
  switch (kind) {
    case 'image':
      return 'images'
    case 'video':
    case 'audio':
      return 'videos'
    default:
      return 'docs'
  }
}

export function writeAssetFile(context, repoId, asset) {
  assertNonEmptyString(asset.assetId, '附件标识')
  assertNonEmptyString(asset.ext, '附件扩展名')
  if (!Buffer.isBuffer(asset.buffer)) {
    throw new TestDataError('附件内容必须是 Buffer')
  }
  const ext = asset.ext.trim().toLowerCase().replace(/^\./u, '')
  const fileType = context.assetFileTypes.get(ext)
  if (!fileType) {
    throw new TestDataError(`附件类型契约未收录扩展名：${ext}`)
  }
  const month = asset.month ?? noteMonthFolder(asset.assetId)
  if (!MONTH_PATTERN.test(month)) {
    throw new TestDataError(`附件月份目录必须形如 YYYY-MM：${month}`)
  }
  const category = assetCategory(fileType.kind)
  const relativePath = path.posix.join(ASSETS_DIR, category, month, `${asset.assetId}.${ext}`)
  const absolutePath = path.join(repoRootPath(context.outDir, repoId), relativePath)
  fs.mkdirSync(path.dirname(absolutePath), { recursive: true })
  writeFileAtomic(absolutePath, asset.buffer)

  const timestamps = asset.timestamps ?? context.baseTimeMs
  return {
    metadataVersion: context.dataContract.assetMetadataVersion,
    assetId: asset.assetId,
    ext,
    path: relativePath,
    kind: fileType.kind,
    mime: fileType.mime,
    size: asset.buffer.length,
    createdAtMs: timestamps,
    uploadedAtMs: timestamps,
    updatedAtMs: timestamps,
    modifiedMs: timestamps,
    sourceName: asset.sourceName ?? `${asset.assetId}.${ext}`,
    displayName: asset.displayName ?? '',
    tags: Array.isArray(asset.tags) ? asset.tags : [],
    ...(asset.remark === undefined ? {} : { remark: asset.remark }),
  }
}

export function mergeAssetIndex(context, repoId, entries) {
  const target = path.join(repoRootPath(context.outDir, repoId), ASSETS_INDEX_FILE)
  const existing = readJsonFileIfExists(target, '附件索引')
  const version = existing?.version ?? context.dataContract.assetIndexVersion
  const assets = isPlainObject(existing?.assets) ? { ...existing.assets } : {}
  for (const entry of entries) {
    assets[`${entry.assetId}.${entry.ext}`] = entry
  }
  writeJsonAtomic(target, { version, assets })
  return { version, assets }
}

// ---------------------------------------------------------------------------
// 引用语法与派生索引
// ---------------------------------------------------------------------------

// 与 backend-go/faceplugin/refs.go 的单行占位符语法一致：[[note_id=...|face=...|...]]。
export function extractPlaceholderRefs(content) {
  const refs = []
  const seen = new Set()
  let text = String(content).replace(/\r\n/gu, '\n')
  for (;;) {
    const start = text.indexOf('[[')
    if (start < 0) break
    text = text.slice(start + 2)
    const end = text.indexOf(']]')
    if (end < 0) break
    const inner = text.slice(0, end)
    text = text.slice(end + 2)
    if (inner.includes('\n') || inner.includes(']')) continue
    let noteId = ''
    let faceId = ''
    for (const part of inner.split('|')) {
      const segment = part.trim()
      const eq = segment.indexOf('=')
      if (eq < 0) continue
      const key = segment.slice(0, eq).trim()
      const value = segment.slice(eq + 1).trim()
      if (key === 'note_id') noteId = value
      if (key === 'face') faceId = value
    }
    if (noteId === '') continue
    const dedupeKey = `${noteId}\u0000${faceId}`
    if (seen.has(dedupeKey)) continue
    seen.add(dedupeKey)
    refs.push(faceId === '' ? { noteId } : { noteId, faceId })
  }
  return refs
}

function maskRanges(content, ranges) {
  let masked = content
  for (const [start, end] of ranges) {
    masked = masked.slice(0, start) + ' '.repeat(end - start) + masked.slice(end)
  }
  return masked
}

// 与 backend-go/faceplugins/markdown/refs.go 一致：遮蔽 ``` 围栏代码块。
function maskMarkdownFences(content) {
  const ranges = []
  const fenceOpen = /^[ \t]{0,3}```/u
  const fenceClose = /^[ \t]{0,3}```\s*$/u
  let offset = 0
  let inFence = false
  let openAt = 0
  const lines = content.split('\n')
  for (let index = 0; index < lines.length; index += 1) {
    const line = lines[index]
    const lineEnd = offset + line.length + (index < lines.length - 1 ? 1 : 0)
    if (!inFence && fenceOpen.test(line)) {
      inFence = true
      openAt = offset
    } else if (inFence && fenceClose.test(line)) {
      ranges.push([openAt, lineEnd])
      inFence = false
    }
    offset = lineEnd
  }
  if (inFence) ranges.push([openAt, content.length])
  return ranges
}

// 与 backend-go/faceplugins/markdown/refs.go 一致：遮蔽行内代码区间（含两端标记）。
function maskMarkdownInlineCode(content) {
  const ranges = []
  let index = 0
  while (index < content.length) {
    if (content[index] !== '`') {
      index += 1
      continue
    }
    let end = index
    while (end < content.length && content[end] === '`') end += 1
    const fence = content.slice(index, end)
    const closeAt = content.indexOf(fence, end)
    if (closeAt < 0) {
      index = end
      continue
    }
    ranges.push([index, closeAt + fence.length])
    index = closeAt + fence.length
  }
  return ranges
}

function extractMarkdownRefs(content) {
  const masked = maskRanges(content, [...maskMarkdownFences(content), ...maskMarkdownInlineCode(content)])
  return extractPlaceholderRefs(masked)
}

// 与 backend-go/faceplugins/html/refs.go 一致：遮蔽脚本、样式、预格式文本、代码与注释。
function extractHtmlRefs(content) {
  const patterns = [
    /<script\b[^>]*>[\s\S]*?<\/script\s*>/giu,
    /<style\b[^>]*>[\s\S]*?<\/style\s*>/giu,
    /<pre\b[^>]*>[\s\S]*?<\/pre\s*>/giu,
    /<code\b[^>]*>[\s\S]*?<\/code\s*>/giu,
    /<!--[\s\S]*?-->/gu,
  ]
  const ranges = []
  for (const pattern of patterns) {
    for (const match of content.matchAll(pattern)) {
      ranges.push([match.index, match.index + match[0].length])
    }
  }
  return extractPlaceholderRefs(maskRanges(content, ranges))
}

function extractMindmapTexts(content) {
  let parsed
  try {
    parsed = JSON.parse(content)
  } catch {
    return []
  }
  const texts = []
  const walk = (node) => {
    if (!isPlainObject(node)) return
    if (isPlainObject(node.data) && typeof node.data.text === 'string') texts.push(node.data.text)
    if (Array.isArray(node.children)) node.children.forEach(walk)
  }
  walk(parsed)
  return texts
}

export function extractFaceRefs(kind, content) {
  if (kind === 'markdown') return extractMarkdownRefs(content)
  if (kind === 'mindmap') {
    const refs = []
    for (const text of extractMindmapTexts(content)) refs.push(...extractPlaceholderRefs(text))
    const seen = new Set()
    return refs.filter((ref) => {
      const key = `${ref.noteId}\u0000${ref.faceId ?? ''}`
      if (seen.has(key)) return false
      seen.add(key)
      return true
    })
  }
  if (kind === 'html') return extractHtmlRefs(content)
  return []
}

function markdownSearchText(content) {
  return content
    .replace(/\[\[([^\]\n]+?)\]\]/gu, (placeholder, inner) => {
      let noteId = ''
      let title = ''
      let remarks = ''
      for (const part of inner.split('|')) {
        const segment = part.trim()
        const eq = segment.indexOf('=')
        if (eq < 0) continue
        const key = segment.slice(0, eq).trim()
        const value = segment.slice(eq + 1).trim()
        if (key === 'note_id') noteId = value
        if (key === 'title') title = value
        if (key === 'remarks') remarks = value
      }
      if (noteId === '') return placeholder
      return title !== '' ? title : remarks
    })
    .replace(/\{\{asset:[^\}\n]+?\}\}/gu, ' ')
}

export function faceSearchText(kind, content) {
  if (kind === 'markdown') return markdownSearchText(content).trim()
  if (kind === 'mindmap') {
    return extractMindmapTexts(content)
      .map((text) => text.trim())
      .filter((text) => text !== '')
      .join('\n')
  }
  return ''
}

function readNoteManifestFiles(context, repoId) {
  const root = path.join(repoRootPath(context.outDir, repoId), NOTES_DIR)
  if (!fs.existsSync(root)) return []
  const packages = []
  for (const month of fs.readdirSync(root).sort()) {
    if (!MONTH_PATTERN.test(month)) continue
    const monthDir = path.join(root, month)
    if (!fs.statSync(monthDir).isDirectory()) continue
    for (const packageName of fs.readdirSync(monthDir).sort()) {
      const packageDir = path.join(monthDir, packageName)
      if (!fs.statSync(packageDir).isDirectory()) continue
      const manifestPath = path.join(packageDir, MANIFEST_FILE)
      if (!fs.existsSync(manifestPath)) continue
      let manifest
      try {
        manifest = JSON.parse(fs.readFileSync(manifestPath, 'utf8'))
      } catch {
        continue
      }
      if (!isPlainObject(manifest) || typeof manifest.id !== 'string' || manifest.id === '') continue
      packages.push({
        relativeDir: path.posix.join(NOTES_DIR, month, packageName),
        absoluteDir: packageDir,
        manifest,
      })
    }
  }
  return packages
}

// 从磁盘真实笔记包重建笔记索引、引用索引与搜索索引，保持与 Go 侧 rebuild* 同语义。
export function rebuildNoteIndexes(context, repoId) {
  const packages = readNoteManifestFiles(context, repoId)
  const notes = {}
  const refsIndex = {}
  const searchNotes = {}
  let refCount = 0

  for (const item of packages) {
    const manifest = item.manifest
    const tags = Array.isArray(manifest.tags) ? manifest.tags : []
    const faces = isPlainObject(manifest.faces) ? manifest.faces : {}
    const faceOrder = Array.isArray(manifest.faceOrder) ? manifest.faceOrder : Object.keys(faces).sort()
    notes[manifest.id] = {
      id: manifest.id,
      title: typeof manifest.title === 'string' && manifest.title.trim() !== '' ? manifest.title : '未命名',
      description: typeof manifest.description === 'string' ? manifest.description : '',
      tags,
      dir: item.relativeDir,
      createdAtMs: manifest.createdAtMs,
      updatedAtMs: manifest.updatedAtMs,
    }

    const noteRefs = {}
    const searchFaces = []
    for (const faceId of faceOrder) {
      const face = faces[faceId]
      if (!isPlainObject(face)) continue
      const filePath = path.join(item.absoluteDir, String(face.file ?? ''))
      const content = fs.existsSync(filePath) ? fs.readFileSync(filePath, 'utf8') : ''
      const kind = String(face.kind ?? '')
      const title = String(face.title ?? '') || (kind === 'markdown' ? '文本' : kind === 'mindmap' ? '思维导图' : kind === 'html' ? 'HTML' : kind)
      const faceRefs = extractFaceRefs(kind, content)
      if (faceRefs.length > 0) {
        noteRefs[faceId] = faceRefs
        refCount += faceRefs.length
      }
      searchFaces.push({ faceId, kind, title, text: faceSearchText(kind, content) })
    }
    if (Object.keys(noteRefs).length > 0) refsIndex[manifest.id] = noteRefs
    searchNotes[manifest.id] = {
      title: notes[manifest.id].title,
      description: notes[manifest.id].description,
      dir: item.relativeDir,
      tags,
      createdAtMs: manifest.createdAtMs,
      updatedAtMs: manifest.updatedAtMs,
      faces: searchFaces,
    }
  }

  const root = repoRootPath(context.outDir, repoId)
  writeRepoJson(root, INDEX_FILE, {
    version: context.dataContract.noteIndexVersion,
    notes,
  })
  writeRepoJson(root, REFS_FILE, refsIndex)
  writeRepoJson(root, SEARCH_FILE, {
    version: context.dataContract.noteSearchIndexVersion,
    notes: searchNotes,
  })

  return {
    notes: Object.keys(notes).length,
    refs: refCount,
    searchedFaces: Object.values(searchNotes).reduce((total, note) => total + note.faces.length, 0),
  }
}
