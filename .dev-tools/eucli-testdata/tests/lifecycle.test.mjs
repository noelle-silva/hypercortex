import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import '../topics/base.mjs'
import { clean } from '../engine/lifecycle.mjs'
import { readManifest } from '../engine/manifest.mjs'
import { loadDataContractVersion } from '../engine/paths.mjs'
import { DEFAULT_SEED, generate } from '../engine/runner.mjs'
import {
  ACCESS_FILE,
  METADATA_FILE,
  MIGRATIONS_FILE,
  STATE_DIR,
  deriveDefaultRepoId,
} from '../engine/repo-io.mjs'
import { REPO_ROOT, createTempDir, readJson } from './test-helpers.mjs'

const BATCH_ONE_BASE_TIME_MS = Date.UTC(2026, 0, 1) + 86400000
const DATA_CONTRACT = loadDataContractVersion(REPO_ROOT)

test('fresh → append → reset → clean 全生命周期', (t) => {
  const workspace = createTempDir(t, 'lifecycle')
  const outDir = path.join(workspace, 'out')
  const migrationsPath = path.join(outDir, MIGRATIONS_FILE)
  const metadataPath = path.join(outDir, STATE_DIR, METADATA_FILE)
  const accessPath = path.join(outDir, STATE_DIR, ACCESS_FILE)
  const repoId = deriveDefaultRepoId(DEFAULT_SEED)
  const repoRoot = path.join(outDir, 'repos', repoId)

  // fresh：在不存在目录中铺设必备基底与默认仓库骨架。
  const fresh = generate({ outDir })
  assert.equal(fresh.ok, true)
  assert.equal(fresh.mode, 'fresh')
  assert.equal(fresh.batchIndex, 1)
  assert.equal(fresh.batchPrefix, 'b001')
  assert.equal(fresh.preset, 'fresh-empty')
  assert.deepEqual(fresh.topics, ['base'])
  assert.equal(fresh.reused, false)
  assert.deepEqual(fresh.counts, {
    base: { migrations: 1, metadata: 1, access: 1, repos: 1 },
  })

  assert.deepEqual(readJson(migrationsPath), {
    schemaVersion: 1,
    dataVersion: fresh.dataVersion,
    updatedAtMs: BATCH_ONE_BASE_TIME_MS,
    applied: [],
  })
  assert.deepEqual(readJson(metadataPath), { version: 1 })
  assert.deepEqual(readJson(accessPath), { version: 1, port: 0, keys: [] })

  assert.deepEqual(readJson(path.join(repoRoot, 'hypercortex-repo.json')), {
    version: 1,
    id: repoId,
    title: '默认仓库',
    createdAtMs: BATCH_ONE_BASE_TIME_MS,
  })
  assert.deepEqual(readJson(path.join(repoRoot, 'hypercortex-index.json')), {
    version: DATA_CONTRACT.noteIndexVersion,
    notes: {},
  })
  assert.deepEqual(readJson(path.join(repoRoot, 'hypercortex-refs.json')), {})
  for (const dir of ['Notes', 'Assets', 'Trash']) {
    assert.equal(fs.statSync(path.join(repoRoot, dir)).isDirectory(), true)
  }

  const freshManifest = readManifest(outDir)
  assert.equal(freshManifest.tool, 'hypercortex-testdata')
  assert.equal(freshManifest.batches.length, 1)
  assert.equal(freshManifest.batches[0].mode, 'fresh')
  assert.deepEqual(freshManifest.batches[0].topics, ['base'])

  // append：批次顺延，且绝不复写既有基底文件。
  const accessBytesBeforeAppend = fs.readFileSync(accessPath)
  const migrationsBytesBeforeAppend = fs.readFileSync(migrationsPath)
  const metadataBytesBeforeAppend = fs.readFileSync(metadataPath)

  const append = generate({ outDir, mode: 'append' })
  assert.equal(append.ok, true)
  assert.equal(append.mode, 'append')
  assert.equal(append.batchIndex, 2)
  assert.equal(append.batchPrefix, 'b002')
  assert.equal(append.reused, true)
  assert.deepEqual(append.counts, {
    base: { migrations: 0, metadata: 0, access: 0, repos: 0 },
  })
  assert.equal(append.notes.length, 1)
  assert.match(append.notes[0], /复用已有基底文件/u)

  assert.ok(fs.readFileSync(accessPath).equals(accessBytesBeforeAppend))
  assert.ok(fs.readFileSync(metadataPath).equals(metadataBytesBeforeAppend))
  assert.ok(fs.readFileSync(migrationsPath).equals(migrationsBytesBeforeAppend))

  const appendedManifest = readManifest(outDir)
  assert.equal(appendedManifest.batches.length, 2)
  assert.deepEqual(
    appendedManifest.batches.map((batch) => batch.batchIndex),
    [1, 2],
  )
  assert.deepEqual(
    appendedManifest.batches.map((batch) => batch.batchPrefix),
    ['b001', 'b002'],
  )

  // reset：清空重建，批次回到 1。
  const reset = generate({ outDir, mode: 'reset' })
  assert.equal(reset.ok, true)
  assert.equal(reset.mode, 'reset')
  assert.equal(reset.batchIndex, 1)
  assert.equal(reset.batchPrefix, 'b001')
  assert.deepEqual(readJson(accessPath), { version: 1, port: 0, keys: [] })

  const resetManifest = readManifest(outDir)
  assert.equal(resetManifest.batches.length, 1)
  assert.equal(resetManifest.batches[0].mode, 'reset')
  assert.equal(resetManifest.batches[0].batchIndex, 1)

  // clean：仅凭本工具合法清单递归删除。
  const cleaned = clean({ outDir, root: REPO_ROOT })
  assert.deepEqual(cleaned, {
    ok: true,
    outDir: path.resolve(outDir),
    tool: 'hypercortex-testdata',
    batches: 1,
  })
  assert.equal(fs.existsSync(outDir), false)
})

test('fresh 接受已存在的空目录', (t) => {
  const workspace = createTempDir(t, 'empty-fresh')
  const outDir = path.join(workspace, 'empty')
  fs.mkdirSync(outDir)
  const result = generate({ outDir })
  assert.equal(result.batchIndex, 1)
  assert.equal(fs.existsSync(path.join(outDir, '.testdata-manifest.json')), true)
})

test('append 的基准时间随批次序号推进且保持确定性', (t) => {
  const workspace = createTempDir(t, 'batch-time')
  const outDir = path.join(workspace, 'out')
  generate({ outDir })
  const append = generate({ outDir, mode: 'append' })
  assert.equal(append.batchIndex, 2)
  assert.equal(
    Number(readJson(path.join(outDir, '.testdata-manifest.json')).batches[1].batchIndex),
    2,
  )
  // append 不复写迁移账本，基准时间只在 fresh/reset 产物中体现。
  assert.equal(
    readJson(path.join(outDir, MIGRATIONS_FILE)).updatedAtMs,
    BATCH_ONE_BASE_TIME_MS,
  )
})
