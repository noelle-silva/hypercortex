import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { TestDataError } from '../engine/errors.mjs'
import { loadDataContractVersion } from '../engine/paths.mjs'
import { createRegistry } from '../engine/registry.mjs'
import { DEFAULT_SEED, generate } from '../engine/runner.mjs'
import {
  ACCESS_FILE,
  METADATA_FILE,
  MIGRATIONS_FILE,
  STATE_DIR,
  deriveDefaultRepoId,
  listRepoIdentities,
  readAccessDoc,
  writeAccessDoc,
} from '../engine/repo-io.mjs'
import { baseTopic } from '../topics/base.mjs'
import { knowledgeShowcaseTopic } from '../topics/knowledge-showcase.mjs'
import { bulkKnowledgeTopic } from '../topics/bulk-knowledge.mjs'
import {
  PLACEHOLDER_ACCESS_KEY_PREFIX,
  accessConfigTopic,
  placeholderAccessKey,
} from '../topics/access-config.mjs'
import { customInjectTopic } from '../topics/custom-inject.mjs'
import { REPO_ROOT, createTempDir, readJson } from './test-helpers.mjs'

const PNG_SIGNATURE = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])
const DATA_CONTRACT = loadDataContractVersion(REPO_ROOT)

function createRegistryWith(...topics) {
  const registry = createRegistry()
  registry.registerTopic(baseTopic)
  for (const topic of topics) registry.registerTopic(topic)
  return registry
}

function makeOutDir(t, prefix) {
  return path.join(createTempDir(t, prefix), 'out')
}

function primaryRepo(outDir) {
  const identities = listRepoIdentities(outDir)
  assert.ok(identities.length >= 1, '至少需要一个合法仓库')
  return { identity: identities[0], root: path.join(outDir, 'repos', identities[0].id) }
}

function readRepoIndex(outDir) {
  return readJson(path.join(primaryRepo(outDir).root, 'hypercortex-index.json'))
}

function listNotePackageDirs(repoRoot) {
  const root = path.join(repoRoot, 'Notes')
  const dirs = []
  for (const month of fs.readdirSync(root).sort()) {
    for (const packageName of fs.readdirSync(path.join(root, month)).sort()) {
      const packageDir = path.join(root, month, packageName)
      if (fs.statSync(packageDir).isDirectory()) dirs.push(packageDir)
    }
  }
  return dirs
}

function assertNoHostDrivePaths(outDir) {
  const forbidden = /(^|[^A-Za-z])[A-Za-z]:[\\/]/u
  const walk = (dir) => {
    for (const entry of fs.readdirSync(dir)) {
      const target = path.join(dir, entry)
      if (fs.statSync(target).isDirectory()) {
        walk(target)
        continue
      }
      if (!/\.(json|md|html)$/u.test(entry)) continue
      const text = fs.readFileSync(target, 'utf8')
      assert.equal(forbidden.test(text), false, `产物包含宿主机盘符路径：${target}`)
    }
  }
  walk(outDir)
}

test('base：写入动态契约版本、应用元数据、访问配置与默认仓库骨架', (t) => {
  const outDir = makeOutDir(t, 'base')
  const registry = createRegistryWith()
  const result = generate({ outDir, seed: DEFAULT_SEED }, registry)

  assert.deepEqual(result.counts.base, { migrations: 1, metadata: 1, access: 1, repos: 1 })
  assert.deepEqual(readJson(path.join(outDir, MIGRATIONS_FILE)), {
    schemaVersion: 1,
    dataVersion: DATA_CONTRACT.dataVersion,
    updatedAtMs: Date.UTC(2026, 0, 1) + 86400000,
    applied: [],
  })
  assert.deepEqual(readJson(path.join(outDir, STATE_DIR, METADATA_FILE)), { version: 1 })
  assert.deepEqual(readJson(path.join(outDir, STATE_DIR, ACCESS_FILE)), {
    version: 1,
    port: 0,
    keys: [],
  })

  const { identity, root } = primaryRepo(outDir)
  assert.equal(identity.id, deriveDefaultRepoId(DEFAULT_SEED))
  assert.equal(identity.title, '默认仓库')
  assert.deepEqual(readJson(path.join(root, 'hypercortex-repo.json')), {
    version: 1,
    id: identity.id,
    title: '默认仓库',
    createdAtMs: Date.UTC(2026, 0, 1) + 86400000,
  })
  assert.deepEqual(readJson(path.join(root, 'hypercortex-index.json')), {
    version: DATA_CONTRACT.noteIndexVersion,
    notes: {},
  })
  assert.deepEqual(readJson(path.join(root, 'hypercortex-refs.json')), {})
  assert.deepEqual(readJson(path.join(root, 'hypercortex-search.json')), {
    version: DATA_CONTRACT.noteSearchIndexVersion,
    notes: {},
  })
  assert.deepEqual(readJson(path.join(root, 'hypercortex-assets-index.json')), {
    version: DATA_CONTRACT.assetIndexVersion,
    assets: {},
  })
  assert.deepEqual(readJson(path.join(root, 'hypercortex-repo-state.json')), { version: 1 })
  assert.deepEqual(readJson(path.join(root, 'face-plugins-state.json')), {
    version: 1,
    declarationFingerprint: '',
  })
  assert.deepEqual(
    readJson(path.join(root, 'hypercortex-favorites.json')),
    {
      version: 1,
      rootFolderId: 'root',
      folders: {
        root: {
          id: 'root',
          title: '根目录',
          description: '',
          createdAtMs: Date.UTC(2026, 0, 1) + 86400000,
          updatedAtMs: Date.UTC(2026, 0, 1) + 86400000,
        },
      },
      refsByFolderId: { root: [] },
      updatedAtMs: Date.UTC(2026, 0, 1) + 86400000,
    },
  )
})

test('knowledge-showcase：多篇互引笔记、多面文档、收藏夹、PNG 素材与回收站记录', (t) => {
  const outDir = makeOutDir(t, 'showcase')
  const registry = createRegistryWith(knowledgeShowcaseTopic)
  const result = generate({ outDir, topics: ['knowledge-showcase'] }, registry)

  assert.deepEqual(result.counts['knowledge-showcase'], {
    repos: 1,
    notes: 3,
    markdownFaces: 3,
    mindmapFaces: 1,
    htmlFaces: 1,
    folders: 2,
    folderRefs: 5,
    assets: 1,
    trashNotes: 1,
    refs: 6,
  })

  const { identity, root } = primaryRepo(outDir)
  assert.equal(identity.title, '展示知识库')

  const index = readJson(path.join(root, 'hypercortex-index.json'))
  assert.equal(index.version, DATA_CONTRACT.noteIndexVersion)
  assert.equal(Object.keys(index.notes).length, 3)
  const noteDirs = listNotePackageDirs(root)
  assert.equal(noteDirs.length, 3)
  for (const packageDir of noteDirs) {
    const manifest = readJson(path.join(packageDir, 'manifest.json'))
    assert.equal(manifest.schemaVersion, 2)
    assert.ok(Array.isArray(manifest.faceOrder) && manifest.faceOrder.length >= 1)
    assert.equal(index.notes[manifest.id].dir, `Notes/2026-01/${manifest.id}`)
    for (const faceId of manifest.faceOrder) {
      const face = manifest.faces[faceId]
      assert.equal(typeof face.file, 'string')
      assert.ok(fs.existsSync(path.join(packageDir, face.file)))
      assert.equal(face.settings !== null && typeof face.settings === 'object', true)
      assert.equal(typeof face.capabilities.searchable, 'boolean')
    }
  }

  const facesManifest = noteDirs
    .map((packageDir) => readJson(path.join(packageDir, 'manifest.json')))
    .find((manifest) => manifest.faceOrder.includes('mindmap'))
  assert.ok(facesManifest, '缺少思维导图面')
  const mindmapDoc = readJson(path.join(root, 'Notes', '2026-01', facesManifest.id, 'mindmap.json'))
  assert.equal(typeof mindmapDoc.data.text, 'string')
  assert.ok(Array.isArray(mindmapDoc.children))

  const htmlManifest = noteDirs
    .map((packageDir) => readJson(path.join(packageDir, 'manifest.json')))
    .find((manifest) => manifest.faceOrder.includes('html'))
  assert.ok(htmlManifest, '缺少 HTML 面')
  const htmlContent = fs.readFileSync(
    path.join(root, 'Notes', '2026-01', htmlManifest.id, 'html-view.html'),
    'utf8',
  )
  assert.match(htmlContent, /<!doctype html>/u)
  assert.match(htmlContent, /\[\[note_id=/u)

  const refs = readJson(path.join(root, 'hypercortex-refs.json'))
  assert.equal(Object.keys(refs).length, 3)
  const refCount = Object.values(refs).reduce(
    (total, faces) => total + Object.values(faces).reduce((sum, list) => sum + list.length, 0),
    0,
  )
  assert.equal(refCount, 6)

  const favorites = readJson(path.join(root, 'hypercortex-favorites.json'))
  assert.equal(Object.keys(favorites.folders).length, 3)
  assert.equal(favorites.refsByFolderId.root.length, 2)
  assert.equal(favorites.folders['fav-b001-featured'].title, '精选笔记（b001）')
  assert.equal(favorites.folders['fav-b001-reading'].title, '扩展阅读（b001）')
  assert.equal(favorites.refsByFolderId['fav-b001-featured'].length, 2)
  assert.equal(favorites.refsByFolderId['fav-b001-reading'].length, 2)

  const assets = readJson(path.join(root, 'hypercortex-assets-index.json'))
  assert.equal(assets.version, DATA_CONTRACT.assetIndexVersion)
  const assetKeys = Object.keys(assets.assets)
  assert.equal(assetKeys.length, 1)
  const asset = assets.assets[assetKeys[0]]
  assert.equal(asset.metadataVersion, DATA_CONTRACT.assetMetadataVersion)
  assert.equal(asset.ext, 'png')
  assert.equal(asset.kind, 'image')
  assert.equal(asset.mime, 'image/png')
  assert.match(asset.path, /^Assets\/images\/2026-01\/[A-Za-z0-9_-]+\.png$/u)
  assert.equal(`${asset.assetId}.${asset.ext}`, assetKeys[0])
  const assetBytes = fs.readFileSync(path.join(root, asset.path))
  assert.ok(assetBytes.subarray(0, PNG_SIGNATURE.length).equals(PNG_SIGNATURE), 'PNG 魔数无效')
  assert.equal(assetBytes.readUInt32BE(16), 1, 'PNG 宽度必须为 1')
  assert.equal(assetBytes.readUInt32BE(20), 1, 'PNG 高度必须为 1')
  assert.equal(asset.size, assetBytes.length)

  const trashRoot = path.join(root, 'Trash', '2026-01')
  assert.equal(fs.existsSync(trashRoot), true)
  const trashDirs = fs.readdirSync(trashRoot).filter((name) => fs.statSync(path.join(trashRoot, name)).isDirectory())
  assert.equal(trashDirs.length, 1)
  const trashDir = path.join(trashRoot, trashDirs[0])
  const trashManifest = readJson(path.join(trashDir, 'manifest.json'))
  assert.equal(trashManifest.schemaVersion, 2)
  const trashMeta = readJson(path.join(trashDir, 'trash-meta.json'))
  assert.equal(trashMeta.version, 1)
  assert.equal(trashMeta.kind, 'note')
  assert.equal(trashMeta.originalDir, `Notes/2026-01/${trashManifest.id}`)

  assertNoHostDrivePaths(outDir)
})

test('knowledge-showcase：--append 生成批次隔离的标识、收藏夹与素材', (t) => {
  const outDir = makeOutDir(t, 'showcase-append')
  const registry = createRegistryWith(knowledgeShowcaseTopic)
  generate({ outDir, topics: ['knowledge-showcase'] }, registry)
  const appended = generate({ outDir, mode: 'append', topics: ['knowledge-showcase'] }, registry)

  assert.equal(appended.batchIndex, 2)
  assert.deepEqual(appended.counts['knowledge-showcase'].notes, 3)
  const { root } = primaryRepo(outDir)
  const index = readJson(path.join(root, 'hypercortex-index.json'))
  assert.equal(Object.keys(index.notes).length, 6)
  assert.ok(Object.keys(index.notes).some((id) => id.includes('b002')))
  assert.ok(Object.keys(index.notes).some((id) => id.includes('b001')))

  const favorites = readJson(path.join(root, 'hypercortex-favorites.json'))
  assert.equal(Object.keys(favorites.folders).length, 5)
  assert.equal(favorites.refsByFolderId['fav-b002-featured'].length, 2)

  const assets = readJson(path.join(root, 'hypercortex-assets-index.json'))
  assert.equal(Object.keys(assets.assets).length, 2)
  assert.ok(Object.keys(assets.assets).some((key) => key.includes('b002')))
})

test('access-config：确定性占位密钥、端口保持 0 且 append 共存', (t) => {
  const outDir = makeOutDir(t, 'access')
  const registry = createRegistryWith(accessConfigTopic)
  const result = generate({ outDir, seed: 20261211, topics: ['access-config'] }, registry)

  const expectedKey = placeholderAccessKey(20261211, 'b001')
  assert.match(expectedKey, new RegExp(`^${PLACEHOLDER_ACCESS_KEY_PREFIX}-20261211-b001$`, 'u'))
  let access = readJson(path.join(outDir, STATE_DIR, ACCESS_FILE))
  assert.equal(access.version, 1)
  assert.equal(access.port, 0)
  assert.equal(access.keys.length, 1)
  assert.equal(access.keys[0].key, expectedKey)
  assert.equal(access.keys[0].repoId, primaryRepo(outDir).identity.id)
  assert.equal(access.keys[0].createdAtMs, Date.UTC(2026, 0, 1) + 86400000)
  assert.equal(result.counts['access-config'].port, 0)

  generate({ outDir, mode: 'append', seed: 20261211, topics: ['access-config'] }, registry)
  access = readJson(path.join(outDir, STATE_DIR, ACCESS_FILE))
  assert.equal(access.keys.length, 2)
  assert.ok(access.keys.some((item) => item.key === placeholderAccessKey(20261211, 'b002')))

  // 已有非零端口时 append 不得把它抹回 0。
  writeAccessDoc(outDir, { version: 1, port: 2345, keys: access.keys })
  generate({ outDir, mode: 'append', seed: 20261211, topics: ['access-config'] }, registry)
  access = readAccessDoc(outDir)
  assert.equal(access.port, 2345)
  assert.equal(access.keys.length, 3)
})

test('bulk-knowledge：scale 线性放缩并准确汇报计数', (t) => {
  const workspace = createTempDir(t, 'bulk-scale')
  const outOne = path.join(workspace, 'one')
  const outTwo = path.join(workspace, 'two')
  const registry = createRegistryWith(bulkKnowledgeTopic)

  const one = generate({ outDir: outOne, topics: ['bulk-knowledge'], seed: 7, scale: 1 }, registry)
  const two = generate({ outDir: outTwo, topics: ['bulk-knowledge'], seed: 7, scale: 2 }, registry)

  assert.deepEqual(one.counts['bulk-knowledge'], {
    notes: 6,
    folders: 1,
    folderRefs: 4,
    refs: 6,
  })
  assert.deepEqual(two.counts['bulk-knowledge'], {
    notes: 12,
    folders: 1,
    folderRefs: 4,
    refs: 12,
  })

  const indexOne = readRepoIndex(outOne)
  const indexTwo = readRepoIndex(outTwo)
  assert.equal(Object.keys(indexOne.notes).length, 6)
  assert.equal(Object.keys(indexTwo.notes).length, 12)
  assert.ok(Object.keys(indexOne.notes).every((id) => id.includes('b001')))

  const favoritesOne = readJson(path.join(primaryRepo(outOne).root, 'hypercortex-favorites.json'))
  assert.equal(favoritesOne.folders['fav-b001-bulk'].title, '批量收藏（b001）')
  assert.equal(favoritesOne.refsByFolderId['fav-b001-bulk'].length, 4)
})

test('bulk-knowledge：--append 批次隔离且与既有笔记共存', (t) => {
  const outDir = makeOutDir(t, 'bulk-append')
  const registry = createRegistryWith(bulkKnowledgeTopic)
  generate({ outDir, topics: ['bulk-knowledge'], seed: 20261211, scale: 1 }, registry)
  const second = generate(
    { outDir, mode: 'append', topics: ['bulk-knowledge'], seed: 20261211, scale: 1 },
    registry,
  )
  assert.deepEqual(second.counts['bulk-knowledge'], {
    notes: 6,
    folders: 1,
    folderRefs: 4,
    refs: 6,
  })

  const { root } = primaryRepo(outDir)
  const index = readJson(path.join(root, 'hypercortex-index.json'))
  assert.equal(Object.keys(index.notes).length, 12)
  assert.ok(Object.keys(index.notes).some((id) => id.includes('b001')))
  assert.ok(Object.keys(index.notes).some((id) => id.includes('b002')))
  const favorites = readJson(path.join(root, 'hypercortex-favorites.json'))
  assert.equal(Object.keys(favorites.folders).length, 3)
})

test('custom-inject：定向注入笔记、收藏夹与仓库标记并共存', (t) => {
  const outDir = makeOutDir(t, 'custom-inject')
  const registry = createRegistryWith(knowledgeShowcaseTopic, customInjectTopic)
  generate({ outDir, topics: ['knowledge-showcase'] }, registry)

  const result = generate(
    {
      outDir,
      mode: 'append',
      topics: ['custom-inject'],
      customSpecRaw: JSON.stringify({
        noteTitle: '自定义注入笔记',
        folderTitle: '自定义注入收藏夹',
        repoTitle: '自定义仓库标记',
      }),
    },
    registry,
  )
  assert.deepEqual(result.counts['custom-inject'], { noteTitle: 1, folderTitle: 1, repoTitle: 1 })

  const { identity, root } = primaryRepo(outDir)
  assert.equal(identity.title, '自定义仓库标记')
  const index = readJson(path.join(root, 'hypercortex-index.json'))
  assert.equal(Object.keys(index.notes).length, 4)
  assert.ok(Object.values(index.notes).some((note) => note.title === '自定义注入笔记'))

  const favorites = readJson(path.join(root, 'hypercortex-favorites.json'))
  assert.equal(Object.keys(favorites.folders).length, 4)
  const injectedFolder = favorites.folders['fav-b002-custom']
  assert.equal(injectedFolder.title, '自定义注入收藏夹')
  assert.equal(favorites.refsByFolderId['fav-b002-custom'].length, 1)
  assert.equal(
    favorites.refsByFolderId['fav-b002-custom'][0].targetId,
    Object.values(index.notes).find((note) => note.title === '自定义注入笔记').id,
  )
})

test('custom-inject：空规格、非法 JSON、未知字段与非字符串值均显式报错并回滚', (t) => {
  const workspace = createTempDir(t, 'custom-inject-errors')
  const registry = createRegistryWith(customInjectTopic)
  const cases = [
    { name: 'empty-raw', raw: null, pattern: /custom-inject 需要/u },
    { name: 'empty-object', raw: '{}', pattern: /规格为空/u },
    { name: 'invalid-json', raw: '{invalid', pattern: /不是合法 JSON/u },
    {
      name: 'unknown-key',
      raw: JSON.stringify({ noteTitle: '示例', extra: {} }),
      pattern: /未知字段/u,
    },
    { name: 'non-string', raw: JSON.stringify({ noteTitle: 42 }), pattern: /非空字符串/u },
  ]

  for (const item of cases) {
    const outDir = path.join(workspace, item.name)
    assert.throws(
      () => generate({ outDir, topics: ['custom-inject'], customSpecRaw: item.raw }, registry),
      (error) => error instanceof TestDataError && item.pattern.test(error.message) && error.message.includes('示例'),
      `${item.name} 未按其语义显式报错`,
    )
    assert.equal(fs.existsSync(outDir), false, `${item.name} 失败后应回滚输出目录`)
  }
})
