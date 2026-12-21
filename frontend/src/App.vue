<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { storeToRefs } from 'pinia'
import { WindowFullscreen, WindowIsFullscreen, WindowUnfullscreen } from '../wailsjs/runtime/runtime'
import { bindings, BridgeError, call, confirmForget, explanation, onAnswer, onAutoCommit, onCaptureHotkey, onClose, onEditorWindow, previewForget, type app, type index as indexModels, type vault } from './bridge'
import { useWorkspace, uniqueDocumentViews, type Tab } from './features/workspace/store'
import WorkspaceSetsDialog from './features/workspace/WorkspaceSetsDialog.vue'
import { useWorkspaceDialog } from './features/workspace/dialog'
import { useWorkspaceTransition } from './features/workspace/transition'
import WorkspaceTree from './features/explorer/WorkspaceTree.vue'
import AreaPane from './features/editor/AreaPane.vue'
import VisualPreview from './features/preview/VisualPreview.vue'
import DiagramViewer from './features/preview/DiagramViewer.vue'
import { useDiagramViewerStore } from './features/preview/diagramViewer'
import RendererSettings from './features/preview/RendererSettings.vue'
import GitPanel from './features/git/GitPanel.vue'
import { useGit } from './features/git/store'
import { isMarkdown, visualEngine } from './features/preview/formats'
import SearchDialog from './features/search/SearchDialog.vue'
import NoteLinks from './features/search/NoteLinks.vue'
import GraphView from './features/knowledge/GraphView.vue'
import TagCloudView from './features/knowledge/TagCloudView.vue'
import CollectionsView from './features/knowledge/CollectionsView.vue'
import ProblemsView from './features/knowledge/ProblemsView.vue'
import { useNavigation } from './features/navigation/store'
import { useBookmarks } from './features/navigation/bookmarks'
import { useLinkPreview } from './features/navigation/linkPreview'
import BookmarksDialog from './features/navigation/BookmarksDialog.vue'
import LinkPreviewPopover from './features/navigation/LinkPreviewPopover.vue'
import WritingDialog from './features/writing/WritingDialog.vue'
import { useWriting, type FormatPreview } from './features/writing/store'
import HistoryDialog from './features/history/HistoryDialog.vue'
import { useIndexStatus } from './features/search/indexStatus'
import AssistantPanel from './features/assistant/AssistantPanel.vue'
import { useAssistant } from './features/assistant/store'
import DiagnosticsPanel from './features/diagnostics/DiagnosticsPanel.vue'
import AutoSaveSettings from './features/settings/AutoSaveSettings.vue'
import RefactorCommands from './features/refactor/RefactorCommands.vue'
import RefactorDialog from './features/refactor/RefactorDialog.vue'
import { useRefactor } from './features/refactor/store'
import CommandPalette from './features/commands/CommandPalette.vue'
import CommandMenu from './features/commands/CommandMenu.vue'
import { APP_COMMANDS, createCommandRegistry, type CommandContext, type CommandResult, type PaletteCommand } from './features/commands/catalog'
import {
  DOCUMENT_MARKDOWN_ONLY_COMMANDS, MENU_SHORT_LABELS, MENU_TITLE_HINTS, MODE_COMMANDS, MODE_LABELS,
  MODE_SHORT_LABELS, OVERVIEW_MENU_SECTIONS, INSERT_MENU_SECTIONS, documentMenuSections, modeCommandFromValue,
  projectMenuSections, type ActionMenuItem, type ActionMenuSection, type MenuSectionDefinition,
} from './features/commands/menus'
import { createMenuController, type MenuId } from './features/commands/menuController'
import TemplateDialog from './features/templates/TemplateDialog.vue'
import NotesSettings from './features/settings/NotesSettings.vue'
import AttachmentSettings from './features/settings/AttachmentSettings.vue'
import ExportDialog from './features/export/ExportDialog.vue'
import PrivacySettings from './features/settings/PrivacySettings.vue'
import { useExport } from './features/export/store'
import {
  attachmentOperation, attachmentSourceName, chooseAttachmentFiles, importAttachment, markdownAttachmentLink,
  readFileBase64, resolveVaultPath, type AttachmentSettingsView, type AttachmentUsageView, type AttachmentView,
} from './features/attachments/api'
import AttachmentPanel from './features/attachments/AttachmentPanel.vue'
import AttachmentCard from './features/attachments/AttachmentCard.vue'
import ImageParamsDialog from './features/editor/ImageParamsDialog.vue'
import PdfViewer from './features/preview/PdfViewer.vue'
import {
  applyImageParams, occurrenceAt, scanImageOccurrences, type ImageOccurrence, type ImageParams,
} from './features/editor/imageParams'
import QuickCaptureDialog from './features/capture/QuickCaptureDialog.vue'
import { acknowledgeCapture, captureCall, openToday as requestOpenToday } from './features/notes/api'
import atlasIcon from './assets/atlas-icon.png'
import BasesBuilder from './features/bases/BasesBuilder.vue'
import BasesView from './features/bases/BasesView.vue'
import { formatQueryBlock } from './features/bases/block'
import type { BaseDefinition } from './features/bases/format'

const store = useWorkspace()
const refactor = useRefactor()
const diagramViewer = useDiagramViewerStore()
const { active, recent, tabs, areas, focusedAreaId, activeKey, current, folders, selectedFolder, sidebarWidth, assistantWidth, error, notice, recovery, switching } = storeToRefs(store)
const { locked: workspaceLocked, run: runWorkspaceTransition } = useWorkspaceTransition(switching, store.setAutoSavePaused)
const assistant = useAssistant()
const { settings: assistantSettings } = storeToRefs(assistant)
const assistantOpen = ref(false)
const assistantFullscreen = ref(false)
const assistantPanel = useTemplateRef('assistantPanel')
const assistantToggle = useTemplateRef('assistantToggle')
const git = useGit()
const navigation = useNavigation()
const bookmarks = useBookmarks()
const linkPreview = useLinkPreview()
const writing = useWriting()
const exportStore = useExport()
const { settings: gitSettings, status: gitStatus, autoCommitLabel, autoCommitJob } = storeToRefs(git)
const gitOpen = ref(false)
const gitDirty = computed(() => tabs.value.filter(tab => tab.dirty || tab.pendingCell || tab.saving || tab.uncertain))
async function saveAllForGit() {
  for (const tab of [...tabs.value]) {
    if ((tab.dirty || tab.pendingCell || tab.uncertain) && !tab.base.readOnly) await store.save(tab)
  }
}
const documentMode = computed(() => {
  const tab = current.value
  if (gitSettings.value?.readOnly || (tab?.mode === 'live' && (tab.base.readOnly || !isMarkdown(tab.path)))) return 'read'
  return tab?.mode
})
const paneRefs = ref(new Map<string, InstanceType<typeof AreaPane>>())
function setPaneRef(areaId: string, instance: InstanceType<typeof AreaPane> | null) {
  if (instance) paneRefs.value.set(areaId, instance)
  else paneRefs.value.delete(areaId)
}
const editor = computed(() => paneRefs.value.get(focusedAreaId.value))
const topbarEl = useTemplateRef<HTMLElement>('topbar')
const documentPanelEl = useTemplateRef<HTMLElement>('documentPanel')
const projectMenu = useTemplateRef<{ focusTrigger: () => void }>('projectMenu')
const overviewMenu = useTemplateRef<{ focusTrigger: () => void }>('overviewMenu')
const insertMenu = useTemplateRef<{ focusTrigger: () => void }>('insertMenu')
const documentMenu = useTemplateRef<{ focusTrigger: () => void }>('documentMenu')
const modeMenu = useTemplateRef<{ focusTrigger: () => void }>('modeMenu')
const topbarWidth = ref(typeof window === 'undefined' ? 1280 : window.innerWidth)
const documentPanelWidth = ref(typeof window === 'undefined' ? 1000 : window.innerWidth)
const topbarCompact = computed(() => topbarWidth.value < 1000)
const docModeCompact = computed(() => documentPanelWidth.value < 900)
const docInsertInDocument = computed(() => documentPanelWidth.value < 600)
const docTiny = computed(() => documentPanelWidth.value < 400)
let topbarObserver: ResizeObserver | undefined
let documentPanelObserver: ResizeObserver | undefined
const dialog = useTemplateRef('dialog')
const chooseFolder = useTemplateRef('chooseFolder')
const forgetting = ref(false)
const explorerOpen = ref(true)
const recoveryOpen = ref(false)
const diagnosticsOpen = ref(false)
const commandsOpen = ref(false)
const refactorOpen = ref(false)
const refactorInitialOperation = ref('replace')
const paletteOpen = ref(false)
const paletteToken = ref('')
const workspacesOpen = ref(false)
const bookmarksOpen = ref(false)
const writingOpen = ref(false)
const historyOpen = ref(false)
const writingCount = computed(() => writing.lintFindings.length +
  (writing.spellEnabled ? writing.spellFindings.length : 0))
const zen = ref(false)
interface ZenSnapshot {
  explorerOpen: boolean
  assistantOpen: boolean
  assistantFullscreen: boolean
  sidebarWidth: number
  assistantWidth: number
  noteLinksOpen: boolean
  attachmentsPanelOpen: boolean
  recoveryOpen: boolean
  overview?: 'graph' | 'tags' | 'collections' | 'problems'
  inspectedImage?: vault.Node
  inspectedAttachment?: vault.Node
  wasFullscreen: boolean
}
let zenSnapshot: ZenSnapshot | undefined
let zenReturnFocus: HTMLElement | null = null
const templateOpen = ref(false)
const templateContext = ref<{ sourceText: string; selection: string; parentPath: string }>()
const refactorTitle = ref('Предпросмотр изменений')
const refactorConfirmLabel = ref('Применить')
const inspectedImage = ref<vault.Node>()
const inspectedAttachment = ref<vault.Node>()
interface ImageParamsFormState {
  tabKey: string
  start: number
  end: number
  originalText: string
  editSeq: number
  baseRevision: string
  occurrence: ImageOccurrence
  width: number
  caption: string
}
const imageForm = ref<ImageParamsFormState>()
const imageFormError = ref('')
const pdfTarget = ref<{ key: string; node: vault.Node; revision?: string }>()
const attachmentsPanelOpen = ref(false)
const attachmentBatch = ref<AttachmentBatch>()
const tree = useTemplateRef<{ focusPath: (path: string) => void }>('tree')
const imageEngine = computed(() => inspectedImage.value && visualEngine(inspectedImage.value.path) === 'svg' ? 'svg' : 'image')
const rendererSettingsOpen = ref(false)
const autoSaveSettingsOpen = ref(false)
const notesSettingsOpen = ref(false)
const attachmentSettingsOpen = ref(false)
const exportOpen = ref(false)
const exportMode = ref<'note' | 'site'>('note')
const privacySettingsOpen = ref(false)
const exportDialog = useTemplateRef<{ noteSaved: () => void; noteSaveFailed: (message: string) => void }>('exportDialog')
const captureOpen = ref(false)
const captureSending = ref(false)
const captureDialog = useTemplateRef('captureDialog')
const captureDefaultDestination = computed(() => store.notesSettings?.settings.captureDestination ?? '')
const canExportNote = computed(() => !!current.value && !current.value.missing && isMarkdown(current.value.path))
const exportNote = computed(() => {
  const tab = current.value
  if (!tab) return undefined
  return {
    fileId: tab.fileId, path: tab.path, name: tab.path.split('/').at(-1) ?? tab.path,
    dirty: tab.dirty || !!tab.pendingCell || tab.saving || tab.uncertain,
  }
})
const exportFolderId = computed(() => selectedFolder.value || active.value?.rootId || '')
const exportFolderPath = computed(() => {
  if (!selectedFolder.value || !active.value || selectedFolder.value === active.value.rootId) return '.'
  for (const folder of Object.values(store.folders)) {
    const item = folder.items.find(candidate => candidate.id === selectedFolder.value && candidate.kind === 'directory')
    if (item) return item.path
  }
  return ''
})
const renderEpoch = ref(0)
const basesCreateOpen = ref(false)
const basesCreateError = ref('')
const basesCreateDefinition = ref<BaseDefinition>()
const basesCreateTabKey = ref('')
function openBasesCreate() {
  const tab = current.value
  if (!tab || tab.base.readOnly || gitSettings.value?.readOnly || !isMarkdown(tab.path)) return
  if (!commitCurrentTable()) return
  basesCreateError.value = ''
  basesCreateTabKey.value = tab.key
  basesCreateDefinition.value = {
    from: exportFolderPath.value || '.',
    select: [{ field: 'name' }],
    view: { type: 'TABLE' },
  }
  basesCreateOpen.value = true
}
function applyBasesCreate(payload: { definition: BaseDefinition; text: string }) {
  const tab = tabs.value.find(candidate => candidate.key === basesCreateTabKey.value)
  if (!tab) {
    basesCreateError.value = 'Целевая вкладка закрыта. Блок не вставлен.'
    return
  }
  if (tab.base.readOnly || gitSettings.value?.readOnly) {
    basesCreateError.value = 'Документ доступен только для чтения.'
    return
  }
  if (tab.pendingCell) {
    basesCreateError.value = 'Подтвердите или отмените правку ячейки в целевой заметке.'
    return
  }
  if (!store.insertQueryBlock(tab.key, formatQueryBlock(payload.text))) {
    basesCreateError.value = 'Не удалось вставить блок: буфер заметки изменился или недоступен для записи.'
    return
  }
  basesCreateOpen.value = false
  basesCreateDefinition.value = undefined
  basesCreateTabKey.value = ''
  focusInsertReturn()
}
function cancelBasesCreate() {
  basesCreateOpen.value = false
  basesCreateDefinition.value = undefined
  basesCreateTabKey.value = ''
  basesCreateError.value = ''
  focusInsertReturn()
}
function focusInsertReturn() {
  void nextTick(() => {
    if (current.value && isMarkdown(current.value.path) && !docInsertInDocument.value) insertMenu.value?.focusTrigger()
    else if (current.value) documentMenu.value?.focusTrigger()
  })
}
const searchMode = ref<'search' | 'names' | 'filters' | 'tag'>()
const selectedTag = ref('')
const noteLinksOpen = ref(false)
const overview = ref<'graph' | 'tags' | 'collections' | 'problems'>()
const graphCenterId = ref('')
const currentFavorite = computed(() => !!current.value && isMarkdown(current.value.path) && navigation.isFavorite(current.value.path))
const graphCenterPath = computed(() => graphCenterId.value && current.value?.fileId === graphCenterId.value ? current.value.path : '')
const graphFolders = computed(() => Object.values(folders.value)
  .flatMap(folder => folder.items)
  .filter(node => node.kind === 'directory')
  .sort((left, right) => left.path.localeCompare(right.path, 'ru')))
const choices = ref<app.LinkedTarget[]>([])
const choicesAreaId = ref<string>()
const wikiChoice = ref<{ tabKey: string; fragment: string; saved?: boolean }>()
const linkRequests = new Map<string, number>()
function nextLinkRequest(areaId = focusedAreaId.value) {
  const next = (linkRequests.get(areaId) ?? 0) + 1
  linkRequests.set(areaId, next)
  return next
}
function currentLinkRequest(areaId = focusedAreaId.value) {
  return linkRequests.get(areaId) ?? 0
}
watch(overview, () => { nextLinkRequest() }, { flush: 'sync' })
watch([() => active.value?.sessionId, activeKey, focusedAreaId], ([session, key, area], [previousSession, previousKey, previousArea]) => {
  if (session !== previousSession) {
    linkRequests.clear()
    nextLinkRequest(area)
  } else if (area === previousArea && key !== previousKey) {
    nextLinkRequest(area)
  }
  choices.value = []
  choicesAreaId.value = undefined
  wikiChoice.value = undefined
}, { flush: 'sync' })
const canInsertChoice = computed(() => !wikiChoice.value?.saved && wikiChoice.value?.tabKey === current.value?.key &&
  current.value && !current.value.base.readOnly && new Set(choices.value.map(item => item.node.path)).size > 1)
const { status: indexStatus, snapshot: refreshIndex } = useIndexStatus(computed(() => active.value?.sessionId ?? ''))
const overviewIndexKey = computed(() => (indexStatus.value?.available ?? false) + ':' + (indexStatus.value?.code ?? ''))
const previewEpoch = computed(() => renderEpoch.value + (indexStatus.value?.generation ?? 0))
watch(() => active.value?.sessionId, id => {
  if (zen.value) {
    zen.value = false
    applyWindowFullscreen(zenSnapshot?.wasFullscreen === true)
    zenSnapshot = undefined
    zenReturnFocus = null
  }
  diagramViewer.close()
  overview.value = undefined
  graphCenterId.value = ''
  navigation.bind(id ?? '')
  if (!id) navigation.clear()
  linkPreview.hide()
  void bookmarks.bind(id ?? '')
  bookmarksOpen.value = false
  writingOpen.value = false
  historyOpen.value = false
  if (id) void writing.bind(id, active.value?.vaultId ?? id)
  else writing.reset()
  selectedTag.value = ''
  searchMode.value = undefined
  rendererSettingsOpen.value = false
  autoSaveSettingsOpen.value = false
  notesSettingsOpen.value = false
  attachmentSettingsOpen.value = false
  exportOpen.value = false
  privacySettingsOpen.value = false
  exportStore.bind(id ?? '')
  attachmentBatch.value = undefined
  attachmentsPanelOpen.value = false
  inspectedAttachment.value = undefined
  imageForm.value = undefined
  imageFormError.value = ''
  pdfTarget.value = undefined
  captureOpen.value = false
  captureSending.value = false
  hotkeySession = id ?? ''
  hotkeyHandledSeq = 0
  deferredHotkeyCall = undefined
  diagnosticsOpen.value = false
  commandsOpen.value = false
  workspacesOpen.value = false
  basesCreateOpen.value = false
  basesCreateDefinition.value = undefined
  basesCreateError.value = ''
  refactorOpen.value = false
  templateOpen.value = false
  templateContext.value = undefined
  void refactor.discard(id ?? '')
  gitOpen.value = false
  git.bind(id ?? '')
  assistantOpen.value = false
  assistantFullscreen.value = false
  if (assistant.sessionId !== (id ?? '')) {
    assistant.bind(id ?? '', id ? active.value?.layout?.assistantDraft : undefined)
  }
  if (id) void checkHotkeyCall()
})
const indexLabel = computed(() => {
  if (!active.value) return 'Папка не выбрана'
  if (!active.value.fts5) return 'SQLite FTS5 недоступен'
  const state = indexStatus.value
  if (!state) return 'Индекс запускается'
  if (state.running) return state.state === 'rebuilding' ? 'Перестройка индекса' : 'Индекс обновляется'
  if (state.state === 'cancelled') return 'Индексация отменена'
  if (state.code === 'INDEX_CORRUPT') return 'Требуется перестройка индекса'
  if (state.code === 'INDEX_SCHEMA') return 'Индекс создан более новой версией'
  if (state.state === 'error') return 'Индекс недоступен'
  return state.partial ? 'Индекс частичный' : 'Индекс готов'
})
const { modal, name, selected, ask, answer } = useWorkspaceDialog(dialog)
const savingEol = ref<'LF' | 'CRLF'>('LF')
const editorState = computed(() => {
  const tab = current.value
  if (!tab) return undefined
  return store.state(tab)
})
const content = computed(() => editorState.value?.doc.toString() ?? '')
const recoveryCount = computed(() => (recovery.value?.drafts.length ?? 0) + (recovery.value?.uncertain.length ?? 0) + (recovery.value?.unreadable ?? 0))

let unsubscribe: (() => void) | undefined
let unsubscribeAnswer: (() => void) | undefined
let unsubscribeAutoCommit: (() => void) | undefined
let unsubscribeHotkey: (() => void) | undefined
let unsubscribeEditorWindow: (() => void) | undefined
let ticker: ReturnType<typeof setInterval> | undefined
let hotkeySession = ''
let hotkeyHandledSeq = 0
let deferredHotkeyCall: { sessionId: string; seq: number } | undefined
const hotkeyModalOpen = computed(() => !!modal.value || gitOpen.value || diagnosticsOpen.value ||
  commandsOpen.value || refactorOpen.value || rendererSettingsOpen.value || autoSaveSettingsOpen.value ||
  notesSettingsOpen.value || attachmentSettingsOpen.value || exportOpen.value || privacySettingsOpen.value ||
  templateOpen.value || searchMode.value !== undefined || forgetting.value || paletteOpen.value ||
  workspacesOpen.value || bookmarksOpen.value || writingOpen.value || historyOpen.value ||
  !!assistant.review || !!assistant.continuity || !!assistant.exportPreview || !!pdfTarget.value || !!imageForm.value || !!attachmentBatch.value?.running)

async function ensureInputSettled(items: Tab[], reason: string): Promise<boolean> {
  for (;;) {
    const settled = await store.settleInput(items, reason)
    if (settled.ok) return true
    if (settled.reason === 'conflict') {
      error.value = 'В отдельном окне есть неразрешённый конфликт' +
        (settled.path ? ' (' + settled.path + ')' : '') + '. Согласуйте версии и повторите.'
      return false
    }
    const action = await ask({
      title: 'Окно редактора недоступно',
      message: 'Не удалось подтвердить ввод в отдельном окне' +
        (settled.path ? ' (' + settled.path + ')' : '') + '. Повторите действие или скопируйте текст из окна редактора.',
      primary: 'Повторить',
    })
    if (action !== 'primary') return false
  }
}

async function guard(items: Tab[], reason = 'close') {
  if (!commitCurrentTable()) return false
  const views = uniqueDocumentViews(items)
  const docKeys = new Set(views.map(tab => store.documentOf(tab)?.key ?? 'legacy-view:' + tab.key))
  const pending = tabs.value.find(tab =>
    (docKeys.has(store.documentOf(tab)?.key ?? 'legacy-view:' + tab.key)) && tab.pendingCell)
  if (pending) {
    activeKey.value = pending.key
    overview.value = undefined
    inspectedImage.value = undefined
    recoveryOpen.value = false
    notice.value = 'Подтвердите или отмените правку ячейки перед закрытием.'
    return false
  }
  if (!(await ensureInputSettled(views, reason))) return false
  const dirty = uniqueDocumentViews(views.filter(tab => tab.dirty || tab.saving || tab.uncertain))
  if (!dirty.length) return true
  if (dirty.some(tab => tab.saving)) {
    notice.value = 'Дождитесь завершения сохранения.'
    return false
  }
  const revisions = new Map(dirty.map(tab => [tab.key, tab.editSeq]))
  const choice = await ask({
    title: 'Несохранённые вкладки', message: 'Выберите действие перед закрытием.',
    primary: 'Сохранить', alternative: 'Отбросить выбранные', tabs: dirty,
  })
  if (choice === 'cancel') return false
  for (const tab of dirty) {
    if (tab.saving || tab.pendingCell || revisions.get(tab.key) !== tab.editSeq) {
      notice.value = 'Состояние вкладки изменилось. Проверьте правки перед закрытием.'
      return false
    }
    const success = choice === 'alternative' && selected.value.includes(tab.key)
      ? await store.discard(tab)
      : await store.save(tab)
    if (!success) {
      activeKey.value = tab.key
      return false
    }
  }
  return true
}

async function guardWorkspace() {
  if (!active.value) return true
  if (captureOpen.value && captureDialog.value?.isBusy()) {
    notice.value = 'Дождитесь завершения отправки захвата.'
    return false
  }
  if (captureOpen.value && captureDialog.value?.hasDraft()) {
    const action = await ask({
      title: 'Несохранённый захват',
      message: 'Текст захвата ещё не сохранён. Вернитесь к вводу или явно отбросьте его.',
      primary: 'Вернуться к вводу', alternative: 'Отбросить текст',
    })
    if (action !== 'alternative') {
      if (action === 'primary') {
        await nextTick()
        captureDialog.value?.focusInput()
      }
      return false
    }
    captureOpen.value = false
  }
  if (!(await guard(tabs.value, 'switch'))) return false
  if (autoCommitJob.value) {
    const action = await ask({
      title: 'Выполняется автокоммит',
      message: 'Можно дождаться результата или остановить автокоммит перед закрытием базы.',
      primary: 'Дождаться автокоммита', alternative: 'Остановить автокоммит',
    })
    if (action === 'cancel') return false
    if (!(await git.finishAutoCommit(action === 'alternative'))) {
      gitOpen.value = true
      return false
    }
  }
  let pending: unknown
  try {
    pending = await call(() => bindings.AutoCommitBatch(store.sessionRef()))
  } catch (reason) {
    if (!(reason instanceof BridgeError && reason.code === 'BRIDGE_UNAVAILABLE')) {
      error.value = explanation(reason)
      return false
    }
  }
  if (typeof pending !== 'object' || pending === null || !('pending' in pending) || pending.pending !== true) return true
  const choice = await ask({
    title: 'Незавершённый автокоммит',
    message: 'Автосохранения ещё не объединены в коммит. Можно дождаться коммита или закрыть базу без него.',
    primary: 'Дождаться коммита', alternative: 'Закрыть без него',
  })
  if (choice === 'cancel') return false
  if (choice === 'alternative') return true
  try {
    const flushed = await call(() => bindings.FlushAutoCommitBatch(store.sessionRef()))
    if (flushed?.operationId) {
      if (await git.waitAutoCommit(store.sessionRef().sessionId, flushed.operationId, flushed.path ?? '')) return true
      gitOpen.value = true
      return false
    }
    return true
  } catch (reason) {
    error.value = explanation(reason)
    return false
  }
}

async function choose(rebind = false, resetProfiles = false) {
  if (workspaceLocked.value) return
  try {
    await store.setWorkspace(() => bindings.ChooseVault({ rebind, resetProfiles }), guardWorkspace)
    recoveryOpen.value = recoveryCount.value > 0
    inspectedImage.value = undefined
    inspectedAttachment.value = undefined
    attachmentsPanelOpen.value = false
  } catch (reason) {
    if (!(reason instanceof BridgeError)) return
    if (reason.code === 'ROOT_CHANGED') await offerRebind()
    if (reason.code === 'PROFILES_DAMAGED') {
      const answer = await ask({
        title: 'Список профилей повреждён', message: 'Атлас сохранит повреждённый список и создаст новый профиль.',
        primary: 'Выбрать папку',
      })
      if (answer === 'primary') await choose(false, true)
    }
  }
}

async function offerRebind() {
  const result = await ask({
    title: 'Каталог заменён', message: 'Выберите папку для нового профиля. Черновики прежнего каталога останутся в прежнем профиле.',
    primary: 'Выбрать папку',
  })
  if (result === 'primary') await choose(true)
}

async function openRecent(vaultId: string) {
  if (workspaceLocked.value) return
  try {
    await store.setWorkspace(() => bindings.OpenRecent({ vaultId }), guardWorkspace)
    recoveryOpen.value = recoveryCount.value > 0
    inspectedImage.value = undefined
    inspectedAttachment.value = undefined
    attachmentsPanelOpen.value = false
  } catch (reason) {
    if (reason instanceof BridgeError && reason.code === 'ROOT_CHANGED') await offerRebind()
  }
}

const cleanupLabels: Record<string, string> = {
  files: 'служебные файлы', credentials: 'ключи моделей', catalogue: 'запись в списке профилей',
}

async function forgetRecent(vaultId: string) {
  if (forgetting.value || switching.value || active.value) return
  forgetting.value = true
  error.value = ''
  let removed = false
  try {
    const preview = await previewForget(vaultId)
    const request = { vaultId, confirmationId: preview.confirmationId }
    const action = await ask({
      title: 'Забыть базу «' + preview.name + '»',
      message: 'Будут удалены локальные настройки, индекс, черновики и ключи этого профиля. Документы и история Git сохранятся.',
      primary: 'Удалить данные профиля',
      forget: preview,
    })
    if (action !== 'primary') {
      await call(() => bindings.CancelForget(request))
      return
    }
    const result = await confirmForget(request)
    removed = result.complete
    if (result.complete) {
      notice.value = 'Служебные данные профиля удалены.'
    } else {
      const remaining = result.remaining.map(category => cleanupLabels[category] ?? category).join(', ')
      error.value = 'Очистка завершена частично. Осталось удалить: ' + remaining + '.'
    }
    await store.loadRecent()
  } catch (reason) {
    error.value = explanation(reason)
    await store.loadRecent()
  } finally {
    forgetting.value = false
    if (removed) {
      await nextTick()
      chooseFolder.value?.focus()
    }
  }
}

async function closeTab(tab: Tab) {
  await runWorkspaceTransition(async () => {
    if (await guard([tab], 'close')) store.closeTab(tab)
  })
}

async function closeVault(quit = false) {
  await runWorkspaceTransition(async () => {
    try {
      if (attachmentBatch.value?.running) {
        notice.value = 'Дождитесь завершения импорта вложений или остановите его.'
        return
      }
      if (!(await guardWorkspace())) return
      if (active.value) {
        await store.saveLayout()
        await store.closeEditorWindows()
        await call(() => bindings.CloseVault(store.sessionRef()))
      }
      store.clear()
      searchMode.value = undefined
      choices.value = []
      inspectedImage.value = undefined
      inspectedAttachment.value = undefined
      attachmentsPanelOpen.value = false
      recoveryOpen.value = false
      diagnosticsOpen.value = false
      if (quit) await call(bindings.Quit)
    } catch (reason) {
      error.value = explanation(reason)
    }
  })
}

function isPDFPath(path: string) {
  return /\.pdf$/i.test(path)
}

function areaTab(areaId: string): Tab | undefined {
  const area = areas.value.find(item => item.id === areaId)
  if (!area) return undefined
  const tab = tabs.value.find(item => item.key === area.activeKey && item.areaId === areaId)
  return tab ?? tabs.value.find(item => item.areaId === areaId)
}

function paneForTab(tab: Tab) {
  return paneRefs.value.get(tab.areaId ?? focusedAreaId.value)
}

function activeInArea(tab: Tab) {
  const areaId = tab.areaId ?? focusedAreaId.value
  return areaTab(areaId)?.key === tab.key
}

function paneTarget(areaId?: string) {
  return paneRefs.value.get(areaId ?? focusedAreaId.value)
}

async function openNode(node: vault.Node, line = 0, expectedRevision?: string, areaId?: string, keepReadMode = false) {
  const targetArea = areaId ?? focusedAreaId.value
  const targetTab = areaTab(targetArea)
  if (targetArea === focusedAreaId.value) {
    if (!commitCurrentTable()) return
  } else if (targetTab?.pendingCell) {
    notice.value = 'Подтвердите или отмените правку ячейки в целевой области.'
    return
  }
  overview.value = undefined
  attachmentsPanelOpen.value = false
  if (isPDFPath(node.path)) {
    inspectedImage.value = undefined
    inspectedAttachment.value = undefined
    pdfTarget.value = {
      key: crypto.randomUUID(), node,
      revision: expectedRevision && /^sha256:[0-9a-f]{64}$/.test(expectedRevision) ? expectedRevision : undefined,
    }
  } else if (node.kind === 'image') {
    inspectedImage.value = node
    inspectedAttachment.value = undefined
  } else if (node.kind === 'note' || node.kind === 'source') {
    inspectedImage.value = undefined
    inspectedAttachment.value = undefined
    const tab = await store.openFileInArea(node.id, targetArea, () => !areaTab(targetArea)?.pendingCell)
    if (tab && line > 0) {
      if (expectedRevision !== undefined && tab.dirty) notice.value = 'Сохраните правки, чтобы перейти к строке сохранённой версии.'
      else if (expectedRevision && tab.base.revision !== expectedRevision) notice.value = 'Файл изменился. Точная строка недоступна.'
      else if (keepReadMode && tab.mode === 'read') {
        store.recordNavigation({ line }, tab, targetArea)
      } else {
        if (tab.mode !== 'live' && !tab.base.readOnly) tab.mode = 'edit'
        await nextTick()
        paneForTab(tab)?.reveal(line)
        store.recordNavigation({ line }, tab, targetArea)
      }
    }
  } else {
    inspectedImage.value = undefined
    inspectedAttachment.value = node
    notice.value = ''
  }
}

function showAttachmentPanel() {
  if (!active.value) return
  overview.value = undefined
  inspectedImage.value = undefined
  inspectedAttachment.value = undefined
  recoveryOpen.value = false
  attachmentsPanelOpen.value = true
}

function closeAttachmentsPanel() {
  attachmentsPanelOpen.value = false
  void nextTick(() => projectMenu.value?.focusTrigger())
}

async function openAttachmentPath(path: string) {
  const ref = store.sessionRef()
  try {
    const node = await resolveVaultPath(ref.sessionId, path)
    if (ref.sessionId !== active.value?.sessionId) return
    await openNode(node)
  } catch (reason) {
    if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
  }
}

async function openAttachmentUsage(usage: AttachmentUsageView) {
  const ref = store.sessionRef()
  try {
    if (usage.unsaved) {
      if (!commitCurrentTable()) return
      const tab = tabs.value.find(candidate => usage.tabId
        ? candidate.key === usage.tabId
        : candidate.path.toLowerCase() === usage.sourcePath.toLowerCase() && candidate.dirty)
      if (!tab || tab.path.toLowerCase() !== usage.sourcePath.toLowerCase() || tab.missing) {
        notice.value = 'Открытая версия заметки недоступна. Повторите проверку.'
        return
      }
      if ((usage.tabId && tab.key !== usage.tabId) ||
        (usage.editSeq !== undefined && tab.editSeq !== usage.editSeq) || !tab.dirty) {
        notice.value = 'Версия буфера изменилась. Повторите проверку.'
        return
      }
      attachmentsPanelOpen.value = false
      inspectedImage.value = undefined
      inspectedAttachment.value = undefined
      overview.value = undefined
      activeKey.value = tab.key
      if (tab.mode !== 'live') tab.mode = 'edit'
      await nextTick()
      if (ref.sessionId !== active.value?.sessionId || current.value?.key !== tab.key) return
      editor.value?.reveal(usage.line)
      return
    }
    const node = await resolveVaultPath(ref.sessionId, usage.sourcePath)
    if (ref.sessionId !== active.value?.sessionId) return
    await openReference(node.id, usage.sourceRevision, usage.line)
  } catch (reason) {
    if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
  }
}

function openImageParams(occurrence: ImageOccurrence) {
  const tab = current.value
  if (!tab || tab.base.readOnly || gitSettings.value?.readOnly || tab.missing || !isMarkdown(tab.path)) return
  if (!commitCurrentTable()) return
  const source = store.text(tab)
  const fresh = scanImageOccurrences(source).find(item => item.start === occurrence.start &&
    item.end === occurrence.end && item.linkRaw === occurrence.linkRaw)
  if (!fresh) {
    notice.value = 'Вставка изображения изменилась. Выберите её заново.'
    return
  }
  imageFormError.value = ''
  imageForm.value = {
    tabKey: tab.key, start: fresh.start, end: fresh.end, originalText: source.slice(fresh.start, fresh.end),
    editSeq: tab.editSeq, baseRevision: tab.base.revision, occurrence: fresh,
    width: fresh.width, caption: fresh.caption,
  }
}

function openImageParamsAtSelection() {
  const tab = current.value
  if (!tab || tab.base.readOnly || gitSettings.value?.readOnly || tab.missing || !isMarkdown(tab.path)) return
  const source = store.text(tab)
  const selection = store.state(tab)?.selection.main
  const occurrence = occurrenceAt(source, selection?.from ?? 0, selection?.to ?? (selection?.from ?? 0))
  if (!occurrence) {
    notice.value = 'Установите курсор на локальное изображение в тексте заметки.'
    return
  }
  openImageParams(occurrence)
}

function openImageParamsFromPreview(order: number) {
  const tab = current.value
  if (!tab || tab.base.readOnly || gitSettings.value?.readOnly || tab.missing || !isMarkdown(tab.path)) return
  const occurrence = scanImageOccurrences(store.text(tab))[order]
  if (!occurrence) {
    notice.value = 'Вставка изображения недоступна для правки.'
    return
  }
  openImageParams(occurrence)
}

function applyImageParamsForm(params: ImageParams) {
  const form = imageForm.value
  if (!form) return
  const tab = tabs.value.find(candidate => candidate.key === form.tabKey)
  if (!tab || tab.fileId === '') {
    imageFormError.value = 'Вкладка заметки закрыта. Параметры не применены.'
    return
  }
  const source = store.text(tab)
  if (tab.editSeq !== form.editSeq || tab.base.revision !== form.baseRevision) {
    imageFormError.value = 'Исходная вставка или буфер изменились. Закройте форму и выберите изображение заново.'
    return
  }
  if (source.slice(form.start, form.end) !== form.originalText) {
    imageFormError.value = 'Исходная вставка изображения изменилась. Закройте форму и выберите изображение заново.'
    return
  }
  let change: { start: number; end: number; replacement: string }
  try {
    change = applyImageParams(source, form.occurrence, params)
  } catch (reason) {
    imageFormError.value = reason instanceof Error ? reason.message : 'Не удалось изменить параметры изображения.'
    return
  }
  if (!store.replaceRange(tab, change.start, change.end, change.replacement)) {
    imageFormError.value = 'Заметка недоступна для правки. Параметры не применены.'
    return
  }
  imageForm.value = undefined
  imageFormError.value = ''
  notice.value = 'Параметры изображения обновлены.'
}

function closeImageParams() {
  imageForm.value = undefined
  imageFormError.value = ''
}

async function revealAttachmentInTree(path: string) {
  const workspace = active.value
  if (!workspace) return
  const segments = path.split('/')
  if (segments.length < 2) {
    selectedFolder.value = workspace.rootId
    await nextTick()
    tree.value?.focusPath(path)
    return
  }
  let folderId = workspace.rootId
  let currentPath = ''
  for (const segment of segments.slice(0, -1)) {
    currentPath = currentPath ? currentPath + '/' + segment : segment
    await store.loadFolder(folderId)
    const folder = folders.value[folderId]
    const child = folder?.items.find(item => item.kind === 'directory' && item.path.toLowerCase() === currentPath.toLowerCase())
    if (!child) return
    folder.expanded = true
    await store.loadFolder(child.id)
    folderId = child.id
  }
  selectedFolder.value = folderId
  await nextTick()
  tree.value?.focusPath(path)
}

function closeOverviewView() {
  overview.value = undefined
  graphCenterId.value = ''
  void nextTick(() => overviewMenu.value?.focusTrigger())
}

function closeGraph() {
  closeOverviewView()
}

function closeTags() {
  closeOverviewView()
}

function closeCollections() {
  closeOverviewView()
}

function closeProblems() {
  closeOverviewView()
}

function openGraphOverview() {
  graphCenterId.value = ''
  showOverview('graph')
}

function openNoteGraph() {
  const tab = current.value
  if (!tab || !isMarkdown(tab.path)) return
  graphCenterId.value = tab.fileId
  showOverview('graph')
}

async function toggleCurrentFavorite() {
  const tab = current.value
  if (!tab || !isMarkdown(tab.path)) return
  try {
    await navigation.setFavorite({ fileId: tab.fileId }, !currentFavorite.value)
  } catch (reason) {
    error.value = explanation(reason)
  }
}

function openCollectionNode(fileId: string) {
  const sessionId = active.value?.sessionId
  const areaId = focusedAreaId.value
  const request = nextLinkRequest(areaId)
  void openReference(fileId, '', 0, undefined, false, () =>
    request === currentLinkRequest(areaId) && overview.value === 'collections' && active.value?.sessionId === sessionId, '', areaId)
}

function openProblemNode(fileId: string, revision: string, line: number) {
  const sessionId = active.value?.sessionId
  const areaId = focusedAreaId.value
  const request = nextLinkRequest(areaId)
  void openReference(fileId, revision, line, undefined, false, () =>
    request === currentLinkRequest(areaId) && overview.value === 'problems' && active.value?.sessionId === sessionId, '', areaId)
}

function openMention(item: app.MentionItem) {
  const tab = current.value
  const stillCurrent = currentDetails(tab)
  const areaId = tab?.areaId ?? focusedAreaId.value
  const request = nextLinkRequest(areaId)
  void openReference(item.fileId, item.revision, item.line, undefined, false, () =>
    request === currentLinkRequest(areaId) && stillCurrent() && !tab?.dirty, '', areaId)
}

function searchTag(key: string) {
  selectedTag.value = key
  searchMode.value = 'tag'
}

function openGraphNode(fileId: string) {
  const sessionId = active.value?.sessionId
  const areaId = focusedAreaId.value
  const request = nextLinkRequest(areaId)
  void openReference(fileId, '', 0, undefined, false, () =>
    request === currentLinkRequest(areaId) && overview.value === 'graph' && active.value?.sessionId === sessionId, '', areaId)
}

function closeNoteLinks() {
  noteLinksOpen.value = false
  if (wikiChoice.value?.saved) {
    nextLinkRequest()
    choices.value = []
    choicesAreaId.value = undefined
    wikiChoice.value = undefined
  }
  void nextTick(() => documentMenu.value?.focusTrigger())
}

function currentDetails(tab = current.value) {
  const sessionId = active.value?.sessionId
  const revision = tab?.base.revision
  return () => noteLinksOpen.value && !overview.value && !inspectedImage.value && !recoveryOpen.value &&
    !!tab && active.value?.sessionId === sessionId &&
    tabs.value.some(candidate => candidate.key === tab.key) && tab.base.revision === revision
}

function openDocumentLine(line: number, revision: string) {
  const tab = current.value
  if (!tab || tab.dirty || tab.base.revision !== revision) return
  const stillCurrent = currentDetails(tab)
  const areaId = tab.areaId ?? focusedAreaId.value
  const request = nextLinkRequest(areaId)
  void openReference(tab.fileId, revision, line, undefined, false, () =>
    request === currentLinkRequest(areaId) && stillCurrent() && !tab.dirty, '', areaId)
}

function openBacklink(item: app.Backlink) {
  const tab = current.value
  const stillCurrent = currentDetails(tab)
  const areaId = tab?.areaId ?? focusedAreaId.value
  const request = nextLinkRequest(areaId)
  void openReference(item.fileId, item.revision, item.line, undefined, false, () =>
    request === currentLinkRequest(areaId) && stillCurrent(), '', areaId)
}

async function followOutgoing(item: indexModels.LinkItem) {
  const tab = current.value
  if (!tab || tab.base.revision !== item.revision) return
  const areaId = tab.areaId ?? focusedAreaId.value
  const request = nextLinkRequest(areaId)
  const stillCurrent = currentDetails(tab)
  try {
    await call(() => bindings.OpenIndexed({
      ...store.sessionRef(), fileId: tab.fileId, revision: item.revision,
      line: 0, query: '', namesOnly: false, searchResult: false,
    }))
    if (request === currentLinkRequest(areaId) && stillCurrent()) await follow(item.target, item.wiki, true)
  } catch (reason) {
    if (request === currentLinkRequest(areaId) && stillCurrent()) error.value = explanation(reason)
  }
}

async function follow(target: string, wiki = false, saved = false) {
  const from = current.value
  if (!from) return
  const areaId = from.areaId ?? focusedAreaId.value
  const request = nextLinkRequest(areaId)
  choices.value = []
  choicesAreaId.value = undefined
  wikiChoice.value = undefined
  const [file, fragment] = target.split('#', 2)
  const ref = store.sessionRef()
  const currentPanel = currentDetails(from)
  const stillCurrent = () => request === currentLinkRequest(areaId) && active.value?.sessionId === ref.sessionId &&
    tabs.value.some(candidate => candidate.key === from.key) && (!saved || currentPanel())
  try {
    if (!active.value?.fts5 && !wiki) {
      if (file) {
        const node = await call(() => bindings.ResolveLink({ ...ref, fromId: from.fileId, target }))
        if (!stillCurrent()) return
        await openNode(node, 0, undefined, areaId)
      }
      if (fragment) {
        const targetFragment = decodeURIComponent(fragment)
        await nextTick()
        showHeading(targetFragment, areaId)
        store.recordNavigation({ fragment: targetFragment }, undefined, areaId)
      }
      return
    }
    const resolution = await call(() => bindings.ResolveDocumentLink({ ...ref, fromId: from.fileId, target, wiki }))
    if (!stillCurrent()) return
    if (resolution.state === 'ambiguous') {
      choices.value = resolution.candidates
      choicesAreaId.value = areaId
      if (wiki) wikiChoice.value = { tabKey: from.key, fragment: fragment ? '#' + fragment : '', saved }
      return
    }
    const choice = resolution.candidates[0]
    if (choice) {
      if (resolution.state === 'missing_anchor') notice.value = 'Раздел отсутствует. Открыта заметка.'
      await openReference(choice.node.id, choice.revision, choice.line, undefined, false, stillCurrent, '', areaId, true)
      if (choice.line === 0 && fragment && !choice.revision) {
        const targetFragment = decodeURIComponent(fragment)
        await nextTick()
        const opened = areaTab(areaId)
        if (opened?.fileId === choice.node.id) {
          showHeading(targetFragment, areaId)
          store.recordNavigation({ fragment: targetFragment }, opened, areaId)
        }
      }
    } else {
      notice.value = resolution.state === 'blocked' ? 'Путь недоступен в текущей базе.' : 'Цель ссылки отсутствует.'
    }
  } catch (reason) {
    if (stillCurrent()) error.value = explanation(reason)
  }
}

function showHeading(fragment: string, areaId?: string) {
  paneTarget(areaId ?? focusedAreaId.value)?.heading(fragment)
}

async function insertExactChoice(choice: app.LinkedTarget) {
  const context = wikiChoice.value
  const author = context ? tabs.value.find(candidate => candidate.key === context.tabKey) : undefined
  if (!author || !context || !canInsertChoice.value) return
  const parent = author.path.split('/').slice(0, -1)
  const target = choice.node.path.split('/')
  let shared = 0
  while (shared < parent.length && parent[shared] === target[shared]) shared++
  const relative = '../'.repeat(parent.length - shared) + target.slice(shared).map(encodeURIComponent).join('/')
  if (author.mode !== 'live') author.mode = 'edit'
  await nextTick()
  if (!tabs.value.some(candidate => candidate.key === author.key)) return
  paneForTab(author)?.insert('[[' + relative + context.fragment + ']]')
  choices.value = []
  choicesAreaId.value = undefined
  wikiChoice.value = undefined
}

async function goToLine(line: number, saved = true) {
  const tab = current.value
  if (!tab || line < 1 || !commitCurrentTable()) return
  if (tab.dirty && saved) notice.value = 'Номер строки относится к сохранённой версии.'
  if (tab.mode !== 'live') tab.mode = 'edit'
  await nextTick()
  if (current.value?.key === tab.key) {
    editor.value?.reveal(line)
    store.recordNavigation({ line }, tab, tab.areaId ?? focusedAreaId.value)
  }
}

async function openReference(
  fileId: string, revision: string, line: number, query?: string, namesOnly = false,
  stillCurrent = () => true, exactTag = '', areaId?: string, keepReadMode = false,
) {
  const ref = store.sessionRef()
  try {
    const checked = await call(() => bindings.OpenIndexed({
      ...ref, fileId, revision, line, query: query ?? '', namesOnly, searchResult: query !== undefined, exactTag,
    }))
    if (ref.sessionId !== active.value?.sessionId || !stillCurrent()) return
    searchMode.value = undefined
    choices.value = []
    choicesAreaId.value = undefined
    recoveryOpen.value = false
    await openNode(checked.node, checked.line, checked.changed ? '' : revision, areaId, keepReadMode)
    if (checked.changed) notice.value = 'Файл изменился. Открыто совпадение в текущей версии.'
  } catch (reason) {
    if (ref.sessionId === active.value?.sessionId && stillCurrent()) error.value = explanation(reason)
  }
}

async function indexAction(rebuild: boolean) {
  const ref = store.sessionRef()
  if (!ref.sessionId) return
  const jobId = indexStatus.value?.jobId
  try {
    if (rebuild) await call(() => bindings.RebuildIndex(ref))
    else if (jobId) await call(() => bindings.Cancel({ ...ref, jobId }))
    await refreshIndex()
  } catch (reason) {
    error.value = explanation(reason)
  }
}

function selectedFolderPath(): string {
  const id = selectedFolder.value
  if (!id || id === active.value?.rootId) return ''
  for (const folder of Object.values(folders.value)) {
    const found = folder.items.find(item => item.id === id)
    if (found) return found.path
  }
  return ''
}

function openTemplate() {
  if (gitSettings.value?.readOnly) return
  if (!active.value || switching.value || workspaceLocked.value) return
  if (!commitCurrentTable()) return
  const tab = current.value
  const state = tab ? store.state(tab) : undefined
  const markdown = !!tab && isMarkdown(tab.path)
  const sourceText = markdown ? (state?.doc.toString() ?? store.text(tab)) : ''
  let selection = ''
  if (markdown && documentMode.value !== 'read' && state && !state.selection.main.empty) {
    selection = state.sliceDoc(state.selection.main.from, state.selection.main.to)
  }
  templateContext.value = { sourceText, selection, parentPath: selectedFolderPath() }
  templateOpen.value = true
}

function openExport(next: 'note' | 'site') {
  if (!active.value || switching.value || workspaceLocked.value) return
  if (next === 'note' && !canExportNote.value) {
    notice.value = 'Откройте сохранённую заметку Markdown для экспорта.'
    return
  }
  if (next === 'note' && !commitCurrentTable()) return
  exportMode.value = next
  exportOpen.value = true
}

async function saveNoteForExport() {
  const tab = current.value
  if (!tab) {
    exportDialog.value?.noteSaveFailed('Заметка недоступна. Текст не изменён.')
    return
  }
  if (!commitCurrentTable()) {
    exportDialog.value?.noteSaveFailed('Подтвердите правку ячейки перед сохранением.')
    return
  }
  const success = await store.save(tab)
  if (!active.value) return
  if (success) {
    await nextTick()
    exportDialog.value?.noteSaved()
  } else {
    exportDialog.value?.noteSaveFailed(tab.error || 'Не удалось сохранить заметку. Текст остался в редакторе.')
  }
}

async function templateCreated(result: vault.NoteResult) {
  const ref = store.sessionRef()
  await store.reloadFolders([result.node.path])
  if (ref.sessionId !== active.value?.sessionId) return
  await openNode(result.node)
  if (ref.sessionId !== active.value?.sessionId) return
  const tab = current.value
  if (tab && tab.path === result.node.path && !tab.base.readOnly && !gitSettings.value?.readOnly) {
    tab.mode = 'edit'
    await nextTick()
    editor.value?.focus()
  }
  notice.value = 'Заметка создана: ' + result.node.path
}

async function templateCopied(result: vault.NoteResult) {
  await store.reloadFolders([result.node.path])
  if (result.node.path) notice.value = 'Копия шаблона сохранена: ' + result.node.path
}

function openCapture() {
  if (!active.value || switching.value || workspaceLocked.value) return
  if (captureOpen.value) {
    captureDialog.value?.focusInput()
    return
  }
  captureSending.value = false
  captureOpen.value = true
}

function notesSettingsSaved(view: app.NotesSettingsView) {
  store.applyNotesSettings(view)
  if (!view.settings.hotkey) deferredHotkeyCall = undefined
}

function hotkeyAllowed(): boolean {
  const view = store.notesSettings
  if (!view) return !store.notesSettingsError
  return !!view.settings.hotkey
}

async function acceptHotkeyCall(call: { sessionId: string; seq: number }) {
  try {
    await acknowledgeCapture(call.sessionId, call.seq)
  } catch {
    // A repeated snapshot on the next focus retries acknowledgement.
  }
}

async function routeHotkeyCall(call: { sessionId: string; seq: number }) {
  const id = active.value?.sessionId
  if (!id || hotkeySession !== id || call.sessionId !== id) return
  if (!hotkeyAllowed()) return
  if (captureOpen.value) {
    hotkeyHandledSeq = Math.max(hotkeyHandledSeq, call.seq)
    deferredHotkeyCall = undefined
    await acceptHotkeyCall(call)
    await nextTick()
    captureDialog.value?.focusInput()
    return
  }
  if (hotkeyModalOpen.value) {
    if (!deferredHotkeyCall || call.seq > deferredHotkeyCall.seq) deferredHotkeyCall = { ...call }
    return
  }
  if (call.seq <= hotkeyHandledSeq) {
    await acceptHotkeyCall(call)
    return
  }
  hotkeyHandledSeq = call.seq
  deferredHotkeyCall = undefined
  captureOpen.value = true
  await acceptHotkeyCall(call)
  await nextTick()
  captureDialog.value?.focusInput()
}

async function flushDeferredHotkey() {
  const pending = deferredHotkeyCall
  if (!pending || hotkeyModalOpen.value || captureOpen.value) return
  deferredHotkeyCall = undefined
  if (pending.sessionId !== active.value?.sessionId || pending.seq <= hotkeyHandledSeq) {
    await acceptHotkeyCall(pending)
    return
  }
  await routeHotkeyCall(pending)
}

async function checkHotkeyCall() {
  const id = active.value?.sessionId
  if (!id) return
  try {
    const call = await captureCall(id)
    if (active.value?.sessionId !== id || hotkeySession !== id) return
    if (!call.pending || call.sessionId !== id || !call.seq) return
    await routeHotkeyCall({ sessionId: call.sessionId, seq: call.seq })
  } catch {
    // Invalid payloads and an unavailable bridge never open the capture form.
  }
}

watch(hotkeyModalOpen, open => {
  if (!open) void flushDeferredHotkey()
})

async function openToday() {
  if (!active.value || switching.value || workspaceLocked.value) return
  if (!commitCurrentTable()) return
  const ref = store.sessionRef()
  error.value = ''
  notice.value = ''
  try {
    const result = await requestOpenToday(ref.sessionId, crypto.randomUUID())
    if (ref.sessionId !== active.value?.sessionId) return
    await store.reloadFolders([result.node.path])
    if (ref.sessionId !== active.value?.sessionId) return
    const existing = tabs.value.find(tab => tab.path.toLowerCase() === result.node.path.toLowerCase())
    if (existing) {
      if (!commitCurrentTable()) return
      activeKey.value = existing.key
      inspectedImage.value = undefined
      overview.value = undefined
      notice.value = 'Открыта дневная заметка: ' + result.node.path
      return
    }
    await openNode(result.node)
    if (ref.sessionId !== active.value?.sessionId) return
    const opened = tabs.value.find(tab => tab.path.toLowerCase() === result.node.path.toLowerCase())
    if (opened) {
      if (!opened.base.readOnly && !gitSettings.value?.readOnly) {
        opened.mode = 'edit'
        await nextTick()
        if (activeKey.value === opened.key) editor.value?.focus()
      }
      activeKey.value = opened.key
    }
    notice.value = (result.created ? 'Создана дневная заметка: ' : 'Открыта дневная заметка: ') + result.node.path
  } catch (reason) {
    if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
  }
}

async function create(folder: boolean) {
  if (gitSettings.value?.readOnly) return
  if (!active.value || switching.value) return
  const ref = store.sessionRef()
  const parentId = selectedFolder.value || active.value.rootId
  if (await ask({ title: folder ? 'Новая папка' : 'Новая заметка', message: '', primary: 'Создать', field: 'Имя' }) !== 'primary') return
  const action = folder ? bindings.CreateDir : bindings.CreateNote
  try {
    const node = await call(() => action({ ...ref, parentId, name: name.value, operationId: crypto.randomUUID() }))
    if (ref.sessionId !== active.value?.sessionId) return
    await store.loadFolder(parentId)
    if (!folder) {
      await openNode(node)
      if (current.value) current.value.mode = 'edit'
      await nextTick()
      editor.value?.focus()
    }
  } catch (reason) {
    error.value = explanation(reason)
  }
}

async function save() {
  if (gitSettings.value?.readOnly) return
  const tab = current.value
  if (!tab || !commitCurrentTable()) return
  if (tab.base.eol === 'MIXED' && tab.dirty) {
    const choice = await ask({
      title: 'Окончания строк', message: 'В файле смешаны окончания строк. Выберите формат для сохранения правок.',
      primary: 'Сохранить с LF', alternative: 'Сохранить с CRLF',
    })
    if (choice === 'cancel') return
    savingEol.value = choice === 'primary' ? 'LF' : 'CRLF'
    await store.save(tab, savingEol.value)
  } else {
    await store.save(tab)
  }
}

async function importImage(file?: File) {
  if (gitSettings.value?.readOnly) return
  const tab = current.value
  if (!tab || tab.base.readOnly || tab.missing || !isMarkdown(tab.path)) return
  if (file && file.size > 25 * 1024 * 1024) {
    error.value = 'Изображение больше 25 МиБ.'
    return
  }
  const ref = store.sessionRef()
  const folder = store.attachmentSettings?.settings.folder ?? '98 Вложения'
  if (await ask({
    title: 'Вставить изображение',
    message: `Атлас сохранит изображение в папке «${folder}» и вставит ссылку в заметку.`,
    primary: file ? 'Вставить' : 'Выбрать файл',
  }) !== 'primary') return
  try {
    const base64 = file ? await readBase64(file) : ''
    const response = await call(() => bindings.ImportImage({ ...ref, fromId: tab.fileId, base64, confirmed: true }))
    if (response.cancelled || !response.attachment || ref.sessionId !== active.value?.sessionId) return
    const link = '![' + 'Изображение' + '](' + response.attachment.link + ')'
    if (current.value?.key !== tab.key || !tabs.value.some(other => other.key === tab.key)) {
      notice.value = link
      return
    }
    if (tab.mode === 'read') tab.mode = 'edit'
    await nextTick()
    if (editor.value) editor.value.insert(link)
    else notice.value = link
    if (active.value) await store.loadFolder(active.value.rootId)
  } catch (reason) {
    error.value = explanation(reason)
  }
}

function readBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => {
      if (typeof reader.result === 'string') resolve(reader.result.slice(reader.result.indexOf(',') + 1))
      else reject(new Error('Не удалось прочитать изображение'))
    }
    reader.onerror = () => reject(reader.error)
    reader.readAsDataURL(file)
  })
}

type AttachmentPlacement = number | { from: number; to: number }
type AttachmentItemStatus = 'pending' | 'importing' | 'done' | 'failed' | 'uncertain' | 'stopped'

interface AttachmentBatchItem {
  id: string
  operationId: string
  name: string
  size: number
  source: 'file' | 'picked'
  file?: File
  pickedId?: string
  sourceName?: string
  status: AttachmentItemStatus
  error?: string
  attachment?: AttachmentView
}

interface AttachmentBatch {
  id: string
  sessionId: string
  tabKey: string
  fileId: string
  notePath: string
  baseRevision: string
  editSeq: number
  placement: AttachmentPlacement
  items: AttachmentBatchItem[]
  running: boolean
  stopped: boolean
  needsRecovery: boolean
  recoveryReason: string
  linksRecovered: string[]
  recoveryNotePath: string
  inserted: boolean
}

interface AttachmentImportContext {
  sessionId: string
  tabKey: string
  fileId: string
  notePath: string
  baseRevision: string
  editSeq: number
  placement: AttachmentPlacement
}

interface AttachmentSeed {
  name: string
  size: number
  file?: File
  pickedId?: string
  sourceName?: string
}

function captureAttachmentContext(tab: Tab, placement: AttachmentPlacement): AttachmentImportContext {
  return {
    sessionId: active.value?.sessionId ?? '',
    tabKey: tab.key,
    fileId: tab.fileId,
    notePath: tab.path,
    baseRevision: tab.base.revision,
    editSeq: tab.editSeq,
    placement,
  }
}

function attachmentSelectionPlacement(tab: Tab): { from: number; to: number } {
  const selection = store.state(tab)?.selection.main
  return { from: selection?.from ?? 0, to: selection?.to ?? 0 }
}

function attachmentStatusLabel(status: AttachmentItemStatus) {
  switch (status) {
    case 'pending': return 'Ожидает'
    case 'importing': return 'Копирование…'
    case 'done': return 'Вложено'
    case 'failed': return 'Ошибка'
    case 'uncertain': return 'Не подтверждено'
    case 'stopped': return 'Остановлено'
  }
}

function attachmentSourcePayload(item: AttachmentBatchItem): Promise<{ base64?: string; sourceName?: string; pickedId?: string }> {
  if (item.source === 'picked' && item.pickedId) return Promise.resolve({ pickedId: item.pickedId })
  if (!item.file) return Promise.reject(new BridgeError('INVALID_OPERATION', 'Исходный файл больше недоступен.', false))
  if (item.file.size > 25 * 1024 * 1024) {
    return Promise.reject(new BridgeError('LIMIT', 'Файл больше 25 МиБ.', false))
  }
  return readFileBase64(item.file).then(base64 => ({ base64, sourceName: item.sourceName ?? '' }))
}

async function importAttachmentItem(batch: AttachmentBatch, item: AttachmentBatchItem): Promise<AttachmentView | undefined> {
  const payload = await attachmentSourcePayload(item)
  if (attachmentBatch.value !== batch || active.value?.sessionId !== batch.sessionId) return undefined
  try {
    return await importAttachment({
      sessionId: batch.sessionId, fromId: batch.fileId, operationId: item.operationId,
      expectedNoteRevision: batch.baseRevision, confirmed: true, ...payload,
    })
  } catch (reason) {
    if (!(reason instanceof BridgeError) || reason.code !== 'BRIDGE_UNAVAILABLE') throw reason
  }
  // The reply was lost. Ask the backend for the confirmed operation result
  // before doing anything else; never blindly repeat the copy.
  try {
    const operation = await attachmentOperation(batch.sessionId, item.operationId)
    if (attachmentBatch.value !== batch || active.value?.sessionId !== batch.sessionId) return undefined
    if (operation.status === 'saved') {
      if (operation.attachment) return operation.attachment
      item.status = 'uncertain'
      item.error = 'Результат импорта не подтверждён. Проверьте файл перед повтором.'
      batch.stopped = true
      batch.needsRecovery = true
      return undefined
    }
    if (operation.status === 'failed') {
      throw new BridgeError('ATTACHMENT_FAILED', 'Импорт файла не подтверждён. Повторите попытку.', true)
    }
    item.status = 'uncertain'
    item.error = operation.status === 'uncertain'
      ? 'Результат импорта не подтверждён. Проверьте файл перед повтором.'
      : 'Результат импорта неизвестен. Проверьте файл перед повтором.'
    batch.stopped = true
    batch.needsRecovery = true
    return undefined
  } catch (statusReason) {
    if (statusReason instanceof BridgeError && statusReason.code === 'ATTACHMENT_FAILED') throw statusReason
    if (attachmentBatch.value !== batch || active.value?.sessionId !== batch.sessionId) return undefined
    // If even the status request is unavailable, the outcome is uncertain:
    // stop the batch and require checking the file instead of writing again.
    item.status = 'uncertain'
    item.error = statusReason instanceof BridgeError && statusReason.code === 'ATTACHMENT_FAILED'
      ? statusReason.message
      : 'Связь прервалась. Результат импорта неизвестен — проверьте файл перед повтором.'
    batch.stopped = true
    batch.needsRecovery = true
    return undefined
  }
}

async function beginAttachmentBatch(context: AttachmentImportContext, seeds: AttachmentSeed[], placement: AttachmentPlacement) {
  if (!seeds.length) return
  if (!active.value || active.value.sessionId !== context.sessionId) return
  if (attachmentBatch.value?.running) {
    notice.value = 'Дождитесь завершения импорта вложений или остановите его.'
    return
  }
  const folder = store.attachmentSettings?.settings.folder ?? '98 Вложения'
  const template = store.attachmentSettings?.settings.template ?? '{date}-{id}'
  const summary = `Файлы будут скопированы в папку «${folder}» (шаблон «${template}»):\n` +
    seeds.map((seed, index) => `${index + 1}. ${seed.name}`).join('\n')
  const choice = await ask({
    title: 'Вложить файлы', message: summary, primary: 'Вложить',
  })
  if (choice !== 'primary') return
  if (!active.value || active.value.sessionId !== context.sessionId) return
  const batch: AttachmentBatch = {
    id: crypto.randomUUID(), ...context, placement,
    items: seeds.map(seed => ({
      id: crypto.randomUUID(), operationId: crypto.randomUUID(), name: seed.name, size: seed.size,
      source: seed.pickedId ? 'picked' : 'file', file: seed.file, pickedId: seed.pickedId, sourceName: seed.sourceName,
      status: 'pending',
    })),
    running: true, stopped: false, needsRecovery: false, recoveryReason: '', linksRecovered: [], recoveryNotePath: '', inserted: false,
  }
  attachmentBatch.value = batch
  // Ref wraps the batch in a reactive proxy; continue with that same instance
  // so identity checks inside the runner and render state updates agree.
  if (attachmentBatch.value) void runAttachmentBatch(attachmentBatch.value)
}

async function startPickedImport() {
  if (gitSettings.value?.readOnly) return
  const tab = current.value
  if (!tab || tab.base.readOnly || tab.missing || !isMarkdown(tab.path)) return
  if (tab.pendingCell) {
    notice.value = 'Подтвердите или отмените правку ячейки перед вложением.'
    return
  }
  const context = captureAttachmentContext(tab, attachmentSelectionPlacement(tab))
  const ref = store.sessionRef()
  try {
    const picked = await chooseAttachmentFiles(ref.sessionId)
    if (ref.sessionId !== active.value?.sessionId || picked.cancelled || !picked.items.length) return
    await beginAttachmentBatch(context, picked.items.map(item => ({
      name: item.name, size: item.size, pickedId: item.id,
    })), context.placement)
  } catch (reason) {
    if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
  }
}

async function startDroppedImport(tabKey: string | undefined, files: File[], placement: AttachmentPlacement) {
  if (gitSettings.value?.readOnly) return
  const tab = tabKey ? tabs.value.find(candidate => candidate.key === tabKey) : current.value
  if (!tab || tab.base.readOnly || tab.missing || !isMarkdown(tab.path) || !files.length) return
  if (tab.pendingCell) {
    notice.value = 'Подтвердите или отмените правку ячейки перед вложением.'
    return
  }
  const context = captureAttachmentContext(tab, placement)
  await beginAttachmentBatch(context, files.map(file => {
    const sourceName = attachmentSourceName(file)
    return { name: file.name || sourceName || 'clipboard', size: file.size, file, sourceName }
  }), placement)
}

function pasteAttachments(tabKey: string, files: File[], range: { from: number; to: number }) {
  void startDroppedImport(tabKey, files, { from: range.from, to: range.to })
}

function dropAttachments(tabKey: string, files: File[], position: number) {
  void startDroppedImport(tabKey, files, position)
}

function attachmentResultItems(batch: AttachmentBatch) {
  return batch.items.filter(item => item.status === 'done' && item.attachment)
}

function recoveryReferencePath(batch: AttachmentBatch) {
  const tab = tabs.value.find(candidate => candidate.key === batch.tabKey) ?? current.value
  return tab && isMarkdown(tab.path) ? tab.path : batch.notePath
}

function collectAttachmentRecoveryLinks(batch: AttachmentBatch) {
  const fromPath = recoveryReferencePath(batch)
  batch.recoveryNotePath = fromPath
  batch.linksRecovered = attachmentResultItems(batch).map(item => markdownAttachmentLink(item.attachment!, fromPath))
  return batch.linksRecovered
}

function getRecoveredAttachmentLinks() {
  const batch = attachmentBatch.value
  if (!batch) return
  collectAttachmentRecoveryLinks(batch)
  notice.value = `Ссылки рассчитаны относительно «${batch.recoveryNotePath}».`
}

async function insertRecoveredAttachmentLinks() {
  const batch = attachmentBatch.value
  if (!batch || batch.running) return
  const tab = current.value
  if (!tab || tab.base.readOnly || gitSettings.value?.readOnly || tab.missing || !isMarkdown(tab.path)) {
    notice.value = 'Откройте доступную для правки Markdown-заметку.'
    return
  }
  if (!commitCurrentTable()) return
  const links = attachmentResultItems(batch).map(item => markdownAttachmentLink(item.attachment!, tab.path))
  if (!links.length) return
  if (tab.mode === 'read') tab.mode = 'edit'
  await nextTick()
  if (attachmentBatch.value !== batch || current.value?.key !== tab.key) return
  if (!editor.value?.insertLinks(links)) {
    notice.value = 'Редактор недоступен для вставки ссылок.'
    return
  }
  batch.linksRecovered = links
  batch.recoveryNotePath = tab.path
  batch.recoveryReason = 'Ссылки вставлены в текущую заметку.'
  notice.value = `Ссылки вставлены в «${tab.path}».`
}

async function finalizeAttachmentBatch(batch: AttachmentBatch) {
  if (attachmentBatch.value !== batch || active.value?.sessionId !== batch.sessionId) return
  const doneItems = attachmentResultItems(batch)
  const failed = batch.items.find(item => item.status === 'failed')
  if (failed?.error) error.value = failed.error
  if (!doneItems.length) {
    batch.running = false
    if (!failed && batch.stopped) notice.value = 'Импорт вложений остановлен.'
    return
  }
  // Published files also belong in the tree when the editor needs recovery.
  void store.reloadFolders(doneItems.map(item => item.attachment!.path))
  const links = doneItems.map(item => markdownAttachmentLink(item.attachment!, batch.notePath))
  const tab = tabs.value.find(candidate => candidate.key === batch.tabKey)
  const pane = tab ? paneForTab(tab) : undefined
  let contextValid = !batch.stopped && !batch.needsRecovery && !!tab && !!pane && activeInArea(tab) &&
    tab.fileId === batch.fileId && tab.path === batch.notePath && tab.base.revision === batch.baseRevision &&
    tab.editSeq === batch.editSeq && !tab.pendingCell && !tab.base.readOnly && !gitSettings.value?.readOnly &&
    !tab.missing && isMarkdown(tab.path)
  let recoveryReason = batch.recoveryReason
  if (!contextValid || !recoveryReason) {
    if (tab && !tab.pendingCell && tab.base.revision === batch.baseRevision && tab.editSeq === batch.editSeq && contextValid) {
      const text = store.text(tab)
      const clamp = (value: number) => Math.max(0, Math.min(text.length, Math.trunc(value)))
      const from = typeof batch.placement === 'number' ? clamp(batch.placement) : clamp(batch.placement.from)
      const to = typeof batch.placement === 'number' ? clamp(batch.placement) : clamp(batch.placement.to)
      const insert = links.join('\n')
      if (text.length - (Math.abs(to - from)) + insert.length > 5 * 1024 * 1024) {
        contextValid = false
        recoveryReason = 'Превышен лимит текста заметки. Созданные файлы сохранены — получите ссылки отдельно.'
      } else if (tab.mode === 'read') {
        tab.mode = 'edit'
      }
      if (contextValid) {
        await nextTick()
        if (attachmentBatch.value !== batch || active.value?.sessionId !== batch.sessionId) return
        const currentPane = paneForTab(tab)
        if (!currentPane || !activeInArea(tab) || tab.editSeq !== batch.editSeq ||
          tab.base.revision !== batch.baseRevision || tab.pendingCell) {
          recoveryReason = 'Активная вкладка изменилась. Созданные файлы сохранены — получите ссылки для текущей заметки.'
        } else if (!currentPane.insertLinks(links, batch.placement)) {
          recoveryReason = 'Редактор недоступен для вставки ссылок.'
        } else {
          batch.inserted = true
        }
      }
    }
  }
  if (!batch.inserted) {
    if (!recoveryReason) {
      if (!tab) {
        recoveryReason = 'Целевая вкладка недоступна. Созданные файлы сохранены — получите ссылки для текущей заметки.'
      } else if (!activeInArea(tab)) {
        recoveryReason = 'Активная вкладка изменилась. Созданные файлы сохранены — получите ссылки для текущей заметки.'
      } else if (tab.pendingCell) {
        recoveryReason = 'В таблице есть незавершённая правка ячейки. Созданные файлы сохранены — получите ссылки заново.'
      } else if (tab.base.revision !== batch.baseRevision || tab.editSeq !== batch.editSeq) {
        recoveryReason = 'Заметка или буфер изменились во время импорта. Созданные файлы сохранены — получите ссылки заново.'
      } else if (tab.base.readOnly || gitSettings.value?.readOnly || tab.missing) {
        recoveryReason = 'Заметка доступна только для чтения. Созданные файлы сохранены — получите ссылки в доступной заметке.'
      } else {
        recoveryReason = 'Результат нельзя вставить автоматически. Созданные файлы сохранены — получите ссылки заново.'
      }
    }
    batch.needsRecovery = true
    batch.recoveryReason = recoveryReason
  } else {
    batch.needsRecovery = false
    batch.recoveryReason = ''
    notice.value = failed
      ? `Вложено файлов: ${doneItems.length}. Не вложено: ${batch.items.filter(item => !['done', 'stopped'].includes(item.status)).length}.`
      : `Вложено файлов: ${doneItems.length}.`
  }
  batch.running = false
}

async function runAttachmentBatch(batch: AttachmentBatch) {
  if (attachmentBatch.value !== batch) return
  batch.running = true
  try {
    for (const item of batch.items) {
      if (attachmentBatch.value !== batch || active.value?.sessionId !== batch.sessionId) return
      if (item.status !== 'pending') continue
      if (batch.stopped) {
        item.status = 'stopped'
        continue
      }
      item.status = 'importing'
      item.error = undefined
      try {
        const attachment = await importAttachmentItem(batch, item)
        if (attachmentBatch.value !== batch || active.value?.sessionId !== batch.sessionId) return
        if (attachment) {
          item.attachment = attachment
          item.status = 'done'
        } else if (item.status === 'importing') {
          item.status = 'failed'
          item.error = 'Файл не вложен.'
        }
      } catch (reason) {
        if (attachmentBatch.value !== batch || active.value?.sessionId !== batch.sessionId) return
        item.status = 'failed'
        item.error = explanation(reason)
      }
    }
    if (attachmentBatch.value !== batch || active.value?.sessionId !== batch.sessionId) return
    for (const item of batch.items) {
      if (item.status === 'pending') item.status = 'stopped'
    }
    await finalizeAttachmentBatch(batch)
  } finally {
    batch.running = false
    if (attachmentBatch.value === batch && active.value?.sessionId !== batch.sessionId) attachmentBatch.value = undefined
  }
}

function stopAttachmentImport() {
  const batch = attachmentBatch.value
  if (!batch?.running || batch.stopped) return
  batch.stopped = true
  notice.value = 'Импорт остановится после текущего файла.'
}

function closeAttachmentBatch() {
  if (attachmentBatch.value?.running) return
  attachmentBatch.value = undefined
}

function attachmentSettingsSaved(view: AttachmentSettingsView) {
  store.applyAttachmentSettings(view)
}

async function removeDraft(entry: vault.DraftEntry) {
  if (await ask({ title: 'Удалить черновик', message: entry.draft.path, primary: 'Удалить' }) !== 'primary') return
  try {
    await call(() => bindings.ResolveDraft({ ...store.sessionRef(), draftId: entry.draft.id, checksum: entry.draft.checksum }))
    await store.loadRecovery()
  } catch (reason) {
    error.value = explanation(reason)
  }
}

function draftDate(value: unknown) {
  if (typeof value !== 'string') return ''
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? '' : date.toLocaleString('ru-RU')
}

async function restore(entry: vault.DraftEntry) {
  if (workspaceLocked.value || !commitCurrentTable()) return
  await runWorkspaceTransition(async () => {
    if (await store.restoreDraft(entry)) {
      recoveryOpen.value = false
      inspectedImage.value = undefined
    }
  })
}

async function resolveConflict(tab: Tab, keepBuffer: boolean) {
  if (workspaceLocked.value || !commitCurrentTable()) return
  await runWorkspaceTransition(async () => {
    await store.useDisk(tab, keepBuffer)
  })
}

function setMode(mode: Tab['mode']) {
  const tab = current.value
  if (!tab || (mode !== 'read' && (tab.base.readOnly || gitSettings.value?.readOnly))) return
  if (mode === 'live' && !isMarkdown(tab.path)) return
  if (!(mode === 'live' && !editor.value && tab.pendingCell) && !commitCurrentTable()) return
  overview.value = undefined
  inspectedImage.value = undefined
  inspectedAttachment.value = undefined
  attachmentsPanelOpen.value = false
  tab.mode = mode
  if (mode !== 'read') void nextTick(() => {
    if (current.value?.key === tab.key && documentMode.value === mode) editor.value?.focus()
  })
}

function commitCurrentTable() {
  if (editor.value && !editor.value.commitTableCell()) return false
  if (current.value?.pendingCell) {
    notice.value = 'Подтвердите или отмените правку ячейки.'
    return false
  }
  return true
}

function openEditorWindow() {
  void store.openEditorWindow(current.value)
}

function currentLineNumber(): number | undefined {
  const tab = current.value
  if (!tab) return undefined
  const state = store.state(tab)
  if (!state) return undefined
  const offset = Math.max(0, Math.min(state.doc.length, tab.cursor))
  return state.doc.lineAt(offset).number
}

async function addBookmarkAtCursor(kind: 'line' | 'heading') {
  const tab = current.value
  const line = currentLineNumber()
  if (!tab || !line) {
    notice.value = 'Откройте заметку и установите курсор.'
    return
  }
  if (await bookmarks.add(tab.fileId, kind, line)) {
    notice.value = kind === 'heading' ? 'Закладка раздела добавлена.' : 'Закладка строки добавлена.'
  } else {
    error.value = bookmarks.error || 'Не удалось добавить закладку.'
  }
}

function previewLinkUnderCursor() {
  const previewed = editor.value?.previewLinkAtCursor?.()
  if (!previewed) notice.value = 'Установите курсор на локальную ссылку.'
}

async function updateTableOfContents() {
  const tab = current.value
  if (!tab || !isMarkdown(tab.path) || tab.base.readOnly || gitSettings.value?.readOnly) return
  if (!commitCurrentTable()) return
  await editor.value?.updateTableOfContents()
}

async function jumpToWritingLine(line: number) {
  const tab = current.value
  if (!tab) return
  writingOpen.value = false
  if (!tab.base.readOnly && tab.mode === 'read') tab.mode = 'edit'
  await nextTick()
  editor.value?.reveal(line)
}

function applySpellSuggestion(finding: { start: number; end: number; word: string }, suggestion: string) {
  const tab = current.value
  if (!tab || writing.spellKey !== tab.key || writing.spellVersion !== tab.editSeq ||
    writing.spellText !== store.text(tab)) {
    writing.spellError = 'Текст изменился после проверки. Повторите проверку.'
    return
  }
  const ok = editor.value?.replaceTextRange(finding.start, finding.end, suggestion, writing.spellText)
  if (!ok) {
    writing.spellError = 'Не удалось применить подсказку: текст изменился.'
    return
  }
  notice.value = `Исправлено: ${finding.word} → ${suggestion}`
  const updated = current.value
  if (updated) writing.scheduleCheck(updated.key, updated.editSeq, store.text(updated))
}

function applyFormatPreview(preview: FormatPreview) {
  const tab = current.value
  if (!tab || preview.key !== tab.key || preview.version !== tab.editSeq || preview.baseText !== store.text(tab)) {
    writing.formatError = 'Текст изменился после просмотра форматирования. Проверьте форматирование снова.'
    return
  }
  const ok = editor.value?.applyTextEdits(preview.edits, preview.baseText)
  if (!ok) {
    writing.formatError = 'Не удалось применить форматирование: текст изменился.'
    return
  }
  writing.cancelFormat()
  notice.value = 'Форматирование применено.'
  const updated = current.value
  if (updated) writing.scheduleCheck(updated.key, updated.editSeq, store.text(updated))
}

async function openBookmark(bookmark: vault.BookmarkView) {
  if (bookmark.state !== 'resolved' || !bookmark.fileId) {
    notice.value = bookmark.state === 'ambiguous'
      ? 'Закладка неоднозначна. Перепривяжите её к нужной позиции.'
      : 'Цель закладки недоступна. Перепривяжите её к текущей позиции.'
    return
  }
  if (!commitCurrentTable()) return
  const sessionId = active.value?.sessionId
  const fileId = bookmark.fileId
  const line = bookmark.currentLine || bookmark.line || 1
  await runWorkspaceTransition(async () => {
    const tab = await store.openFile(fileId, commitCurrentTable)
    if (!tab || active.value?.sessionId !== sessionId) return
    if (!tab.base.readOnly && tab.mode !== 'live') tab.mode = 'edit'
    await nextTick()
    const areaId = tab.areaId ?? focusedAreaId.value
    paneForTab(tab)?.reveal(line)
    store.recordNavigation({ line }, tab, areaId)
    bookmarksOpen.value = false
  })
}

async function navigateHistoryInArea(areaId: string, direction: -1 | 1) {
  if (workspaceLocked.value) return
  let result = await store.navigateHistory(areaId, direction)
  if (!result.ok && result.entry) {
    const action = await ask({
      title: 'Недоступная запись истории',
      message: result.message ?? 'Документ из истории недоступен.',
      primary: 'Пропустить запись',
    })
    if (action !== 'primary') {
      notice.value = result.message ?? 'Переход отменён.'
      return
    }
    result = await store.navigateHistory(areaId, direction, { skipMissing: true })
  }
  if (!result.ok) {
    if (result.message) notice.value = result.message
    return
  }
  await nextTick()
  const pane = paneTarget(areaId)
  if (result.entry?.fragment) pane?.heading(result.entry.fragment)
  else if (result.entry?.line) pane?.reveal(result.entry.line)
  else {
    pane?.restoreScroll(result.entry?.editorScroll ?? 0, result.entry?.previewScroll ?? 0)
    if (result.tab && result.tab.mode !== 'read') pane?.focus()
  }
}

async function openNamedWorkspaceSet(name: string) {
  if (workspaceLocked.value || switching.value) return
  const prepared = await store.prepareNamedWorkspace(name)
  if (!prepared) return
  let applied = false
  await runWorkspaceTransition(async () => {
    if (!(await guard(tabs.value, 'switch'))) return
    await store.applyPreparedNamedWorkspace(prepared)
    applied = true
  })
  if (applied) {
    workspacesOpen.value = false
    recoveryOpen.value = recoveryCount.value > 0
    inspectedImage.value = undefined
    inspectedAttachment.value = undefined
    attachmentsPanelOpen.value = false
  }
}

async function openRefactorCommands(operation = '') {
  if (!active.value || switching.value || workspaceLocked.value) return
  if (!commitCurrentTable()) return
  if (!(await ensureInputSettled(tabs.value, 'refactor'))) return
  refactorInitialOperation.value = operation || 'replace'
  commandsOpen.value = true
}

async function openGlobalReplace() {
  await openRefactorCommands('replace')
}

async function openExtract() {
  await openRefactorCommands('extract')
}

async function openMerge() {
  await openRefactorCommands('merge')
}

function openAreaBeside() {
  const tab = current.value
  if (!tab) return
  store.openAreaWithView(tab, { mode: tab.mode })
}

function closeTabByKey(key: string) {
  const tab = tabs.value.find(candidate => candidate.key === key)
  if (tab) void closeTab(tab)
}

function sourceLineFromPane(key: string, line: number) {
  const tab = tabs.value.find(candidate => candidate.key === key)
  if (!tab) return
  store.activateTab(tab)
  if (tab.mode !== 'edit' && tab.mode !== 'live') tab.mode = 'edit'
  void goToLine(line, false)
}

function selectImageFromPane(key: string, order: number) {
  const tab = tabs.value.find(candidate => candidate.key === key)
  if (!tab) return
  store.activateTab(tab)
  openImageParamsFromPreview(order)
}

function resizeAreas(areaId: string, delta: number) {
  const area = areas.value.find(item => item.id === areaId)
  if (!area) return
  const currentSize = area.size || 1
  store.resizeArea(areaId, currentSize + delta)
}

function showOverview(kind: 'graph' | 'tags' | 'collections' | 'problems') {
  if (!commitCurrentTable()) return
  if (!overview.value) {
    inspectedAttachment.value = undefined
    attachmentsPanelOpen.value = false
  }
  if (kind !== 'graph') graphCenterId.value = ''
  overview.value = kind
}

function toggleRecovery() {
  if (!commitCurrentTable()) return
  overview.value = undefined
  inspectedAttachment.value = undefined
  attachmentsPanelOpen.value = false
  recoveryOpen.value = !recoveryOpen.value
  if (recoveryOpen.value) void store.loadRecovery()
}

function resizeSidebar(width: number) {
  sidebarWidth.value = Math.max(210, Math.min(420, Math.round(width)))
}

function resizeFromPointer(event: PointerEvent) {
  if (!(event.currentTarget instanceof HTMLElement)) return
  event.currentTarget.setPointerCapture(event.pointerId)
  resizeSidebar(event.clientX)
}

function toggleAssistant(open: boolean) {
  assistantOpen.value = open
  void nextTick(() => {
    if (open) assistantPanel.value?.focus()
    else assistantToggle.value?.focus()
  })
}

async function askAboutSelection() {
  toggleAssistant(true)
  await nextTick()
  assistantPanel.value?.command('Объясни выделенный текст.', false, 'selection')
}

function resizeAssistant(width: number) {
  assistantWidth.value = Math.max(325, Math.min(450, Math.round(width)))
}

function resizeAssistantFromPointer(event: PointerEvent) {
  if (!(event.currentTarget instanceof HTMLElement)) return
  event.currentTarget.setPointerCapture(event.pointerId)
  resizeAssistant(window.innerWidth - event.clientX)
}

function moveAssistantResizer(event: PointerEvent) {
  if (event.buttons === 1) resizeAssistant(window.innerWidth - event.clientX)
}

async function navigateCitation(citation: app.CitationResponse) {
  if (!citation.fileId || !commitCurrentTable()) return
  const ref = store.sessionRef()
  const source = citation.source
  let tab: Tab | undefined
  let line = citation.line
  let column = citation.column
  if (source.draft) {
    tab = tabs.value.find(item => item.path === source.path && item.editSeq === source.editSeq && item.base.revision === source.revision)
    line = source.firstLine
    column = source.column
    if (!tab) {
      notice.value = 'Черновик изменился. Текст доступен в карточке цитаты.'
      return
    }
    activeKey.value = tab.key
  } else {
    if (!line) return
    try {
      const checked = await call(() => bindings.OpenIndexed({
        ...ref, fileId: citation.fileId, revision: citation.currentRevision, line,
        query: '', namesOnly: false, searchResult: false,
      }))
      if (ref.sessionId !== active.value?.sessionId) return
      tab = await store.openFile(checked.node.id, commitCurrentTable)
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) notice.value = explanation(reason)
      return
    }
  }
  if (!tab || ref.sessionId !== active.value?.sessionId || current.value?.key !== tab.key) return
  overview.value = undefined
  inspectedImage.value = undefined
  if (window.matchMedia('(max-width: 1160px)').matches) assistantOpen.value = false
  if (!tab.base.readOnly && tab.mode !== 'live') tab.mode = 'edit'
  await nextTick()
  if (!editor.value?.revealRange(line, column, source.text)) await goToLine(line)
}

const contextTokenValue = computed(() => {
  const tab = current.value
  const selection = tab ? store.state(tab)?.selection.main : undefined
  return [
    active.value?.sessionId ?? '', focusedAreaId.value, activeKey.value, tab?.key ?? '',
    tab?.fileId ?? '', tab?.editSeq ?? 0, tab?.base.revision ?? '', tab?.base.readOnly ? '1' : '0',
    gitSettings.value?.readOnly ? '1' : '0', tab?.dirty ? '1' : '0', tab?.pendingCell ? '1' : '0',
    tab?.saving ? '1' : '0', tab?.missing ? '1' : '0', tab?.disk ? '1' : '0',
    tab?.uncertain ? '1' : '0', switching.value ? '1' : '0', tab?.mode ?? '', documentMode.value ?? '',
    selection ? selection.anchor + ':' + selection.head : '',
  ].join('|')
})

const commandContext: CommandContext = {
  get hasVault() { return !!active.value },
  get switching() { return switching.value },
  get workspaceLocked() { return workspaceLocked.value },
  get fts5() { return !!active.value?.fts5 },
  get indexRunning() { return !!indexStatus.value?.running },
  get indexSchemaUnsupported() { return indexStatus.value?.code === 'INDEX_SCHEMA' },
  get gitReadOnly() { return !!gitSettings.value?.readOnly },
  get hasCurrent() { return !!current.value },
  get currentReadOnly() { return !!current.value?.base.readOnly },
  get currentMarkdown() { return !!current.value && isMarkdown(current.value.path) },
  get currentDirty() { return !!current.value && (current.value.dirty || current.value.uncertain) },
  get currentSaving() { return !!current.value?.saving },
  get currentPendingCell() { return !!current.value?.pendingCell },
  get currentConflict() { return !!current.value?.disk },
  get currentMissing() { return !!current.value?.missing },
  get currentUncertain() { return !!current.value?.uncertain },
  get currentMode() { return documentMode.value ?? current.value?.mode ?? 'read' },
  get canExportNote() { return canExportNote.value },
  get hasSelection() {
    const tab = current.value
    const selection = tab ? store.state(tab)?.selection.main : undefined
    return !!selection && selection.from !== selection.to
  },
  get paletteOpen() { return paletteOpen.value },
  get zen() { return zen.value },
  get areaCount() { return areas.value.length },
  get canGoBack() { return store.canGoBack(focusedAreaId.value) },
  get canGoForward() { return store.canGoForward(focusedAreaId.value) },
  get selectionRangeCount() {
    const tab = current.value
    return tab ? (store.state(tab)?.selection.ranges.length ?? 1) : 1
  },
  contextToken() {
    return contextTokenValue.value
  },
  chooseVault: () => choose(),
  closeVault: () => closeVault(),
  toggleExplorer: () => { explorerOpen.value = !explorerOpen.value },
  toggleGit: () => { gitOpen.value = true },
  toggleAssistant: () => { toggleAssistant(!assistantOpen.value) },
  openRefactorCommands: () => openRefactorCommands(),
  openGlobalReplace: () => openGlobalReplace(),
  openExtract: () => openExtract(),
  openMerge: () => openMerge(),
  openTemplate: () => openTemplate(),
  openToday: () => openToday(),
  openCapture: () => openCapture(),
  openNotesSettings: () => { notesSettingsOpen.value = true },
  openExport: next => openExport(next),
  openPrivacySettings: () => { privacySettingsOpen.value = true },
  openAttachmentSettings: () => { attachmentSettingsOpen.value = true },
  showAttachmentPanel: () => showAttachmentPanel(),
  openAutoSaveSettings: () => { autoSaveSettingsOpen.value = true },
  openRendererSettings: () => { rendererSettingsOpen.value = true },
  toggleRecovery: () => toggleRecovery(),
  openDiagnostics: () => { diagnosticsOpen.value = true },
  openSearch: mode => { searchMode.value = mode },
  create: folder => create(folder),
  refreshFolder: () => { void store.loadFolder(selectedFolder.value) },
  openOverview: kind => {
    if (kind === 'graph') openGraphOverview()
    else showOverview(kind)
  },
  saveDocument: () => save(),
  closeCurrentTab: async () => {
    const tab = current.value
    if (tab) await closeTab(tab)
  },
  setMode: mode => setMode(mode),
  toggleEditMode: () => {
    const tab = current.value
    if (tab) setMode(tab.mode === 'read' ? 'edit' : 'read')
  },
  openAreaBeside: () => openAreaBeside(),
  closeFocusedArea: () => { store.closeArea(focusedAreaId.value) },
  focusAreaOffset: direction => {
    const index = areas.value.findIndex(area => area.id === focusedAreaId.value)
    if (index < 0 || areas.value.length < 2) return
    const next = (index + direction + areas.value.length) % areas.value.length
    const target = areas.value[next]
    if (target) store.focusArea(target.id)
  },
  openEditorWindow: () => openEditorWindow(),
  importImage: () => importImage(),
  startPickedImport: () => startPickedImport(),
  openImageParamsAtSelection: () => openImageParamsAtSelection(),
  insertTable: () => { editor.value?.createTable() },
  openBasesCreate: () => openBasesCreate(),
  askAboutSelection: () => askAboutSelection(),
  toggleFavorite: () => toggleCurrentFavorite(),
  toggleNoteLinks: () => { noteLinksOpen.value = !noteLinksOpen.value },
  openNoteGraph: () => openNoteGraph(),
  copyCurrent: async () => { if (current.value) await store.copy(content.value) },
  openPalette: () => openPalette(),
  openWorkspaceSets: () => { workspacesOpen.value = true },
  navigateHistory: direction => navigateHistoryInArea(focusedAreaId.value, direction),
  openBookmarks: () => { bookmarksOpen.value = true },
  openHistory: () => { historyOpen.value = true },
  addBookmark: kind => addBookmarkAtCursor(kind),
  previewLinkAtCursor: () => previewLinkUnderCursor(),
  updateTableOfContents: () => updateTableOfContents(),
  openWriting: () => { writingOpen.value = true },
  toggleZen: () => toggleZen(),
  indexAction: rebuild => indexAction(rebuild),
}
const commandRegistry = createCommandRegistry(APP_COMMANDS, commandContext)
const paletteItems = computed(() => commandRegistry.items())
const paletteById = computed(() => new Map(paletteItems.value.map(item => [item.id, item])))

const MENU_NAMES: Record<MenuId, string> = {
  project: 'Проект', overview: 'Обзор', insert: 'Вставка', document: 'Документ', mode: 'Режим документа',
}

interface MenuItemOverride {
  title?: string
  titleAttr?: string
  role?: ActionMenuItem['role']
  checked?: boolean
}

function buildMenuSections(
  definitions: readonly MenuSectionDefinition[],
  options: {
    include?: (id: string) => boolean
    override?: (id: string, item: PaletteCommand) => MenuItemOverride
  } = {},
): ActionMenuSection[] {
  return definitions.map(section => ({
    id: section.id,
    title: section.title,
    items: section.commands
      .filter(id => options.include?.(id) ?? true)
      .map(id => {
        const item = paletteById.value.get(id)
        const override = item ? options.override?.(id, item) ?? {} : {}
        return {
          id,
          title: override.title ?? MENU_SHORT_LABELS[id] ?? item?.title ?? id,
          shortcut: item?.shortcut,
          titleAttr: override.titleAttr ?? MENU_TITLE_HINTS[id] ?? item?.title ?? id,
          disabled: !item?.available,
          reason: item && !item.available ? item.reason : undefined,
          role: override.role,
          checked: override.checked,
        }
      }),
  }))
}

const currentMarkdown = computed(() => !!current.value && isMarkdown(current.value.path))
const gitLabel = computed(() => gitStatus.value ? `Git · ${gitStatus.value.branch || 'Detached HEAD'}` : 'Git')
const documentPathLabel = computed(() => {
  const tab = current.value
  if (!tab) return ''
  return docTiny.value ? (tab.path.split('/').at(-1) ?? tab.path) : tab.path
})
const availableModes = computed(() => MODE_COMMANDS.flatMap(id => {
  const item = paletteById.value.get(id)
  if (!item?.available) return []
  return [{ id, mode: id.slice('document.mode.'.length), label: MODE_LABELS[id] ?? item.title }]
}))
const modeMenuSectionsBuilt = computed<ActionMenuSection[]>(() => [{
  id: 'document-modes',
  items: MODE_COMMANDS.flatMap(id => {
    const item = paletteById.value.get(id)
    if (!item?.available) return []
    const mode = id.slice('document.mode.'.length)
    return [{
      id, title: MODE_LABELS[id] ?? item.title, disabled: false,
      role: 'menuitemradio' as const, checked: documentMode.value === mode,
    }]
  }),
}])
const currentModeLabel = computed(() => MODE_LABELS[modeCommandFromValue(documentMode.value)] ?? 'Чтение')
const currentModeShortLabel = computed(() => {
  const id = modeCommandFromValue(documentMode.value)
  return id === 'document.mode.live' ? 'Живой' : (MODE_SHORT_LABELS[id] ?? currentModeLabel.value)
})
const projectMenuSectionsBuilt = computed(() => buildMenuSections(projectMenuSections(topbarCompact.value), {
  override: id => {
    if (id === 'explorer.toggle') return { role: 'menuitemcheckbox', checked: explorerOpen.value }
    if (id === 'git.toggle') return { title: gitLabel.value, titleAttr: gitLabel.value }
    if (id === 'attachments.toggle') return { role: 'menuitemcheckbox', checked: attachmentsPanelOpen.value }
    if (id === 'recovery.toggle') {
      return {
        title: 'Восстановление' + (recoveryCount.value ? ' · ' + recoveryCount.value : ''),
        role: 'menuitemcheckbox', checked: recoveryOpen.value,
      }
    }
    return {}
  },
}))
const overviewMenuSectionsBuilt = computed(() => buildMenuSections(OVERVIEW_MENU_SECTIONS, {
  override: id => ({
    role: 'menuitemradio',
    checked: overview.value === id.slice('overview.'.length),
  }),
}))
const insertMenuSectionsBuilt = computed(() => buildMenuSections(INSERT_MENU_SECTIONS))
const documentMenuSectionsBuilt = computed(() => buildMenuSections(
  documentMenuSections(!!currentMarkdown.value && docInsertInDocument.value),
  {
    include: id => currentMarkdown.value ||
      !(DOCUMENT_MARKDOWN_ONLY_COMMANDS as readonly string[]).includes(id),
    override: id => {
      if (id === 'document.favoriteToggle') {
        return {
          title: currentFavorite.value ? 'В избранном' : 'В избранное',
          role: 'menuitemcheckbox', checked: currentFavorite.value,
        }
      }
      if (id === 'writing.open') {
        return { title: 'Проверка' + (writingCount.value ? ' · ' + writingCount.value : '') }
      }
      if (id === 'zen.toggle') return { role: 'menuitemcheckbox', checked: zen.value }
      return {}
    },
  },
))
const canSaveCurrent = computed(() => !!current.value && !current.value.base.readOnly && !gitSettings.value?.readOnly)
const saveDisabled = computed(() => {
  const tab = current.value
  if (!tab) return true
  return (!tab.dirty && !tab.pendingCell) || tab.saving || !!tab.disk || tab.missing || tab.uncertain
})

function focusMenuTrigger(menu: MenuId) {
  void nextTick(() => {
    if (menu === 'project') projectMenu.value?.focusTrigger()
    else if (menu === 'overview') overviewMenu.value?.focusTrigger()
    else if (menu === 'document') documentMenu.value?.focusTrigger()
    else if (menu === 'insert') {
      if (docInsertInDocument.value) documentMenu.value?.focusTrigger()
      else insertMenu.value?.focusTrigger()
    }
  })
}

const menuController = createMenuController({
  registry: commandRegistry,
  contextToken: () => contextTokenValue.value,
  menuName: menu => MENU_NAMES[menu],
  beforeExecute: async () => { await nextTick() },
  onDenied: message => { notice.value = message },
  onClosed: (menu, reason) => {
    if (reason === 'context' || reason === 'resize' || reason === 'escape') focusMenuTrigger(menu)
  },
})
const { openMenu } = menuController

function toggleMenu(menu: MenuId) {
  menuController.toggle(menu)
}

function closeMenu(menu: MenuId) {
  if (menuController.openMenu.value !== menu) return
  menuController.close('programmatic')
}

function selectMenuCommand(menu: MenuId, id: string) {
  void menuController.select(menu, id)
}

watch(contextTokenValue, () => {
  menuController.closeIfContextChanged()
})

watch(topbarWidth, (width, previous) => {
  if (Math.abs(width - previous) < 0.5) return
  const menu = menuController.openMenu.value
  if (menu !== 'project' && menu !== 'overview') return
  menuController.close('resize')
})

watch(documentPanelWidth, (width, previous) => {
  if (Math.abs(width - previous) < 0.5) return
  const menu = menuController.openMenu.value
  if (menu !== 'insert' && menu !== 'document' && menu !== 'mode') return
  menuController.close('resize')
})

watch([workspaceLocked, captureSending, zen, hotkeyModalOpen], () => {
  if (!menuController.openMenu.value) return
  if (workspaceLocked.value || captureSending.value || zen.value || hotkeyModalOpen.value) {
    menuController.close('programmatic')
  }
})

watch(topbarEl, (element, _previous, onCleanup) => {
  topbarObserver?.disconnect()
  topbarObserver = undefined
  if (!element) return
  if (typeof ResizeObserver === 'undefined') {
    topbarWidth.value = element.clientWidth
    return
  }
  topbarObserver = new ResizeObserver(entries => {
    const entry = entries[0]
    if (entry) topbarWidth.value = entry.contentRect.width
  })
  topbarObserver.observe(element)
  onCleanup(() => {
    topbarObserver?.disconnect()
    topbarObserver = undefined
  })
}, { immediate: true, flush: 'post' })

watch(documentPanelEl, (element, _previous, onCleanup) => {
  documentPanelObserver?.disconnect()
  documentPanelObserver = undefined
  if (!element) return
  if (typeof ResizeObserver === 'undefined') {
    documentPanelWidth.value = element.clientWidth
    return
  }
  documentPanelObserver = new ResizeObserver(entries => {
    const entry = entries[0]
    if (entry) documentPanelWidth.value = entry.contentRect.width
  })
  documentPanelObserver.observe(element)
  onCleanup(() => {
    documentPanelObserver?.disconnect()
    documentPanelObserver = undefined
  })
}, { immediate: true, flush: 'post' })

function openPalette() {
  if (workspaceLocked.value || paletteOpen.value) return
  paletteToken.value = commandContext.contextToken()
  paletteOpen.value = true
}

async function executeCommand(id: string): Promise<CommandResult> {
  const result = await commandRegistry.execute(id)
  if (!result.ok && result.message) notice.value = result.message
  return result
}

async function runPaletteCommand(id: string, token: string): Promise<CommandResult> {
  const check = commandRegistry.check(id, token)
  if (!check.ok) return check
  paletteOpen.value = false
  await nextTick()
  const result = await commandRegistry.execute(id, token)
  if (!result.ok && result.message) notice.value = result.message
  return result
}

async function isWindowFullscreen(): Promise<boolean> {
  if (!('runtime' in window)) return false
  try {
    return await WindowIsFullscreen()
  } catch {
    return false
  }
}

function applyWindowFullscreen(fullscreen: boolean) {
  if (!('runtime' in window)) return
  try {
    if (fullscreen) WindowFullscreen()
    else WindowUnfullscreen()
  } catch {
    // Browser-only previews do not expose the Wails runtime.
  }
}

async function toggleZen() {
  if (!active.value || workspaceLocked.value) return
  if (!zen.value) {
    if (!current.value) {
      notice.value = 'Откройте заметку для режима Zen.'
      return
    }
    zenReturnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
    const wasFullscreen = await isWindowFullscreen()
    zenSnapshot = {
      explorerOpen: explorerOpen.value,
      assistantOpen: assistantOpen.value,
      assistantFullscreen: assistantFullscreen.value,
      sidebarWidth: sidebarWidth.value,
      assistantWidth: assistantWidth.value,
      noteLinksOpen: noteLinksOpen.value,
      attachmentsPanelOpen: attachmentsPanelOpen.value,
      recoveryOpen: recoveryOpen.value,
      overview: overview.value,
      inspectedImage: inspectedImage.value,
      inspectedAttachment: inspectedAttachment.value,
      wasFullscreen,
    }
    overview.value = undefined
    inspectedImage.value = undefined
    inspectedAttachment.value = undefined
    noteLinksOpen.value = false
    attachmentsPanelOpen.value = false
    recoveryOpen.value = false
    assistantFullscreen.value = false
    zen.value = true
    applyWindowFullscreen(true)
    await nextTick()
    if (documentMode.value !== 'read') editor.value?.focus()
    return
  }
  const snapshot = zenSnapshot
  zenSnapshot = undefined
  zen.value = false
  applyWindowFullscreen(snapshot?.wasFullscreen === true)
  if (snapshot) {
    explorerOpen.value = snapshot.explorerOpen
    assistantOpen.value = snapshot.assistantOpen
    assistantFullscreen.value = snapshot.assistantFullscreen
    sidebarWidth.value = snapshot.sidebarWidth
    assistantWidth.value = snapshot.assistantWidth
    noteLinksOpen.value = snapshot.noteLinksOpen
    attachmentsPanelOpen.value = snapshot.attachmentsPanelOpen
    recoveryOpen.value = snapshot.recoveryOpen
    overview.value = snapshot.overview
    inspectedImage.value = snapshot.inspectedImage
    inspectedAttachment.value = snapshot.inspectedAttachment
  }
  await nextTick()
  const focusTarget = zenReturnFocus
  zenReturnFocus = null
  if (current.value && documentMode.value !== 'read') editor.value?.focus()
  else if (focusTarget?.isConnected && focusTarget.getClientRects().length) focusTarget.focus()
}

function keys(event: KeyboardEvent) {
  if (workspaceLocked.value) return
  if (event.isComposing || paletteOpen.value) return
  if (menuController.openMenu.value && (event.key === 'Escape' || event.code === 'Escape')) {
    event.preventDefault()
    event.stopPropagation()
    menuController.close('escape')
    return
  }
  if (modal.value || gitOpen.value || diagnosticsOpen.value || commandsOpen.value ||
    refactorOpen.value || exportOpen.value || privacySettingsOpen.value || captureOpen.value ||
    basesCreateOpen.value || assistant.review || assistant.continuity || assistant.exportPreview ||
    hotkeyModalOpen.value) return
  if ((event.key === 'Escape' || event.code === 'Escape') && linkPreview.visible) {
    event.preventDefault()
    linkPreview.hide()
    return
  }
  if ((event.key === 'Escape' || event.code === 'Escape') && zen.value &&
    !event.ctrlKey && !event.metaKey && !event.altKey) {
    event.preventDefault()
    void toggleZen()
    return
  }
  const command = commandRegistry.matchShortcut(event)
  if (!command) return
  event.preventDefault()
  const openMenuId = menuController.openMenu.value
  if (openMenuId) {
    menuController.close('programmatic')
    focusMenuTrigger(openMenuId)
    void nextTick().then(() => executeCommand(command.id))
    return
  }
  void executeCommand(command.id)
}

watch([
  () => active.value?.sessionId, () => current.value?.key, () => current.value?.editSeq,
  () => current.value?.base.readOnly, () => current.value?.mode, () => writing.spellEnabled,
], () => {
  const tab = current.value
  if (!active.value || !tab || !isMarkdown(tab.path) || tab.base.readOnly || tab.missing ||
    writing.sessionId !== active.value.sessionId) return
  writing.scheduleCheck(tab.key, tab.editSeq, store.text(tab))
}, { flush: 'post' })

function onWindowFocus() {
  void store.checkDisk()
  void checkHotkeyCall()
}

onMounted(() => {
  void store.loadRecent()
  unsubscribe = onClose(() => { void closeVault(true) })
  unsubscribeAnswer = onAnswer(assistant.receive)
  unsubscribeAutoCommit = onAutoCommit(git.receiveAutoCommit)
  unsubscribeHotkey = onCaptureHotkey(event => { void routeHotkeyCall(event) })
  unsubscribeEditorWindow = onEditorWindow(event => { void store.receiveEditorWindowEvent(event) })
  ticker = setInterval(() => { void store.checkDisk() }, 3500)
  window.addEventListener('keydown', keys, true)
  window.addEventListener('focus', onWindowFocus)
})
onBeforeUnmount(() => {
  if (zen.value) applyWindowFullscreen(zenSnapshot?.wasFullscreen === true)
  topbarObserver?.disconnect()
  documentPanelObserver?.disconnect()
  unsubscribe?.()
  unsubscribeAnswer?.()
  unsubscribeAutoCommit?.()
  unsubscribeHotkey?.()
  unsubscribeEditorWindow?.()
  linkPreview.hide()
  writing.reset()
  assistant.bind('')
  git.bind('')
  clearInterval(ticker)
  window.removeEventListener('keydown', keys, true)
  window.removeEventListener('focus', onWindowFocus)
  store.clear()
})

</script>

<template>
  <div class="shell" :class="{ 'zen-mode': zen }">
    <button v-if="zen" type="button" class="ghost zen-exit-button" title="Esc" @click="executeCommand('zen.toggle')">
      Выйти из Zen <kbd>Esc</kbd>
    </button>
    <header ref="topbarEl" class="topbar" :inert="workspaceLocked || captureSending">
      <div class="brand"><img class="brand-mark" :src="atlasIcon" alt=""> Атлас</div>
      <span v-if="active" class="vault-name" :title="active.name">{{ active.name }}</span>
      <template v-if="active">
        <CommandMenu
          ref="projectMenu" menu-id="project-menu" label="Проект" menu-name="Проект"
          :title="'Проект: ' + active.name" :header="active.name"
          :sections="projectMenuSectionsBuilt" :open="openMenu === 'project'"
          button-class="project-menu-toggle"
          @toggle="toggleMenu('project')" @close="closeMenu('project')"
          @select="id => selectMenuCommand('project', id)"
        />
        <CommandMenu
          ref="overviewMenu" menu-id="overview-menu" label="Обзор" menu-name="Обзор"
          title="Обзор базы" :header="active.name"
          :sections="overviewMenuSectionsBuilt" :open="openMenu === 'overview'"
          button-class="overview-menu-toggle"
          @toggle="toggleMenu('overview')" @close="closeMenu('overview')"
          @select="id => selectMenuCommand('overview', id)"
        />
        <button
          v-if="active.fts5" class="button global-search" aria-label="Поиск" :title="topbarCompact ? undefined : 'Ctrl+K'"
          @click="executeCommand('search.search')"
        >Поиск <kbd v-if="!topbarCompact" class="search-shortcut">Ctrl+K</kbd></button>
      </template>
      <div class="top-actions">
        <button class="ghost command-palette-toggle" title="Ctrl+Shift+P" @click="executeCommand('app.palette')">Команды</button>
        <template v-if="active">
          <button
            v-if="!topbarCompact" class="ghost explorer-toggle" :aria-pressed="explorerOpen"
            @click="executeCommand('explorer.toggle')"
          >Файлы</button>
          <button
            v-if="!topbarCompact" class="ghost git-toggle" aria-label="Git"
            :title="'Ctrl+Shift+G · ' + gitLabel" @click="executeCommand('git.toggle')"
          >{{ gitLabel }}</button>
          <button
            ref="assistantToggle" class="ghost assistant-toggle" title="Ctrl+Shift+A"
            :aria-expanded="assistantOpen" @click="executeCommand('assistant.toggle')"
          >Ассистент</button>
        </template>
        <button v-else class="button open-vault-button" :disabled="switching || forgetting" @click="executeCommand('vault.choose')">
          Открыть папку
        </button>
      </div>
    </header>

    <div v-if="error" class="message error global-message" role="alert">
      <span>{{ error }}</span><button class="ghost" aria-label="Скрыть сообщение" @click="error = ''">×</button>
    </div>
    <div v-if="notice" class="message global-message" role="status">
      <span>{{ notice }}</span><button class="ghost" aria-label="Скрыть уведомление" @click="notice = ''">×</button>
    </div>
    <div v-if="store.historyWarning" class="message global-message history-warning-banner" role="alert">
      <span>{{ store.historyWarning.message }}</span>
      <button type="button" class="link-button" @click="historyOpen = true">Открыть историю и повторить</button>
      <button type="button" class="ghost" aria-label="Скрыть предупреждение истории" @click="store.historyWarning = undefined">×</button>
    </div>
    <div v-if="autoCommitLabel" class="message global-message" role="status">
      <span>{{ autoCommitLabel }}</span>
      <button class="ghost" @click="gitOpen = true">Открыть Git</button>
    </div>
    <div v-if="gitSettings?.readOnly" class="message error global-message" role="alert">
      <span>Запись приостановлена после Pull. Проверьте рабочую папку и обновите статус Git.</span>
    </div>

    <main v-if="!active" class="welcome">
      <section>
        <h1>Локальная база знаний</h1>
        <p>Откройте папку с заметками Markdown.</p>
        <button ref="chooseFolder" class="button primary" :disabled="switching || forgetting" @click="executeCommand('vault.choose')">Выбрать папку</button>
        <div v-if="recent.length" class="recent">
          <h2>Недавние базы</h2>
          <div v-for="profile in recent" :key="profile.vaultId" class="recent-row">
            <button class="recent-item" :disabled="switching || forgetting || profile.forgetPending" @click="openRecent(profile.vaultId)">
              {{ profile.name }} <span aria-hidden="true">›</span>
            </button>
            <button
              type="button" class="ghost" :aria-disabled="forgetting || switching"
              :aria-label="(profile.forgetPending ? 'Повторить очистку ' : 'Забыть базу ') + profile.name" @click="forgetRecent(profile.vaultId)"
            >
              {{ profile.forgetPending ? 'Повторить очистку' : 'Забыть базу' }}
            </button>
          </div>
        </div>
      </section>
    </main>

    <div
      v-else class="workspace" :inert="workspaceLocked || captureSending" :aria-busy="workspaceLocked || captureSending" :class="{ 'explorer-hidden': !explorerOpen, 'with-assistant': assistantOpen, 'assistant-fullscreen': assistantOpen && assistantFullscreen }"
      :style="{ '--sidebar-width': sidebarWidth + 'px', '--assistant-width': assistantWidth + 'px' }"
    >
      <aside v-if="explorerOpen" class="explorer">
        <div class="explorer-actions">
          <button class="ghost" title="Ctrl+N" @click="executeCommand('file.create')">+ Заметка</button>
          <button class="ghost" @click="executeCommand('file.createFolder')">+ Папка</button>
          <button class="ghost" aria-label="Обновить папку" @click="executeCommand('folder.refresh')">↻</button>
        </div>
        <WorkspaceTree ref="tree" @open="openNode" />
      </aside>
      <div
        v-if="explorerOpen" class="sidebar-resizer" role="separator" aria-label="Ширина дерева"
        aria-orientation="vertical" aria-valuemin="210" aria-valuemax="420" :aria-valuenow="sidebarWidth" tabindex="0"
        @pointerdown="resizeFromPointer"
        @pointermove="event => { if (event.buttons === 1) resizeSidebar(event.clientX) }"
        @keydown.left.prevent="resizeSidebar(sidebarWidth - 10)"
        @keydown.right.prevent="resizeSidebar(sidebarWidth + 10)"
      />

      <main class="work-area">
        <section v-if="attachmentBatch" class="attachment-results" role="region" aria-label="Результаты вложений">
          <div class="section-title">
            <h2>Вложения</h2>
            <button class="ghost" :disabled="attachmentBatch.running" @click="closeAttachmentBatch">Закрыть</button>
          </div>
          <p v-if="attachmentBatch.running" role="status">
            Копирование файлов…
            <button type="button" class="link-button" :disabled="attachmentBatch.stopped" @click="stopAttachmentImport">Остановить импорт</button>
          </p>
          <p v-if="attachmentBatch.needsRecovery" class="message" role="status">
            <span>{{ attachmentBatch.recoveryReason }}</span>
            <button type="button" class="link-button" @click="getRecoveredAttachmentLinks">Получить ссылки</button>
            <button type="button" class="link-button" @click="insertRecoveredAttachmentLinks">Вставить ссылки</button>
          </p>
          <ul class="attachment-result-list">
            <li v-for="item in attachmentBatch.items" :key="item.id" class="attachment-result-item" :data-status="item.status">
              <strong>{{ item.name }}</strong>
              <span class="attachment-status">{{ attachmentStatusLabel(item.status) }}</span>
              <span v-if="item.attachment" class="attachment-path">{{ item.attachment.path }}</span>
              <span v-if="item.error" class="attachment-item-error" role="alert">{{ item.error }}</span>
            </li>
          </ul>
          <div v-if="attachmentBatch.linksRecovered.length" class="attachment-recovered">
            <p>Ссылки для заметки «{{ attachmentBatch.recoveryNotePath }}»:</p>
            <ul>
              <li v-for="(link, index) in attachmentBatch.linksRecovered" :key="index"><code>{{ link }}</code></li>
            </ul>
          </div>
        </section>

        <GraphView
          v-if="overview === 'graph'" :key="active.sessionId" :session-id="active.sessionId"
          :generation="indexStatus?.generation ?? 0" :index-key="overviewIndexKey" :updating="indexStatus?.running ?? false"
          :folders="graphFolders" :center-id="graphCenterId" :center-path="graphCenterPath"
          @close="closeGraph" @open="openGraphNode"
        />
        <TagCloudView
          v-else-if="overview === 'tags'" :key="active.sessionId" :session-id="active.sessionId"
          :generation="indexStatus?.generation ?? 0" :index-key="overviewIndexKey" :updating="indexStatus?.running ?? false"
          @close="closeTags" @tag="searchTag"
        />
        <CollectionsView
          v-else-if="overview === 'collections'" :key="active.sessionId" :session-id="active.sessionId"
          :generation="indexStatus?.generation ?? 0" :index-key="overviewIndexKey" :updating="indexStatus?.running ?? false"
          @close="closeCollections" @open="openCollectionNode"
        />
        <ProblemsView
          v-else-if="overview === 'problems'" :key="active.sessionId" :session-id="active.sessionId"
          :generation="indexStatus?.generation ?? 0" :index-key="overviewIndexKey" :updating="indexStatus?.running ?? false"
          @close="closeProblems" @open="openProblemNode"
        />
        <AttachmentPanel
          v-else-if="attachmentsPanelOpen" :key="active.sessionId" :session-id="active.sessionId"
          @close="closeAttachmentsPanel" @open-file="openAttachmentPath" @open-usage="openAttachmentUsage"
          @settings="attachmentSettingsOpen = true"
        />
        <section v-else-if="recoveryOpen" class="recovery">
          <div class="section-title"><h2>Восстановление</h2><button class="ghost" @click="recoveryOpen = false">Закрыть</button></div>
          <p v-if="!recoveryCount">Сохранённых черновиков и незавершённых замен нет.</p>
          <p v-if="recovery?.unreadable" role="alert">Повреждённых записей: {{ recovery.unreadable }}. Они сохранены в профиле.</p>
          <div v-for="entry in recovery?.drafts" :key="entry.draft.id" class="recovery-card">
            <h3>{{ entry.draft.path }}</h3>
            <p v-if="draftDate(entry.draft.updatedAt)">{{ draftDate(entry.draft.updatedAt) }}</p>
            <p v-if="entry.status === 'conflict'">Файл изменился после создания черновика.</p>
            <p v-if="entry.status === 'missing'">Исходный файл недоступен.</p>
            <details><summary>Посмотреть черновик</summary><pre>{{ entry.draft.text }}</pre></details>
            <div class="row-actions">
              <button v-if="entry.disk" class="button" @click="restore(entry)">{{ entry.status === 'conflict' ? 'Сравнить' : 'Восстановить в редакторе' }}</button>
              <button class="ghost" @click="store.copy(entry.draft.text)">Сохранить копию</button>
              <button class="ghost" @click="removeDraft(entry)">Удалить черновик</button>
            </div>
          </div>
          <div v-for="entry in recovery?.uncertain" :key="entry.id" class="recovery-card">
            <h3>{{ entry.path }}</h3>
            <p>Замена требует сверки. Доступные версии сохранены.</p>
            <details v-for="version in entry.versions" :key="version.kind">
              <summary>{{ { disk: 'Текущая версия', backup: 'Резервная версия', staged: 'Подготовленная версия' }[version.kind] ?? version.kind }}</summary>
              <pre>{{ version.text }}</pre>
              <button class="ghost" @click="store.copy(version.text)">Сохранить копию</button>
            </details>
          </div>
        </section>

        <AttachmentCard
          v-else-if="inspectedAttachment" :node="inspectedAttachment"
          @close="inspectedAttachment = undefined" @reveal="revealAttachmentInTree"
        />
        <section v-else-if="inspectedImage" class="standalone-image">
          <div class="document-toolbar"><span>{{ inspectedImage.name }}</span><button class="ghost" @click="inspectedImage = undefined">Закрыть</button></div>
          <div class="image-area">
            <VisualPreview
              :key="inspectedImage.id" :engine="imageEngine" :session-id="active.sessionId" :file-id="inspectedImage.id"
              revision="" :label="inspectedImage.name" :epoch="previewEpoch"
            />
          </div>
        </section>

        <template v-else-if="current && editorState">
          <div ref="documentPanelEl" class="document-panel" :class="{ 'document-panel-compact': docModeCompact, 'document-panel-tiny': docTiny }">
            <span class="document-path" :title="current.path">{{ documentPathLabel }}</span>
            <div class="document-actions">
              <template v-if="!docModeCompact">
                <div class="segment" role="group" aria-label="Режим документа">
                  <button
                    v-for="mode in availableModes" :key="mode.id"
                    :aria-pressed="documentMode === mode.mode"
                    :title="mode.id === 'document.mode.edit' ? 'Ctrl+E' : undefined"
                    @click="executeCommand(mode.id)"
                  >{{ mode.label }}</button>
                </div>
              </template>
              <CommandMenu
                v-else ref="modeMenu" menu-id="document-mode-menu" :label="currentModeShortLabel"
                menu-name="Режим документа" :title="'Режим документа: ' + currentModeLabel"
                :sections="modeMenuSectionsBuilt" :open="openMenu === 'mode'"
                button-class="mode-menu-toggle"
                @toggle="toggleMenu('mode')" @close="closeMenu('mode')"
                @select="id => selectMenuCommand('mode', id)"
              />
              <CommandMenu
                v-if="currentMarkdown && !docInsertInDocument"
                ref="insertMenu" menu-id="insert-menu" label="Вставка" menu-name="Вставка"
                title="Вставка" :sections="insertMenuSectionsBuilt" :open="openMenu === 'insert'"
                button-class="insert-menu-toggle"
                @toggle="toggleMenu('insert')" @close="closeMenu('insert')"
                @select="id => selectMenuCommand('insert', id)"
              />
              <CommandMenu
                ref="documentMenu" menu-id="document-menu" label="Документ" menu-name="Документ"
                title="Документ" :icon-only="docTiny" :header="current.path"
                :sections="documentMenuSectionsBuilt" :open="openMenu === 'document'"
                button-class="document-menu-toggle"
                @toggle="toggleMenu('document')" @close="closeMenu('document')"
                @select="id => selectMenuCommand('document', id)"
              />
              <button
                v-if="canSaveCurrent" type="button" class="button primary document-save-button"
                :class="{ 'document-save-icon': docTiny }" :title="docTiny ? (current.saving ? 'Сохранение…' : 'Сохранить (Ctrl+S)') : (current.saving ? 'Сохранение…' : 'Ctrl+S')"
                :disabled="saveDisabled" @click="executeCommand('document.save')"
              >
                <svg v-if="docTiny" viewBox="0 0 20 20" width="16" height="16" aria-hidden="true">
                  <path d="M10 3v9m0 0 3.5-3.5M10 12 6.5 8.5M4 15.5h12" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" />
                </svg>
                <span :class="{ 'sr-only': docTiny }">{{ current.saving ? 'Сохранение…' : 'Сохранить' }}</span>
              </button>
            </div>
          </div>
          <div v-if="current.pendingCell && documentMode === 'read'" class="message" role="status">
            <label>Неподтверждённый текст ячейки <textarea readonly :value="current.pendingCell.value" /></label>
            <button type="button" class="button" @click="current.pendingCell = undefined">Отменить правку ячейки</button>
          </div>
          <div v-if="choices.length" class="message link-choices" role="region" aria-label="Цели ссылки">
            <strong>Выберите цель</strong>
            <ul class="link-items">
              <li v-for="candidate in choices" :key="candidate.node.id + ':' + candidate.line">
                <button class="link-button" @click="openReference(candidate.node.id, candidate.revision, candidate.line, undefined, false, undefined, '', choicesAreaId)">
                  {{ candidate.node.path }}<span v-if="candidate.line"> · строка {{ candidate.line }}</span>
                </button>
                <button v-if="canInsertChoice" class="ghost" @click="insertExactChoice(candidate)">Вставить точную ссылку</button>
              </li>
            </ul>
            <button type="button" class="ghost" @click="choices = []">Отмена</button>
          </div>
          <div v-if="current.error || current.draftError || current.missing || current.base.readOnly" class="message document-message" role="status">
            <span>{{ current.error || current.draftError || (current.missing ? 'Исходный файл недоступен. Текст остался в редакторе.' : current.base.readOnlyReason) }}</span>
            <button v-if="current.missing || current.error || current.base.readOnly" class="ghost" @click="store.copy(content)">Сохранить копию</button>
            <button v-if="current.uncertain" class="ghost" @click="store.loadRecovery(); recoveryOpen = true">Сверить версии</button>
          </div>
          <div v-if="current.disk" class="conflict" role="region" aria-label="Конфликт версий">
            <strong>Файл изменился на диске</strong>
            <details><summary>Сравнить версии</summary>
              <div class="comparison">
                <div v-if="current.base.text"><h3>Исходная</h3><pre>{{ current.base.text }}</pre></div>
                <div><h3>На диске</h3><pre>{{ current.disk.text }}</pre></div>
                <div><h3>В редакторе</h3><pre>{{ content }}</pre></div>
              </div>
            </details>
            <div class="row-actions">
              <button class="button" :disabled="current.uncertain" @click="resolveConflict(current, true)">Продолжить с моими правками</button>
              <button class="ghost" :disabled="current.uncertain" @click="resolveConflict(current, false)">Открыть версию с диска</button>
              <button class="ghost" @click="store.copy(content)">Сохранить копию</button>
            </div>
          </div>
          <div class="document-body">
          <div class="areas" aria-label="Рабочие панели">
            <template v-for="(area, index) in areas" :key="area.id">
              <AreaPane
                :ref="instance => setPaneRef(area.id, instance as InstanceType<typeof AreaPane> | null)"
                :area-id="area.id" :session-id="active.sessionId" :epoch="previewEpoch"
                :allow-cell-edit="!gitSettings?.readOnly"
                :style="{ flexGrow: area.size, flexBasis: 0 }"
                @link="follow" @open-resource="openNode" @message="notice = $event"
                @paste-files="pasteAttachments" @drop-files="dropAttachments"
                @close-tab="closeTabByKey" @source-line="sourceLineFromPane" @select-image="selectImageFromPane"
                @navigate="navigateHistoryInArea"
                @settings="rendererSettingsOpen = true"
              />
              <div
                v-if="index < areas.length - 1" class="area-resizer" role="separator" aria-label="Ширина областей"
                aria-orientation="vertical" tabindex="0" :data-area-id="area.id"
                @pointerdown.prevent="(event: PointerEvent) => { const target = event.currentTarget as HTMLElement; target.setPointerCapture(event.pointerId); const startX = event.clientX; const start = area.size || 1; const onMove = (move: PointerEvent) => { if (move.buttons === 1) store.resizeArea(area.id, start + (move.clientX - startX) / Math.max(200, (target.parentElement?.clientWidth ?? 800) / areas.length * 1)) }; const onUp = () => { target.removeEventListener('pointermove', onMove); target.removeEventListener('pointerup', onUp) }; target.addEventListener('pointermove', onMove); target.addEventListener('pointerup', onUp) }"
                @keydown.left.prevent="resizeAreas(area.id, -0.1)"
                @keydown.right.prevent="resizeAreas(area.id, 0.1)"
              />
            </template>
          </div>
          <NoteLinks
            v-if="noteLinksOpen && isMarkdown(current.path)" :session-id="active.sessionId" :file-id="current.fileId"
            :generation="indexStatus?.generation ?? 0" :revision="current.base.revision"
            :index-key="overviewIndexKey" :updating="indexStatus?.running ?? false" :dirty="current.dirty"
            @close="closeNoteLinks" @heading="openDocumentLine" @backlink="openBacklink" @outgoing="followOutgoing" @tag="searchTag"
            @mention="openMention"
          />
          </div>
        </template>
        <section v-else class="empty-document"><h1>Откройте заметку</h1><p>Выберите файл в дереве или создайте заметку.</p></section>
      </main>
      <div
        v-if="assistantOpen" class="assistant-resizer sidebar-resizer" role="separator" aria-label="Ширина ассистента"
        aria-orientation="vertical" aria-valuemin="325" aria-valuemax="450" :aria-valuenow="assistantWidth" tabindex="0"
        @pointerdown="resizeAssistantFromPointer"
        @pointermove="moveAssistantResizer"
        @keydown.left.prevent="resizeAssistant(assistantWidth + 10)"
        @keydown.right.prevent="resizeAssistant(assistantWidth - 10)"
      />
      <AssistantPanel
        v-if="assistantOpen" ref="assistantPanel" :key="active.sessionId" :fullscreen="assistantFullscreen"
        @close="toggleAssistant(false)" @navigate="navigateCitation" @fullscreen="assistantFullscreen = !assistantFullscreen"
      />
    </div>

    <footer class="statusbar">
      <span role="status">{{ indexLabel }}<span v-if="indexStatus?.running && indexStatus.scanned"> · {{ indexStatus.scanned }}</span></span>
      <button v-if="active?.fts5 && indexStatus?.running" type="button" class="link-button" @click="executeCommand('index.cancel')">Отменить индексацию</button>
      <button v-else-if="active?.fts5 && indexStatus?.code !== 'INDEX_SCHEMA'" type="button" class="link-button" @click="executeCommand('index.rebuild')">Перестроить индекс</button>
      <span v-if="current" role="status" :data-save-status="store.tabStatus(current)">{{ store.statusLabel(current) }}</span>
      <button v-if="active" type="button" class="link-button assistant-status" @click="toggleAssistant(true)">
        {{ assistantSettings?.mode === 'OFF' ? 'Ассистент выключен' : assistantSettings?.model || 'Модель не настроена' }}
      </button>
      <span v-if="current" class="encoding">UTF-8{{ current.base.bom ? ' BOM' : '' }} · {{ current.base.eol === 'NONE' ? 'Без переносов' : current.base.eol }}</span>
      <button v-if="active" type="button" class="link-button" @click="executeCommand('diagnostics.open')">Диагностика</button>
    </footer>

    <CommandPalette
      v-if="paletteOpen" :key="paletteToken" :items="paletteItems" :context-token="paletteToken"
      :run="runPaletteCommand" @close="paletteOpen = false"
    />
    <WorkspaceSetsDialog
      v-if="active && workspacesOpen" :key="active.sessionId"
      @close="workspacesOpen = false" @open="openNamedWorkspaceSet"
    />
    <BookmarksDialog
      v-if="active && bookmarksOpen" :key="active.sessionId"
      @close="bookmarksOpen = false" @open="openBookmark"
    />
    <WritingDialog
      v-if="active && writingOpen" :key="active.sessionId"
      @close="writingOpen = false" @jump="jumpToWritingLine"
      @apply-suggestion="applySpellSuggestion" @apply-format="applyFormatPreview"
    />
    <HistoryDialog
      v-if="active && historyOpen" :key="active.sessionId"
      @close="historyOpen = false"
    />
    <LinkPreviewPopover />
    <DiagnosticsPanel v-if="active && diagnosticsOpen" :key="active.sessionId" :session-id="active.sessionId" @close="diagnosticsOpen = false" />
    <SearchDialog
      v-if="searchMode && active" :mode="searchMode" :session-id="active.sessionId" :exact-tag="selectedTag"
      :scope-id="selectedFolder === active.rootId ? '' : selectedFolder"
      :root-id="active.rootId" :folders="graphFolders"
      :generation="indexStatus?.generation ?? 0" @close="searchMode = undefined"
      @open="(hit, query, namesOnly, tag) => openReference(hit.fileId, hit.revision, hit.line, query, namesOnly, undefined, tag)"
    />
    <RendererSettings
      v-if="active && rendererSettingsOpen" :key="active.sessionId" :session-id="active.sessionId"
      @close="rendererSettingsOpen = false" @changed="renderEpoch++"
    />
    <AutoSaveSettings
      v-if="active && autoSaveSettingsOpen" :key="active.sessionId" :session-id="active.sessionId"
      @close="autoSaveSettingsOpen = false" @saved="store.applyAutoSaveSettings"
    />
    <NotesSettings
      v-if="active && notesSettingsOpen" :key="active.sessionId" :session-id="active.sessionId"
      @close="notesSettingsOpen = false" @saved="notesSettingsSaved"
    />
    <AttachmentSettings
      v-if="active && attachmentSettingsOpen" :key="active.sessionId" :session-id="active.sessionId"
      @close="attachmentSettingsOpen = false" @saved="attachmentSettingsSaved"
    />
    <PrivacySettings
      v-if="active && privacySettingsOpen" :key="active.sessionId" :session-id="active.sessionId"
      :selected-folder-id="exportFolderId" @close="privacySettingsOpen = false"
    />
    <ExportDialog
      v-if="active && exportOpen" ref="exportDialog" :key="active.sessionId"
      :session-id="active.sessionId" :initial-mode="exportMode" :note="exportNote"
      :folder-id="exportFolderId" :folder-path="exportFolderPath" :root-id="active.rootId"
      @close="exportOpen = false" @save="saveNoteForExport"
    />
    <ImageParamsDialog
      v-if="imageForm" :key="imageForm.tabKey + ':' + imageForm.start"
      :initial-width="imageForm.width" :initial-caption="imageForm.caption" :error="imageFormError"
      @close="closeImageParams" @apply="applyImageParamsForm"
    />
    <PdfViewer
      v-if="pdfTarget && active" :key="pdfTarget.key" :session-id="active.sessionId"
      :file-id="pdfTarget.node.id" :path="pdfTarget.node.path" :revision="pdfTarget.revision"
      @close="pdfTarget = undefined"
    />
    <QuickCaptureDialog
      v-if="active && captureOpen" ref="captureDialog" :key="active.sessionId"
      :session-id="active.sessionId" :default-destination="captureDefaultDestination"
      :settings-problem="store.notesSettingsError" @close="captureOpen = false"
      @sending="captureSending = $event"
    />
    <TemplateDialog
      v-if="active && templateOpen && templateContext" :key="active.sessionId"
      :session-id="active.sessionId" :source-text="templateContext.sourceText"
      :selection="templateContext.selection" :parent-path="templateContext.parentPath"
      @close="templateOpen = false" @created="templateCreated" @copied="templateCopied"
    />
    <RefactorCommands
      v-if="active && commandsOpen" :key="active.sessionId" :initial-operation="refactorInitialOperation"
      @close="commandsOpen = false"
      @previewed="payload => { commandsOpen = false; refactorTitle = payload.title; refactorConfirmLabel = payload.confirmLabel; refactorOpen = true }"
    />
    <RefactorDialog
      v-if="active && refactorOpen" :open="refactorOpen" :session-id="active.sessionId"
      :title="refactorTitle" :confirm-label="refactorConfirmLabel" @close="refactorOpen = false"
    />
    <div
      v-if="active && basesCreateOpen && basesCreateDefinition"
      class="bases-create-overlay" @keydown.esc.stop.prevent="cancelBasesCreate"
    >
      <div class="bases-create-dialog" role="dialog" aria-modal="true" aria-label="Новое представление Atlas Bases">
        <BasesBuilder
          :session-id="active.sessionId" :definition="basesCreateDefinition" :initial-error="basesCreateError"
          @apply="applyBasesCreate" @cancel="cancelBasesCreate"
        >
          <template #preview="{ definition, valid }">
            <BasesView
              v-if="valid" :session-id="active.sessionId" :definition="definition" :epoch="previewEpoch"
              :allow-edit="false"
            />
          </template>
        </BasesBuilder>
      </div>
    </div>
    <DiagramViewer />
    <GitPanel
      v-if="active && gitOpen" :key="active.sessionId" :session-id="active.sessionId"
      :file-id="inspectedImage?.id || current?.fileId || ''" :dirty="gitDirty" :root-id="active.rootId"
      @close="gitOpen = false" @refresh="store.reconcileAfterGit" @restored="node => { store.reconcileAfterGit(); openNode(node) }"
      @save-all="saveAllForGit"
    />
    <dialog ref="dialog" class="dialog" aria-labelledby="modal-title" @cancel.prevent="answer('cancel')">
      <form v-if="modal" @submit.prevent="answer('primary')">
        <h2 id="modal-title">{{ modal.title }}</h2>
        <p v-if="modal.message">{{ modal.message }}</p>
        <div v-if="modal.forget" class="cleanup-preview">
          <p v-if="modal.forget.forgetPending">
            Остаток профиля. Служебные файлы {{ modal.forget.filesRemain ? 'есть' : 'удалены' }},
            ключи {{ modal.forget.credentialsRemain ? 'требуют проверки или очистки' : 'отсутствуют' }}.
          </p>
          <template v-if="modal.forget.drafts.length">
            <h3>Черновики</h3>
            <ul><li v-for="(path, index) in modal.forget.drafts" :key="index">{{ path }}</li></ul>
          </template>
          <template v-if="modal.forget.recovery.length">
            <h3>Восстановление</h3>
            <ul><li v-for="(path, index) in modal.forget.recovery" :key="index">{{ path }}</li></ul>
          </template>
          <template v-if="modal.forget.gitMergeCopies">
            <h3>Копии слияний Git</h3>
            <p>В профиле сохранено операций слияния: {{ modal.forget.gitMergeCopies }}. Копии вытесненных версий также будут удалены из профиля.</p>
          </template>
          <template v-if="modal.forget.assistantHistory">
            <h3>История ассистента</h3>
            <p>Локальная история чатов профиля (вопросы, ответы, снимки цитат, отметки и данные отмены правок) будет удалена вместе с профилем.</p>
          </template>
          <p v-if="modal.forget.unreadable">Записей, которые не удалось прочитать: {{ modal.forget.unreadable }}.</p>
        </div>
        <label v-if="modal.field" class="name-field">{{ modal.field }}<input v-model="name" required autofocus maxlength="255"></label>
        <div v-if="modal.tabs" class="dirty-list">
          <label v-for="tab in modal.tabs" :key="tab.key">
            <input v-model="selected" type="checkbox" :value="tab.key"> {{ tab.path }}
          </label>
        </div>
        <div class="dialog-actions">
          <button type="button" class="button" @click="answer('cancel')">Отмена</button>
          <button v-if="modal.alternative" type="button" class="button" @click="answer('alternative')">{{ modal.alternative }}</button>
          <button type="submit" class="button primary">{{ modal.primary }}</button>
        </div>
      </form>
    </dialog>
  </div>
</template>
