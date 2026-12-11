import { TestDataError } from '../engine/errors.mjs'
import { registerTopic } from '../engine/registry.mjs'
import {
  ACCESS_FILE,
  readAccessDoc,
  requirePrimaryRepo,
  writeAccessDoc,
} from '../engine/repo-io.mjs'
import { isPlainObject } from '../engine/validation.mjs'

export const PLACEHOLDER_ACCESS_KEY_PREFIX = 'td-hypercortex-placeholder-key'

// 明显非真实的占位密钥格式：便于人工识别，且不会触发密钥扫描的真实凭据规则。
export function placeholderAccessKey(seed, batchPrefix) {
  return `${PLACEHOLDER_ACCESS_KEY_PREFIX}-${seed}-${batchPrefix}`
}

export const accessConfigTopic = {
  name: 'access-config',
  category: 'curated',
  description: '写入确定性的外部访问占位密钥；默认端口 0，不监听宿主机端口',
  standaloneRaw: false,
  generate(context) {
    const repo = requirePrimaryRepo(context.outDir)
    const existing = readAccessDoc(context.outDir)
    if (!isPlainObject(existing)) {
      throw new TestDataError(`access-config 要求外部访问配置已存在：${ACCESS_FILE}`)
    }
    if (!Number.isSafeInteger(existing.port) || existing.port < 0 || existing.port > 65535) {
      throw new TestDataError('外部访问配置 port 必须是 0~65535 的整数')
    }
    if (!Array.isArray(existing.keys)) {
      throw new TestDataError('外部访问配置 keys 必须是数组')
    }

    const key = placeholderAccessKey(context.seed, context.batchPrefix)
    const name = `测试占位密钥（${context.batchPrefix}）`
    const keys = existing.keys.filter((item) => item?.key !== key)
    keys.push({ name, key, repoId: repo.id, createdAtMs: context.baseTimeMs })

    const doc = writeAccessDoc(context.outDir, {
      version: 1,
      port: existing.port,
      keys,
    })

    return {
      counts: { keys: 1, port: doc.port, totalKeys: doc.keys.length },
      notes: [
        `已写入占位密钥 ${key}（端口保持 ${doc.port}，端口为 0 表示不监听宿主机端口）`,
      ],
    }
  },
}

registerTopic(accessConfigTopic)
