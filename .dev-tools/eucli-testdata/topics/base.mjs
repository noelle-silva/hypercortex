import fs from 'node:fs'
import path from 'node:path'
import { TestDataError } from '../engine/errors.mjs'
import { defaultRegistry } from '../engine/registry.mjs'
import {
  ACCESS_FILE,
  METADATA_FILE,
  MIGRATIONS_FILE,
  STATE_DIR,
  ensureDefaultRepo,
  freshAccessDoc,
  listRepoIdentities,
  readAccessDoc,
  readMigrationsLedger,
  writeAccessDoc,
  writeAppMetadata,
  writeMigrationsLedger,
} from '../engine/repo-io.mjs'
import { isPlainObject } from '../engine/validation.mjs'

function assertContractVersion(value, expected, label) {
  if (!Number.isSafeInteger(value)) {
    throw new TestDataError(`${label} 必须是整数`)
  }
  if (value !== expected) {
    throw new TestDataError(`${label} 为 ${value}，与当前仓库期望的 ${expected} 不一致，拒绝 --append`)
  }
}

// append 批次只核验既有基底，绝不覆盖任何已有文件内容。
function reuseExistingBase(context) {
  const ledger = readMigrationsLedger(context.outDir)
  if (!isPlainObject(ledger)) {
    throw new TestDataError(`--append 要求数据升级账本存在：${path.join(context.outDir, MIGRATIONS_FILE)}`)
  }
  if (!Number.isSafeInteger(ledger.schemaVersion) || ledger.schemaVersion <= 0) {
    throw new TestDataError('数据升级账本 schemaVersion 必须是正整数')
  }
  assertContractVersion(ledger.dataVersion, context.dataVersion, '数据升级账本 dataVersion')
  if (!Array.isArray(ledger.applied)) {
    throw new TestDataError('数据升级账本 applied 必须是数组')
  }

  const metadataPath = path.join(context.outDir, STATE_DIR, METADATA_FILE)
  if (!fs.existsSync(metadataPath)) {
    throw new TestDataError(`--append 要求应用元数据存在：${metadataPath}`)
  }
  let metadata
  try {
    metadata = JSON.parse(fs.readFileSync(metadataPath, 'utf8'))
  } catch (error) {
    throw new TestDataError(`应用元数据不是合法 JSON：${metadataPath}`, { cause: error })
  }
  if (!isPlainObject(metadata)) {
    throw new TestDataError(`应用元数据必须是对象：${metadataPath}`)
  }
  const access = readAccessDoc(context.outDir)
  if (!isPlainObject(access)) {
    throw new TestDataError(`--append 要求外部访问配置存在：${path.join(context.outDir, STATE_DIR, ACCESS_FILE)}`)
  }
  if (!Number.isSafeInteger(access.port) || access.port < 0 || access.port > 65535) {
    throw new TestDataError('外部访问配置 port 必须是 0~65535 的整数')
  }
  if (!Array.isArray(access.keys)) {
    throw new TestDataError('外部访问配置 keys 必须是数组')
  }

  const identities = listRepoIdentities(context.outDir)
  if (identities.length === 0) {
    throw new TestDataError(`--append 要求至少存在一个合法仓库：${path.join(context.outDir, 'repos')}`)
  }

  return {
    counts: { migrations: 0, metadata: 0, access: 0, repos: 0 },
    notes: ['复用已有基底文件，未覆盖任何内容'],
  }
}

function writeFreshBase(context) {
  writeMigrationsLedger(context)
  writeAppMetadata(context.outDir)
  writeAccessDoc(context.outDir, freshAccessDoc())
  const repo = ensureDefaultRepo(context)

  return {
    counts: { migrations: 1, metadata: 1, access: 1, repos: 1 },
    notes: [
      repo.created
        ? `已创建默认仓库 ${repo.repoId} 与空索引骨架`
        : `复用已有默认仓库 ${repo.repoId}`,
      'face-plugins-state.json 保留空声明指纹，真实侧车首次激活仓库时按插件声明重建派生索引',
    ],
  }
}

export const baseTopic = {
  name: 'base',
  category: 'base',
  description: '必备基底：数据升级账本、应用元数据、访问配置与默认仓库池骨架索引',
  standaloneRaw: false,
  generate(context) {
    if (context.mode === 'append') return reuseExistingBase(context)
    return writeFreshBase(context)
  },
}

export function registerBaseTopic(registry) {
  if (!registry || typeof registry.registerTopic !== 'function') {
    throw new TestDataError('registerBaseTopic 需要有效的主题注册表')
  }
  registry.registerTopic(baseTopic)
  return registry
}

registerBaseTopic(defaultRegistry)
