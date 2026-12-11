#!/usr/bin/env node
// verify-testdata：hypercortex 测试数据生成器端到端验收原子。
//
// 场景 A：在 eucli-inst 命名租约内用 eucli-testdata 灌入 showcase 预设，
// 再以 --append --topics custom-inject 追加定向标记；通过 eucli-inst up 拉起真实
// dev-web 轻量托管实例（真实编译的 backend-go 侧车），经真实 WebSocket RPC
// 逐项核验仓库列表、笔记索引、收藏夹、引用索引、搜索、附件素材与外部访问配置，
// 最后断言 down 的 protectReport.clean 与租约释放。
//
// 场景 B：用冻结异常样本对真实侧车做反证：future-version 启动必须显式失败，
// corrupt-migrations 必须显式报错且不静默覆盖原损坏字节；随后验证
// eucli-testdata clean 的安全回收与非生成器目录拒绝。
//
// 协议对齐 backend-go/main.go 与 backend-go/dispatch.go：
//   - WebSocket 地址来自开发桥接端点的 url，鉴权令牌是同一份会话令牌；
//   - 请求帧 { id, type: "request", method, params }；
//   - 响应帧 { id, type: "response", ok, result?, error? }。
//
// 全程零源码工作区污染：侧车编译到系统临时目录，所有租约在 finally 中回收。

import { spawn, spawnSync } from 'node:child_process'
import crypto from 'node:crypto'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import process from 'node:process'
import { fileURLToPath, pathToFileURL } from 'node:url'

const SCRIPT_PATH = fileURLToPath(import.meta.url)
const SCRIPT_DIR = path.dirname(SCRIPT_PATH)
// 从 .dev-tools/general-verification-tools/verify-testdata/ 上溯 3 级即仓库根。
const REPO_ROOT = path.resolve(SCRIPT_DIR, '..', '..', '..')
const TESTDATA_CLI = path.join(REPO_ROOT, '.dev-tools', 'eucli-testdata', 'cli.mjs')

const IS_WINDOWS = process.platform === 'win32'
const PNG_SIGNATURE = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])

const E2E_NOTE_TITLE = 'E2E 追加笔记'
const E2E_FOLDER_TITLE = 'E2E 追加收藏夹'
const E2E_REPO_TITLE = 'E2E 标记仓库'
const SHOWCASE_NOTE_KEYWORD = 'HyperCortex'
export const PLACEHOLDER_ACCESS_KEY_PREFIX = 'td-hypercortex-placeholder-key'

const BACKEND_BUILD_TIMEOUT_MS = 180000
const INST_UP_TIMEOUT_MS = 180000
const INST_DOWN_TIMEOUT_MS = 60000
const INST_COMMAND_TIMEOUT_MS = 60000
const SIDECAR_EXIT_TIMEOUT_MS = 30000
const DEV_ENDPOINT_TIMEOUT_MS = 15000
const DEV_ENDPOINT_REQUEST_TIMEOUT_MS = 5000
const RPC_CONNECT_TIMEOUT_MS = 10000
const RPC_REQUEST_TIMEOUT_MS = 10000
const POLL_INTERVAL_MS = 250

// ---------------------------------------------------------------------------
// 通用工具
// ---------------------------------------------------------------------------

function log(message) {
  process.stdout.write(`[verify-testdata] ${message}\n`)
}

function warn(message) {
  process.stderr.write(`[verify-testdata] ${message}\n`)
}

function errorText(error) {
  return String(error?.message || error || '未知错误')
}

function compactOutput(text, limit = 3000) {
  const value = String(text || '').trim()
  return value.length > limit ? `${value.slice(0, limit)}…（已截断）` : value
}

function assert(condition, message) {
  if (!condition) throw new Error(message)
}

function delay(milliseconds) {
  return new Promise((resolve) => setTimeout(resolve, milliseconds))
}

function isPlainObject(value) {
  return value !== null && typeof value === 'object' && !Array.isArray(value)
}

async function pollUntil(description, probe, timeoutMs) {
  const deadline = Date.now() + timeoutMs
  let lastObservation = null
  while (Date.now() <= deadline) {
    try {
      const value = await probe()
      if (value !== undefined) return value
      lastObservation = value
    } catch (error) {
      lastObservation = { error: errorText(error) }
    }
    await delay(POLL_INTERVAL_MS)
  }
  throw new Error(
    `等待「${description}」超时（${timeoutMs}ms）；最后一次观测：${compactOutput(JSON.stringify(lastObservation))}`,
  )
}

function normalizedPathForCompare(value) {
  const resolved = path.resolve(String(value || ''))
  try {
    return fs.realpathSync.native(resolved)
  } catch {
    return resolved
  }
}

function samePath(left, right) {
  const leftPath = normalizedPathForCompare(left)
  const rightPath = normalizedPathForCompare(right)
  return IS_WINDOWS ? leftPath.toLowerCase() === rightPath.toLowerCase() : leftPath === rightPath
}

function runProcess(command, args, options = {}) {
  const result = spawnSync(command, args, {
    cwd: options.cwd ?? REPO_ROOT,
    encoding: 'utf8',
    windowsHide: true,
    timeout: options.timeoutMs ?? INST_COMMAND_TIMEOUT_MS,
    maxBuffer: 32 * 1024 * 1024,
    env: options.env ?? process.env,
  })
  if (result.error) throw new Error(`无法执行 ${command}：${errorText(result.error)}`)
  return result
}

export function parseJsonOutput(stdout, label = '命令输出') {
  const text = String(stdout ?? '').trim()
  assert(text !== '', `${label}为空，无法解析 JSON`)
  try {
    return JSON.parse(text)
  } catch (error) {
    throw new Error(`${label}不是合法 JSON：${errorText(error)}\n原文：${compactOutput(text)}`)
  }
}

function parseOptionalJson(stdout) {
  const text = String(stdout ?? '').trim()
  if (text === '') return null
  try {
    return JSON.parse(text)
  } catch {
    return null
  }
}

function runTestdata(args, label) {
  const result = runProcess(process.execPath, [TESTDATA_CLI, ...args], { timeoutMs: 120000 })
  if (result.status !== 0) {
    throw new Error(
      `${label}失败（退出码 ${result.status ?? 'null'}）：${compactOutput(result.stderr || result.stdout)}`,
    )
  }
  return parseJsonOutput(result.stdout, label)
}

function runInst(args, label, options = {}) {
  const result = runProcess('eucli-inst', args, { timeoutMs: options.timeoutMs ?? INST_COMMAND_TIMEOUT_MS })
  const payload = parseOptionalJson(result.stdout)
  if (result.status !== 0 && !options.allowFailure) {
    const detail = isPlainObject(payload?.error)
      ? `${payload.error.code || 'UNKNOWN'} ${payload.error.message || ''}`.trim()
      : compactOutput(result.stderr || result.stdout)
    throw new Error(`${label}失败（退出码 ${result.status ?? 'null'}）：${detail}`)
  }
  return {
    status: result.status,
    payload,
    stdout: String(result.stdout || ''),
    stderr: String(result.stderr || ''),
  }
}

function expectInstSuccess(args, label, options = {}) {
  const run = runInst(args, label, options)
  assert(run.payload?.ok === true, `${label}未返回 ok: true：${compactOutput(run.stdout || run.stderr)}`)
  return run.payload.data
}

// ---------------------------------------------------------------------------
// 可独立测试的断言与解析
// ---------------------------------------------------------------------------

export function assertReposPayload(result, expectedTitle) {
  assert(Array.isArray(result), 'hypercortex.repos.list 结果不是数组')
  assert(result.length >= 1, 'hypercortex.repos.list 至少应有一个仓库')
  const repo = result[0]
  assert(isPlainObject(repo), 'hypercortex.repos.list 条目不是对象')
  assert(/^[0-9a-f]{32}$/u.test(String(repo.id || '')), `仓库标识不是 32 位十六进制：${String(repo.id)}`)
  assert(typeof repo.title === 'string' && repo.title.trim() !== '', '仓库缺少非空名称')
  assert(Number.isSafeInteger(repo.createdAtMs) && repo.createdAtMs > 0, '仓库缺少有效创建时间')
  assert(
    repo.title === expectedTitle,
    `仓库名称应为 ${expectedTitle}，实际 ${String(repo.title)}`,
  )
  return { repoId: repo.id, title: repo.title, repoCount: result.length }
}

export function assertNoteIndexPayload(result, expectedTitles) {
  assert(isPlainObject(result), 'hypercortex.notes.loadIndex 结果不是对象')
  assert(Number.isSafeInteger(result.version) && result.version > 0, '笔记索引 version 非法')
  assert(isPlainObject(result.notes), '笔记索引 notes 不是对象')
  const notes = Object.values(result.notes)
  assert(notes.length >= expectedTitles.length, `笔记数量不足：${notes.length} < ${expectedTitles.length}`)
  for (const expected of expectedTitles) {
    const matched = notes.some((note) => String(note.title || '').includes(expected))
    assert(matched, `笔记索引中缺少标题包含「${expected}」的笔记`)
  }
  for (const note of notes) {
    assert(typeof note.id === 'string' && note.id !== '', '笔记条目缺少 id')
    assert(typeof note.dir === 'string' && note.dir.startsWith('Notes/'), `笔记目录不合法：${String(note.dir)}`)
    assert(Array.isArray(note.tags), `笔记标签必须是数组：${note.id}`)
  }
  return { version: result.version, noteCount: notes.length }
}

export function assertFavoritesPayload(result, expectedFolderTitle) {
  assert(isPlainObject(result), 'hypercortex.favorites.tryLoad 结果不是对象')
  assert(result.version === 1, `收藏夹文档 version 应为 1，实际 ${String(result.version)}`)
  assert(result.rootFolderId === 'root', '收藏夹根标识应为 root')
  assert(isPlainObject(result.folders), '收藏夹 folders 不是对象')
  assert(isPlainObject(result.refsByFolderId), '收藏夹 refsByFolderId 不是对象')
  const folders = Object.values(result.folders)
  const injected = folders.find((folder) => String(folder.title || '').includes(expectedFolderTitle))
  assert(injected, `收藏夹中缺少标题包含「${expectedFolderTitle}」的条目`)
  const folderRefCount = Object.values(result.refsByFolderId).reduce(
    (total, refs) => total + (Array.isArray(refs) ? refs.length : 0),
    0,
  )
  assert(folderRefCount >= 1, '收藏夹引用数量不能为 0')
  return { folderCount: folders.length, folderRefCount, injectedFolderId: injected.id }
}

export function assertRefsPayload(result, minimumRefs) {
  assert(isPlainObject(result), 'hypercortex.refs.loadIndex 结果不是对象')
  let refCount = 0
  for (const faces of Object.values(result)) {
    assert(isPlainObject(faces), '引用索引面映射不是对象')
    for (const refs of Object.values(faces)) {
      assert(Array.isArray(refs), '引用索引条目必须是数组')
      refCount += refs.length
      for (const ref of refs) {
        assert(typeof ref.noteId === 'string' && ref.noteId !== '', '引用缺少 noteId')
      }
    }
  }
  assert(refCount >= minimumRefs, `引用数量不足：${refCount} < ${minimumRefs}`)
  return { refCount }
}

export function assertSearchPayload(result, minimumHits) {
  assert(isPlainObject(result), 'hypercortex.search.query 结果不是对象')
  assert(Number.isSafeInteger(result.total), '搜索 total 必须是整数')
  assert(Array.isArray(result.items), '搜索 items 必须是数组')
  assert(result.total >= minimumHits, `搜索命中不足：${result.total} < ${minimumHits}`)
  return { total: result.total }
}

export function isPngBuffer(buffer) {
  return Buffer.isBuffer(buffer)
    && buffer.length > PNG_SIGNATURE.length
    && buffer.subarray(0, PNG_SIGNATURE.length).equals(PNG_SIGNATURE)
}

export function assertAssetListPayload(result) {
  assert(Array.isArray(result), 'hypercortex.assets.list 结果不是数组')
  const png = result.find((item) => item?.ext === 'png' && item?.kind === 'image')
  assert(png, '附件清单中缺少 PNG 图片')
  assert(typeof png.assetId === 'string' && png.assetId !== '', '附件缺少 assetId')
  assert(/^Assets\/images\/2026-01\/[A-Za-z0-9_-]+\.png$/u.test(String(png.relPath || '')), `附件路径不合法：${String(png.relPath)}`)
  assert(Number.isSafeInteger(png.size) && png.size > 0, '附件大小必须为正整数')
  return { assetId: png.assetId, ext: png.ext, relPath: png.relPath, size: png.size }
}

export function assertAssetDataUrlPayload(dataUrl) {
  assert(typeof dataUrl === 'string', '附件 data URL 不是字符串')
  const prefix = 'data:image/png;base64,'
  assert(dataUrl.startsWith(prefix), `附件 data URL 前缀不合法：${compactOutput(dataUrl, 80)}`)
  const buffer = Buffer.from(dataUrl.slice(prefix.length), 'base64')
  assert(isPngBuffer(buffer), '附件 data URL 解码后不是合法 PNG')
  return buffer
}

export function assertAccessPayload(result) {
  assert(isPlainObject(result), 'hypercortex.access.load 结果不是对象')
  assert(result.version === 1, `外部访问配置 version 应为 1，实际 ${String(result.version)}`)
  assert(result.port === 0, `外部访问配置 port 应为 0（不监听宿主机固定端口），实际 ${String(result.port)}`)
  assert(Array.isArray(result.keys), '外部访问配置 keys 必须是数组')
  const placeholder = result.keys.find((item) => String(item?.key || '').startsWith(PLACEHOLDER_ACCESS_KEY_PREFIX))
  assert(placeholder, `外部访问配置缺少占位密钥 ${PLACEHOLDER_ACCESS_KEY_PREFIX}-*`)
  assert(/^[0-9a-f]{32}$/u.test(String(placeholder.repoId || '')), '占位密钥 repoId 不合法')
  return { port: result.port, keyCount: result.keys.length, keyName: placeholder.name }
}

export function assertTrashPayload(result, expectedTitle) {
  assert(Array.isArray(result), 'hypercortex.trash.list 结果不是数组')
  const note = result.find((item) => item?.kind === 'note')
  assert(note, '回收站中缺少笔记条目')
  assert(String(note.title || '').includes(expectedTitle), `回收站笔记标题应包含「${expectedTitle}」`)
  assert(Number.isSafeInteger(note.deletedAtMs) && note.deletedAtMs > 0, '回收站条目缺少删除时间')
  assert(typeof note.originalDir === 'string' && note.originalDir.startsWith('Notes/'), '回收站条目原始目录不合法')
  return { trashCount: result.length, title: note.title }
}

// future-version 必须启动期显式失败，且 stderr 报出版本过高与具体版本号。
export function assertFutureVersionRejected(status, stderr) {
  assert(status !== 0 && status !== null, `future-version 侧车应显式失败，实际退出码 ${status ?? 'null'}`)
  const text = String(stderr || '')
  assert(
    text.includes('数据目录版本') || text.includes('数据版本'),
    `future-version stderr 未报告数据版本拦截：${compactOutput(text)}`,
  )
  assert(text.includes('999'), `future-version stderr 未包含高版本号 999：${compactOutput(text)}`)
  assert(
    text.includes('高于当前程序支持版本'),
    `future-version stderr 未报告高版本拦截文案：${compactOutput(text)}`,
  )
  return { status, errorLine: compactOutput(text, 300) }
}

// corrupt-migrations 必须显式报错；原损坏字节在启动前后必须逐字节一致。
export function assertCorruptMigrationsRejected(status, stderr, beforeBytes, afterBytes) {
  assert(status !== 0 && status !== null, `corrupt-migrations 侧车应显式失败，实际退出码 ${status ?? 'null'}`)
  const text = String(stderr || '')
  assert(
    text.includes('读取数据升级账本失败') || text.includes('数据升级失败'),
    `corrupt-migrations stderr 未报告账本解析失败：${compactOutput(text)}`,
  )
  assert(Buffer.isBuffer(beforeBytes) && Buffer.isBuffer(afterBytes), '必须提供启动前后的账本字节')
  assert(beforeBytes.equals(afterBytes), 'corrupt-migrations 的损坏账本字节被侧车静默覆盖')
  return { status, errorLine: compactOutput(text, 300) }
}

export function assertLeaseAbsent(leases, leaseId, leaseName) {
  assert(Array.isArray(leases), 'eucli-inst ls 结果不是数组')
  const stillActive = leases.some(
    (lease) => String(lease?.leaseId || '') === leaseId || String(lease?.name || '') === leaseName,
  )
  assert(!stillActive, `本次租约仍残留在活跃列表中：${leaseName}（${leaseId}）`)
  return { activeLeases: leases.length }
}

// ---------------------------------------------------------------------------
// 侧车真实 WebSocket 帧客户端
// ---------------------------------------------------------------------------

class SidecarRpcClient {
  constructor(ws, timeoutMs) {
    this.ws = ws
    this.timeoutMs = timeoutMs
    this.pending = new Map()
    this.nextId = 1
    this.closed = false
    ws.addEventListener('message', (event) => this.handleMessage(event))
    ws.addEventListener('close', () => this.handleClose())
  }

  static connect(url, token, timeoutMs = RPC_CONNECT_TIMEOUT_MS) {
    return new Promise((resolve, reject) => {
      const target = `${url}?token=${encodeURIComponent(token)}`
      const ws = new WebSocket(target)
      let settled = false
      let timer = null

      const onOpen = () => settle(null)
      const onError = () => settle(new Error(`无法连接侧车 WebSocket：${url}`))
      const settle = (error) => {
        if (settled) return
        settled = true
        clearTimeout(timer)
        ws.removeEventListener('open', onOpen)
        ws.removeEventListener('error', onError)
        if (error) {
          try {
            ws.close()
          } catch {
            // 连接尚未建立时 close 可能失败，这里无需处理。
          }
          reject(error)
          return
        }
        resolve(new SidecarRpcClient(ws, RPC_REQUEST_TIMEOUT_MS))
      }

      timer = setTimeout(() => settle(new Error(`连接侧车 WebSocket 超时（${timeoutMs}ms）：${url}`)), timeoutMs)
      ws.addEventListener('open', onOpen)
      ws.addEventListener('error', onError)
    })
  }

  handleMessage(event) {
    const raw = typeof event.data === 'string' ? event.data : Buffer.from(event.data).toString('utf8')
    let frame = null
    try {
      frame = JSON.parse(raw)
    } catch {
      return
    }
    if (!isPlainObject(frame) || frame.type !== 'response' || typeof frame.id !== 'string') return
    const entry = this.pending.get(frame.id)
    if (!entry) return
    this.pending.delete(frame.id)
    clearTimeout(entry.timer)
    entry.resolve(frame)
  }

  handleClose() {
    this.closed = true
    const error = new Error('侧车 WebSocket 已关闭')
    for (const entry of this.pending.values()) {
      clearTimeout(entry.timer)
      entry.reject(error)
    }
    this.pending.clear()
  }

  request(method, params = {}) {
    if (this.closed) return Promise.reject(new Error('侧车 WebSocket 已关闭'))
    const id = `verify-${this.nextId}`
    this.nextId += 1
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        if (!this.pending.delete(id)) return
        reject(new Error(`RPC 超时（${this.timeoutMs}ms）：${method}`))
      }, this.timeoutMs)
      this.pending.set(id, { resolve, reject, timer })
      try {
        this.ws.send(JSON.stringify({ id, type: 'request', method, params }))
      } catch (error) {
        clearTimeout(timer)
        this.pending.delete(id)
        reject(new Error(`发送 RPC 失败：${errorText(error)}`))
      }
    })
  }

  close() {
    if (this.closed) return
    this.closed = true
    try {
      this.ws.close()
    } catch {
      // 已关闭的连接再次 close 可能失败，这里无需处理。
    }
    this.handleClose()
  }
}

async function requestOk(rpc, method, params, label) {
  const frame = await rpc.request(method, params)
  if (frame.ok !== true) {
    const code = frame.error?.code || 'UNKNOWN'
    const message = frame.error?.message || '(无错误信息)'
    throw new Error(`${label} 返回错误：${code} ${message}`)
  }
  return frame.result
}

// ---------------------------------------------------------------------------
// 记录与报告
// ---------------------------------------------------------------------------

const checks = []

function recordCheck(name, detail) {
  checks.push({ name, detail })
  log(`PASS ${name}：${JSON.stringify(detail)}`)
}

// ---------------------------------------------------------------------------
// 场景 A：命名租约 + dev-web 托管 + 真实侧车 RPC
// ---------------------------------------------------------------------------

function acquireLease(leaseName, backendExe) {
  const data = expectInstSuccess(
    [
      'lease',
      'acquire',
      '--repo',
      REPO_ROOT,
      '--name',
      leaseName,
      '--var',
      `backend_exe=${backendExe}`,
      '--json',
    ],
    '租约申请',
  )
  assert(typeof data?.leaseId === 'string' && data.leaseId !== '', '租约申请结果缺少 leaseId')
  assert(typeof data?.dirs?.data === 'string' && data.dirs.data !== '', '租约申请结果缺少 dirs.data')
  assert(Number.isInteger(data?.ports?.web), '租约申请结果缺少 ports.web')
  return data
}

function releaseLease(leaseName) {
  const data = expectInstSuccess(['lease', 'release', leaseName, '--json'], '租约释放')
  assert(typeof data?.leaseId === 'string', '租约释放结果缺少 leaseId')
  return data
}

function startInstance(leaseName, backendExe) {
  const data = expectInstSuccess(
    ['up', '--repo', REPO_ROOT, '--name', leaseName, '--var', `backend_exe=${backendExe}`, '--json'],
    '实例启动',
    { timeoutMs: INST_UP_TIMEOUT_MS },
  )
  assert(data?.state === 'running', `实例启动后 state 应为 running，实际 ${String(data?.state)}`)
  assert(Number.isInteger(data?.ports?.web), '实例启动结果缺少 ports.web')
  const processes = Array.isArray(data.processes) ? data.processes : []
  const devWeb = processes.find((item) => item?.name === 'dev-web')
  assert(devWeb !== undefined, '实例启动结果缺少 dev-web 进程记录')
  assert(devWeb.ready === true, 'dev-web 进程未就绪')
  assert(devWeb.running === true, 'dev-web 进程未运行')
  return data
}

function stopInstance(leaseName) {
  const run = runInst(['down', leaseName, '--json'], '实例停止', {
    allowFailure: true,
    timeoutMs: INST_DOWN_TIMEOUT_MS,
  })
  const data = run.payload?.data
  const report = data?.protectReport
  assert(
    run.status === 0,
    `实例停止失败（退出码 ${run.status ?? 'null'}）：${compactOutput(run.stderr || run.stdout)}`,
  )
  assert(run.payload?.ok === true, `实例停止未返回 ok: true：${compactOutput(run.stdout || run.stderr)}`)
  assert(isPlainObject(report), '实例停止结果缺少 protectReport')
  assert(report.clean === true, `实例停止后 protectReport.clean 不为 true：${compactOutput(JSON.stringify(report))}`)
  return {
    clean: report.clean,
    gitChanged: report.git?.changed === true,
    directoryCount: Array.isArray(report.directories) ? report.directories.length : 0,
  }
}

function assertLeaseListedAbsent(leaseName, leaseId) {
  const data = expectInstSuccess(['ls', '--json'], '租约列表查询')
  return assertLeaseAbsent(data, leaseId, leaseName)
}

function generateManagedFixtures(dataDir) {
  const preset = runTestdata(
    ['generate', '--out', dataDir, '--preset', 'showcase', '--json'],
    'showcase 批次生成',
  )
  assert(preset.ok === true, 'showcase 批次未返回 ok: true')
  assert(Array.isArray(preset.topics), 'showcase 批次缺少 topics')
  assert(
    preset.topics.includes('knowledge-showcase') && preset.topics.includes('access-config'),
    'showcase 未展开知识库展示与访问配置主题',
  )

  const append = runTestdata(
    [
      'generate',
      '--out',
      dataDir,
      '--append',
      '--topics',
      'custom-inject',
      '--custom-json',
      JSON.stringify({
        noteTitle: E2E_NOTE_TITLE,
        folderTitle: E2E_FOLDER_TITLE,
        repoTitle: E2E_REPO_TITLE,
      }),
      '--json',
    ],
    'custom-inject 追加批次生成',
  )
  assert(append.ok === true, 'custom-inject 追加批次未返回 ok: true')
  assert(append.reused === true, 'custom-inject 追加批次未复用已有基底')
  return { presetTopics: preset.topics, appendTopics: append.topics }
}

async function waitForDevEndpoint(port, expectedDataDir) {
  const endpointUrl = `http://127.0.0.1:${port}/__hypercortex_dev_endpoint`
  return pollUntil(
    'dev-web 开发桥接端点',
    async () => {
      let response
      try {
        response = await fetch(endpointUrl, {
          cache: 'no-store',
          signal: AbortSignal.timeout(DEV_ENDPOINT_REQUEST_TIMEOUT_MS),
        })
      } catch {
        return undefined
      }
      if (response.status !== 200) {
        throw new Error(`开发桥接端点状态码应为 200，实际 ${response.status}`)
      }
      const cacheControl = String(response.headers.get('cache-control') || '')
      assert(
        cacheControl.toLowerCase().includes('no-store'),
        `开发桥接端点 Cache-Control 缺少 no-store：${cacheControl || '(空)'}`,
      )
      const payload = await response.json()
      const url = String(payload?.url || '').trim()
      const token = String(payload?.token || '').trim()
      const dataDir = String(payload?.dataDir || '').trim()
      assert(url.startsWith('ws://127.0.0.1:'), `开发桥接端点 url 不是本机 WebSocket 地址：${url || '(空)'}`)
      assert(token !== '', '开发桥接端点 token 为空')
      assert(dataDir !== '', '开发桥接端点 dataDir 为空')
      assert(samePath(dataDir, expectedDataDir), `开发桥接端点 dataDir 与租约目录不一致：${dataDir} ≠ ${expectedDataDir}`)
      return { url, token, dataDir, endpointUrl, cacheControl }
    },
    DEV_ENDPOINT_TIMEOUT_MS,
  )
}

async function verifySidecarRpc(endpoint, dataDir) {
  const rpc = await SidecarRpcClient.connect(endpoint.url, endpoint.token)
  try {
    const repos = await requestOk(rpc, 'hypercortex.repos.list', {}, 'hypercortex.repos.list')
    const repo = assertReposPayload(repos, E2E_REPO_TITLE)
    recordCheck('repos.list', repo)

    const activated = await requestOk(
      rpc,
      'hypercortex.repos.activate',
      { repoId: repo.repoId },
      'hypercortex.repos.activate',
    )
    assert(activated?.id === repo.repoId, '激活返回的仓库标识与列表不一致')
    assert(activated?.title === E2E_REPO_TITLE, '激活返回的仓库名称与注入标记不一致')
    recordCheck('repos.activate', { repoId: activated.id, title: activated.title })

    const index = await requestOk(
      rpc,
      'hypercortex.notes.loadIndex',
      { scope: repo.repoId },
      'hypercortex.notes.loadIndex',
    )
    const noteIndex = assertNoteIndexPayload(index, [SHOWCASE_NOTE_KEYWORD, E2E_NOTE_TITLE])
    recordCheck('notes.loadIndex', noteIndex)

    const favorites = await requestOk(
      rpc,
      'hypercortex.favorites.tryLoad',
      { scope: repo.repoId },
      'hypercortex.favorites.tryLoad',
    )
    recordCheck('favorites.tryLoad', assertFavoritesPayload(favorites, E2E_FOLDER_TITLE))

    const refs = await requestOk(
      rpc,
      'hypercortex.refs.loadIndex',
      { scope: repo.repoId },
      'hypercortex.refs.loadIndex',
    )
    recordCheck('refs.loadIndex', assertRefsPayload(refs, 6))

    const search = await requestOk(
      rpc,
      'hypercortex.search.query',
      { scope: repo.repoId, query: SHOWCASE_NOTE_KEYWORD },
      'hypercortex.search.query',
    )
    recordCheck('search.query', assertSearchPayload(search, 1))

    const assets = await requestOk(
      rpc,
      'hypercortex.assets.list',
      { scope: repo.repoId },
      'hypercortex.assets.list',
    )
    const asset = assertAssetListPayload(assets)
    const assetFile = path.join(dataDir, 'repos', repo.repoId, asset.relPath)
    assert(fs.existsSync(assetFile), `生成目录中缺少附件文件：${assetFile}`)
    assert(isPngBuffer(fs.readFileSync(assetFile)), '生成目录中的附件不是合法 PNG')
    recordCheck('assets.list', asset)

    const dataUrl = await requestOk(
      rpc,
      'hypercortex.assets.readDataUrl',
      { scope: repo.repoId, assetId: asset.assetId, ext: asset.ext },
      'hypercortex.assets.readDataUrl',
    )
    const decoded = assertAssetDataUrlPayload(dataUrl)
    assert(decoded.equals(fs.readFileSync(assetFile)), '附件 data URL 与生成目录文件字节不一致')
    recordCheck('assets.readDataUrl', { bytes: decoded.length })

    const access = await requestOk(rpc, 'hypercortex.access.load', {}, 'hypercortex.access.load')
    recordCheck('access.load', assertAccessPayload(access))

    const trash = await requestOk(
      rpc,
      'hypercortex.trash.list',
      { scope: repo.repoId },
      'hypercortex.trash.list',
    )
    recordCheck('trash.list', assertTrashPayload(trash, '待恢复样例'))
  } finally {
    rpc.close()
  }
}

async function runManagedScenario(backendExe) {
  const leaseName = `verify-testdata-${process.pid}-${Date.now().toString(36)}`
  let lease = null
  let running = false
  try {
    lease = acquireLease(leaseName, backendExe)
    recordCheck('lease-acquire', { leaseId: lease.leaseId, leaseName })

    const fixtures = generateManagedFixtures(lease.dirs.data)
    recordCheck('generate-fixtures', fixtures)

    const up = startInstance(leaseName, backendExe)
    running = true
    assert(up.leaseId === lease.leaseId, `up 复用的租约与申请不一致：${up.leaseId} ≠ ${lease.leaseId}`)
    recordCheck('instance-up', { leaseId: up.leaseId, webPort: up.ports.web })

    const endpoint = await waitForDevEndpoint(up.ports.web, lease.dirs.data)
    recordCheck('dev-endpoint', {
      url: endpoint.url,
      dataDir: endpoint.dataDir,
      cacheControl: endpoint.cacheControl,
    })

    await verifySidecarRpc(endpoint, lease.dirs.data)

    const protect = stopInstance(leaseName)
    running = false
    recordCheck('protect-clean', protect)

    const released = releaseLease(leaseName)
    assert(released.leaseId === lease.leaseId, '租约释放返回的 leaseId 与申请不一致')
    lease = null
    recordCheck('lease-release', { leaseId: released.leaseId })

    recordCheck('lease-list', assertLeaseListedAbsent(leaseName, released.leaseId))
  } finally {
    if (lease) {
      if (running) {
        try {
          stopInstance(leaseName)
        } catch (error) {
          warn(`清理时停止实例失败：${errorText(error)}`)
        }
      }
      try {
        releaseLease(leaseName)
      } catch (error) {
        warn(`清理时释放租约失败：${errorText(error)}`)
      }
    }
  }
}

// ---------------------------------------------------------------------------
// 场景 B：冻结异常样本反证与 clean 安全回收
// ---------------------------------------------------------------------------

function sidecarEnvironment(dataDir, token) {
  return {
    ...process.env,
    FW_APP_SESSION_TOKEN: token,
    FW_APP_DATA_DIR: dataDir,
  }
}

function runSidecarExpectFailure(backendExe, dataDir) {
  const token = crypto.randomBytes(32).toString('hex')
  const result = spawnSync(backendExe, [], {
    cwd: REPO_ROOT,
    env: sidecarEnvironment(dataDir, token),
    encoding: 'utf8',
    windowsHide: true,
    timeout: SIDECAR_EXIT_TIMEOUT_MS,
  })
  if (result.error) throw new Error(`侧车无法执行：${errorText(result.error)}`)
  return { status: result.status, stderr: String(result.stderr || '') }
}

function runLegacyScenario(backendExe, tempRoot) {
  const outDir = path.join(tempRoot, 'legacy')
  const generated = runTestdata(
    ['generate', '--out', outDir, '--topics', 'corrupt-and-legacy', '--json'],
    'corrupt-and-legacy 生成',
  )
  assert(generated.ok === true, 'corrupt-and-legacy 生成未返回 ok: true')
  for (const variant of ['future-version', 'corrupt-migrations', 'corrupt-repos']) {
    assert(fs.existsSync(path.join(outDir, variant)), `缺少冻结变体目录：${variant}`)
  }
  recordCheck('legacy-generate', {
    topics: generated.topics,
    variants: generated.counts?.['corrupt-and-legacy']?.variants,
  })

  const future = runSidecarExpectFailure(backendExe, path.join(outDir, 'future-version'))
  recordCheck('future-version-rejected', assertFutureVersionRejected(future.status, future.stderr))

  const corruptDataDir = path.join(outDir, 'corrupt-migrations')
  const corruptLedgerPath = path.join(corruptDataDir, '_migrations.json')
  const beforeBytes = fs.readFileSync(corruptLedgerPath)
  const corrupt = runSidecarExpectFailure(backendExe, corruptDataDir)
  const afterBytes = fs.readFileSync(corruptLedgerPath)
  recordCheck(
    'corrupt-migrations-rejected',
    assertCorruptMigrationsRejected(corrupt.status, corrupt.stderr, beforeBytes, afterBytes),
  )

  const cleaned = runTestdata(['clean', '--out', outDir, '--json'], '测试数据清理')
  assert(cleaned.ok === true, 'eucli-testdata clean 未返回 ok: true')
  assert(cleaned.removed === true, 'eucli-testdata clean 未返回 removed: true')
  assert(!fs.existsSync(outDir), `eucli-testdata clean 后目录仍然存在：${outDir}`)
  recordCheck('clean-removed', { outDir, removed: cleaned.removed })

  const plainDir = path.join(tempRoot, 'plain-dir')
  fs.mkdirSync(plainDir, { recursive: true })
  fs.writeFileSync(path.join(plainDir, 'keep.txt'), 'keep')
  const rejected = runProcess(process.execPath, [TESTDATA_CLI, 'clean', '--out', plainDir], {
    timeoutMs: 60000,
  })
  assert(rejected.status === 1, `非生成器目录 clean 应失败，实际退出码 ${rejected.status ?? 'null'}`)
  assert(
    String(rejected.stderr || '').includes('缺少本工具清单'),
    `非生成器目录 clean 未报告拒绝原因：${compactOutput(rejected.stderr)}`,
  )
  assert(fs.readFileSync(path.join(plainDir, 'keep.txt'), 'utf8') === 'keep', '非生成器目录中的普通文件被改写')
  recordCheck('clean-rejects-plain-dir', { outDir: plainDir })
}

// ---------------------------------------------------------------------------
// 源码零污染与入口
// ---------------------------------------------------------------------------

function readGitStatus() {
  const result = runProcess('git', ['status', '--porcelain=v1', '--untracked-files=all'], { timeoutMs: 30000 })
  if (result.status !== 0) {
    throw new Error(`git status 失败（退出码 ${result.status ?? 'null'}）：${compactOutput(result.stderr)}`)
  }
  return String(result.stdout || '')
}

async function main() {
  const startedAt = Date.now()
  let tempRoot = ''
  const beforeStatus = readGitStatus()

  try {
    tempRoot = fs.mkdtempSync(path.join(os.tmpdir(), 'hypercortex-verify-testdata-'))
    log(`临时目录：${tempRoot}`)

    const exeName = IS_WINDOWS ? 'hypercortex-backend.exe' : 'hypercortex-backend'
    const backendExe = path.join(tempRoot, exeName)
    log('现场编译最新 backend-go 侧车到临时目录…')
    const build = spawnSync('go', ['-C', 'backend-go', 'build', '-trimpath', '-o', backendExe, '.'], {
      cwd: REPO_ROOT,
      stdio: 'inherit',
      windowsHide: true,
      timeout: BACKEND_BUILD_TIMEOUT_MS,
      env: process.env,
    })
    if (build.error) throw new Error(`无法执行 go 编译：${errorText(build.error)}`)
    if (build.status !== 0) throw new Error(`go build 失败（退出码 ${build.status ?? 'null'}）`)
    assert(fs.existsSync(backendExe) && fs.statSync(backendExe).size > 0, `go build 未产出有效侧车：${backendExe}`)
    recordCheck('backend-build', { backendExe })

    await runManagedScenario(backendExe)
    runLegacyScenario(backendExe, tempRoot)

    const afterStatus = readGitStatus()
    assert(
      afterStatus === beforeStatus,
      `源码工作区 git status 前后不一致：\n变更前：\n${compactOutput(beforeStatus)}\n变更后：\n${compactOutput(afterStatus)}`,
    )
    recordCheck('git-status-unchanged', { entries: beforeStatus === '' ? 0 : beforeStatus.split('\n').length })

    log(`PASS：verify-testdata 全部 ${checks.length} 项检查通过（总耗时 ${Date.now() - startedAt}ms）`)
    return 0
  } catch (error) {
    warn(`失败：${errorText(error)}`)
    return 1
  } finally {
    if (tempRoot) {
      fs.rmSync(tempRoot, { recursive: true, force: true })
      log(`已清理临时目录：${tempRoot}`)
    }
  }
}

const invokedUrl = process.argv[1] ? pathToFileURL(path.resolve(process.argv[1])).href : ''
const isMain = IS_WINDOWS
  ? invokedUrl.toLowerCase() === import.meta.url.toLowerCase()
  : invokedUrl === import.meta.url

if (isMain) {
  main().then((code) => {
    process.exitCode = code
  })
}
