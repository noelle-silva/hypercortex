#!/usr/bin/env node
/**
 * 完整静默实机档验收原子。
 *
 * 外层：定位（必要时构建）桌面应用包，交给 eucli-inst 在租约临时目录组装并静默启动，
 * 运行内层真机验收后核验零污染、进程树清零与 CDP 端口关闭。
 * 内层（--inner）：核验 Win32 隐藏窗口、WebView2 隔离目录，并通过 CDP 接入真实页面做运行时断言。
 *
 * 纯 Node ESM，零第三方依赖。
 */
import fs from 'node:fs'
import net from 'node:net'
import path from 'node:path'
import { spawn, spawnSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'

const SCRIPT_DIR = path.dirname(fileURLToPath(import.meta.url))
const REPO_ROOT = path.resolve(SCRIPT_DIR, '..', '..', '..')
const SCRIPT_PATH = fileURLToPath(import.meta.url)
const MANIFEST = 'launch/eucli-inst-desktop.toml'
const REPORT_FILE = 'verify-desktop-silent.report.json'
const SCREENSHOT_FILE = 'desktop-silent-verified.png'
const SCREENSHOT_MIN_BYTES = 1024
const APP_EXE_NAME = 'hypercortex-app.exe'
const BACKEND_EXE_NAME = 'hypercortex-backend.exe'
const SESSION_PREFIX = 'hc-desktop'
const INNER_REPORT_MARKER = '[verify-desktop-silent] inner report:'
const APP_PACKAGE_CANDIDATES = [
  path.join('dist-app', 'v5-windows', 'package'),
  path.join('dist-app', 'v5-windows-dev', 'package'),
]
const ALLOWED_PAGE_PREFIXES = ['http://tauri.localhost', 'http://127.0.0.1']
const INFRA_WINDOW_CLASSES = ['Tao Thread Event Target', 'IME', 'MSCTFIME UI']
const PLAYWRIGHT_CLI_ENTRY = path.join('node_modules', '@playwright', 'cli', 'playwright-cli.js')
const CHROME_DEVTOOLS_ENTRY = path.join('node_modules', 'chrome-devtools-mcp', 'build', 'src', 'bin', 'chrome-devtools.js')

const USAGE = `用法：node run.mjs [选项]

选项：
  --app-dir <dir>      指定装配好的桌面应用包目录（含 ${APP_EXE_NAME}）
  --build-if-missing   未找到应用包时执行 pnpm run build:app:dev
  --inner              内层模式：由 eucli-inst 托管调用，执行真机静默验收
  -h, --help           显示本帮助

默认依次探测：${APP_PACKAGE_CANDIDATES.join('、')}`

const HIDDEN_WINDOW_SCRIPT = String.raw`[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$ErrorActionPreference = 'Stop'
Add-Type -TypeDefinition @'
using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
using System.Text;

public static class HcWindowProbe
{
    public delegate bool EnumWindowsProc(IntPtr hWnd, IntPtr lParam);

    [UnmanagedFunctionPointer(CallingConvention.Winapi, CharSet = CharSet.Unicode)]
    public delegate bool EnumNameProc(string name, IntPtr lParam);

    [DllImport("user32.dll")] public static extern bool EnumWindows(EnumWindowsProc callback, IntPtr lParam);
    [DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr hWnd);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetClassName(IntPtr hWnd, StringBuilder text, int count);
    [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr hWnd, out uint processId);
    [DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern bool EnumWindowStations(EnumNameProc callback, IntPtr lParam);
    [DllImport("user32.dll", SetLastError = true, CharSet = CharSet.Unicode)] public static extern IntPtr OpenWindowStation(string name, bool inherit, uint access);
    [DllImport("user32.dll", SetLastError = true, CharSet = CharSet.Unicode)] public static extern bool EnumDesktops(IntPtr winStation, EnumNameProc callback, IntPtr lParam);
    [DllImport("user32.dll", SetLastError = true, CharSet = CharSet.Unicode)] public static extern IntPtr OpenDesktop(string name, uint flags, bool inherit, uint access);
    [DllImport("user32.dll")] public static extern bool EnumDesktopWindows(IntPtr desktop, EnumWindowsProc callback, IntPtr lParam);
    [DllImport("user32.dll")] public static extern bool CloseDesktop(IntPtr desktop);
    [DllImport("user32.dll")] public static extern bool CloseWindowStation(IntPtr winStation);

    private static void AddRow(List<object[]> rows, HashSet<long> seen, string station, string desktop, IntPtr hWnd)
    {
        if (!seen.Add((long)hWnd)) return;
        uint pid;
        GetWindowThreadProcessId(hWnd, out pid);
        var className = new StringBuilder(256);
        GetClassName(hWnd, className, className.Capacity);
        rows.Add(new object[] { pid, (long)hWnd, IsWindowVisible(hWnd), className.ToString(), station, desktop });
    }

    // 先枚举当前桌面，再遍历可访问的窗口站与桌面：托管进程可能运行在与调用方不同的桌面。
    public static List<object[]> Collect()
    {
        var rows = new List<object[]>();
        var seen = new HashSet<long>();
        EnumWindows((hWnd, lParam) => { AddRow(rows, seen, "", "", hWnd); return true; }, IntPtr.Zero);
        EnumWindowStations((station, p1) =>
        {
            if (station == null) return true;
            var winStation = OpenWindowStation(station, false, 0x0001 | 0x0002);
            if (winStation == IntPtr.Zero) return true;
            EnumDesktops(winStation, (desktop, p2) =>
            {
                if (desktop == null) return true;
                var desktopHandle = OpenDesktop(desktop, 0, false, 0x0040 | 0x0001);
                if (desktopHandle == IntPtr.Zero) return true;
                EnumDesktopWindows(desktopHandle, (hWnd, p3) => { AddRow(rows, seen, station, desktop, hWnd); return true; }, IntPtr.Zero);
                CloseDesktop(desktopHandle);
                return true;
            }, IntPtr.Zero);
            CloseWindowStation(winStation);
            return true;
        }, IntPtr.Zero);
        return rows;
    }

    public static string ClassOf(IntPtr hWnd)
    {
        var className = new StringBuilder(256);
        GetClassName(hWnd, className, className.Capacity);
        return className.ToString();
    }
}
'@
$appPrefix = $env:HC_VERIFY_APP_PREFIX
$processes = @(Get-CimInstance Win32_Process -Filter "Name='hypercortex-app.exe'" | Where-Object {
    $_.ExecutablePath -and $_.ExecutablePath.StartsWith($appPrefix, [System.StringComparison]::OrdinalIgnoreCase)
} | ForEach-Object {
    $mainHandle = [int64]0
    $mainClass = ''
    try {
        $process = Get-Process -Id $_.ProcessId -ErrorAction Stop
        $mainHandle = [int64]$process.MainWindowHandle
        if ($mainHandle -ne 0) { $mainClass = [HcWindowProbe]::ClassOf([IntPtr]$mainHandle) }
    } catch {
    }
    [pscustomobject]@{
        pid = [int]$_.ProcessId
        path = $_.ExecutablePath
        mainWindowHandle = $mainHandle
        mainWindowClass = $mainClass
    }
})
$appPids = @($processes | ForEach-Object { $_.pid })
$windows = @([HcWindowProbe]::Collect() | ForEach-Object {
    [pscustomobject]@{ pid = [int]$_[0]; handle = [int64]$_[1]; visible = [bool]$_[2]; className = [string]$_[3]; station = [string]$_[4]; desktop = [string]$_[5] }
} | Where-Object { $appPids -contains $_.pid })
$infraClasses = @('Tao Thread Event Target', 'IME', 'MSCTFIME UI')
$visibleAppWindows = @($windows | Where-Object { $_.visible -and ($infraClasses -notcontains $_.className) })
[pscustomobject]@{
    processes = $processes
    windows = $windows
    visibleAppWindowCount = $visibleAppWindows.Count
    visibleAppWindows = $visibleAppWindows
} | ConvertTo-Json -Depth 6 -Compress`

const WEBVIEW2_SCRIPT = String.raw`[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$ErrorActionPreference = 'Stop'
$marker = $env:HC_VERIFY_DATA_MARKER
$matches = @(Get-CimInstance Win32_Process -Filter "Name='msedgewebview2.exe'" | Where-Object {
    $_.CommandLine -and $_.CommandLine.IndexOf($marker, [System.StringComparison]::OrdinalIgnoreCase) -ge 0
} | ForEach-Object {
    [pscustomobject]@{ pid = [int]$_.ProcessId; commandLine = $_.CommandLine }
})
[pscustomobject]@{ count = $matches.Count; processes = $matches } | ConvertTo-Json -Depth 4 -Compress`

const RESIDUAL_PROCESS_SCRIPT = String.raw`[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$ErrorActionPreference = 'Stop'
$appPrefix = $env:HC_VERIFY_APP_PREFIX
$dataMarker = $env:HC_VERIFY_DATA_MARKER
$residual = @(Get-CimInstance Win32_Process | Where-Object {
    ($_.ExecutablePath -and $_.ExecutablePath.StartsWith($appPrefix, [System.StringComparison]::OrdinalIgnoreCase)) -or
    ($_.CommandLine -and $_.CommandLine.IndexOf($dataMarker, [System.StringComparison]::OrdinalIgnoreCase) -ge 0)
} | ForEach-Object {
    [pscustomobject]@{ pid = [int]$_.ProcessId; name = $_.Name; path = $_.ExecutablePath; commandLine = $_.CommandLine }
})
[pscustomobject]@{ count = $residual.Count; processes = $residual } | ConvertTo-Json -Depth 4 -Compress`

function fail(message) {
  throw new Error(message)
}

function parseArgs(argv) {
  const options = { appDir: '', buildIfMissing: false, inner: false, help: false }
  for (let index = 0; index < argv.length; index += 1) {
    const token = argv[index]
    if (token === '--app-dir') {
      const value = String(argv[index + 1] || '').trim()
      if (!value) fail('--app-dir 需要非空路径')
      options.appDir = value
      index += 1
      continue
    }
    if (token === '--build-if-missing') {
      options.buildIfMissing = true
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

function withTrailingSep(dir) {
  return dir.endsWith(path.sep) ? dir : `${dir}${path.sep}`
}

function resolveNodeCliEntry(command, relativeEntry) {
  if (process.platform !== 'win32') return ''
  const which = spawnSync('where.exe', [command], { encoding: 'utf8', windowsHide: true })
  if (which.status !== 0) return ''
  for (const line of String(which.stdout || '').split(/\r?\n/).map(value => value.trim()).filter(Boolean)) {
    const candidate = path.join(path.dirname(line), relativeEntry)
    if (fs.existsSync(candidate)) return candidate
  }
  return ''
}

function nodeCliSpec(command, relativeEntry, args) {
  const entry = resolveNodeCliEntry(command, relativeEntry)
  if (entry) return { command: process.execPath, args: [entry, ...args] }
  return { command, args }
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

async function waitForCondition(description, probe, timeoutMs = 30000, intervalMs = 250) {
  const deadline = Date.now() + timeoutMs
  let lastError = null
  while (Date.now() < deadline) {
    try {
      const value = await probe()
      if (value) return value
    } catch (error) {
      lastError = error
    }
    await new Promise(resolve => setTimeout(resolve, intervalMs))
  }
  const detail = lastError ? `；最后错误：${lastError.message || lastError}` : ''
  fail(`条件等待超时（${timeoutMs}ms）：${description}${detail}`)
}

async function runPowerShellJson(script, env) {
  const result = await runCaptured('powershell.exe', ['-NoProfile', '-NonInteractive', '-Command', script], {
    env: { ...process.env, ...env },
  })
  if (result.status !== 0) {
    fail(`PowerShell 探测失败（exit=${result.status}）：${result.stderr.trim() || result.output.trim()}`)
  }
  const text = result.stdout.trim()
  if (!text) fail('PowerShell 探测没有输出')
  try {
    return JSON.parse(text)
  } catch (error) {
    fail(`PowerShell 探测输出不是合法 JSON：${error.message}\n${text}`)
  }
}

function parseEvidenceDir(output) {
  const match = /^\s*evidence:\s*(.+?)\s*$/m.exec(output)
  return match ? match[1] : ''
}

function isAppPackageDir(dir) {
  return fs.existsSync(path.join(dir, APP_EXE_NAME)) && fs.existsSync(path.join(dir, BACKEND_EXE_NAME))
}

async function buildAppIfMissing() {
  console.log('[verify-desktop-silent] 未找到桌面应用包，执行 pnpm run build:app:dev……')
  const result = await runCaptured(process.env.ComSpec || 'cmd.exe', ['/d', '/s', '/c', 'pnpm run build:app:dev'], {
    tee: true,
  })
  if (result.status !== 0) fail(`pnpm run build:app:dev 失败（exit=${result.status}）`)
}

async function resolveAppDir(options) {
  if (options.appDir) {
    const dir = path.resolve(REPO_ROOT, options.appDir)
    if (!isAppPackageDir(dir)) fail(`--app-dir 不是有效应用包目录（缺少 ${APP_EXE_NAME} 或 ${BACKEND_EXE_NAME}）：${dir}`)
    return dir
  }
  const candidates = APP_PACKAGE_CANDIDATES.map(relative => path.join(REPO_ROOT, relative))
  const found = candidates.find(isAppPackageDir)
  if (found) return found
  if (options.buildIfMissing) {
    await buildAppIfMissing()
    const rebuilt = candidates.find(isAppPackageDir)
    if (rebuilt) return rebuilt
    fail(`构建后仍未找到应用包目录：${candidates.join('、')}`)
  }
  fail(`未找到桌面应用包目录：${candidates.join('、')}；可传 --build-if-missing`)
}

function fetchJson(url, timeoutMs = 5000) {
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), timeoutMs)
  return fetch(url, { signal: controller.signal, cache: 'no-store' })
    .then(async response => {
      if (!response.ok) throw new Error(`HTTP ${response.status}`)
      return response.json()
    })
    .finally(() => clearTimeout(timer))
}

function isAllowedPageUrl(url) {
  return ALLOWED_PAGE_PREFIXES.some(prefix => String(url || '').startsWith(prefix))
}

async function waitForCdpTargets(cdpPort) {
  await waitForCondition('CDP /json/version 就绪', async () => {
    try {
      const version = await fetchJson(`http://127.0.0.1:${cdpPort}/json/version`)
      return version && typeof version === 'object' ? version : null
    } catch {
      return null
    }
  }, 20000)

  return waitForCondition('CDP /json/list 出现应用页面目标', async () => {
    try {
      const targets = await fetchJson(`http://127.0.0.1:${cdpPort}/json/list`)
      if (!Array.isArray(targets)) return null
      const target = targets.find(entry => entry?.type === 'page' && isAllowedPageUrl(entry.url))
      return target || null
    } catch {
      return null
    }
  }, 30000)
}

async function verifySilentWindows(appDir) {
  const prefix = withTrailingSep(appDir)
  // 启动初期进程与窗口的可见状态可能瞬时不完整：先条件轮询到窗口树稳定，再做硬断言。
  const result = await waitForCondition('Win32 隐藏窗口树就绪', async () => {
    const probe = await runPowerShellJson(HIDDEN_WINDOW_SCRIPT, { HC_VERIFY_APP_PREFIX: prefix })
    const probeProcesses = Array.isArray(probe?.processes) ? probe.processes : []
    if (probeProcesses.length === 0) return null
    const probeWindows = Array.isArray(probe?.windows) ? probe.windows : []
    const hasTauriWindow = probeWindows.some(item => item?.className === 'Tauri Window')
    if (!hasTauriWindow) return null
    return Number(probe?.visibleAppWindowCount) === 0 ? probe : null
  }, 20000)
  const processes = Array.isArray(result?.processes) ? result.processes : []
  const windows = Array.isArray(result?.windows) ? result.windows : []
  const visibleAppWindowCount = Number(result?.visibleAppWindowCount)

  if (processes.length === 0) fail(`未找到运行中的 ${APP_EXE_NAME}（路径前缀 ${prefix}）`)
  if (visibleAppWindowCount !== 0) {
    fail(`存在 ${visibleAppWindowCount} 个可见应用窗口：${JSON.stringify(result?.visibleAppWindows)}`)
  }
  const infra = new Set(INFRA_WINDOW_CLASSES)
  for (const item of processes) {
    if (Number(item?.mainWindowHandle) !== 0 && !infra.has(String(item?.mainWindowClass || ''))) {
      fail(`进程 ${item?.pid} 的 MainWindowHandle 指向非基础设施窗口：${item?.mainWindowClass}`)
    }
  }
  const tauriWindows = windows.filter(item => item?.className === 'Tauri Window')
  if (tauriWindows.length === 0) fail('未枚举到 Tauri Window，无法确认窗口隐藏状态')
  if (tauriWindows.some(item => item?.visible)) fail('Tauri Window 仍处于可见状态')

  return {
    processCount: processes.length,
    visibleAppWindowCount,
    tauriWindowCount: tauriWindows.length,
    windows,
  }
}

async function verifyWebview2DataDir(dataDir) {
  const result = await runPowerShellJson(WEBVIEW2_SCRIPT, { HC_VERIFY_DATA_MARKER: dataDir })
  const count = Number(result?.count)
  if (!Number.isInteger(count) || count < 1) {
    fail(`未找到命令行指向租约数据目录的 msedgewebview2.exe：${dataDir}`)
  }
  return { count, processes: Array.isArray(result?.processes) ? result.processes : [] }
}

async function runPlaywrightCli(session, args, options = {}) {
  const spec = nodeCliSpec('playwright-cli', PLAYWRIGHT_CLI_ENTRY, [`-s=${session}`, ...args])
  return runCaptured(spec.command, spec.args, { cwd: options.cwd })
}

async function runChromeDevtoolsCli(args, options = {}) {
  const spec = nodeCliSpec('chrome-devtools', CHROME_DEVTOOLS_ENTRY, args)
  return runCaptured(spec.command, spec.args, { cwd: options.cwd })
}

function deriveSessionName(leaseId) {
  const safe = String(leaseId || '').replace(/[^A-Za-z0-9_-]/g, '-').replace(/-+/g, '-')
  return `${SESSION_PREFIX}-${safe || 'lease'}`
}

/**
 * 真机 CDP 主流程：接入真实 WebView2 页面，刷新后验证运行时与交互就绪。
 * 该函数会被序列化后交给 playwright-cli run-code 执行，因此必须自包含。
 */
async function desktopFlow(page, config) {
  const report = { checks: [], consoleErrors: [], pageErrors: [], inPageErrors: [], pageUrl: '' }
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
  const pickTargetPage = () => {
    const isAllowed = candidate => config.allowedPagePrefixes.some(prefix => candidate.url().startsWith(prefix))
    if (isAllowed(page)) return page
    return page.context().pages().find(isAllowed) || null
  }
  const installPageErrorListeners = async targetPage => {
    await targetPage.evaluate(() => {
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

  const targetPage = pickTargetPage()
  if (!targetPage) throw new Error('未找到应用页面（Playwright 接入的目标列表中没有 tauri.localhost）')
  report.pageUrl = targetPage.url()

  targetPage.on('console', message => {
    if (message.type() === 'error') report.consoleErrors.push(message.text())
  })
  targetPage.on('pageerror', error => {
    report.pageErrors.push(String(error && error.message ? error.message : error))
  })

  const internalsType = await targetPage.evaluate(() => typeof window.__TAURI_INTERNALS__)
  check('window.__TAURI_INTERNALS__ 为 object', internalsType === 'object', String(internalsType))

  const repoButton = targetPage.locator('button[aria-label="切换仓库"]')
  const initFailureDialog = targetPage.getByRole('dialog').filter({ hasText: '初始化失败' })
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
  await assertWorkspaceReady('接入后')

  // 重新装载页面以在本进程内完整观察一次加载期异常，再验证真机工作区仍就绪。
  await installPageErrorListeners(targetPage)
  await targetPage.reload({ waitUntil: 'domcontentloaded', timeout: 60000 })
  await installPageErrorListeners(targetPage)
  await assertWorkspaceReady('刷新后')
  check('刷新后默认仓库工作区仍就绪', true)

  await targetPage.screenshot({ path: config.screenshotPath, timeout: 30000 })

  const inPageErrors = await targetPage.evaluate(() => {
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

function collectPageEntries(value, out = []) {
  if (Array.isArray(value)) {
    for (const item of value) collectPageEntries(item, out)
    return out
  }
  if (value && typeof value === 'object') {
    const id = typeof value.pageId === 'number' ? value.pageId : (typeof value.id === 'number' ? value.id : null)
    if (id !== null && typeof value.url === 'string') out.push({ id, url: value.url })
    for (const item of Object.values(value)) collectPageEntries(item, out)
  }
  return out
}

function parseJsonLoose(text) {
  try {
    return JSON.parse(text)
  } catch {
    return null
  }
}

function collectConsoleErrorsFromPages(value, out = []) {
  if (Array.isArray(value)) {
    for (const item of value) collectConsoleErrorsFromPages(item, out)
    return out
  }
  if (value && typeof value === 'object') {
    const type = String(value.type || value.level || '').toLowerCase()
    if (type === 'error') {
      const text = String(value.text || value.message || value.description || '').trim()
      if (text) out.push(text)
    }
    for (const item of Object.values(value)) collectConsoleErrorsFromPages(item, out)
  }
  return out
}

async function runChromeDevtoolsDesktop(cdpPort, evidenceDir, screenshotPath) {
  const startResult = await runChromeDevtoolsCli(['start', `--browserUrl=http://127.0.0.1:${cdpPort}`], { cwd: evidenceDir })
  if (startResult.status !== 0) fail(`chrome-devtools start 失败：${startResult.output.trim()}`)
  try {
    const pageInfo = await waitForCondition('chrome-devtools 列出应用页面', async () => {
      const listed = await runChromeDevtoolsCli(['list_pages', '--output-format=json'], { cwd: evidenceDir })
      if (listed.status !== 0) return null
      const entries = collectPageEntries(parseJsonLoose(listed.stdout))
      return entries.find(entry => isAllowedPageUrl(entry.url)) || null
    }, 30000)

    const probeFunction = `() => {
      const button = document.querySelector('button[aria-label="切换仓库"]');
      return {
        tauri: typeof window.__TAURI_INTERNALS__ === 'object',
        repoReady: !!button && !button.disabled && getComputedStyle(button).display !== 'none' && getComputedStyle(button).visibility !== 'hidden',
        initFailure: document.body ? document.body.innerText.includes('初始化失败') : false,
        url: location.href
      };
    }`
    const probe = await waitForCondition('真机运行时与默认仓库工作区就绪', async () => {
      const evaluated = await runChromeDevtoolsCli([
        'evaluate_script', probeFunction,
        '--pageId', String(pageInfo.id),
        '--output-format=json',
      ], { cwd: evidenceDir })
      if (evaluated.status !== 0) return null
      const parsed = parseJsonLoose(evaluated.stdout)
      const value = extractFirstObject(parsed, candidate => typeof candidate.tauri === 'boolean')
      if (!value) return null
      if (value.initFailure) return { initFailure: true }
      return value.tauri && value.repoReady ? value : null
    }, 60000)
    if (probe.initFailure) fail('出现初始化失败弹窗')

    const consoleResult = await runChromeDevtoolsCli([
      'list_console_messages', String(pageInfo.id), '--output-format=json',
    ], { cwd: evidenceDir })
    const consoleErrors = consoleResult.status === 0
      ? collectConsoleErrorsFromPages(parseJsonLoose(consoleResult.stdout))
      : []

    const shot = await runChromeDevtoolsCli([
      'take_screenshot', String(pageInfo.id), `--filePath=${screenshotPath}`,
    ], { cwd: evidenceDir })
    if (shot.status !== 0) fail(`chrome-devtools 截图失败：${shot.output.trim()}`)

    return {
      ok: true,
      mode: 'chrome-devtools',
      checks: ['window.__TAURI_INTERNALS__ 为 object', '默认仓库工作区就绪'],
      pageUrl: probe.url,
      consoleErrors,
      pageErrors: [],
      inPageErrors: [],
    }
  } finally {
    await runChromeDevtoolsCli(['stop'], { cwd: evidenceDir })
  }
}

function extractFirstObject(value, predicate, seen = new Set()) {
  if (!value || typeof value !== 'object' || seen.has(value)) return null
  seen.add(value)
  if (!Array.isArray(value) && predicate(value)) return value
  if (Array.isArray(value)) {
    for (const item of value) {
      const found = extractFirstObject(item, predicate, seen)
      if (found) return found
    }
    return null
  }
  for (const item of Object.values(value)) {
    const found = extractFirstObject(item, predicate, seen)
    if (found) return found
  }
  return null
}

async function runDesktopRuntime(cdpPort, evidenceDir, leaseId) {
  const session = deriveSessionName(leaseId)
  const screenshotPath = path.join(evidenceDir, SCREENSHOT_FILE)
  const attach = await runPlaywrightCli(session, ['attach', `--cdp=http://127.0.0.1:${cdpPort}`], { cwd: evidenceDir })
  if (attach.status !== 0) {
    console.error(`[verify-desktop-silent] playwright attach 失败，回退 chrome-devtools：${attach.output.trim()}`)
    return runChromeDevtoolsDesktop(cdpPort, evidenceDir, screenshotPath)
  }
  try {
    const flowCode = `async page => (${desktopFlow.toString()})(page, ${JSON.stringify({
      screenshotPath,
      allowedPagePrefixes: ALLOWED_PAGE_PREFIXES,
    })})`
    const result = await runPlaywrightCli(session, ['--raw', 'run-code', flowCode], { cwd: evidenceDir })
    if (result.status !== 0) fail(`真机页面验收失败：${result.output.trim()}`)
    let report
    try {
      report = JSON.parse(result.stdout.trim())
    } catch (error) {
      fail(`无法解析真机页面验收结果：${error.message}\n${result.output.trim()}`)
    }
    if (report?.ok !== true) fail('真机页面验收未返回 ok: true')
    return { ...report, mode: 'playwright' }
  } finally {
    const detach = await runPlaywrightCli(session, ['detach'], { cwd: evidenceDir })
    if (detach.status !== 0) {
      console.error(`[verify-desktop-silent] playwright detach 失败：${detach.output.trim()}`)
    }
  }
}

async function runInner() {
  const cdpPort = readPort('EUCLI_INST_PORT_CDP')
  const tempDir = path.resolve(readRequiredEnv('EUCLI_INST_TEMP_DIR'))
  const dataDir = path.resolve(readRequiredEnv('EUCLI_INST_DATA_DIR'))
  const evidenceDir = path.resolve(readRequiredEnv('EUCLI_INST_EVIDENCE_DIR'))
  const leaseId = readRequiredEnv('EUCLI_INST_LEASE_ID')
  const appDir = path.join(tempDir, 'app')
  if (!fs.existsSync(evidenceDir)) fs.mkdirSync(evidenceDir, { recursive: true })

  const target = await waitForCdpTargets(cdpPort)
  const win32 = await verifySilentWindows(appDir)
  const webview2 = await verifyWebview2DataDir(dataDir)
  const runtime = await runDesktopRuntime(cdpPort, evidenceDir, leaseId)

  const report = {
    ok: true,
    suite: 'verify-desktop-silent',
    leaseId,
    leaseTempDir: tempDir,
    leaseDataDir: dataDir,
    appDir,
    cdpPort,
    cdpTargetUrl: target.url,
    screenshot: SCREENSHOT_FILE,
    generatedAt: new Date().toISOString(),
    win32,
    webview2,
    runtime,
    checks: [
      'CDP /json/version 与 /json/list 就绪',
      'Win32 可见应用窗口为 0',
      'Tauri Window 不可见',
      `WebView2 进程命令行指向租约数据目录（${webview2.count} 个）`,
      ...(runtime.checks || []),
    ],
  }
  const screenshotPath = path.join(evidenceDir, SCREENSHOT_FILE)
  if (!fs.existsSync(screenshotPath)) fail(`缺少真机截图：${screenshotPath}`)
  const screenshotSize = fs.statSync(screenshotPath).size
  if (screenshotSize <= SCREENSHOT_MIN_BYTES) fail(`真机截图过小（${screenshotSize} 字节）`)
  if (runtime.consoleErrors?.length) fail(`存在 console error：${JSON.stringify(runtime.consoleErrors.slice(0, 8))}`)
  const uncaught = [...(runtime.pageErrors || []), ...(runtime.inPageErrors || [])]
  if (uncaught.length) fail(`存在页面未捕获异常：${JSON.stringify(uncaught.slice(0, 8))}`)

  const reportPath = path.join(evidenceDir, REPORT_FILE)
  fs.writeFileSync(reportPath, `${JSON.stringify(report, null, 2)}\n`, 'utf8')
  console.log(`${INNER_REPORT_MARKER} ${reportPath}`)
}

function isTcpClosed(port) {
  return new Promise(resolve => {
    const socket = net.connect({ host: '127.0.0.1', port })
    let settled = false
    const finish = closed => {
      if (settled) return
      settled = true
      socket.destroy()
      resolve(closed)
    }
    socket.setTimeout(1500)
    socket.once('connect', () => finish(false))
    socket.once('timeout', () => finish(false))
    socket.once('error', () => finish(true))
  })
}

async function verifyNoResidualProcesses(leaseTempDir, leaseDataDir) {
  const prefix = withTrailingSep(path.join(leaseTempDir, 'app'))
  const result = await waitForCondition('残留进程清零', async () => {
    const probe = await runPowerShellJson(RESIDUAL_PROCESS_SCRIPT, {
      HC_VERIFY_APP_PREFIX: prefix,
      HC_VERIFY_DATA_MARKER: leaseDataDir,
    })
    const count = Number(probe?.count)
    if (!Number.isInteger(count)) fail('残留进程探测返回结构不合法')
    return count === 0 ? { count } : null
  }, 20000)
  return result.count
}

async function verifyCdpPortClosed(cdpPort) {
  await waitForCondition(`CDP 端口关闭（127.0.0.1:${cdpPort}）`, async () => (await isTcpClosed(cdpPort)) ? true : null, 20000)
}

async function verifyLeaseReleased(leaseId) {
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
  const appDir = await resolveAppDir(options)
  console.log(`[verify-desktop-silent] 应用包：${appDir}`)
  const result = await runCaptured('eucli-inst', [
    'run',
    '--manifest', MANIFEST,
    '--var', `app_dir=${appDir}`,
    '--', process.execPath, SCRIPT_PATH, '--inner',
  ], { tee: true })
  if (result.status !== 0) fail(`eucli-inst run 失败（exit=${result.status}）`)
  if (!result.output.includes('protect: clean')) fail('eucli-inst 输出缺少 protect: clean')
  if (!result.output.includes(INNER_REPORT_MARKER)) fail('eucli-inst 输出缺少内层报告标记')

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
  if (report?.ok !== true) fail(`${REPORT_FILE} 未标记 ok: true`)
  const screenshotPath = path.join(evidenceDir, SCREENSHOT_FILE)
  if (!fs.existsSync(screenshotPath)) fail(`缺少截图：${screenshotPath}`)
  if (fs.statSync(screenshotPath).size <= SCREENSHOT_MIN_BYTES) fail(`截图过小：${screenshotPath}`)

  const leaseTempDir = String(report.leaseTempDir || '')
  const leaseDataDir = String(report.leaseDataDir || '')
  const cdpPort = Number(report.cdpPort)
  if (!leaseTempDir || !leaseDataDir) fail('报告缺少租约目录信息')
  if (!Number.isInteger(cdpPort) || cdpPort < 1 || cdpPort > 65535) fail('报告缺少合法 CDP 端口')

  const residual = await verifyNoResidualProcesses(leaseTempDir, leaseDataDir)
  await verifyCdpPortClosed(cdpPort)
  if (report.leaseId) await verifyLeaseReleased(report.leaseId)

  console.log(`[verify-desktop-silent] PASS | lease=${report.leaseId} | evidence=${evidenceDir}`)
  console.log(`[verify-desktop-silent] silent-windows=0 | residual-processes=${residual} | cdp-port=${cdpPort}:closed | protection=clean`)
}

async function main() {
  let options
  try {
    options = parseArgs(process.argv.slice(2))
  } catch (error) {
    console.error(`[verify-desktop-silent] 参数错误：${error.message}`)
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
    console.error(`[verify-desktop-silent] FAIL：${error.message}`)
    process.exitCode = 1
  }
}

main()
