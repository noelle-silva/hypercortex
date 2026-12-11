import test from 'node:test'
import assert from 'node:assert/strict'
import { createPngBuffer } from '../../eucli-testdata/engine/png.mjs'
import {
  PLACEHOLDER_ACCESS_KEY_PREFIX,
  assertAccessPayload,
  assertAssetDataUrlPayload,
  assertAssetListPayload,
  assertCorruptMigrationsRejected,
  assertFavoritesPayload,
  assertFutureVersionRejected,
  assertLeaseAbsent,
  assertNoteIndexPayload,
  assertRefsPayload,
  assertReposPayload,
  assertSearchPayload,
  assertTrashPayload,
  isPngBuffer,
  parseJsonOutput,
} from './run.mjs'

const PNG_SIGNATURE = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])
const REPO_ID = '0123456789abcdef0123456789abcdef'
const REPO_TITLE = 'E2E 标记仓库'

function validRepo(overrides = {}) {
  return { version: 1, id: REPO_ID, title: REPO_TITLE, createdAtMs: 1767312000000, ...overrides }
}

function validNoteIndex() {
  return {
    version: 2,
    notes: {
      '20260101b001show001': {
        id: '20260101b001show001',
        title: '欢迎使用 HyperCortex（b001）',
        description: '演示笔记',
        tags: ['展示'],
        dir: 'Notes/2026-01/20260101b001show001',
        createdAtMs: 1767312000000,
        updatedAtMs: 1767312000000,
      },
      '20260101b002custom001': {
        id: '20260101b002custom001',
        title: 'E2E 追加笔记',
        description: '注入笔记',
        tags: ['定制'],
        dir: 'Notes/2026-01/20260101b002custom001',
        createdAtMs: 1767312000000,
        updatedAtMs: 1767312000000,
      },
    },
  }
}

function validFavorites() {
  return {
    version: 1,
    rootFolderId: 'root',
    folders: {
      root: { id: 'root', title: '根目录', description: '', createdAtMs: 1, updatedAtMs: 1 },
      'fav-b002-custom': {
        id: 'fav-b002-custom',
        title: 'E2E 追加收藏夹',
        description: '',
        createdAtMs: 1,
        updatedAtMs: 1,
      },
    },
    refsByFolderId: {
      root: [
        {
          id: 'ref_root__folder__fav-b002-custom',
          folderId: 'root',
          kind: 'folder',
          targetId: 'fav-b002-custom',
          layout: { x: 0, y: 0, w: 2, h: 2 },
          createdAtMs: 1,
          updatedAtMs: 1,
        },
      ],
      'fav-b002-custom': [],
    },
    updatedAtMs: 1,
  }
}

test('parseJsonOutput 解析单行与多行 JSON，空输出与坏 JSON 显式报错', () => {
  assert.deepEqual(parseJsonOutput('{"ok":true}\n', '单行输出'), { ok: true })
  assert.deepEqual(parseJsonOutput('{\n  "ok": true\n}\n', '多行输出'), { ok: true })

  assert.throws(() => parseJsonOutput('', '空输出'), /为空/u)
  assert.throws(() => parseJsonOutput('not-json', '坏输出'), /不是合法 JSON/u)
})

test('assertReposPayload 校验仓库标识、名称与数量', () => {
  assert.deepEqual(assertReposPayload([validRepo()], REPO_TITLE), {
    repoId: REPO_ID,
    title: REPO_TITLE,
    repoCount: 1,
  })
  assert.throws(() => assertReposPayload([], REPO_TITLE), /至少应有一个仓库/u)
  assert.throws(() => assertReposPayload([validRepo({ id: 'bad' })], REPO_TITLE), /32 位十六进制/u)
  assert.throws(() => assertReposPayload([validRepo({ title: 'other' })], REPO_TITLE), /仓库名称应为/u)
})

test('assertNoteIndexPayload 校验版本、标题与目录', () => {
  assert.deepEqual(
    assertNoteIndexPayload(validNoteIndex(), ['HyperCortex', 'E2E 追加笔记']),
    { version: 2, noteCount: 2 },
  )
  assert.throws(() => assertNoteIndexPayload(null, []), /不是对象/u)
  assert.throws(() => assertNoteIndexPayload({ version: 0, notes: {} }, []), /version 非法/u)
  assert.throws(
    () => assertNoteIndexPayload(validNoteIndex(), ['不存在的标题']),
    /缺少标题/u,
  )
  const wrongDir = validNoteIndex()
  wrongDir.notes['20260101b001show001'].dir = '/absolute/path'
  assert.throws(() => assertNoteIndexPayload(wrongDir, []), /笔记目录不合法/u)
})

test('assertFavoritesPayload 校验文档结构与注入收藏夹', () => {
  assert.deepEqual(assertFavoritesPayload(validFavorites(), 'E2E 追加收藏夹'), {
    folderCount: 2,
    folderRefCount: 1,
    injectedFolderId: 'fav-b002-custom',
  })
  assert.throws(() => assertFavoritesPayload(null, ''), /不是对象/u)
  assert.throws(() => assertFavoritesPayload({ ...validFavorites(), version: 2 }, ''), /version 应为 1/u)
  assert.throws(() => assertFavoritesPayload(validFavorites(), '不存在'), /缺少标题/u)
})

test('assertRefsPayload、assertSearchPayload 与 assertTrashPayload 校验计数与条目', () => {
  const refs = {
    noteA: { text: [{ noteId: 'noteB', faceId: 'text' }, { noteId: 'noteC' }] },
  }
  assert.deepEqual(assertRefsPayload(refs, 2), { refCount: 2 })
  assert.throws(() => assertRefsPayload(refs, 3), /引用数量不足/u)
  assert.throws(() => assertRefsPayload({ noteA: { text: [{}] } }, 1), /缺少 noteId/u)

  assert.deepEqual(assertSearchPayload({ total: 2, items: [] }, 1), { total: 2 })
  assert.throws(() => assertSearchPayload({ total: 0, items: [] }, 1), /搜索命中不足/u)

  const trash = [
    {
      kind: 'note',
      id: 'note-1',
      title: '待恢复样例（b001）',
      dir: 'Trash/2026-01/note-1',
      originalDir: 'Notes/2026-01/note-1',
      createdAtMs: 1,
      updatedAtMs: 1,
      deletedAtMs: 2,
    },
  ]
  assert.deepEqual(assertTrashPayload(trash, '待恢复样例'), {
    trashCount: 1,
    title: '待恢复样例（b001）',
  })
  assert.throws(() => assertTrashPayload([], '待恢复样例'), /缺少笔记条目/u)
  assert.throws(
    () => assertTrashPayload([{ ...trash[0], originalDir: '/abs' }], '待恢复样例'),
    /原始目录不合法/u,
  )
})

test('附件断言校验清单字段、PNG 魔数与 data URL 回环', () => {
  const png = createPngBuffer({ width: 1, height: 1 })
  assert.equal(isPngBuffer(png), true)
  assert.equal(isPngBuffer(Buffer.from('not-a-png')), false)

  const items = [
    {
      relPath: 'Assets/images/2026-01/20260101b001asset001.png',
      name: '20260101b001asset001.png',
      assetId: '20260101b001asset001',
      ext: 'png',
      kind: 'image',
      mime: 'image/png',
      size: png.length,
    },
  ]
  assert.deepEqual(assertAssetListPayload(items), {
    assetId: '20260101b001asset001',
    ext: 'png',
    relPath: 'Assets/images/2026-01/20260101b001asset001.png',
    size: png.length,
  })
  assert.throws(() => assertAssetListPayload([]), /缺少 PNG 图片/u)
  assert.throws(
    () => assertAssetListPayload([{ ...items[0], relPath: '/abs/path.png' }]),
    /附件路径不合法/u,
  )

  const dataUrl = `data:image/png;base64,${png.toString('base64')}`
  assert.ok(assertAssetDataUrlPayload(dataUrl).equals(png))
  assert.throws(() => assertAssetDataUrlPayload('not-a-data-url'), /前缀不合法/u)
  assert.throws(
    () => assertAssetDataUrlPayload(`data:image/png;base64,${Buffer.from('x').toString('base64')}`),
    /不是合法 PNG/u,
  )
  assert.ok(PNG_SIGNATURE.equals(png.subarray(0, 8)))
})

test('assertAccessPayload 校验占位密钥与端口 0', () => {
  const doc = {
    version: 1,
    port: 0,
    keys: [
      {
        name: '测试占位密钥（b001）',
        key: `${PLACEHOLDER_ACCESS_KEY_PREFIX}-20261211-b001`,
        repoId: REPO_ID,
        createdAtMs: 1767312000000,
      },
    ],
  }
  assert.deepEqual(assertAccessPayload(doc), {
    port: 0,
    keyCount: 1,
    keyName: '测试占位密钥（b001）',
  })
  assert.throws(() => assertAccessPayload({ ...doc, port: 8080 }), /port 应为 0/u)
  assert.throws(() => assertAccessPayload({ ...doc, keys: [] }), /缺少占位密钥/u)
  assert.throws(
    () => assertAccessPayload({ ...doc, keys: [{ ...doc.keys[0], repoId: 'bad' }] }),
    /repoId 不合法/u,
  )
})

test('冻结异常反证断言校验退出码、文案与原始字节不变', () => {
  const futureStderr = 'fatal 数据升级失败：数据目录版本 999 高于当前程序支持版本 9'
  assert.deepEqual(assertFutureVersionRejected(1, futureStderr), {
    status: 1,
    errorLine: futureStderr,
  })
  assert.throws(() => assertFutureVersionRejected(0, futureStderr), /应显式失败/u)
  assert.throws(() => assertFutureVersionRejected(1, 'other'), /未报告数据版本拦截/u)

  const before = Buffer.from('{broken')
  const after = Buffer.from('{broken')
  const corruptStderr = 'fatal 数据升级失败：读取数据升级账本失败: unexpected end of JSON input'
  assert.deepEqual(assertCorruptMigrationsRejected(1, corruptStderr, before, after), {
    status: 1,
    errorLine: corruptStderr,
  })
  assert.throws(
    () => assertCorruptMigrationsRejected(0, corruptStderr, before, after),
    /应显式失败/u,
  )
  assert.throws(
    () => assertCorruptMigrationsRejected(1, corruptStderr, before, Buffer.from('{changed')),
    /静默覆盖/u,
  )
  assert.throws(
    () => assertCorruptMigrationsRejected(1, 'other', before, after),
    /未报告账本解析失败/u,
  )
})

test('assertLeaseAbsent 拒绝残留租约', () => {
  const leases = [{ leaseId: 'other', name: 'other' }]
  assert.deepEqual(assertLeaseAbsent(leases, 'lease-1', 'verify-testdata-1'), { activeLeases: 1 })
  assert.throws(
    () => assertLeaseAbsent([{ leaseId: 'lease-1', name: 'verify-testdata-1' }], 'lease-1', 'verify-testdata-1'),
    /仍残留/u,
  )
  assert.throws(() => assertLeaseAbsent(null, 'lease-1', 'name'), /不是数组/u)
})
