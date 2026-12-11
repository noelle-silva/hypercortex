import fs from 'node:fs'
import path from 'node:path'
import ts from 'typescript'

/**
 * 治理棘轮的源码契约扫描：用 TypeScript AST 精确统计生产源码中的
 * useEffect 调用、原生定时器调用与 Tauri 受控适配导入。
 * 只做扫描与计数，不读写业务数据，供 contract 测试与后续治理脚本复用。
 */

// 受控 @tauri-apps/* 适配隔离：仅这些既有文件允许直接导入 Tauri API。
export const CONTROLLED_TAURI_ADAPTER_FILES = [
  'src/gateway/index.ts',
  'src/services/localAssetFilePicker.ts',
  'src/services/pastedAssetUpload.ts',
  'src/ui/index.tsx',
  'src/externalLinkGuard.ts',
]

const TAURI_MODULE_PREFIX = '@tauri-apps/'
const NATIVE_TIMER_NAMES = new Set([
  'setTimeout',
  'setInterval',
  'requestAnimationFrame',
  'requestIdleCallback',
])

export type SourceContractScanResult = {
  /** 生产源码文件（仓库相对、POSIX 分隔），不含测试与类型声明。 */
  sourceFiles: string[]
  useEffectCallCount: number
  timerCallCount: number
  /** 出现 @tauri-apps/* 静态或动态导入的文件（仓库相对、POSIX 分隔）。 */
  tauriImportFiles: string[]
}

function isProductionSourceFile(filePath: string): boolean {
  if (!/\.(ts|tsx)$/.test(filePath)) return false
  if (/\.(test|spec)\.(ts|tsx)$/.test(filePath)) return false
  if (/\.d\.ts$/.test(filePath)) return false
  return true
}

function collectSourceFiles(dir: string, out: string[] = []): string[] {
  const entries = fs.readdirSync(dir, { withFileTypes: true })
  for (const entry of entries) {
    const entryPath = path.join(dir, entry.name)
    if (entry.isDirectory()) {
      collectSourceFiles(entryPath, out)
    } else if (entry.isFile() && isProductionSourceFile(entry.name)) {
      out.push(entryPath)
    }
  }
  return out
}

function toRepoPath(repoRoot: string, filePath: string): string {
  return path.relative(repoRoot, filePath).split(path.sep).join('/')
}

function calleeName(expression: ts.Expression): string | null {
  if (ts.isIdentifier(expression)) return expression.text
  if (ts.isPropertyAccessExpression(expression)) return expression.name.text
  return null
}

function tauriSpecifierOf(node: ts.Node): string | null {
  if (ts.isImportDeclaration(node) || ts.isExportDeclaration(node)) {
    const specifier = node.moduleSpecifier
    if (specifier && ts.isStringLiteral(specifier)) return specifier.text
    return null
  }
  if (ts.isCallExpression(node) && node.expression.kind === ts.SyntaxKind.ImportKeyword) {
    const [argument] = node.arguments
    if (argument && ts.isStringLiteralLike(argument)) return argument.text
  }
  return null
}

function scriptKindOf(filePath: string): ts.ScriptKind {
  return filePath.endsWith('.tsx') ? ts.ScriptKind.TSX : ts.ScriptKind.TS
}

/**
 * 扫描仓库 `src/`：生产源码文件数、useEffect 调用总数、原生定时器调用总数，
 * 以及 @tauri-apps/* 导入分布。任何结构异常直接抛出，不做静默兜底。
 */
export function scanSourceContracts(repoRoot: string): SourceContractScanResult {
  const srcDir = path.join(repoRoot, 'src')
  let srcStat: fs.Stats
  try {
    srcStat = fs.statSync(srcDir)
  } catch {
    throw new Error(`源码目录不存在：${srcDir}`)
  }
  if (!srcStat.isDirectory()) throw new Error(`源码路径不是目录：${srcDir}`)

  const sourceFiles = collectSourceFiles(srcDir)
    .map((filePath) => toRepoPath(repoRoot, filePath))
    .sort((a, b) => a.localeCompare(b))

  let useEffectCallCount = 0
  let timerCallCount = 0
  const tauriImportFiles = new Set<string>()

  for (const relativePath of sourceFiles) {
    const absolutePath = path.join(repoRoot, relativePath)
    const sourceFile = ts.createSourceFile(
      relativePath,
      fs.readFileSync(absolutePath, 'utf8'),
      ts.ScriptTarget.Latest,
      true,
      scriptKindOf(absolutePath),
    )

    const visit = (node: ts.Node): void => {
      if (ts.isCallExpression(node)) {
        const name = calleeName(node.expression)
        if (name === 'useEffect') useEffectCallCount += 1
        if (name !== null && NATIVE_TIMER_NAMES.has(name)) timerCallCount += 1
      }
      const tauriSpecifier = tauriSpecifierOf(node)
      if (tauriSpecifier !== null && tauriSpecifier.startsWith(TAURI_MODULE_PREFIX)) {
        tauriImportFiles.add(relativePath)
      }
      ts.forEachChild(node, visit)
    }
    visit(sourceFile)
  }

  return {
    sourceFiles,
    useEffectCallCount,
    timerCallCount,
    tauriImportFiles: [...tauriImportFiles].sort((a, b) => a.localeCompare(b)),
  }
}
