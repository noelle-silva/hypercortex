import fs from 'node:fs'
import path from 'node:path'
import { writeFileAtomic } from '../engine/atomic-file.mjs'
import { TestDataError } from '../engine/errors.mjs'
import { createHexId } from '../engine/prng.mjs'
import { registerTopic } from '../engine/registry.mjs'
import { MIGRATIONS_FILE, REPOS_DIR, REPO_IDENTITY_FILE, STATE_DIR, METADATA_FILE } from '../engine/repo-io.mjs'
import { isPlainObject } from '../engine/validation.mjs'

// 冻结异常样本：刻意保留固定字节，不使用当前时钟或随机源。
const FROZEN_TIMESTAMP_MS = 1704067200000
const FUTURE_DATA_VERSION = 999
const ALL_VARIANTS_SELECTOR = 'all-variants'

const VARIANT_NAMES = Object.freeze(['future-version', 'corrupt-migrations', 'corrupt-repos'])
const LEGAL_VARIANTS = Object.freeze([...VARIANT_NAMES, ALL_VARIANTS_SELECTOR])
const LEGAL_VARIANTS_TEXT = LEGAL_VARIANTS.join('、')

function variantError(reason) {
  return new TestDataError(`corrupt-and-legacy ${reason}；合法变体：${LEGAL_VARIANTS_TEXT}`)
}

// 变体选择：缺省或 variant 为空时生成全部隔离变体；
// 未知变体与非法规格立即抛错，绝不静默回退。
export function selectVariants(customSpecRaw) {
  if (customSpecRaw === null || customSpecRaw === undefined) {
    return [...VARIANT_NAMES]
  }

  let spec
  try {
    spec = JSON.parse(customSpecRaw)
  } catch (error) {
    throw new TestDataError(
      `corrupt-and-legacy 的 customSpecRaw 不是合法 JSON；合法变体：${LEGAL_VARIANTS_TEXT}`,
      { cause: error },
    )
  }
  if (!isPlainObject(spec)) {
    throw variantError('的 customSpecRaw 必须是形如 {"variant":"future-version"} 的 JSON 对象')
  }

  const rawVariant = spec.variant
  if (rawVariant === undefined || rawVariant === null) {
    return [...VARIANT_NAMES]
  }
  if (typeof rawVariant !== 'string') {
    throw variantError('的 customSpecRaw.variant 必须是字符串')
  }

  const variant = rawVariant.trim()
  if (variant === '' || variant === ALL_VARIANTS_SELECTOR) {
    return [...VARIANT_NAMES]
  }
  if (!VARIANT_NAMES.includes(variant)) {
    throw variantError(`的未知变体「${rawVariant}」`)
  }
  return [variant]
}

function buildVariantFiles(context) {
  const frozenStateMetadata = `${JSON.stringify({ version: 1 }, null, 2)}\n`
  const legalLedger = `${JSON.stringify(
    {
      schemaVersion: 1,
      dataVersion: context.dataVersion,
      updatedAtMs: FROZEN_TIMESTAMP_MS,
      applied: [],
    },
    null,
    2,
  )}\n`
  const futureLedger = `${JSON.stringify(
    {
      schemaVersion: 1,
      dataVersion: FUTURE_DATA_VERSION,
      updatedAtMs: FROZEN_TIMESTAMP_MS,
      applied: [],
    },
    null,
    2,
  )}\n`
  // 截断样本：JSON 结构不完整，命中侧车 json.Unmarshal 失败路径。
  const corruptLedger = `{
  "schemaVersion": 1,
  "dataVersion": ${context.dataVersion},
  "applied": [
`
  const corruptRepoId = createHexId(context.seed, context.batchIndex, 'corrupt-repo')
  const corruptRepoIdentity = `{
  "version": 1,
  "id": "${corruptRepoId}",
  "title": "截断仓库
`
  return {
    'future-version': {
      [MIGRATIONS_FILE]: futureLedger,
      [path.join(STATE_DIR, METADATA_FILE)]: frozenStateMetadata,
    },
    'corrupt-migrations': {
      [MIGRATIONS_FILE]: corruptLedger,
      [path.join(STATE_DIR, METADATA_FILE)]: frozenStateMetadata,
    },
    'corrupt-repos': {
      [MIGRATIONS_FILE]: legalLedger,
      [path.join(STATE_DIR, METADATA_FILE)]: frozenStateMetadata,
      [path.join(REPOS_DIR, corruptRepoId, REPO_IDENTITY_FILE)]: corruptRepoIdentity,
    },
  }
}

function writeVariant(outDir, variantName, files) {
  const variantDir = path.join(outDir, variantName)
  for (const [relativePath, content] of Object.entries(files)) {
    const target = path.join(variantDir, relativePath)
    fs.mkdirSync(path.dirname(target), { recursive: true })
    writeFileAtomic(target, content)
  }
  return Object.keys(files).length
}

export const corruptAndLegacyTopic = {
  name: 'corrupt-and-legacy',
  category: 'legacy',
  description: '冻结高版本账本、损坏迁移账本与损坏仓库身份的隔离异常样本',
  standaloneRaw: true,
  generate(context) {
    const variants = selectVariants(context.customSpecRaw)
    const allFiles = buildVariantFiles(context)
    let files = 0
    for (const variantName of variants) {
      files += writeVariant(context.outDir, variantName, allFiles[variantName])
    }
    return {
      counts: { variants: variants.length, files },
      notes: [`已生成冻结变体：${variants.join('、')}`],
    }
  },
}

registerTopic(corruptAndLegacyTopic)
