import path from 'node:path'
import { fileURLToPath } from 'node:url'

import { describe, expect, it } from 'vitest'

import {
  CONTROLLED_TAURI_ADAPTER_FILES,
  scanSourceContracts,
} from '../../testing/sourceContractScan'

// 基线由 TypeScript AST 对 src/ 非测试源码精确扫描得出，只允许下降，不允许新增。
const USE_EFFECT_BASELINE = 193
const NATIVE_TIMER_BASELINE = 39
const MIN_SOURCE_FILE_COUNT = 200

const REPO_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..', '..')
const scan = scanSourceContracts(REPO_ROOT)

describe('源码治理棘轮', () => {
  it('生产源码文件数保持在 200 个以上', () => {
    expect(scan.sourceFiles.length).toBeGreaterThan(MIN_SOURCE_FILE_COUNT)
  })

  it('useEffect 调用总数不超过当前精确基线', () => {
    expect(scan.useEffectCallCount).toBeLessThanOrEqual(USE_EFFECT_BASELINE)
  })

  it('原生定时器调用总数不超过当前精确基线', () => {
    expect(scan.timerCallCount).toBeLessThanOrEqual(NATIVE_TIMER_BASELINE)
  })

  it('受控适配层之外不存在 @tauri-apps/* 导入', () => {
    const uncontrolledFiles = scan.tauriImportFiles.filter(
      (file) => !CONTROLLED_TAURI_ADAPTER_FILES.includes(file),
    )
    expect(uncontrolledFiles).toEqual([])
  })
})
