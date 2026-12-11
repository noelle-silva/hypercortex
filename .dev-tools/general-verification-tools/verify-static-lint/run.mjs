#!/usr/bin/env node
/**
 * 统一静态检查原子：串行执行 TypeScript、ESLint、双 Go 模块 golangci-lint 与 Rust clippy，
 * 任一失败立即非零退出。纯 Node ESM，零第三方依赖。
 *
 * 用法：node run.mjs [--rust-test]
 *
 * Rust 检查带零污染保护：
 *   - 启动前快照 src-tauri/gen/schemas/*.json，结束后精确恢复被改写文件并删除新生成文件；
 *   - dist/index.html 与后端 sidecar 缺失时创建最小临时占位，结束后删除自建占位与空目录；
 *   - 默认 src-tauri/target 路径过长且未显式设置 CARGO_TARGET_DIR 时改道系统临时目录。
 */
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { spawnSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'

const SCRIPT_DIR = path.dirname(fileURLToPath(import.meta.url))
const DEFAULT_ROOT = path.resolve(SCRIPT_DIR, '..', '..', '..')
const APP_MANIFEST_FILE = 'fw-app.json'
const RUST_MANIFEST = path.join('src-tauri', 'Cargo.toml')
const SCHEMA_DIR = path.join('src-tauri', 'gen', 'schemas')
const TARGET_DIR_MAX_LENGTH = 100
const BACKEND_SIDECAR_PREFIX = 'hypercortex-backend'
const PLACEHOLDER_INDEX_HTML = '<!doctype html><html><head><meta charset="utf-8"><title>placeholder</title></head><body></body></html>\n'

const USAGE = `用法：node run.mjs [选项]

选项：
  --rust-test  跳过静态检查，仅执行 Rust 测试（复用同一套零污染保护）
  -h, --help   显示本帮助

默认模式依次执行 5 项静态检查：
  1. pnpm run typecheck
  2. pnpm run lint
  3. backend-go：golangci-lint config verify + run
  4. hyp-cli：golangci-lint config verify + run
  5. src-tauri：cargo clippy --all-targets -- -D warnings

退出码：全部通过 0，检查失败 1，参数或环境错误 2。`

function isFile(candidate) {
  try {
    return fs.statSync(candidate).isFile()
  } catch {
    return false
  }
}

/**
 * 解析命令行参数；纯函数，不做文件系统访问。
 */
export function parseArgs(argv) {
  const options = { rustTest: false, help: false }
  for (const token of argv) {
    if (token === '--rust-test') {
      options.rustTest = true
      continue
    }
    if (token === '-h' || token === '--help') {
      options.help = true
      continue
    }
    throw new Error(`未知参数：${token}`)
  }
  return options
}

/**
 * 校验目标目录确为本仓库根：fw-app.json 形状合法，且双 Go 模块与 Rust 清单齐备。
 */
export function assertRepoRoot(root) {
  const resolvedRoot = path.resolve(root)
  let rootStat
  try {
    rootStat = fs.statSync(resolvedRoot)
  } catch {
    throw new Error(`仓库根目录不存在：${resolvedRoot}`)
  }
  if (!rootStat.isDirectory()) throw new Error(`仓库根路径不是目录：${resolvedRoot}`)

  const appManifestPath = path.join(resolvedRoot, APP_MANIFEST_FILE)
  if (!isFile(appManifestPath)) throw new Error(`缺少 ${APP_MANIFEST_FILE}：${resolvedRoot}`)
  let manifest
  try {
    manifest = JSON.parse(fs.readFileSync(appManifestPath, 'utf8'))
  } catch (error) {
    throw new Error(`${APP_MANIFEST_FILE} 不是合法 JSON：${error.message}`)
  }
  if (manifest?.type !== 'desktop-app') {
    throw new Error(`${APP_MANIFEST_FILE} 的 type 必须为 desktop-app`)
  }
  for (const key of ['id', 'name']) {
    if (typeof manifest[key] !== 'string' || manifest[key].trim() === '') {
      throw new Error(`${APP_MANIFEST_FILE} 缺少非空字符串字段 ${key}`)
    }
  }

  for (const moduleDir of ['backend-go', 'hyp-cli']) {
    const configPath = path.join(resolvedRoot, moduleDir, '.golangci.yml')
    if (!isFile(configPath)) throw new Error(`缺少 ${moduleDir}/.golangci.yml：${resolvedRoot}`)
  }
  if (!isFile(path.join(resolvedRoot, RUST_MANIFEST))) {
    throw new Error(`缺少 ${RUST_MANIFEST}：${resolvedRoot}`)
  }
  return { root: resolvedRoot, manifest }
}

// Windows 下 pnpm 是 .cmd 脚本，必须经由 cmd.exe 解释执行。
function resolveSpawnSpec(command, args) {
  if (process.platform === 'win32' && command === 'pnpm') {
    return {
      command: process.env.ComSpec || 'cmd.exe',
      args: ['/d', '/s', '/c', ['pnpm.cmd', ...args].map(quoteCmdArg).join(' ')],
    }
  }
  return { command, args }
}

function quoteCmdArg(value) {
  if (value === '') return '""'
  if (!/[\s"^&|<>()%!]/.test(value)) return value
  return `"${value.replaceAll('"', '""')}"`
}

function runCommand(command, args, { cwd, env = process.env }) {
  const spec = resolveSpawnSpec(command, args)
  const result = spawnSync(spec.command, spec.args, { cwd, env, stdio: 'inherit', shell: false })
  if (result.error) throw result.error
  return result.status ?? 1
}

function runGoLint(moduleDir) {
  const configPath = path.join(moduleDir, '.golangci.yml')
  const verifyCode = runCommand('golangci-lint', ['config', 'verify', '--config', configPath], { cwd: moduleDir })
  if (verifyCode !== 0) return verifyCode
  return runCommand(
    'golangci-lint',
    ['run', '--config', configPath, '--max-issues-per-linter=0', '--max-same-issues=0', './...'],
    { cwd: moduleDir },
  )
}

/**
 * 读取 Rust 宿主三元组，用于定位后端 sidecar 占位文件。
 */
export function resolveHostTriple() {
  const result = spawnSync('rustc', ['-vV'], { encoding: 'utf8' })
  if (result.error) throw new Error(`无法执行 rustc：${result.error.message}`)
  if (result.status !== 0) throw new Error(`rustc -vV 失败：${(result.stderr || '').trim()}`)
  const match = /^host:\s*(\S+)$/m.exec(result.stdout)
  if (!match) throw new Error('rustc -vV 未输出 host 三元组')
  return match[1]
}

/**
 * 创建 Rust 检查所需的最小临时占位；只补缺失项，绝不触碰既有真实产物。
 */
export function createRustPlaceholders(root) {
  const created = { files: [], dirs: [] }

  const distDir = path.join(root, 'dist')
  const distIndex = path.join(distDir, 'index.html')
  if (!isFile(distIndex)) {
    const distExisted = fs.existsSync(distDir)
    fs.mkdirSync(distDir, { recursive: true })
    if (!distExisted) created.dirs.push(distDir)
    fs.writeFileSync(distIndex, PLACEHOLDER_INDEX_HTML)
    created.files.push(distIndex)
  }

  const binariesDir = path.join(root, 'src-tauri', 'binaries')
  const sidecar = path.join(binariesDir, `${BACKEND_SIDECAR_PREFIX}-${resolveHostTriple()}.exe`)
  if (!isFile(sidecar)) {
    const binariesExisted = fs.existsSync(binariesDir)
    fs.mkdirSync(binariesDir, { recursive: true })
    if (!binariesExisted) created.dirs.push(binariesDir)
    fs.writeFileSync(sidecar, '')
    created.files.push(sidecar)
  }
  return created
}

function removeDirIfEmpty(dir) {
  try {
    if (fs.existsSync(dir) && fs.readdirSync(dir).length === 0) fs.rmdirSync(dir)
  } catch (error) {
    console.error(`[verify-static-lint] 清理临时目录失败：${dir}（${error.message}）`)
  }
}

/**
 * 删除本次自建的占位文件与空目录；倒序清理以便子目录先于父目录移除。
 */
export function removeRustPlaceholders(created) {
  for (const file of created.files) {
    try {
      fs.rmSync(file, { force: true })
    } catch (error) {
      console.error(`[verify-static-lint] 清理临时占位失败：${file}（${error.message}）`)
    }
  }
  for (const dir of [...created.dirs].reverse()) removeDirIfEmpty(dir)
}

function isJsonFile(dir, entry) {
  return entry.isFile() && entry.name.endsWith('.json')
}

/**
 * 快照 gen/schemas 下的原始字节，并记录目录是否原本存在。
 */
export function snapshotSchemas(root) {
  const dir = path.join(root, SCHEMA_DIR)
  const snapshot = { dir, genDir: path.dirname(dir), existed: fs.existsSync(dir), genExisted: fs.existsSync(path.dirname(dir)), files: new Map() }
  if (!snapshot.existed) return snapshot
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (!isJsonFile(dir, entry)) continue
    const absolute = path.join(dir, entry.name)
    snapshot.files.set(absolute, fs.readFileSync(absolute))
  }
  return snapshot
}

/**
 * 精确恢复 schema 快照：改写或删除的原始文件按字节还原，本次新生成的 JSON 直接删除；
 * 快照前不存在的目录在清空后移除。
 */
export function restoreSchemas(snapshot) {
  const { dir } = snapshot
  if (fs.existsSync(dir)) {
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
      if (!isJsonFile(dir, entry)) continue
      const absolute = path.join(dir, entry.name)
      if (!snapshot.files.has(absolute)) fs.rmSync(absolute, { force: true })
    }
    for (const [absolute, original] of snapshot.files) {
      const current = fs.existsSync(absolute) ? fs.readFileSync(absolute) : null
      if (current !== null && current.equals(original)) continue
      fs.writeFileSync(absolute, original)
    }
    if (!snapshot.existed) removeDirIfEmpty(dir)
  }
  if (!snapshot.genExisted) removeDirIfEmpty(snapshot.genDir)
}

/**
 * 默认 target 路径过长时改道系统临时目录；外部显式设置的 CARGO_TARGET_DIR 优先。
 */
export function resolveRustEnv(root, env = process.env) {
  const resolved = { ...env }
  const targetDir = path.join(root, 'src-tauri', 'target')
  if (targetDir.length > TARGET_DIR_MAX_LENGTH && !resolved.CARGO_TARGET_DIR) {
    resolved.CARGO_TARGET_DIR = path.join(os.tmpdir(), 'hypercortex-cargo-target')
  }
  return resolved
}

/**
 * 在零污染保护下执行 Rust 检查或测试。
 */
export function runRustStep(root, rustTest) {
  const schemaSnapshot = snapshotSchemas(root)
  let placeholders = { files: [], dirs: [] }
  try {
    placeholders = createRustPlaceholders(root)
    const args = rustTest
      ? ['test', '--manifest-path', RUST_MANIFEST]
      : ['clippy', '--manifest-path', RUST_MANIFEST, '--all-targets', '--', '-D', 'warnings']
    return runCommand('cargo', args, { cwd: root, env: resolveRustEnv(root) })
  } finally {
    try {
      restoreSchemas(schemaSnapshot)
    } finally {
      removeRustPlaceholders(placeholders)
    }
  }
}

function runStaticStep(name, action) {
  console.log(`[verify-static-lint] 开始：${name}`)
  const code = action()
  if (code !== 0) {
    console.error(`FAIL | ${name} | exit=${code}`)
    return false
  }
  console.log(`PASS | ${name}`)
  return true
}

function main() {
  let options
  try {
    options = parseArgs(process.argv.slice(2))
  } catch (error) {
    console.error(`[verify-static-lint] 参数错误：${error.message}`)
    console.error(USAGE)
    process.exitCode = 2
    return
  }
  if (options.help) {
    console.log(USAGE)
    return
  }

  try {
    const { root } = assertRepoRoot(DEFAULT_ROOT)
    const steps = options.rustTest
      ? [{ name: 'rust-test', action: () => runRustStep(root, true) }]
      : [
          { name: 'typecheck', action: () => runCommand('pnpm', ['run', 'typecheck'], { cwd: root }) },
          { name: 'lint', action: () => runCommand('pnpm', ['run', 'lint'], { cwd: root }) },
          { name: 'backend-go', action: () => runGoLint(path.join(root, 'backend-go')) },
          { name: 'hyp-cli', action: () => runGoLint(path.join(root, 'hyp-cli')) },
          { name: 'src-tauri', action: () => runRustStep(root, false) },
        ]
    let passed = 0
    for (const step of steps) {
      if (!runStaticStep(step.name, step.action)) {
        console.error(`[verify-static-lint] ${passed}/${steps.length} PASS | 失败于 ${step.name}`)
        process.exitCode = 1
        return
      }
      passed += 1
    }
    console.log(`[verify-static-lint] ${passed}/${steps.length} PASS | root=${root}`)
  } catch (error) {
    console.error(`[verify-static-lint] 错误：${error.message}`)
    process.exitCode = 2
  }
}

const invokedDirectly = process.argv[1] !== undefined
  && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)
if (invokedDirectly) main()
