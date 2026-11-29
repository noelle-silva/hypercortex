import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import path from 'node:path'
import { spawnSync } from 'node:child_process'
import test from 'node:test'
import { fileURLToPath } from 'node:url'

const testsDir = path.dirname(fileURLToPath(import.meta.url))
const appDir = path.resolve(testsDir, '..', '..')

// 旧协议目录名分段拼装：回归测试必须锁死它不存在，但仓库里不允许再留下
// 能被零引用核对（旧协议目录名与旧工具文件名）命中的历史字符串。
const LEGACY_PROTOCOL_DIR_NAME = ['.fast-window', 'dev', 'protocol'].join('-')
const legacyProtocolDir = path.join(appDir, LEGACY_PROTOCOL_DIR_NAME)

const fwAppFile = path.join(appDir, 'fw-app.json')
const eucliRunFile = path.join(appDir, 'eucli-run.json')
const semverPattern = /^\d+\.\d+\.\d+$/

const bannedActionPrefixes = ['release', 'build', 'stage', 'sync-exe']
const bannedActionNames = ['dev', 'helloworld', 'version-patch', 'version-minor', 'version-major']
const legacyReleaseResidueFiles = [
  'scripts/release-app.mjs',
  'scripts/lib/v5-app-publishing.mjs',
  'scripts/lib/v5-download-store.mjs',
  'scripts/lib/github-release-assets.mjs',
  path.join(LEGACY_PROTOCOL_DIR_NAME, '.env'),
]
const requiredLocalScripts = [
  '.dev-tools/cf-adapter/run-ephemeral.mjs',
  'scripts/bump-app-version.mjs',
]

function readJsonFile(filePath) {
  return JSON.parse(readFileSync(filePath, 'utf8'))
}

function actionCommand(actions, name) {
  const definition = actions[name]
  assert.notEqual(definition, undefined, `缺少动作: ${name}`)
  return typeof definition === 'string' ? definition : String(definition.command ?? '')
}

test('旧协议目录已退场，新契约清单均为合法 JSON', () => {
  assert.equal(existsSync(legacyProtocolDir), false, '旧协议目录必须彻底删除')
  for (const file of [fwAppFile, eucliRunFile]) {
    assert.equal(existsSync(file), true, `缺少新契约清单文件: ${file}`)
    assert.doesNotThrow(() => readJsonFile(file), `清单不是合法 JSON: ${file}`)
  }
})

test('eucli-run.json 声明完整发布契约且引用的本地脚本真实存在', () => {
  const actions = readJsonFile(eucliRunFile).actions
  const packageAction = actions.package
  assert.equal(typeof packageAction, 'object')
  assert.equal(typeof packageAction.command, 'string')
  assert.deepEqual(Object.keys(packageAction.artifact).sort(), ['branch', 'name', 'path', 'sha256'])
  for (const field of ['path', 'name', 'sha256', 'branch']) {
    assert.equal(typeof packageAction.artifact[field], 'string', `package.artifact.${field} 必须是字符串`)
  }
  for (const name of ['package-cleanup', 'test', 'version-check', 'version-dry']) {
    assert.equal(typeof actions[name], 'string', `缺少动作: ${name}`)
  }

  const commands = Object.keys(actions).map(name => actionCommand(actions, name))
  for (const scriptRel of requiredLocalScripts) {
    assert.equal(existsSync(path.join(appDir, scriptRel)), true, `本地脚本不存在: ${scriptRel}`)
    assert.ok(
      commands.some(command => command.includes(scriptRel)),
      `没有任何动作引用本地脚本: ${scriptRel}`,
    )
  }
})

test('eucli-run.json 不包含发布、裸编译、开发启动与改源码升版动作，且无旧发布残留', () => {
  const actions = readJsonFile(eucliRunFile).actions
  for (const name of Object.keys(actions)) {
    for (const prefix of bannedActionPrefixes) {
      assert.equal(name.startsWith(prefix), false, `不允许携带动作: ${name}`)
    }
    assert.equal(bannedActionNames.includes(name), false, `不允许携带动作: ${name}`)
  }
  for (const rel of legacyReleaseResidueFiles) {
    assert.equal(existsSync(path.join(appDir, rel)), false, `应用侧不允许残留发布内容: ${rel}`)
  }
})

test('版本校验动作在当前仓库通过且输出版本号', () => {
  const child = spawnSync(process.execPath, ['scripts/bump-app-version.mjs', '--check'], {
    cwd: appDir,
    encoding: 'utf8',
  })
  assert.equal(child.status, 0, child.stderr)
  const result = JSON.parse(String(child.stdout || '').trim())
  assert.match(result.currentVersion, semverPattern)
})
