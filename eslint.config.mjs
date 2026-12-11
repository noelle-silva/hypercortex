// ESLint v9 Flat Config：TypeScript / React 常规规则 + 三条治理硬门禁。
// 历史清单由 TypeScript AST 对 src/ 非测试源码精确扫描生成，严禁改为目录通配符；
// 总数棘轮由 src/ui/contracts/governanceRatchet.contract.test.ts 锁定。
import js from '@eslint/js'
import tseslint from 'typescript-eslint'

const SOURCE_FILES = ['src/**/*.{ts,tsx}']
const TEST_FILES = ['src/**/*.test.{ts,tsx}', 'src/**/*.spec.{ts,tsx}']

// 受控 @tauri-apps/* 适配隔离：仅这 5 个既有文件允许直接导入 Tauri API。
export const CONTROLLED_TAURI_ADAPTER_FILES = [
  'src/gateway/index.ts',
  'src/services/localAssetFilePicker.ts',
  'src/services/pastedAssetUpload.ts',
  'src/ui/index.tsx',
  'src/externalLinkGuard.ts',
]

export const USE_EFFECT_HISTORY_FILES = [
  'src/facePlugins/html/AutoHeightHtmlIframe.tsx',
  'src/facePlugins/html/CodeMirrorCodeEditor.tsx',
  'src/facePlugins/html/HtmlFaceFullscreenDialog.tsx',
  'src/facePlugins/html/HtmlFaceIframe.tsx',
  'src/facePlugins/markdown/editView.tsx',
  'src/facePlugins/markdown/HyperCodeMirrorEditor.tsx',
  'src/facePlugins/markdown/MermaidDialog.tsx',
  'src/facePlugins/markdown/readView.tsx',
  'src/facePlugins/markdown/useMarkdownFaceRuntime.ts',
  'src/facePlugins/mindmap/MindmapCanvas.tsx',
  'src/ui/App.tsx',
  'src/ui/AssetDetailSession.tsx',
  'src/ui/AssetPoolPanel.tsx',
  'src/ui/assetPreview/EpubAssetReader.tsx',
  'src/ui/assetPreview/PdfAssetReader.tsx',
  'src/ui/assetPreview/PdfPageFrameView.tsx',
  'src/ui/assetPreview/useAssetReaderElementSize.ts',
  'src/ui/assetPreview/usePdfPageVisibility.ts',
  'src/ui/assetPreview/VideoAssetReader.tsx',
  'src/ui/assetPreview/WordAssetReader.tsx',
  'src/ui/ContextMenu.tsx',
  'src/ui/entity-icon/EntityIcon.tsx',
  'src/ui/entity-icon/EntityIconEditor.tsx',
  'src/ui/EntityInfoDialog.tsx',
  'src/ui/ExternalAccessSettingsPanel.tsx',
  'src/ui/face-settings/FaceNoteSettingsSection.tsx',
  'src/ui/FavoritesSidebarPanel.tsx',
  'src/ui/FavoritesTreePickerDialog.tsx',
  'src/ui/GlobalRelationGraphCanvas.tsx',
  'src/ui/index-page/IndexPickerDialog.tsx',
  'src/ui/index-page/MuuriGrid.tsx',
  'src/ui/index-page/useIndexLayoutEditor.ts',
  'src/ui/index-page/useIndexPageActions.tsx',
  'src/ui/index.tsx',
  'src/ui/menuSubmenu.tsx',
  'src/ui/note-detail/NoteConflictDialog.tsx',
  'src/ui/note-version-history/NoteVersionHistoryDialog.tsx',
  'src/ui/NoteDetailSession.tsx',
  'src/ui/NoteLocalRelationGraphDialog.tsx',
  'src/ui/noteScrollMemory.ts',
  'src/ui/preview/ImageDialog.tsx',
  'src/ui/QuickSearchPopover.tsx',
  'src/ui/quickSearchSession.ts',
  'src/ui/repo-management/PermanentDeleteRepoDialog.tsx',
  'src/ui/repo-management/RepoTrashPanel.tsx',
  'src/ui/RepoCacheSettingsPanel.tsx',
  'src/ui/RepoSwitcher.tsx',
  'src/ui/scrollMemory.ts',
  'src/ui/ShortcutSettingsPanel.tsx',
  'src/ui/sidebar-preview/AssetPreviewPane.tsx',
  'src/ui/sidebar-preview/NotePreviewSurface.tsx',
  'src/ui/sidebar-preview/useSidebarHoldPreview.ts',
  'src/ui/TrashPanel.tsx',
  'src/ui/TrashSettingsPanel.tsx',
  'src/ui/useAppCommandDispatch.ts',
  'src/ui/useAppSettings.ts',
  'src/ui/useAssetPoolSessions.tsx',
  'src/ui/useAssetThumbnailLoader.ts',
  'src/ui/useAssetUploadTasks.ts',
  'src/ui/useClipboardFilesPaste.ts',
  'src/ui/useExternalChangeSync.ts',
  'src/ui/useFavoritesSidebarDnd.ts',
  'src/ui/useFavoritesWorkspace.ts',
  'src/ui/useGlobalShortcuts.ts',
  'src/ui/useNoteCardMenus.tsx',
  'src/ui/useNoteDetailFaceContent.ts',
  'src/ui/useNoteDetailReferences.ts',
  'src/ui/useNoteIndex.ts',
  'src/ui/useNoteSessionHandles.ts',
  'src/ui/useNoteSessions.tsx',
  'src/ui/useOpenTabsPointerDnd.ts',
  'src/ui/useOpenTabsSortableDnd.ts',
  'src/ui/usePageNavigation.ts',
  'src/ui/useRefIndex.ts',
  'src/ui/useRepoStateBootstrap.tsx',
  'src/ui/useRepoWorkspaceActions.ts',
  'src/ui/useRepoWorkspaceState.ts',
  'src/ui/useTabWorkspaceSidebarState.ts',
  'src/ui/useTabWorkspaceSidebarWorkspaceActions.ts',
  'src/ui/workspaceDnd.tsx',
]

export const TIMER_HISTORY_FILES = [
  'src/facePlugins/html/CodeMirrorCodeEditor.tsx',
  'src/facePlugins/html/HtmlFaceFullscreenDialog.tsx',
  'src/facePlugins/markdown/HyperCodeMirrorEditor.tsx',
  'src/facePlugins/markdown/HyperCodeMirrorWidgets.tsx',
  'src/facePlugins/markdown/MermaidDialog.tsx',
  'src/facePlugins/markdown/render/engine.ts',
  'src/facePlugins/mindmap/MindmapCanvas.tsx',
  'src/gateway/backgroundClient.ts',
  'src/gateway/toast.ts',
  'src/services/pastedAssetUpload.ts',
  'src/ui/assetPreview/PdfAssetReader.tsx',
  'src/ui/FavoritesSidebarPanel.tsx',
  'src/ui/GlobalRelationGraphCanvas.tsx',
  'src/ui/index-page/MuuriGrid.tsx',
  'src/ui/noteScrollMemory.ts',
  'src/ui/preview/ImageDialog.tsx',
  'src/ui/QuickSearchPopover.tsx',
  'src/ui/quickSearchSession.ts',
  'src/ui/scrollMemory.ts',
  'src/ui/sidebar-preview/useSidebarHoldPreview.ts',
  'src/ui/useAssetPoolSessions.tsx',
  'src/ui/useAssetUploadTasks.ts',
  'src/ui/useFavoritesSidebarDnd.ts',
  'src/ui/useGlobalShortcuts.ts',
  'src/ui/useOpenTabsPointerDnd.ts',
  'src/videoPlayer/index.ts',
]

// 同时出现在两份历史清单中的文件：两类限制都无法单独放行，整体关闭调用限制；
// 其用量仍由治理棘轮单测的总数基线兜底。
const BOTH_HISTORY_FILES = USE_EFFECT_HISTORY_FILES.filter((file) => TIMER_HISTORY_FILES.includes(file))
const USE_EFFECT_ONLY_FILES = USE_EFFECT_HISTORY_FILES.filter((file) => !TIMER_HISTORY_FILES.includes(file))
const TIMER_ONLY_FILES = TIMER_HISTORY_FILES.filter((file) => !USE_EFFECT_HISTORY_FILES.includes(file))

const USE_EFFECT_MESSAGE =
  '禁止新增 useEffect：优先改为渲染期派生计算、用 key 重置组件状态、在事件回调中执行副作用；确需订阅外部数据源时使用 useSyncExternalStore，或封装为受控底层适配钩子。'
const TIMER_MESSAGE = '禁止新增原生定时器：请使用既有调度/节流封装，避免散落的 setTimeout / setInterval / requestAnimationFrame / requestIdleCallback。'

// 调用层与导入层双重拦截：裸调用、成员调用（如 React.useEffect / window.setTimeout）与具名导入都会命中；
// 不使用 no-restricted-imports 的 importNames，以免误伤 `import * as React from 'react'` 之类的命名空间导入。
const USE_EFFECT_SELECTORS = [
  { selector: "CallExpression[callee.name='useEffect']", message: USE_EFFECT_MESSAGE },
  { selector: "CallExpression[callee.property.name='useEffect']", message: USE_EFFECT_MESSAGE },
  {
    selector: "ImportDeclaration[source.value='react'] > ImportSpecifier[imported.name='useEffect']",
    message: USE_EFFECT_MESSAGE,
  },
]
const TIMER_SELECTORS = ['setTimeout', 'setInterval', 'requestAnimationFrame', 'requestIdleCallback'].flatMap(
  (name) => [
    { selector: `CallExpression[callee.name='${name}']`, message: TIMER_MESSAGE },
    { selector: `CallExpression[callee.property.name='${name}']`, message: TIMER_MESSAGE },
  ],
)

const TAURI_IMPORT_PATTERN = {
  group: ['@tauri-apps/*'],
  message: '受控适配隔离：仅允许在既有受控适配文件中直接导入 @tauri-apps/*。',
}

// 内建面插件导入隔离：同级面插件之间禁止互引，共享能力下沉到共享契约或宿主公共层。
const FACE_PLUGIN_IDS = ['html', 'markdown', 'mindmap']
const FACE_PLUGIN_RELATIVE_PREFIXES = ['..', '../..', '../../..']

function buildSiblingImportPattern(pluginId, siblingId) {
  const group = [
    ...FACE_PLUGIN_RELATIVE_PREFIXES.flatMap((prefix) => [
      `${prefix}/${siblingId}`,
      `${prefix}/${siblingId}/*`,
    ]),
    `**/facePlugins/${siblingId}`,
    `**/facePlugins/${siblingId}/**`,
  ]
  return {
    group,
    message: `面插件导入隔离：禁止 ${pluginId} 面插件直接导入同级 ${siblingId} 面插件；共享能力请下沉到共享契约或宿主公共层。`,
  }
}

const FACE_PLUGIN_ISOLATION_CONFIGS = FACE_PLUGIN_IDS.map((pluginId) => ({
  files: [`src/facePlugins/${pluginId}/**/*.{ts,tsx}`],
  rules: {
    'no-restricted-imports': [
      'error',
      {
        patterns: [
          TAURI_IMPORT_PATTERN,
          ...FACE_PLUGIN_IDS.filter((siblingId) => siblingId !== pluginId).map((siblingId) =>
            buildSiblingImportPattern(pluginId, siblingId),
          ),
        ],
      },
    ],
  },
}))

export default tseslint.config(
  {
    ignores: [
      'dist/**',
      'dist-app/**',
      'node_modules/**',
      'src-tauri/**',
      'backend-go/**',
      'hyp-cli/**',
      '.tmp/**',
      'scripts/**',
    ],
  },
  {
    files: SOURCE_FILES,
    extends: [js.configs.recommended, ...tseslint.configs.recommended],
    linterOptions: {
      reportUnusedDisableDirectives: 'off',
    },
    rules: {
      '@typescript-eslint/no-explicit-any': 'off',
      '@typescript-eslint/no-unused-vars': [
        'error',
        {
          argsIgnorePattern: '^_',
          varsIgnorePattern: '^_',
          caughtErrorsIgnorePattern: '^_',
          destructuredArrayIgnorePattern: '^_',
        },
      ],
      'no-empty': ['error', { allowEmptyCatch: true }],
    },
  },
  {
    files: SOURCE_FILES,
    ignores: TEST_FILES,
    rules: {
      'no-restricted-imports': ['error', { patterns: [TAURI_IMPORT_PATTERN] }],
      'no-restricted-syntax': ['error', ...USE_EFFECT_SELECTORS, ...TIMER_SELECTORS],
    },
  },
  {
    files: CONTROLLED_TAURI_ADAPTER_FILES,
    rules: {
      'no-restricted-imports': 'off',
    },
  },
  ...FACE_PLUGIN_ISOLATION_CONFIGS,
  {
    files: USE_EFFECT_ONLY_FILES,
    rules: {
      'no-restricted-syntax': ['error', ...TIMER_SELECTORS],
    },
  },
  {
    files: TIMER_ONLY_FILES,
    rules: {
      'no-restricted-syntax': ['error', ...USE_EFFECT_SELECTORS],
    },
  },
  {
    files: BOTH_HISTORY_FILES,
    rules: {
      'no-restricted-syntax': 'off',
    },
  },
)
