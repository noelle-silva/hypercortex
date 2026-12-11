import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { TestDataError } from '../engine/errors.mjs'
import { clean } from '../engine/lifecycle.mjs'
import { MANIFEST_FILE } from '../engine/manifest.mjs'
import { loadDataContractVersion } from '../engine/paths.mjs'
import { createRegistry, defaultRegistry } from '../engine/registry.mjs'
import { generate } from '../engine/runner.mjs'
import { baseTopic } from '../topics/base.mjs'
import { corruptAndLegacyTopic } from '../topics/corrupt-and-legacy.mjs'
import { REPO_ROOT, assertSameTree, createTempDir } from './test-helpers.mjs'

const TOPIC_NAME = 'corrupt-and-legacy'
const DATA_CONTRACT = loadDataContractVersion(REPO_ROOT)
const VARIANT_NAMES = Object.freeze(['future-version', 'corrupt-migrations', 'corrupt-repos'])
const ALL_VARIANTS = Object.freeze([...VARIANT_NAMES, 'all-variants'])

const INPUT_CASES = Object.freeze([
  { id: 'future-version', spec: '{"variant":"future-version"}', variants: ['future-version'], files: 2 },
  { id: 'corrupt-migrations', spec: '{"variant":"corrupt-migrations"}', variants: ['corrupt-migrations'], files: 2 },
  { id: 'corrupt-repos', spec: '{"variant":"corrupt-repos"}', variants: ['corrupt-repos'], files: 3 },
  { id: 'all-variants', spec: '{"variant":"all-variants"}', variants: VARIANT_NAMES, files: 7 },
  { id: 'empty-variant', spec: '{"variant":""}', variants: VARIANT_NAMES, files: 7 },
  { id: 'default', spec: null, variants: VARIANT_NAMES, files: 7 },
])

function createCorruptLegacyRegistry() {
  const registry = createRegistry()
  registry.registerTopic(baseTopic)
  registry.registerTopic(corruptAndLegacyTopic)
  return registry
}

// 逐一核验冻结变体：合法文件可解析，损坏文件必然解析失败。
function verifyFrozenVariant(outDir, variant) {
  const migrationsPath = path.join(outDir, variant, '_migrations.json')
  const metadataPath = path.join(outDir, variant, 'state', 'hypercortex-metadata.json')
  assert.deepEqual(JSON.parse(fs.readFileSync(metadataPath, 'utf8')), { version: 1 })

  if (variant === 'future-version') {
    const ledger = JSON.parse(fs.readFileSync(migrationsPath, 'utf8'))
    assert.equal(ledger.schemaVersion, 1)
    assert.equal(ledger.dataVersion, 999)
    assert.ok(Array.isArray(ledger.applied))
    return
  }

  if (variant === 'corrupt-migrations') {
    const text = fs.readFileSync(migrationsPath, 'utf8')
    assert.throws(() => JSON.parse(text), SyntaxError)
    assert.match(text, /"applied"/u)
    assert.equal(text.trimEnd().endsWith('}'), false)
    return
  }

  if (variant === 'corrupt-repos') {
    const ledger = JSON.parse(fs.readFileSync(migrationsPath, 'utf8'))
    assert.equal(ledger.dataVersion, DATA_CONTRACT.dataVersion)
    const reposDir = path.join(outDir, variant, 'repos')
    const repoIds = fs.readdirSync(reposDir)
    assert.equal(repoIds.length, 1)
    assert.match(repoIds[0], /^[0-9a-f]{32}$/u)
    const identityText = fs.readFileSync(path.join(reposDir, repoIds[0], 'hypercortex-repo.json'), 'utf8')
    assert.throws(() => JSON.parse(identityText), SyntaxError)
    assert.equal(identityText.trimEnd().endsWith('}'), false)
    return
  }

  assert.fail(`未知变体：${variant}`)
}

test('主题声明为 legacy 独立原始主题并自动注册进默认注册表', () => {
  assert.equal(corruptAndLegacyTopic.name, TOPIC_NAME)
  assert.equal(corruptAndLegacyTopic.category, 'legacy')
  assert.equal(corruptAndLegacyTopic.standaloneRaw, true)
  assert.equal(typeof corruptAndLegacyTopic.generate, 'function')

  const registered = defaultRegistry.listTopics().find((topic) => topic.name === TOPIC_NAME)
  assert.ok(registered)
  assert.equal(registered.category, 'legacy')
  assert.equal(registered.standaloneRaw, true)
})

test('与常规主题混跑及 --append 均被引擎明确拒绝', (t) => {
  const workspace = createTempDir(t, 'corrupt-legacy-reject')
  const registry = createCorruptLegacyRegistry()

  const mixedDir = path.join(workspace, 'mixed')
  assert.throws(
    () => generate({ outDir: mixedDir, topics: [TOPIC_NAME, 'base'] }, registry),
    /禁止与常规主题/u,
  )
  assert.equal(fs.existsSync(mixedDir), false)

  const appendDir = path.join(workspace, 'append')
  assert.throws(
    () => generate({ outDir: appendDir, mode: 'append', topics: [TOPIC_NAME] }, registry),
    /不支持 --append/u,
  )
  assert.equal(fs.existsSync(appendDir), false)
})

test('全部输入形式的落盘路径、冻结内容与两次运行逐字节一致', (t) => {
  const workspace = createTempDir(t, 'corrupt-legacy-inputs')
  const registry = createCorruptLegacyRegistry()

  for (const inputCase of INPUT_CASES) {
    const firstDir = path.join(workspace, `${inputCase.id}-first`)
    const secondDir = path.join(workspace, `${inputCase.id}-second`)
    const request = { topics: [TOPIC_NAME], outDir: firstDir }
    if (inputCase.spec !== null) request.customSpecRaw = inputCase.spec

    const first = generate(request, registry)
    const second = generate({ ...request, outDir: secondDir }, registry)

    assert.deepEqual(first.topics, [TOPIC_NAME])
    assert.equal(first.counts[TOPIC_NAME].variants, inputCase.variants.length)
    assert.equal(first.counts[TOPIC_NAME].files, inputCase.files)
    assert.deepEqual(second.counts, first.counts)
    assertSameTree(firstDir, secondDir)

    assert.deepEqual(fs.readdirSync(firstDir).sort(), [MANIFEST_FILE, ...inputCase.variants].sort())
    for (const variant of inputCase.variants) {
      verifyFrozenVariant(firstDir, variant)
    }
    assert.equal(fs.existsSync(path.join(firstDir, '_migrations.json')), false)
  }
})

test('未知变体、坏 JSON 与非对象规格均显式报错并列出全部合法变体', (t) => {
  const workspace = createTempDir(t, 'corrupt-legacy-errors')
  const registry = createCorruptLegacyRegistry()
  const cases = [
    { id: 'unknown', raw: '{"variant":"mystery"}', pattern: /未知变体/u },
    { id: 'bad-json', raw: '{"variant":', pattern: /不是合法 JSON/u },
    { id: 'non-object', raw: '["future-version"]', pattern: /JSON 对象/u },
    { id: 'non-string', raw: '{"variant":42}', pattern: /必须是字符串/u },
  ]

  for (const item of cases) {
    const outDir = path.join(workspace, item.id)
    let captured = null
    assert.throws(
      () => generate({ topics: [TOPIC_NAME], outDir, customSpecRaw: item.raw }, registry),
      (error) => {
        captured = error
        assert.ok(error instanceof TestDataError)
        assert.match(error.message, item.pattern)
        for (const variantName of ALL_VARIANTS) {
          assert.ok(error.message.includes(variantName), `错误消息应列出合法变体：${variantName}`)
        }
        return true
      },
    )
    assert.ok(captured)
    assert.equal(fs.existsSync(outDir), false)
  }
})

test('clean 依据清单彻底回收含全部变体子目录的输出目录', (t) => {
  const workspace = createTempDir(t, 'corrupt-legacy-clean')
  const registry = createCorruptLegacyRegistry()
  const outDir = path.join(workspace, 'out')
  generate({ topics: [TOPIC_NAME], outDir }, registry)

  for (const variant of VARIANT_NAMES) {
    assert.ok(fs.existsSync(path.join(outDir, variant)))
  }
  assert.ok(fs.existsSync(path.join(outDir, MANIFEST_FILE)))

  const result = clean({ outDir, root: REPO_ROOT })
  assert.equal(result.ok, true)
  assert.equal(result.batches, 1)
  assert.equal(fs.existsSync(outDir), false)
})
