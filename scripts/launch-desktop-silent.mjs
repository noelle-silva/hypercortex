#!/usr/bin/env node
/**
 * 完整静默实机档托管入口：把已装配的桌面应用包完整复制到租约临时目录，
 * 注入指向租约数据目录的 launch.local.json，再以隐藏窗口方式拉起真实 Tauri 客户端。
 * 纯 Node ESM，零第三方依赖；源应用目录只读，绝不修改。
 */
import fs from 'node:fs'
import path from 'node:path'
import { spawn, spawnSync } from 'node:child_process'

const LOG_PREFIX = '[launch-desktop-silent]'
const APP_EXE_NAME = 'hypercortex-app.exe'
const LAUNCH_CONFIG_FILE = 'launch.local.json'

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

function prepareAppCopy(sourceAppDir, tempDir, instance, dataDir) {
  if (!fs.existsSync(sourceAppDir) || !fs.statSync(sourceAppDir).isDirectory()) {
    fail(`源应用目录不存在：${sourceAppDir}`)
  }
  const sourceExe = path.join(sourceAppDir, APP_EXE_NAME)
  if (!fs.existsSync(sourceExe)) fail(`源应用缺少 ${APP_EXE_NAME}：${sourceAppDir}`)

  fs.mkdirSync(tempDir, { recursive: true })
  const appDir = path.join(tempDir, 'app')
  fs.rmSync(appDir, { recursive: true, force: true })
  fs.cpSync(sourceAppDir, appDir, { recursive: true })

  const exePath = path.join(appDir, APP_EXE_NAME)
  if (!fs.existsSync(exePath)) fail(`复制后缺少 ${APP_EXE_NAME}：${appDir}`)

  // 必须用 JSON.stringify 生成：Windows 反斜杠由序列化器正确转义，避免模板替换破坏 JSON。
  fs.writeFileSync(
    path.join(appDir, LAUNCH_CONFIG_FILE),
    `${JSON.stringify({ instance, dataDir }, null, 2)}\n`,
    'utf8',
  )
  return { appDir, exePath }
}

function main() {
  const sourceAppDir = path.resolve(readRequiredEnv('HYPERCORTEX_SILENT_APP_DIR'))
  const tempDir = path.resolve(readRequiredEnv('HYPERCORTEX_SILENT_TEMP_DIR'))
  const cdpPort = readPort('HYPERCORTEX_SILENT_CDP_PORT')
  const instance = readRequiredEnv('HYPERCORTEX_SILENT_INSTANCE')
  const dataDir = path.resolve(readRequiredEnv('HYPERCORTEX_SILENT_DATA_DIR'))

  const { appDir, exePath } = prepareAppCopy(sourceAppDir, tempDir, instance, dataDir)
  log(`应用副本：${appDir}`)
  log(`租约数据目录：${dataDir}`)

  let child = null
  let shuttingDown = false
  const shutdown = (code, reason) => {
    if (shuttingDown) return
    shuttingDown = true
    if (reason) logError(reason)
    killProcessTree(child?.pid)
    process.exit(code)
  }

  process.on('SIGINT', () => shutdown(0, '收到 SIGINT，回收桌面进程树'))
  process.on('SIGTERM', () => shutdown(0, '收到 SIGTERM，回收桌面进程树'))

  child = spawn(exePath, ['--fw-launched', '--fw-action', 'hide'], {
    cwd: appDir,
    env: {
      ...process.env,
      WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS: `--remote-debugging-port=${cdpPort}`,
    },
    stdio: ['ignore', 'inherit', 'inherit'],
    windowsHide: true,
  })
  child.once('error', error => shutdown(1, `启动桌面客户端失败：${error.message}`))
  child.once('exit', (code, signal) => {
    if (shuttingDown) return
    const detail = `桌面客户端退出（code=${code ?? 'null'} signal=${signal ?? 'null'}）`
    if (code === 0) {
      log(detail)
      process.exit(0)
    }
    shutdown(1, detail)
  })
  log(`桌面客户端已拉起：pid=${child.pid} cdp=${cdpPort}`)
}

try {
  main()
} catch (error) {
  logError(`启动失败：${error.message}`)
  process.exit(1)
}
