#!/usr/bin/env node
/**
 * 轻量快检档界面自动化验收原子。
 *
 * 外层：编译或使用指定的后台可执行文件，交给 eucli-inst 托管拉起真实后台与 Vite，
 * 运行内层无头浏览器流程，并在结束后核验零污染、租约回收与证据文件。
 * 内层（--inner）：在租约证据目录中以 playwright-cli 驱动真实页面完成仓库创建与持久化回环。
 *
 * 纯 Node ESM，零第三方依赖。
 */
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { spawn, spawnSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'

const SCRIPT_DIR = path.dirname(fileURLToPath(import.meta.url))
const REPO_ROOT = path.resolve(SCRIPT_DIR, '..', '..', '..')
const SCRIPT_PATH = fileURLToPath(import.meta.url)
const MANIFEST = 'launch/eucli-inst.toml'
const REPORT_FILE = 'verify-ui-light.report.json'
const SCREENSHOT_FILE = 'ui-light-verified.png'
const SCREENSHOT_MIN_BYTES = 1024
const EXPECTED_REPO_TITLE = '烟测仓库-01'
const SESSION_PREFIX = 'hc-ui-light'
const PLAYWRIGHT_CLI_ENTRY = path.join('node_modules', '@playwright', 'cli', 'playwright-cli.js')

const USAGE = `用法：node run.mjs [选项]

选项：
  --backend-exe <path>  使用指定的 hypercortex-backend.exe，缺省现场 go build 到临时目录
  --inner               内层模式：由 eucli-inst 托管调用，驱动无头浏览器完成验收
  -h, --help            显示本帮助

外层核验：eucli-inst 退出码 0、protect: clean、租约回收、截图与报告齐全。`

function fail(message) {
  throw new Error(message)
}

function parseArgs(argv) {
  const options = { backendExe: '', inner: false, help: false }
  for (let index = 0; index < argv.length; index += 1) {
    const token = argv[index]
    if (token === '--backend-exe') {
      const value = String(argv[index + 1] || '').trim()
      if (!value) fail('--backend-exe 需要非空路径')
      options.backendExe = value
      index += 1
      continue
    }
    if (token === '--inner') {
      options.inner = true
      continue
    }
    if (token === '-h' || token === '--help') {
      options.help = true
      continue
    }
    fail(`未知参数：${token}`)
  }
  return options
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

// Windows 下 playwright-cli 是 .cmd 垫片，spawn 无法直接执行；
// 这里从 PATH 上的垫片位置定位真实的 Node 入口，绕开 shell 引号处理。
function resolvePlaywrightCliEntry() {
  if (process.platform !== 'win32') return ''
  const which = spawnSync('where.exe', ['playwright-cli'], { encoding: 'utf8', windowsHide: true })
  if (which.status !== 0) return ''
  for (const line of String(which.stdout || '').split(/\r?\n/).map(value => value.trim()).filter(Boolean)) {
    const candidate = path.join(path.dirname(line), PLAYWRIGHT_CLI_ENTRY)
    if (fs.existsSync(candidate)) return candidate
  }
  return ''
}

function playwrightCliSpec(args) {
  const entry = resolvePlaywrightCliEntry()
  if (entry) return { command: process.execPath, args: [entry, ...args] }
  return { command: 'playwright-cli', args }
}

function runCaptured(command, args, options = {}) {
  return new Promise((resolve, reject) => {
    const child = spawn(command, args, {
      cwd: options.cwd || REPO_ROOT,
      env: options.env || process.env,
      stdio: ['ignore', 'pipe', 'pipe'],
      windowsHide: true,
    })
    let stdout = ''
    let stderr = ''
    child.stdout.on('data', chunk => {
      const text = chunk.toString('utf8')
      stdout += text
      if (options.tee) process.stdout.write(text)
    })
    child.stderr.on('data', chunk => {
      const text = chunk.toString('utf8')
      stderr += text
      if (options.tee) process.stderr.write(text)
    })
    child.once('error', error => reject(new Error(`无法执行 ${command}：${error.message}`)))
    child.once('exit', code => resolve({ status: code ?? 1, stdout, stderr, output: `${stdout}${stderr}` }))
  })
}

function toComparablePath(value) {
  const resolved = path.resolve(String(value || ''))
  return process.platform === 'win32' ? resolved.toLowerCase() : resolved
}

function parseEvidenceDir(output) {
  const match = /^\s*evidence:\s*(.+?)\s*$/m.exec(output)
  return match ? match[1] : ''
}

function assertEvidenceFiles(evidenceDir, report) {
  if (!fs.existsSync(evidenceDir) || !fs.statSync(evidenceDir).isDirectory()) {
    fail(`证据目录不存在：${evidenceDir}`)
  }
  const screenshotPath = path.join(evidenceDir, SCREENSHOT_FILE)
  if (!fs.existsSync(screenshotPath)) fail(`缺少截图：${screenshotPath}`)
  const screenshotSize = fs.statSync(screenshotPath).size
  if (screenshotSize <= SCREENSHOT_MIN_BYTES) {
    fail(`截图过小（${screenshotSize} 字节）：${screenshotPath}`)
  }
  if (report?.ok !== true) fail(`${REPORT_FILE} 未标记 ok: true`)
}

async function verifyEndpoint(webPort, dataDir) {
  const endpointUrl = `http://127.0.0.1:${webPort}/__hypercortex_dev_endpoint`
  let response
  try {
    response = await fetch(endpointUrl, { cache: 'no-store' })
  } catch (error) {
    fail(`开发桥接端点不可达：${endpointUrl}（${error.message}）`)
  }
  if (response.status !== 200) fail(`开发桥接端点 HTTP ${response.status}：${endpointUrl}`)
  if (response.headers.get('cache-control') !== 'no-store') {
    fail(`开发桥接端点 Cache-Control 不是 no-store：${response.headers.get('cache-control')}`)
  }
  const payload = await response.json()
  if (typeof payload?.url !== 'string' || !payload.url.startsWith('ws://127.0.0.1:')) {
    fail(`开发桥接端点 url 不合法：${payload?.url}`)
  }
  if (typeof payload?.token !== 'string' || payload.token.trim() === '') {
    fail('开发桥接端点 token 为空')
  }
  if (toComparablePath(payload?.dataDir) !== toComparablePath(dataDir)) {
    fail(`开发桥接端点 dataDir 与租约不一致：${payload?.dataDir} != ${dataDir}`)
  }
  return payload
}

function deriveSessionName(leaseId) {
  const safe = String(leaseId || '').replace(/[^A-Za-z0-9_-]/g, '-').replace(/-+/g, '-')
  return `${SESSION_PREFIX}-${safe || 'lease'}`
}

async function runPlaywrightCli(session, args, options = {}) {
  const spec = playwrightCliSpec([`-s=${session}`, ...args])
  return runCaptured(spec.command, spec.args, {
    cwd: options.cwd,
    tee: options.tee,
  })
}

/**
 * 无头浏览器主流程：以真实页面完成仓库创建与刷新持久化回环。
 * 该函数会被序列化后交给 playwright-cli run-code 执行，因此必须自包含。
 */
async function uiLightFlow(page, config) {
  const report = { checks: [], consoleErrors: [], pageErrors: [], inPageErrors: [], activeRepoTitle: '' }
  const check = (name, condition, detail) => {
    if (!condition) {
      throw new Error(`断言失败：${name}${detail ? `；${detail}` : ''}`)
    }
    report.checks.push(name)
  }
  const waitFor = async (description, probe, timeoutMs = 30000) => {
    const deadline = Date.now() + timeoutMs
    let lastError = null
    while (Date.now() < deadline) {
      try {
        const value = await probe()
        if (value) return value
      } catch (error) {
        lastError = error
      }
      await page.waitForTimeout(100)
    }
    const detail = lastError ? `；最后错误：${lastError.message || lastError}` : ''
    throw new Error(`条件等待超时（${timeoutMs}ms）：${description}${detail}`)
  }
  const installPageErrorListeners = async () => {
    await page.evaluate(() => {
      const state = { errors: [] }
      window.__hypercortexVerifyErrors = state
      window.addEventListener('error', event => {
        state.errors.push(`error: ${String(event.message || event.type)}`)
      })
      window.addEventListener('unhandledrejection', event => {
        state.errors.push(`unhandledrejection: ${String(event.reason)}`)
      })
    })
  }

  page.on('console', message => {
    if (message.type() === 'error') report.consoleErrors.push(message.text())
  })
  page.on('pageerror', error => {
    report.pageErrors.push(String(error && error.message ? error.message : error))
  })

  await page.setViewportSize({ width: 1280, height: 800 })
  // 浏览器会自动探测 /favicon.ico；应用没有站点图标，Vite 开发服务器会回 404。
  // 这是与业务无关的浏览器噪声，在测试侧直接回空响应，避免污染 console error 断言。
  await page.route('**/favicon.ico', route => route.fulfill({ status: 204 }))
  await installPageErrorListeners()
  await page.goto(config.pageUrl, { waitUntil: 'domcontentloaded', timeout: 60000 })

  const repoButton = page.locator('button[aria-label="切换仓库"]')
  const initFailureDialog = page.getByRole('dialog').filter({ hasText: '初始化失败' })
  const assertWorkspaceReady = async label => {
    const state = await waitFor(`${label}：默认仓库工作区就绪`, async () => {
      if ((await initFailureDialog.count()) > 0) {
        return { initFailure: (await initFailureDialog.textContent()) || '初始化失败弹窗' }
      }
      const ready = (await repoButton.count()) === 1
        && (await repoButton.isVisible())
        && (await repoButton.isEnabled())
      return ready ? { ready: true } : null
    })
    if (state.initFailure) throw new Error(`出现初始化失败弹窗：${state.initFailure}`)
  }

  await assertWorkspaceReady('首屏')
  check('首屏默认仓库工作区就绪', true)

  // 真实交互回环：切换仓库菜单 → 新建仓库弹窗 → 输入并提交。
  await repoButton.click()
  const createMenuItem = page.getByRole('menuitem', { name: '新建仓库…' })
  await waitFor('仓库菜单出现新建仓库入口', async () => {
    return (await createMenuItem.count()) === 1 && (await createMenuItem.isVisible()) ? { visible: true } : null
  })
  await createMenuItem.click()

  const createDialog = page.getByRole('dialog').filter({ hasText: '新建仓库' })
  await waitFor('新建仓库弹窗打开', async () => {
    return (await createDialog.count()) === 1 && (await createDialog.isVisible()) ? { visible: true } : null
  })
  const nameInput = createDialog.getByLabel('仓库名称')
  await nameInput.fill(config.expectedRepoTitle)
  await createDialog.getByRole('button', { name: '创建', exact: true }).click()

  await waitFor('仓库切换按钮文本更新为新仓库', async () => {
    const title = String((await repoButton.textContent()) || '').trim()
    return title === config.expectedRepoTitle ? { title } : null
  }, 60000)
  report.activeRepoTitle = String((await repoButton.textContent()) || '').trim()
  check('新建仓库后切换按钮文本更新', report.activeRepoTitle === config.expectedRepoTitle)

  // 刷新并重新安装页面异常监听，验证新建仓库已由真实后台写入租约数据目录。
  await page.reload({ waitUntil: 'domcontentloaded', timeout: 60000 })
  await installPageErrorListeners()
  await assertWorkspaceReady('刷新后')
  check('刷新后默认仓库工作区仍就绪', true)

  let persisted = String((await repoButton.textContent()) || '').trim() === config.expectedRepoTitle
  if (!persisted) {
    await repoButton.click()
    const repoMenuItem = page.getByRole('menuitem', { name: config.expectedRepoTitle })
    persisted = Boolean(await waitFor('仓库菜单出现烟测仓库', async () => {
      return (await repoMenuItem.count()) === 1 && (await repoMenuItem.isVisible()) ? { visible: true } : null
    }))
    await page.keyboard.press('Escape')
  }
  check('刷新后烟测仓库已持久化', persisted)

  await page.screenshot({ path: config.screenshotPath })

  const inPageErrors = await page.evaluate(() => {
    const state = window.__hypercortexVerifyErrors
    return state && Array.isArray(state.errors) ? state.errors.slice() : null
  })
  check('页面异常监听器已安装', Array.isArray(inPageErrors))
  report.inPageErrors = Array.isArray(inPageErrors) ? inPageErrors : []
  check('console error 为 0', report.consoleErrors.length === 0, JSON.stringify(report.consoleErrors.slice(0, 8)))
  const uncaught = [...report.pageErrors, ...report.inPageErrors]
  check('页面未捕获异常为 0', uncaught.length === 0, JSON.stringify(uncaught.slice(0, 8)))

  return { ...report, ok: true }
}

async function runInner() {
  const webPort = readPort('EUCLI_INST_PORT_WEB')
  const dataDir = path.resolve(readRequiredEnv('EUCLI_INST_DATA_DIR'))
  const evidenceDir = path.resolve(readRequiredEnv('EUCLI_INST_EVIDENCE_DIR'))
  const leaseId = readRequiredEnv('EUCLI_INST_LEASE_ID')
  if (!fs.existsSync(evidenceDir)) fs.mkdirSync(evidenceDir, { recursive: true })

  await verifyEndpoint(webPort, dataDir)

  const session = deriveSessionName(leaseId)
  const screenshotPath = path.join(evidenceDir, SCREENSHOT_FILE)
  const reportPath = path.join(evidenceDir, REPORT_FILE)
  let opened = false
  let flowError = null
  try {
    const openResult = await runPlaywrightCli(session, ['open', 'about:blank'], { cwd: evidenceDir })
    if (openResult.status !== 0) fail(`playwright-cli open 失败：${openResult.output.trim()}`)
    opened = true

    const resizeResult = await runPlaywrightCli(session, ['resize', '1280', '800'], { cwd: evidenceDir })
    if (resizeResult.status !== 0) fail(`playwright-cli resize 失败：${resizeResult.output.trim()}`)

    const flowCode = `async page => (${uiLightFlow.toString()})(page, ${JSON.stringify({
      pageUrl: `http://127.0.0.1:${webPort}/`,
      screenshotPath,
      expectedRepoTitle: EXPECTED_REPO_TITLE,
    })})`
    const flowResult = await runPlaywrightCli(session, ['--raw', 'run-code', flowCode], { cwd: evidenceDir })
    if (flowResult.status !== 0) fail(`无头浏览器验收失败：${flowResult.output.trim()}`)

    let flowReport
    try {
      flowReport = JSON.parse(flowResult.stdout.trim())
    } catch (error) {
      fail(`无法解析无头浏览器结果：${error.message}\n${flowResult.output.trim()}`)
    }
    if (flowReport?.ok !== true) fail('无头浏览器流程未返回 ok: true')

    const report = {
      ok: true,
      suite: 'verify-ui-light',
      leaseId,
      webPort,
      dataDir,
      expectedRepoTitle: EXPECTED_REPO_TITLE,
      screenshot: SCREENSHOT_FILE,
      generatedAt: new Date().toISOString(),
      ...flowReport,
    }
    fs.writeFileSync(reportPath, `${JSON.stringify(report, null, 2)}\n`, 'utf8')
    assertEvidenceFiles(evidenceDir, report)
    console.log(`[verify-ui-light] inner report: ${reportPath}`)
  } catch (error) {
    flowError = error
    throw error
  } finally {
    if (opened) {
      const closeResult = await runPlaywrightCli(session, ['close'], { cwd: evidenceDir })
      if (closeResult.status !== 0) {
        const message = `playwright-cli close 失败（会话可能泄漏）：${closeResult.output.trim()}`
        if (!flowError) throw new Error(message)
        console.error(`[verify-ui-light] ${message}`)
      }
    }
  }
}

async function buildBackendToTemp() {
  const tempRoot = fs.mkdtempSync(path.join(os.tmpdir(), 'hypercortex-ui-light-'))
  const backendExe = path.join(tempRoot, 'hypercortex-backend.exe')
  console.log(`[verify-ui-light] 现场编译后台：${backendExe}`)
  try {
    const result = await runCaptured('go', ['-C', 'backend-go', 'build', '-trimpath', '-o', backendExe, '.'], { tee: true })
    if (result.status !== 0) fail(`go build 失败（exit=${result.status}）`)
    if (!fs.existsSync(backendExe)) fail(`go build 未产出可执行文件：${backendExe}`)
    return { backendExe, tempRoot }
  } catch (error) {
    fs.rmSync(tempRoot, { recursive: true, force: true })
    throw error
  }
}

async function runOuter(options) {
  let built = null
  try {
    let backendExe = options.backendExe ? path.resolve(options.backendExe) : ''
    if (backendExe) {
      if (!fs.existsSync(backendExe)) fail(`--backend-exe 指向的文件不存在：${backendExe}`)
    } else {
      built = await buildBackendToTemp()
      backendExe = built.backendExe
    }

    console.log('[verify-ui-light] 托管运行轻量快检档……')
    const result = await runCaptured('eucli-inst', [
      'run',
      '--manifest', MANIFEST,
      '--var', `backend_exe=${backendExe}`,
      '--', process.execPath, SCRIPT_PATH, '--inner',
    ], { tee: true })
    if (result.status !== 0) fail(`eucli-inst run 失败（exit=${result.status}）`)
    if (!result.output.includes('protect: clean')) fail('eucli-inst 输出缺少 protect: clean')

    const evidenceDir = parseEvidenceDir(result.output)
    if (!evidenceDir) fail('无法从 eucli-inst 输出解析 evidence 目录')
    const reportPath = path.join(evidenceDir, REPORT_FILE)
    if (!fs.existsSync(reportPath)) fail(`缺少验收报告：${reportPath}`)
    let report
    try {
      report = JSON.parse(fs.readFileSync(reportPath, 'utf8'))
    } catch (error) {
      fail(`验收报告不是合法 JSON：${error.message}`)
    }
    assertEvidenceFiles(evidenceDir, report)

    const lsResult = await runCaptured('eucli-inst', ['ls', '--json'])
    if (lsResult.status !== 0) fail(`eucli-inst ls 失败（exit=${lsResult.status}）`)
    let leases
    try {
      leases = JSON.parse(lsResult.stdout.trim())
    } catch (error) {
      fail(`eucli-inst ls 输出不是合法 JSON：${error.message}`)
    }
    if (leases?.ok !== true || !Array.isArray(leases.data)) fail('eucli-inst ls 返回结构不合法')
    if (report.leaseId && leases.data.some(entry => entry?.leaseId === report.leaseId)) {
      fail(`租约未回收：${report.leaseId}`)
    }

    console.log(`[verify-ui-light] PASS | lease=${report.leaseId} | evidence=${evidenceDir}`)
    console.log(`[verify-ui-light] checks=${report.checks?.length ?? 0} | protection=clean | lease-released`)
  } finally {
    if (built) fs.rmSync(built.tempRoot, { recursive: true, force: true })
  }
}

async function main() {
  let options
  try {
    options = parseArgs(process.argv.slice(2))
  } catch (error) {
    console.error(`[verify-ui-light] 参数错误：${error.message}`)
    console.error(USAGE)
    process.exitCode = 2
    return
  }
  if (options.help) {
    console.log(USAGE)
    return
  }
  try {
    if (options.inner) {
      await runInner()
    } else {
      await runOuter(options)
    }
  } catch (error) {
    console.error(`[verify-ui-light] FAIL：${error.message}`)
    process.exitCode = 1
  }
}

main()
