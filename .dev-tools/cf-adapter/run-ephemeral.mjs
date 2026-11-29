// eucli-run.json 的极薄隔离调度脚本：只用 Node 内置模块，不写任何磁盘文件。
import { spawnSync } from 'node:child_process'
import path from 'node:path'
import process from 'node:process'
import { fileURLToPath } from 'node:url'

const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..')
const ephemeralPrefix = '000-ephemeral/pkg-'
const testBranchPrefix = '000-ephemeral/test-'
const waitRounds = 6
const waitTimeoutSeconds = 300
const succeededState = 'succeeded'
const runningState = 'running'

function cmdQuote(value) {
  const raw = String(value)
  if (!raw) return '""'
  if (!/[\s"^&|<>%]/.test(raw)) return raw
  return `"${raw.replaceAll('%', '%%').replace(/["^]/g, m => `^${m}`)}"`
}

// Windows 上 eucli-cf 只有 .cmd shim，必须经 cmd.exe 解析，避免 spawn ENOENT。
function spawnCf(args, cwd, stdio) {
  if (process.platform === 'win32') {
    return spawnSync(
      process.env.ComSpec || 'cmd.exe',
      ['/d', '/s', '/c', ['eucli-cf.cmd', ...args].map(cmdQuote).join(' ')],
      { cwd, stdio, encoding: 'utf8', shell: false, windowsHide: true },
    )
  }
  return spawnSync('eucli-cf', args, { cwd, stdio, encoding: 'utf8', shell: false })
}

function assertSpawnOk(result, args) {
  if (result.error) throw result.error
  const status = result.status ?? 0
  if (status !== 0) {
    const detail = String(result.stdout || '').trim() || String(result.stderr || '').trim()
    throw new Error(`eucli-cf ${args.join(' ')} 失败（退出码 ${status}）: ${detail}`)
  }
  return result
}

function parseJsonOrNull(text) {
  try {
    return JSON.parse(text)
  } catch {
    return null
  }
}

function cfJson(args, cwd) {
  const result = spawnCf(args, cwd, ['ignore', 'pipe', 'pipe'])
  if (result.error) throw result.error
  const stdout = String(result.stdout || '').trim()
  const parsed = parseJsonOrNull(stdout)
  const status = result.status ?? 0
  if (status !== 0) {
    const reason = String(parsed?.reason || '').trim()
    throw new Error(`eucli-cf ${args.join(' ')} 失败（退出码 ${status}）: ${reason || stdout || String(result.stderr || '').trim()}`)
  }
  if (!parsed) throw new Error(`eucli-cf ${args.join(' ')} 输出不是合法 JSON: ${stdout}`)
  return parsed
}

function waitJob(jobId, cwd) {
  let job = cfJson(['wait', jobId, '--timeout', String(waitTimeoutSeconds)], cwd)
  for (let round = 1; job.state === runningState && round < waitRounds; round += 1) {
    job = cfJson(['wait', jobId, '--timeout', String(waitTimeoutSeconds)], cwd)
  }
  if (job.state !== succeededState) {
    throw new Error(`eucli-cf 作业 ${jobId} 未成功（state=${job.state}）: ${JSON.stringify(job.result ?? job)}`)
  }
  return job
}

function retireBranch(branch, cwd) {
  const job = cfJson(['branch', 'retire', branch], cwd)
  waitJob(job.id, cwd)
  process.stderr.write(`[cf-ephemeral] retired ${branch}\n`)
}

function createEphemeralBranch(name, cwd) {
  const job = cfJson(['branch', 'new', name], cwd)
  const created = waitJob(job.id, cwd)
  const branch = String(created.result?.branch || name)
  if (created.result?.depsStatus === 'failed') {
    retireBranch(branch, cwd)
    throw new Error(`临时分支 ${branch} 依赖准备失败（depsStatus=failed）`)
  }
  const worktree = String(created.result?.worktree || '')
  if (!worktree) {
    retireBranch(branch, cwd)
    throw new Error(`临时分支 ${branch} 未返回工作树路径`)
  }
  return { branch, worktree }
}

function execInBranch(branch, worktree, commandLine, { streamStdout = false } = {}) {
  const args = ['exec', '--branch', branch, '--', ...commandLine]
  const stdio = ['ignore', streamStdout ? 'inherit' : 'pipe', 'inherit']
  return spawnCf(args, worktree, stdio)
}

function emitLine(payload) {
  process.stdout.write(`${JSON.stringify(payload)}\n`)
}

function cmdPackage() {
  const name = `${ephemeralPrefix}${Date.now().toString(36)}-${process.pid}`
  const { branch, worktree } = createEphemeralBranch(name, repoRoot)
  try {
    const result = assertSpawnOk(
      execInBranch(branch, worktree, ['node', '.dev-tools/cf-adapter/index.mjs', 'package']),
      ['exec', branch, 'package'],
    )
    let parsed
    try {
      parsed = JSON.parse(String(result.stdout || '').trim())
    } catch {
      throw new Error(`包构建输出不是合法 JSON: ${String(result.stdout || '').trim()}`)
    }
    if (!parsed?.zipPath) throw new Error('包构建输出缺少 zipPath')
    emitLine({ ...parsed, branch })
  } catch (error) {
    retireBranch(branch, repoRoot)
    throw error
  }
}

function cmdPackageCleanup(targetBranch) {
  const retired = []
  if (targetBranch) {
    if (!targetBranch.startsWith(ephemeralPrefix)) {
      throw new Error(`拒绝退役非临时分支: ${targetBranch}`)
    }
    retireBranch(targetBranch, repoRoot)
    retired.push(targetBranch)
  } else {
    const status = cfJson(['status'], repoRoot)
    for (const entry of status.branches || []) {
      const name = String(entry?.name || '')
      if (!name.startsWith(ephemeralPrefix)) continue
      retireBranch(name, repoRoot)
      retired.push(name)
    }
  }
  emitLine({ status: 'ok', retired })
}

function cmdTest() {
  const name = `${testBranchPrefix}${Date.now().toString(36)}-${process.pid}`
  const { branch, worktree } = createEphemeralBranch(name, repoRoot)
  let exitCode = 1
  try {
    exitCode = execInBranch(branch, worktree, ['npm', 'run', 'test'], { streamStdout: true }).status ?? 1
  } finally {
    retireBranch(branch, repoRoot)
  }
  process.exit(exitCode)
}

function main() {
  const sub = process.argv[2]
  if (sub === 'package') {
    cmdPackage()
    return
  }
  if (sub === 'package-cleanup') {
    cmdPackageCleanup(String(process.argv[3] || '').trim())
    return
  }
  if (sub === 'test') {
    cmdTest()
    return
  }
  process.stderr.write(`未知临时调度子命令: ${sub || '(空)'}\n`)
  process.exit(1)
}

try {
  main()
} catch (error) {
  process.stderr.write(`[cf-ephemeral] ${String(error?.message || error)}\n`)
  process.exit(1)
}
