#!/usr/bin/env node
/**
 * 界面级随机属性探索原子。
 *
 * 外层：编译或使用指定的后台可执行文件，交给 eucli-inst 托管拉起真实后台与 Vite，
 * 运行内层无头浏览器随机探索流程，并在结束后核验零污染、租约回收、完整轨迹与证据文件。
 * 内层（--inner）：在租约证据目录中以 playwright-cli 驱动真实页面，用确定性 Mulberry32
 * 伪随机序列连续执行加权交互动作，并在每一步后校验硬不变量；失败时留存最小复现信息。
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
const REPORT_FILE = 'verify-ui-property.report.json'
const FINAL_SCREENSHOT = 'ui-property-final.png'
const FAILURE_SCREENSHOT = 'ui-property-failure.png'
const SCREENSHOT_MIN_BYTES = 1024
const DEFAULT_SEED = 20261210
const DEFAULT_STEPS = 24
const MAX_SEED = 0xffffffff
const MAX_STEPS = 500
const SESSION_PREFIX = 'hc-ui-property'
const REPRODUCE_ENTRY = '.dev-tools/general-verification-tools/verify-ui-property/run.mjs'
const PLAYWRIGHT_CLI_ENTRY = path.join('node_modules', '@playwright', 'cli', 'playwright-cli.js')

const USAGE = `用法：node run.mjs [选项]

选项：
  --seed <n>            伪随机种子，十进制整数 0..${MAX_SEED}（默认 ${DEFAULT_SEED}）
  --steps <n>           随机交互步数，1..${MAX_STEPS}（默认 ${DEFAULT_STEPS}）
  --backend-exe <path>  使用指定的 hypercortex-backend.exe，缺省现场 go build 到临时目录
  --inner               内层模式：由 eucli-inst 托管调用，驱动无头浏览器完成随机探索
  -h, --help            显示本帮助

外层核验：eucli-inst 退出码 0、protect: clean、租约回收、报告 ok: true、完整 trace 与终态截图大于 1KB。`

function fail(message) {
  throw new Error(message)
}

function parseSafeInt(raw, optionName, min, max) {
  const text = String(raw ?? '').trim()
  if (!/^(0|[1-9]\d*)$/.test(text)) {
    fail(`${optionName} 需要 ${min}..${max} 的十进制整数，收到：${JSON.stringify(text)}`)
  }
  const value = Number(text)
  if (!Number.isSafeInteger(value) || value < min || value > max) {
    fail(`${optionName} 超出安全整数范围 ${min}..${max}：${text}`)
  }
  return value
}

function parseArgs(argv) {
  const options = { seed: DEFAULT_SEED, steps: DEFAULT_STEPS, backendExe: '', inner: false, help: false }
  for (let index = 0; index < argv.length; index += 1) {
    const token = argv[index]
    if (token === '--seed') {
      options.seed = parseSafeInt(argv[index + 1], '--seed', 0, MAX_SEED)
      index += 1
      continue
    }
    if (token === '--steps') {
      options.steps = parseSafeInt(argv[index + 1], '--steps', 1, MAX_STEPS)
      index += 1
      continue
    }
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

function readScreenshotSize(screenshotPath) {
  return fs.existsSync(screenshotPath) ? fs.statSync(screenshotPath).size : 0
}

function assertReportScreenshot(evidenceDir, report) {
  if (report?.ok !== true) fail(`${REPORT_FILE} 未标记 ok: true`)
  const screenshotName = String(report.screenshot || FINAL_SCREENSHOT)
  const screenshotPath = path.join(evidenceDir, screenshotName)
  const size = readScreenshotSize(screenshotPath)
  if (size <= SCREENSHOT_MIN_BYTES) fail(`截图缺失或过小（${size} 字节）：${screenshotPath}`)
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
 * 无头浏览器随机探索主流程。
 * 该函数会被序列化后交给 playwright-cli run-code 执行，因此必须自包含；
 * 随机序列只来自 Mulberry32(seed)，动作选择与参数都不读取时钟或 Math.random()。
 */
async function uiPropertyFlow(page, config) {
  const ACTION_POOL = [
    { name: 'open_and_close_repo_switcher', weight: 3 },
    { name: 'open_and_close_quick_search', weight: 3 },
    { name: 'fill_quick_search_query', weight: 3 },
    { name: 'press_navigation_key', weight: 3 },
    { name: 'resize_viewport', weight: 2 },
    { name: 'reload_page', weight: 1 },
  ]
  const VIEWPORTS = [
    { width: 1024, height: 720 },
    { width: 1280, height: 800 },
    { width: 1440, height: 900 },
    { width: 960, height: 640 },
  ]
  const SEARCH_TOKENS = ['note', 'asset', 'demo', '烟测', 'query', 'x']
  const NAV_TARGETS = ['附件', '全部笔记']

  const report = { checks: [], consoleErrors: [], pageErrors: [], inPageErrors: [], trace: [], current: null }
  const check = (name, condition, detail) => {
    if (!condition) throw new Error(`断言失败：${name}${detail ? `；${detail}` : ''}`)
    report.checks.push(name)
  }

  // 全程条件轮询：按尝试次数推进，不依赖时钟决定随机序列。
  const waitFor = async (description, probe, timeoutMs = 30000) => {
    const attempts = Math.max(1, Math.ceil(timeoutMs / 100))
    let lastError = null
    for (let attempt = 0; attempt < attempts; attempt += 1) {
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
      window.__hypercortexPropertyErrors = state
      window.addEventListener('error', event => {
        state.errors.push(`error: ${String(event.message || event.type)}`)
      })
      window.addEventListener('unhandledrejection', event => {
        state.errors.push(`unhandledrejection: ${String(event.reason)}`)
      })
    })
  }

  const readInPageErrors = async () =>
    page.evaluate(() => {
      const state = window.__hypercortexPropertyErrors
      return state && Array.isArray(state.errors) ? state.errors.slice() : null
    })

  const isVisible = async locator => (await locator.count()) > 0 && (await locator.first().isVisible())
  const waitVisible = (description, locator, timeoutMs = 30000) =>
    waitFor(description, async () => ((await isVisible(locator)) ? { visible: true } : null), timeoutMs)
  const waitHidden = (description, locator, timeoutMs = 30000) =>
    waitFor(description, async () => ((await isVisible(locator)) ? null : { hidden: true }), timeoutMs)

  // Mulberry32：纯确定性 32 位伪随机序列。
  const mulberry32 = seed => {
    let state = seed >>> 0
    return () => {
      state = (state + 0x6d2b79f5) | 0
      let t = Math.imul(state ^ (state >>> 15), 1 | state)
      t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
      return ((t ^ (t >>> 14)) >>> 0) / 4294967296
    }
  }

  const pickWeightedAction = rng => {
    const total = ACTION_POOL.reduce((sum, action) => sum + action.weight, 0)
    let cursor = rng() * total
    for (const action of ACTION_POOL) {
      cursor -= action.weight
      if (cursor < 0) return action.name
    }
    return ACTION_POOL[ACTION_POOL.length - 1].name
  }

  page.on('console', message => {
    if (message.type() === 'error') report.consoleErrors.push(message.text())
  })
  page.on('pageerror', error => {
    report.pageErrors.push(String(error && error.message ? error.message : error))
  })

  const repoButton = page.locator('button[aria-label="切换仓库"]')
  const initFailureDialog = page.getByRole('dialog').filter({ hasText: '初始化失败' })
  const searchButton = page.locator('button[aria-label="搜索"]')
  const searchInput = page.locator('input[placeholder^="搜索笔记"]')
  // MUI Dialog 把外部 aria-label 放在模态根节点，role="dialog" 在内部纸面；
  // 用模态根节点的标签探测浮层开合，避免把两者要求在同一元素上。
  const pageOverlay = page.locator('[aria-label="页面浮层"]')
  const repoMenu = page.getByRole('menu')

  const assertWorkspaceReady = async (label, timeoutMs = 60000) => {
    const state = await waitFor(
      `${label}：默认仓库工作区就绪`,
      async () => {
        if ((await initFailureDialog.count()) > 0) {
          return { initFailure: (await initFailureDialog.first().textContent()) || '初始化失败弹窗' }
        }
        const ready =
          (await repoButton.count()) === 1 && (await repoButton.isVisible()) && (await repoButton.isEnabled())
        return ready ? { ready: true } : null
      },
      timeoutMs,
    )
    if (state.initFailure) throw new Error(`出现初始化失败弹窗：${state.initFailure}`)
  }

  const assertInvariants = async label => {
    const inPageErrors = await readInPageErrors()
    if (!Array.isArray(inPageErrors)) throw new Error(`${label}：页面异常监听器丢失`)
    report.inPageErrors = inPageErrors
    const uncaught = [...report.pageErrors, ...inPageErrors]
    if (report.consoleErrors.length > 0) {
      throw new Error(`${label}：console error 为 ${report.consoleErrors.length}：${JSON.stringify(report.consoleErrors.slice(0, 8))}`)
    }
    if (uncaught.length > 0) {
      throw new Error(`${label}：页面未捕获异常为 ${uncaught.length}：${JSON.stringify(uncaught.slice(0, 8))}`)
    }
    if ((await initFailureDialog.count()) > 0) throw new Error(`${label}：出现初始化失败弹窗`)
    const rootMounted = await page.evaluate(() => {
      const host = document.getElementById('app') || document.body
      return Boolean(host) && host.childElementCount > 0
    })
    check(`${label}：主工作区仍挂载`, rootMounted)
    check(
      `${label}：切换仓库按钮健康`,
      (await repoButton.count()) === 1 && (await repoButton.isVisible()) && (await repoButton.isEnabled()),
    )
  }

  const settleBaseState = async () => {
    if (await isVisible(searchInput)) {
      await page.keyboard.press('Escape')
      await waitHidden('快速搜索关闭', searchInput)
    }
    if (await isVisible(pageOverlay)) {
      await page.keyboard.press('Escape')
      await waitHidden('页面浮层关闭', pageOverlay)
    }
  }

  const openQuickSearch = async () => {
    if (!(await isVisible(searchInput))) {
      await searchButton.click()
    }
    await waitVisible('快速搜索打开', searchInput)
  }

  const closeQuickSearch = async () => {
    if (await isVisible(searchInput)) {
      await page.keyboard.press('Escape')
      await waitHidden('快速搜索关闭', searchInput)
    }
  }

  const actions = {
    open_and_close_repo_switcher: async () => {
      await settleBaseState()
      await repoButton.click()
      await waitVisible('仓库菜单打开', repoMenu)
      await page.keyboard.press('Escape')
      await waitHidden('仓库菜单关闭', repoMenu)
      return { menu: 'opened_and_closed' }
    },
    open_and_close_quick_search: async () => {
      await settleBaseState()
      await openQuickSearch()
      await page.keyboard.press('Escape')
      await waitHidden('快速搜索关闭', searchInput)
      return { query: '' }
    },
    fill_quick_search_query: async rng => {
      await settleBaseState()
      await openQuickSearch()
      const token = SEARCH_TOKENS[Math.floor(rng() * SEARCH_TOKENS.length)]
      const query = `${token}-${Math.floor(rng() * 90 + 10)}`
      await searchInput.fill(query)
      await waitFor('快速搜索输入框接受查询', async () => ((await searchInput.inputValue()) === query ? { query } : null))
      await closeQuickSearch()
      return { query }
    },
    press_navigation_key: async rng => {
      await settleBaseState()
      const target = NAV_TARGETS[Math.floor(rng() * NAV_TARGETS.length)]
      const navButton = page.locator(`button[aria-label="${target}"]`)
      await navButton.click()
      await waitVisible(`${target}页面浮层打开`, pageOverlay)
      await page.keyboard.press('Escape')
      await waitHidden(`${target}页面浮层关闭`, pageOverlay)
      return { navigation: target }
    },
    resize_viewport: async rng => {
      await settleBaseState()
      const viewport = VIEWPORTS[Math.floor(rng() * VIEWPORTS.length)]
      await page.setViewportSize({ width: viewport.width, height: viewport.height })
      await waitFor(`视口切换为 ${viewport.width}x${viewport.height}`, async () => {
        const size = await page.evaluate(() => ({ width: window.innerWidth, height: window.innerHeight }))
        return size.width === viewport.width && size.height === viewport.height ? { size } : null
      })
      return { width: viewport.width, height: viewport.height }
    },
    reload_page: async () => {
      await settleBaseState()
      await page.reload({ waitUntil: 'domcontentloaded', timeout: 60000 })
      await installPageErrorListeners()
      await assertWorkspaceReady('随机重载后')
      return { reloaded: true }
    },
  }

  try {
    await page.setViewportSize({ width: 1280, height: 800 })
    // 浏览器会自动探测 /favicon.ico；应用没有站点图标，Vite 开发服务器会回 404。
    // 这是与业务无关的浏览器噪声，在测试侧直接回空响应，避免污染 console error 断言。
    await page.route('**/favicon.ico', route => route.fulfill({ status: 204 }))
    await page.goto(config.pageUrl, { waitUntil: 'domcontentloaded', timeout: 60000 })
    // 页面导航会重置执行环境，页面内异常监听必须在每次导航后重新安装。
    await installPageErrorListeners()
    await assertWorkspaceReady('首屏')
    await assertInvariants('首屏')

    const rng = mulberry32(config.seed)
    for (let step = 1; step <= config.steps; step += 1) {
      const action = pickWeightedAction(rng)
      report.current = { step, action }
      const detail = await actions[action](rng)
      await assertInvariants(`第 ${step} 步 ${action} 后`)
      report.trace.push({ step, action, status: 'ok', detail })
      report.current = null
    }

    await page.screenshot({ path: config.finalScreenshotPath })
    return {
      ok: true,
      seed: config.seed,
      steps: config.steps,
      trace: report.trace,
      checks: report.checks,
      consoleErrors: report.consoleErrors,
      pageErrors: report.pageErrors,
      inPageErrors: report.inPageErrors,
    }
  } catch (error) {
    const message = String(error && error.message ? error.message : error)
    let failureScreenshotError = ''
    try {
      await page.screenshot({ path: config.failureScreenshotPath })
    } catch (screenshotError) {
      failureScreenshotError = String(screenshotError && screenshotError.message ? screenshotError.message : screenshotError)
    }
    const failedStep = report.current ? report.current.step : 0
    if (report.current) {
      report.trace.push({ ...report.current, status: 'failed', error: message })
      report.current = null
    }
    return {
      ok: false,
      seed: config.seed,
      steps: config.steps,
      failedStep,
      failure: message,
      trace: report.trace,
      checks: report.checks,
      consoleErrors: report.consoleErrors,
      pageErrors: report.pageErrors,
      inPageErrors: report.inPageErrors,
      failureScreenshotError,
    }
  }
}

function buildReproduceCommand(seed, steps) {
  return `node ${REPRODUCE_ENTRY} --seed ${seed} --steps ${steps}`
}

async function tryCliScreenshot(session, evidenceDir, targetPath) {
  try {
    const result = await runPlaywrightCli(session, ['screenshot', `--filename=${targetPath}`], { cwd: evidenceDir })
    if (result.status !== 0) console.error(`[verify-ui-property] 兜底失败截图未取得：${result.output.trim()}`)
  } catch (error) {
    console.error(`[verify-ui-property] 兜底失败截图异常：${error.message}`)
  }
}

function writeFailureReport(evidenceDir, flowReport, context) {
  const reportPath = path.join(evidenceDir, REPORT_FILE)
  const failedStep = Number.isInteger(flowReport?.failedStep) ? flowReport.failedStep : 0
  const report = {
    ok: false,
    suite: 'verify-ui-property',
    seed: context.seed,
    steps: context.steps,
    leaseId: context.leaseId,
    webPort: context.webPort,
    dataDir: context.dataDir,
    failedStep,
    failure: String(flowReport?.failure || '未知失败'),
    trace: Array.isArray(flowReport?.trace) ? flowReport.trace : [],
    checks: Array.isArray(flowReport?.checks) ? flowReport.checks : [],
    consoleErrors: Array.isArray(flowReport?.consoleErrors) ? flowReport.consoleErrors : [],
    pageErrors: Array.isArray(flowReport?.pageErrors) ? flowReport.pageErrors : [],
    inPageErrors: Array.isArray(flowReport?.inPageErrors) ? flowReport.inPageErrors : [],
    failureScreenshot: FAILURE_SCREENSHOT,
    reproduceCommand: buildReproduceCommand(context.seed, failedStep > 0 ? failedStep : context.steps),
    generatedAt: new Date().toISOString(),
  }
  fs.writeFileSync(reportPath, `${JSON.stringify(report, null, 2)}\n`, 'utf8')
  return report
}

async function runInner(options) {
  const webPort = readPort('EUCLI_INST_PORT_WEB')
  const dataDir = path.resolve(readRequiredEnv('EUCLI_INST_DATA_DIR'))
  const evidenceDir = path.resolve(readRequiredEnv('EUCLI_INST_EVIDENCE_DIR'))
  const leaseId = readRequiredEnv('EUCLI_INST_LEASE_ID')
  if (!fs.existsSync(evidenceDir)) fs.mkdirSync(evidenceDir, { recursive: true })

  await verifyEndpoint(webPort, dataDir)

  const session = deriveSessionName(leaseId)
  const reportPath = path.join(evidenceDir, REPORT_FILE)
  const finalScreenshotPath = path.join(evidenceDir, FINAL_SCREENSHOT)
  const failureScreenshotPath = path.join(evidenceDir, FAILURE_SCREENSHOT)
  const context = { seed: options.seed, steps: options.steps, leaseId, webPort, dataDir }
  let opened = false
  let flowError = null
  try {
    const openResult = await runPlaywrightCli(session, ['open', 'about:blank'], { cwd: evidenceDir })
    if (openResult.status !== 0) fail(`playwright-cli open 失败：${openResult.output.trim()}`)
    opened = true

    const resizeResult = await runPlaywrightCli(session, ['resize', '1280', '800'], { cwd: evidenceDir })
    if (resizeResult.status !== 0) fail(`playwright-cli resize 失败：${resizeResult.output.trim()}`)

    const flowCode = `async page => (${uiPropertyFlow.toString()})(page, ${JSON.stringify({
      pageUrl: `http://127.0.0.1:${webPort}/`,
      seed: options.seed,
      steps: options.steps,
      finalScreenshotPath,
      failureScreenshotPath,
    })})`
    const flowResult = await runPlaywrightCli(session, ['--raw', 'run-code', flowCode], { cwd: evidenceDir })
    if (flowResult.status !== 0) {
      await tryCliScreenshot(session, evidenceDir, failureScreenshotPath)
      const report = writeFailureReport(
        evidenceDir,
        { failure: `playwright run-code 失败（exit=${flowResult.status}）：${flowResult.output.trim()}` },
        context,
      )
      console.error(`[verify-ui-property] 失败最小复现命令：${report.reproduceCommand}`)
      fail(report.failure)
    }

    let flowReport
    try {
      flowReport = JSON.parse(flowResult.stdout.trim())
    } catch (error) {
      fail(`无法解析无头浏览器结果：${error.message}\n${flowResult.output.trim()}`)
    }

    if (flowReport?.ok !== true) {
      if (readScreenshotSize(failureScreenshotPath) <= 0) {
        await tryCliScreenshot(session, evidenceDir, failureScreenshotPath)
      }
      const report = writeFailureReport(evidenceDir, flowReport, context)
      console.error(`[verify-ui-property] seed=${report.seed} steps=${report.steps} failedStep=${report.failedStep}`)
      console.error(`[verify-ui-property] 失败最小复现命令：${report.reproduceCommand}`)
      fail(`随机探索失败：${report.failure}`)
    }

    const finalScreenshotSize = readScreenshotSize(finalScreenshotPath)
    if (finalScreenshotSize <= SCREENSHOT_MIN_BYTES) {
      fail(`终态截图缺失或过小（${finalScreenshotSize} 字节）：${finalScreenshotPath}`)
    }
    const report = {
      ok: true,
      suite: 'verify-ui-property',
      seed: options.seed,
      steps: options.steps,
      leaseId,
      webPort,
      dataDir,
      screenshot: FINAL_SCREENSHOT,
      reproduceCommand: buildReproduceCommand(options.seed, options.steps),
      generatedAt: new Date().toISOString(),
      trace: flowReport.trace,
      checks: flowReport.checks,
      consoleErrors: flowReport.consoleErrors,
      pageErrors: flowReport.pageErrors,
      inPageErrors: flowReport.inPageErrors,
    }
    fs.writeFileSync(reportPath, `${JSON.stringify(report, null, 2)}\n`, 'utf8')
    console.log(`[verify-ui-property] inner report: ${reportPath}`)
  } catch (error) {
    flowError = error
    throw error
  } finally {
    if (opened) {
      const closeResult = await runPlaywrightCli(session, ['close'], { cwd: evidenceDir })
      if (closeResult.status !== 0) {
        const message = `playwright-cli close 失败（会话可能泄漏）：${closeResult.output.trim()}`
        if (!flowError) throw new Error(message)
        console.error(`[verify-ui-property] ${message}`)
      }
    }
  }
}

async function buildBackendToTemp() {
  const tempRoot = fs.mkdtempSync(path.join(os.tmpdir(), 'hypercortex-ui-property-'))
  const backendExe = path.join(tempRoot, 'hypercortex-backend.exe')
  console.log(`[verify-ui-property] 现场编译后台：${backendExe}`)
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

function assertSuccessfulReport(evidenceDir, report, options) {
  if (report?.ok !== true) fail(`${REPORT_FILE} 未标记 ok: true`)
  if (report.seed !== options.seed) fail(`报告 seed 不一致：${report.seed} != ${options.seed}`)
  if (report.steps !== options.steps) fail(`报告 steps 不一致：${report.steps} != ${options.steps}`)
  if (!Array.isArray(report.trace) || report.trace.length !== options.steps) {
    fail(`报告 trace 不完整：期望 ${options.steps} 步，实际 ${Array.isArray(report.trace) ? report.trace.length : '非数组'}`)
  }
  report.trace.forEach((entry, index) => {
    if (entry?.step !== index + 1) fail(`trace 第 ${index + 1} 项步骤序号不连续：${entry?.step}`)
    if (typeof entry?.action !== 'string' || entry.action.trim() === '') fail(`trace 第 ${index + 1} 项缺少动作名`)
    if (entry?.status !== 'ok') fail(`trace 第 ${index + 1} 项未标记 ok：${entry?.status}`)
  })
  if (typeof report.leaseId !== 'string' || report.leaseId.trim() === '') fail('报告缺少租约标识')
  assertReportScreenshot(evidenceDir, report)
}

async function assertLeaseReleased(leaseId) {
  const lsResult = await runCaptured('eucli-inst', ['ls', '--json'])
  if (lsResult.status !== 0) fail(`eucli-inst ls 失败（exit=${lsResult.status}）`)
  let leases
  try {
    leases = JSON.parse(lsResult.stdout.trim())
  } catch (error) {
    fail(`eucli-inst ls 输出不是合法 JSON：${error.message}`)
  }
  if (leases?.ok !== true || !Array.isArray(leases.data)) fail('eucli-inst ls 返回结构不合法')
  if (leases.data.some(entry => entry?.leaseId === leaseId)) fail(`租约未回收：${leaseId}`)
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

    console.log(`[verify-ui-property] 托管运行随机属性探索：seed=${options.seed} steps=${options.steps}……`)
    const result = await runCaptured(
      'eucli-inst',
      [
        'run',
        '--manifest',
        MANIFEST,
        '--var',
        `backend_exe=${backendExe}`,
        '--',
        process.execPath,
        SCRIPT_PATH,
        '--inner',
        '--seed',
        String(options.seed),
        '--steps',
        String(options.steps),
      ],
      { tee: true },
    )
    if (result.status !== 0) fail(`eucli-inst run 失败（exit=${result.status}）`)
    if (!result.output.includes('protect: clean')) fail('eucli-inst 输出缺少 protect: clean')

    const evidenceDir = parseEvidenceDir(result.output)
    if (!evidenceDir) fail('无法从 eucli-inst 输出解析 evidence 目录')
    const reportPath = path.join(evidenceDir, REPORT_FILE)
    if (!fs.existsSync(reportPath)) fail(`缺少探索报告：${reportPath}`)
    let report
    try {
      report = JSON.parse(fs.readFileSync(reportPath, 'utf8'))
    } catch (error) {
      fail(`探索报告不是合法 JSON：${error.message}`)
    }
    assertSuccessfulReport(evidenceDir, report, options)
    await assertLeaseReleased(report.leaseId)

    console.log(`[verify-ui-property] PASS | seed=${report.seed} | steps=${report.steps} | lease=${report.leaseId} | evidence=${evidenceDir}`)
    console.log(`[verify-ui-property] trace=${report.trace.length} | protection=clean | lease-released`)
  } finally {
    if (built) fs.rmSync(built.tempRoot, { recursive: true, force: true })
  }
}

async function main() {
  let options
  try {
    options = parseArgs(process.argv.slice(2))
  } catch (error) {
    console.error(`[verify-ui-property] 参数错误：${error.message}`)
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
      await runInner(options)
    } else {
      await runOuter(options)
    }
  } catch (error) {
    console.error(`[verify-ui-property] FAIL：${error.message}`)
    process.exitCode = 1
  }
}

main()
