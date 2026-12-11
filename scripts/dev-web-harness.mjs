#!/usr/bin/env node
/**
 * 轻量快检档托管入口：先用租约数据目录拉起真实 hypercortex-backend.exe，
 * 解析其 ready 帧后再拉起 Vite 开发服务器，并注入开发期只读桥接所需的地址与凭据。
 * 纯 Node ESM，零第三方依赖；所有路径均由 eucli-inst 注入的环境变量提供。
 */
import crypto from 'node:crypto'
import fs from 'node:fs'
import path from 'node:path'
import readline from 'node:readline'
import { spawn, spawnSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'

const LOG_PREFIX = '[dev-web-harness]'
const READY_TIMEOUT_MS = 30_000
const ROOT_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const VITE_ENTRY = path.join(ROOT_DIR, 'node_modules', 'vite', 'bin', 'vite.js')

function fail(message) {
  throw new Error(message)
}

function readRequiredEnv(name) {
  const value = String(process.env[name] || '').trim()
  if (!value) fail(`缺少环境变量 ${name}`)
  return value
}

function readPort(name) {
  const raw = readRequiredEnv(name)
  const port = Number(raw)
  if (!Number.isInteger(port) || port < 1 || port > 65535) {
    fail(`环境变量 ${name} 不是合法端口：${raw}`)
  }
  return port
}

function log(message) {
  process.stdout.write(`${LOG_PREFIX} ${message}\n`)
}

function logError(message) {
  process.stderr.write(`${LOG_PREFIX} ${message}\n`)
}

function killProcessTree(pid) {
  if (!pid) return
  if (process.platform === 'win32') {
    spawnSync('taskkill', ['/pid', String(pid), '/T', '/F'], { stdio: 'ignore', windowsHide: true })
    return
  }
  try {
    process.kill(pid, 'SIGTERM')
  } catch {
    /* 进程已退出 */
  }
}

function createHarness() {
  const webPort = readPort('HYPERCORTEX_HARNESS_WEB_PORT')
  const dataDir = path.resolve(readRequiredEnv('HYPERCORTEX_HARNESS_DATA_DIR'))
  const tempDir = path.resolve(readRequiredEnv('HYPERCORTEX_HARNESS_TEMP_DIR'))
  const backendExe = path.resolve(readRequiredEnv('HYPERCORTEX_HARNESS_BACKEND_EXE'))

  if (!fs.existsSync(backendExe)) fail(`后台可执行文件不存在：${backendExe}`)
  if (!fs.existsSync(VITE_ENTRY)) fail(`Vite 入口不存在，请先安装依赖：${VITE_ENTRY}`)
  fs.mkdirSync(dataDir, { recursive: true })
  fs.mkdirSync(tempDir, { recursive: true })

  return { webPort, dataDir, tempDir, backendExe }
}

function waitForBackendReady(child) {
  return new Promise((resolve, reject) => {
    const recentLines = []
    const keepRecent = line => {
      recentLines.push(line)
      if (recentLines.length > 40) recentLines.shift()
    }
    const timer = setTimeout(() => {
      reject(new Error(`等待后台 ready 帧超时（${READY_TIMEOUT_MS}ms）\n${recentLines.join('\n')}`))
    }, READY_TIMEOUT_MS)

    child.once('error', error => {
      clearTimeout(timer)
      reject(new Error(`启动后台失败：${error.message}`))
    })
    child.once('exit', (code, signal) => {
      clearTimeout(timer)
      reject(new Error(`后台在就绪前退出（code=${code ?? 'null'} signal=${signal ?? 'null'}）\n${recentLines.join('\n')}`))
    })

    const reader = readline.createInterface({ input: child.stdout })
    reader.on('line', line => {
      keepRecent(line)
      let frame = null
      try {
        frame = JSON.parse(line)
      } catch {
        frame = null
      }
      if (frame && frame.type === 'ready' && typeof frame.ipc?.url === 'string' && frame.ipc.url.startsWith('ws://127.0.0.1:')) {
        clearTimeout(timer)
        resolve(frame.ipc.url)
        return
      }
      process.stdout.write(`${LOG_PREFIX} backend | ${line}\n`)
    })
  })
}

function main() {
  const { webPort, dataDir, tempDir, backendExe } = createHarness()
  const token = crypto.randomBytes(32).toString('hex')
  let backend = null
  let vite = null
  let shuttingDown = false

  const shutdown = (code, reason) => {
    if (shuttingDown) return
    shuttingDown = true
    if (reason) logError(reason)
    killProcessTree(vite?.pid)
    killProcessTree(backend?.pid)
    process.exit(code)
  }

  process.on('SIGINT', () => shutdown(0, '收到 SIGINT，回收 Vite 与后台进程树'))
  process.on('SIGTERM', () => shutdown(0, '收到 SIGTERM，回收 Vite 与后台进程树'))

  backend = spawn(backendExe, [], {
    cwd: ROOT_DIR,
    env: {
      ...process.env,
      FW_APP_SESSION_TOKEN: token,
      FW_APP_DATA_DIR: dataDir,
    },
    stdio: ['ignore', 'pipe', 'pipe'],
    windowsHide: true,
  })
  backend.stderr.on('data', chunk => process.stderr.write(`${LOG_PREFIX} backend | ${chunk}`))

  waitForBackendReady(backend)
    .then(backendUrl => {
      if (shuttingDown) return
      log(`后台就绪：${backendUrl}`)
      vite = spawn(process.execPath, [
        VITE_ENTRY,
        '--host', '127.0.0.1',
        '--port', String(webPort),
        '--strictPort',
      ], {
        cwd: ROOT_DIR,
        env: {
          ...process.env,
          HYPERCORTEX_DEV_BACKEND_URL: backendUrl,
          HYPERCORTEX_DEV_BACKEND_TOKEN: token,
          HYPERCORTEX_DEV_DATA_DIR: dataDir,
        },
        stdio: ['ignore', 'inherit', 'inherit'],
        windowsHide: true,
      })
      vite.once('error', error => shutdown(1, `启动 Vite 失败：${error.message}`))
      vite.once('exit', (code, signal) => {
        if (shuttingDown) return
        shutdown(1, `Vite 意外退出（code=${code ?? 'null'} signal=${signal ?? 'null'}）`)
      })
      log(`Vite 已拉起：http://127.0.0.1:${webPort}/`)
    })
    .catch(error => shutdown(1, error.message))

  backend.once('exit', (code, signal) => {
    if (shuttingDown) return
    shutdown(1, `后台意外退出（code=${code ?? 'null'} signal=${signal ?? 'null'}）`)
  })
}

try {
  main()
} catch (error) {
  logError(`启动失败：${error.message}`)
  process.exit(1)
}
