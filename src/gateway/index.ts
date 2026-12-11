import { createAccessService } from '../services/accessService'
import { createAssetsService } from '../services/assetsService'
import { createChangesService } from '../services/changesService'
import { createFavoritesService } from '../services/favoritesService'
import { createIconsService } from '../services/iconsService'
import { createMetadataService } from '../services/metadataService'
import { createNotesService } from '../services/notesService'
import { createRefsService } from '../services/refsService'
import { createRepoStateService } from '../services/repoStateService'
import { createReposService } from '../services/reposService'
import { createSearchService } from '../services/searchService'
import { createTrashService } from '../services/trashService'
import { invoke } from '@tauri-apps/api/core'
import { getCurrentWindow } from '@tauri-apps/api/window'
import { createBackgroundClient } from './backgroundClient'
import { createClipboardGateway } from './clipboardGateway'
import { createHostGateway } from './hostGateway'
import { bindRepoScope } from './repoScope'
import { HyperCortexRpc } from '../shared/rpcMethods'
import type { BackgroundClient } from './backgroundClient'
import type { DataDirStatus, HyperCortexGateway, LegacyDataImportResult } from './types'

const TAURI_INTERNALS_PROPERTY = '__TAURI_INTERNALS__'
const DEV_ENDPOINT_ROUTE = '/__hypercortex_dev_endpoint'

export type HyperCortexDevEndpoint = {
  url: string
  token: string
  dataDir: string
}

/** 是否运行在真实 Tauri 宿主中：浏览器开发服务器没有该内部对象。 */
export function isTauriRuntime(): boolean {
  if (typeof window === 'undefined') return false
  const internals = (window as unknown as Record<string, unknown>)[TAURI_INTERNALS_PROPERTY]
  return typeof internals === 'object' && internals !== null
}

// 浏览器开发桥接只在 Vite 开发期且非 Tauri 宿主时生效；正式构建会把它裁掉。
function isDevBrowserBridge(): boolean {
  return import.meta.env.DEV && !isTauriRuntime()
}

/** 读取 Vite 开发期只读桥接端点的后台地址与凭据。 */
export async function readHyperCortexDevEndpoint(): Promise<HyperCortexDevEndpoint> {
  const response = await fetch(DEV_ENDPOINT_ROUTE, { cache: 'no-store' })
  if (!response.ok) throw new Error(`开发桥接端点不可用：HTTP ${response.status}`)
  const payload = await response.json() as Partial<HyperCortexDevEndpoint> | null
  const url = String(payload?.url || '')
  const token = String(payload?.token || '')
  const dataDir = String(payload?.dataDir || '')
  if (!url || !token) throw new Error('开发桥接端点返回缺少 url 或 token')
  return { url, token, dataDir }
}

/** 浏览器开发桥接的数据目录状态：目录由租约托管，必然可写。 */
export async function readHyperCortexDevDataDirStatus(): Promise<DataDirStatus> {
  const endpoint = await readHyperCortexDevEndpoint()
  return {
    dataDir: endpoint.dataDir,
    defaultDataDir: endpoint.dataDir,
    configuredDataDir: endpoint.dataDir,
    writable: true,
    error: null,
  }
}

let gatewayCache: HyperCortexGateway | null = null
let gatewayPromise: Promise<HyperCortexGateway> | null = null

// 共享传输：后台连接全局一份，仓库作用域通过按仓库绑定的客户端表达。
type GatewayTransport = { baseApi: any; background: BackgroundClient }
let sharedTransport: GatewayTransport | null = null

export async function createHyperCortexGateway(): Promise<HyperCortexGateway> {
  const baseApi = createHyperCortexAppHostApi()
  const background = await createBackgroundClient(baseApi)
  sharedTransport = { baseApi, background }
  return assembleHyperCortexGateway(sharedTransport, '')
}

// createRepoScopedGateway 为具体仓库创建专属网关：
// 现场内所有仓库作用域请求固定解析到该仓库，多个现场并存时互不串仓。
export function createRepoScopedGateway(repoId: string): HyperCortexGateway {
  const id = String(repoId || '').trim()
  if (!id) throw new Error('仓库标识不能为空')
  if (!sharedTransport) throw new Error('HyperCortex 网关尚未创建')
  return assembleHyperCortexGateway(sharedTransport, id)
}

// 外壳网关不绑定仓库：仓库作用域请求快速失败，从结构上禁止无归属的写入。
function assembleHyperCortexGateway(transport: GatewayTransport, repoId: string): HyperCortexGateway {
  const scopedBackground = bindRepoScope(transport.background, repoId)
  const hostApi = withAppHostMethods(transport.baseApi, transport.background)
  const host = createHostGateway(hostApi, scopedBackground)
  const clipboard = createClipboardGateway(hostApi)

  return {
    host,
    clipboard,
    repos: createReposService(scopedBackground),
    access: createAccessService(scopedBackground),
    refs: createRefsService(scopedBackground),
    changes: createChangesService(scopedBackground),
    search: createSearchService(scopedBackground),
    metadata: createMetadataService(scopedBackground),
    notes: createNotesService(scopedBackground),
    assets: createAssetsService(scopedBackground),
    icons: createIconsService(scopedBackground),
    favorites: createFavoritesService(scopedBackground),
    repoState: createRepoStateService(scopedBackground),
    trash: createTrashService(scopedBackground),
  }
}

function withAppHostMethods(baseApi: any, background: BackgroundClient) {
  return {
    ...baseApi,
    host: {
      ...(baseApi.host || {}),
      getDataDirStatus: () => (
        isDevBrowserBridge()
          ? readHyperCortexDevDataDirStatus()
          : invoke<DataDirStatus>('data_dir_status')
      ),
      pickDataDir: () => invoke<DataDirStatus | null>('pick_data_dir'),
      importLegacyData: async (): Promise<LegacyDataImportResult | null> => {
        const selection = await invoke<{ dir: string } | null>('pick_legacy_data_dir')
        const dir = String(selection?.dir || '').trim()
        if (!dir) return null
        const result = await background.invoke<Omit<LegacyDataImportResult, 'sourceDir'>>(HyperCortexRpc.host.importLegacyData, { dir })
        return { sourceDir: dir, ...result }
      },
    },
  }
}

function createHyperCortexAppHostApi() {
  return {
    __meta: { runtime: 'ui', appId: 'hypercortex' },
    background: {
      endpoint: async () => {
        const endpoint = isDevBrowserBridge()
          ? await readHyperCortexDevEndpoint()
          : await invoke<{ url: string; token: string }>('backend_endpoint')
        return {
          mode: 'direct',
          transport: 'local-websocket',
          protocolVersion: 1,
          url: endpoint.url,
          token: endpoint.token,
        }
      },
    },
    ui: {
      startDragging: () => getCurrentWindow().startDragging(),
    },
    host: {
      back: () => getCurrentWindow().hide(),
      writeClipboardText: (text: string) => invoke('write_clipboard_text', { text: String(text ?? '') }),
    },
  }
}

export async function getHyperCortexGateway(): Promise<HyperCortexGateway> {
  if (gatewayCache) return gatewayCache
  if (!gatewayPromise) gatewayPromise = createHyperCortexGateway()
  gatewayCache = await gatewayPromise
  return gatewayCache
}

export function resetHyperCortexGateway() {
  gatewayCache = null
  gatewayPromise = null
}

export type { AccessService, DataDirStatus, HyperCortexAccessKey, HyperCortexAccessKeyInput, HyperCortexAccessState, HyperCortexDeletedRepo, HyperCortexGateway, HyperCortexRepo, HyperCortexTrashItem, LegacyDataImportResult } from './types'
