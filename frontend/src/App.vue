<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { storeToRefs } from 'pinia'
import { bindings, BridgeError, call, confirmForget, explanation, onAnswer, onAutoCommit, onCaptureHotkey, onClose, previewForget, type app, type index as indexModels, type vault } from './bridge'
import { useWorkspace, type Tab } from './features/workspace/store'
import { useWorkspaceDialog } from './features/workspace/dialog'
import { useWorkspaceTransition } from './features/workspace/transition'
import WorkspaceTree from './features/explorer/WorkspaceTree.vue'
import SourceEditor from './features/editor/SourceEditor.vue'
import MarkdownPreview from './features/preview/MarkdownPreview.vue'
import VisualPreview from './features/preview/VisualPreview.vue'
import DiagramViewer from './features/preview/DiagramViewer.vue'
import { useDiagramViewerStore } from './features/preview/diagramViewer'
import RendererSettings from './features/preview/RendererSettings.vue'
import GitPanel from './features/git/GitPanel.vue'
import { useGit } from './features/git/store'
import { diagramEngine, isMarkdown, visualEngine } from './features/preview/formats'
import SearchDialog from './features/search/SearchDialog.vue'
import NoteLinks from './features/search/NoteLinks.vue'
import GraphView from './features/knowledge/GraphView.vue'
import TagCloudView from './features/knowledge/TagCloudView.vue'
import CollectionsView from './features/knowledge/CollectionsView.vue'
import ProblemsView from './features/knowledge/ProblemsView.vue'
import { useNavigation } from './features/navigation/store'
import { useIndexStatus } from './features/search/indexStatus'
import AssistantPanel from './features/assistant/AssistantPanel.vue'
import { useAssistant } from './features/assistant/store'
import DiagnosticsPanel from './features/diagnostics/DiagnosticsPanel.vue'
import AutoSaveSettings from './features/settings/AutoSaveSettings.vue'
import RefactorCommands from './features/refactor/RefactorCommands.vue'
import RefactorDialog from './features/refactor/RefactorDialog.vue'
import { useRefactor } from './features/refactor/store'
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
import type { PendingTableCell } from './features/editor/markdownTable'
import BasesBuilder from './features/bases/BasesBuilder.vue'
import BasesView from './features/bases/BasesView.vue'
import { formatQueryBlock } from './features/bases/block'
import type { BaseDefinition } from './features/bases/format'

const store = useWorkspace()
const refactor = useRefactor()
const diagramViewer = useDiagramViewerStore()
const { active, recent, tabs, activeKey, current, folders, selectedFolder, sidebarWidth, assistantWidth, error, notice, recovery, switching } = storeToRefs(store)
const { locked: workspaceLocked, run: runWorkspaceTransition } = useWorkspaceTransition(switching, store.setAutoSavePaused)
const assistant = useAssistant()
const { settings: assistantSettings } = storeToRefs(assistant)
const assistantOpen = ref(false)
const assistantFullscreen = ref(false)
const assistantPanel = useTemplateRef('assistantPanel')
const assistantToggle = useTemplateRef('assistantToggle')
const git = useGit()
const navigation = useNavigation()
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
const showPreview = computed(() => documentMode.value === 'read' || documentMode.value === 'split')
const editor = useTemplateRef('editor')
const preview = useTemplateRef('preview')
const dialog = useTemplateRef('dialog')
const chooseFolder = useTemplateRef('chooseFolder')
const forgetting = ref(false)
const explorerOpen = ref(true)
const recoveryOpen = ref(false)
const diagnosticsOpen = ref(false)
const commandsOpen = ref(false)
const refactorOpen = ref(false)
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
const basesInsertButton = useTemplateRef<HTMLButtonElement>('basesInsertButton')
function openBasesCreate() {
  const tab = current.value
  if (!tab || tab.base.readOnly || gitSettings.value?.readOnly || !isMarkdown(tab.path)) return
  if (!commitCurrentTable()) return
  basesCreateError.value = ''
  basesCreateDefinition.value = {
    from: exportFolderPath.value || '.',
    select: [{ field: 'name' }],
    view: { type: 'TABLE' },
  }
  basesCreateOpen.value = true
}
function applyBasesCreate(payload: { definition: BaseDefinition; text: string }) {
  const tab = current.value
  if (!tab) return
  if (tab.base.readOnly || gitSettings.value?.readOnly) {
    basesCreateError.value = 'Документ доступен только для чтения.'
    return
  }
  if (!store.insertQueryBlock(tab.key, formatQueryBlock(payload.text))) {
    basesCreateError.value = 'Не удалось вставить блок: буфер заметки изменился или недоступен для записи.'
    return
  }
  basesCreateOpen.value = false
  basesCreateDefinition.value = undefined
  void nextTick(() => basesInsertButton.value?.focus())
}
function cancelBasesCreate() {
  basesCreateOpen.value = false
  basesCreateDefinition.value = undefined
  basesCreateError.value = ''
  void nextTick(() => basesInsertButton.value?.focus())
}
const searchMode = ref<'search' | 'names' | 'filters' | 'tag'>()
const selectedTag = ref('')
const noteLinksOpen = ref(false)
const noteLinksToggle = useTemplateRef('noteLinksToggle')
const overview = ref<'graph' | 'tags' | 'collections' | 'problems'>()
const graphToggle = useTemplateRef('graphToggle')
const tagToggle = useTemplateRef('tagToggle')
const collectionsToggle = useTemplateRef('collectionsToggle')
const problemsToggle = useTemplateRef('problemsToggle')
const graphCenterId = ref('')
const currentFavorite = computed(() => !!current.value && isMarkdown(current.value.path) && navigation.isFavorite(current.value.path))
const graphCenterPath = computed(() => graphCenterId.value && current.value?.fileId === graphCenterId.value ? current.value.path : '')
const graphFolders = computed(() => Object.values(folders.value)
  .flatMap(folder => folder.items)
  .filter(node => node.kind === 'directory')
  .sort((left, right) => left.path.localeCompare(right.path, 'ru')))
const choices = ref<app.LinkedTarget[]>([])
const wikiChoice = ref<{ tabKey: string; fragment: string; saved?: boolean }>()
let linkRequest = 0
watch(overview, () => { linkRequest++ }, { flush: 'sync' })
watch([() => active.value?.sessionId, activeKey], () => {
  linkRequest++
  choices.value = []
  wikiChoice.value = undefined
}, { flush: 'sync' })
const canInsertChoice = computed(() => !wikiChoice.value?.saved && wikiChoice.value?.tabKey === current.value?.key &&
  current.value && !current.value.base.readOnly && new Set(choices.value.map(item => item.node.path)).size > 1)
const { status: indexStatus, snapshot: refreshIndex } = useIndexStatus(computed(() => active.value?.sessionId ?? ''))
const overviewIndexKey = computed(() => (indexStatus.value?.available ?? false) + ':' + (indexStatus.value?.code ?? ''))
const previewEpoch = computed(() => renderEpoch.value + (indexStatus.value?.generation ?? 0))
watch(() => active.value?.sessionId, id => {
  diagramViewer.close()
  overview.value = undefined
  graphCenterId.value = ''
  navigation.bind(id ?? '')
  if (!id) navigation.clear()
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
const askSelection = computed(() => documentMode.value !== 'read' && editorState.value?.selection.main.empty === false)
const currentDiagram = computed(() => current.value && diagramEngine(current.value.path))
const recoveryCount = computed(() => (recovery.value?.drafts.length ?? 0) + (recovery.value?.uncertain.length ?? 0) + (recovery.value?.unreadable ?? 0))

let unsubscribe: (() => void) | undefined
let unsubscribeAnswer: (() => void) | undefined
let unsubscribeAutoCommit: (() => void) | undefined
let unsubscribeHotkey: (() => void) | undefined
let ticker: ReturnType<typeof setInterval> | undefined
let hotkeySession = ''
let hotkeyHandledSeq = 0
let deferredHotkeyCall: { sessionId: string; seq: number } | undefined
const hotkeyModalOpen = computed(() => !!modal.value || gitOpen.value || diagnosticsOpen.value ||
  commandsOpen.value || refactorOpen.value || rendererSettingsOpen.value || autoSaveSettingsOpen.value ||
  notesSettingsOpen.value || attachmentSettingsOpen.value || exportOpen.value || privacySettingsOpen.value ||
  templateOpen.value || searchMode.value !== undefined || forgetting.value ||
  !!assistant.review || !!assistant.continuity || !!assistant.exportPreview || !!pdfTarget.value || !!imageForm.value || !!attachmentBatch.value?.running)

async function guard(items: Tab[]) {
  if (!commitCurrentTable()) return false
  const pending = items.find(tab => tab.pendingCell)
  if (pending) {
    activeKey.value = pending.key
    overview.value = undefined
    inspectedImage.value = undefined
    recoveryOpen.value = false
    notice.value = 'Подтвердите или отмените правку ячейки перед закрытием.'
    return false
  }
  const dirty = items.filter(tab => tab.dirty || tab.saving || tab.uncertain)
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
  if (!(await guard(tabs.value))) return false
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
    if (await guard([tab])) store.closeTab(tab)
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

async function openNode(node: vault.Node, line = 0, expectedRevision?: string) {
  if (!commitCurrentTable()) return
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
    const tab = await store.openFile(node.id, commitCurrentTable)
    if (tab && line > 0 && current.value?.key === tab.key) {
      if (expectedRevision !== undefined && tab.dirty) notice.value = 'Сохраните правки, чтобы перейти к строке сохранённой версии.'
      else if (expectedRevision && tab.base.revision !== expectedRevision) notice.value = 'Файл изменился. Точная строка недоступна.'
      else await goToLine(line)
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

function closeGraph() {
  overview.value = undefined
  graphCenterId.value = ''
  graphToggle.value?.focus()
}

function closeTags() {
  overview.value = undefined
  tagToggle.value?.focus()
}

function closeCollections() {
  overview.value = undefined
  collectionsToggle.value?.focus()
}

function closeProblems() {
  overview.value = undefined
  problemsToggle.value?.focus()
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
  const request = ++linkRequest
  void openReference(fileId, '', 0, undefined, false, () =>
    request === linkRequest && overview.value === 'collections' && active.value?.sessionId === sessionId)
}

function openProblemNode(fileId: string, revision: string, line: number) {
  const sessionId = active.value?.sessionId
  const request = ++linkRequest
  void openReference(fileId, revision, line, undefined, false, () =>
    request === linkRequest && overview.value === 'problems' && active.value?.sessionId === sessionId)
}

function openMention(item: app.MentionItem) {
  const stillCurrent = currentDetails()
  const request = ++linkRequest
  void openReference(item.fileId, item.revision, item.line, undefined, false, () =>
    request === linkRequest && stillCurrent() && !current.value?.dirty)
}

function searchTag(key: string) {
  selectedTag.value = key
  searchMode.value = 'tag'
}

function openGraphNode(fileId: string) {
  const sessionId = active.value?.sessionId
  const request = ++linkRequest
  void openReference(fileId, '', 0, undefined, false, () =>
    request === linkRequest && overview.value === 'graph' && active.value?.sessionId === sessionId)
}

function closeNoteLinks() {
  noteLinksOpen.value = false
  if (wikiChoice.value?.saved) {
    linkRequest++
    choices.value = []
    wikiChoice.value = undefined
  }
  noteLinksToggle.value?.focus()
}

function currentDetails() {
  const sessionId = active.value?.sessionId
  const tab = current.value
  const revision = tab?.base.revision
  return () => noteLinksOpen.value && !overview.value && !inspectedImage.value && !recoveryOpen.value &&
    !!tab && active.value?.sessionId === sessionId &&
    current.value?.key === tab.key && current.value.base.revision === revision
}

function openDocumentLine(line: number, revision: string) {
  const tab = current.value
  if (!tab || tab.dirty || tab.base.revision !== revision) return
  const stillCurrent = currentDetails()
  const request = ++linkRequest
  void openReference(tab.fileId, revision, line, undefined, false, () =>
    request === linkRequest && stillCurrent() && !current.value?.dirty)
}

function openBacklink(item: app.Backlink) {
  const stillCurrent = currentDetails()
  const request = ++linkRequest
  void openReference(item.fileId, item.revision, item.line, undefined, false, () => request === linkRequest && stillCurrent())
}

async function followOutgoing(item: indexModels.LinkItem) {
  const tab = current.value
  if (!tab || tab.base.revision !== item.revision) return
  const request = ++linkRequest
  const stillCurrent = currentDetails()
  try {
    await call(() => bindings.OpenIndexed({
      ...store.sessionRef(), fileId: tab.fileId, revision: item.revision,
      line: 0, query: '', namesOnly: false, searchResult: false,
    }))
    if (request === linkRequest && stillCurrent()) await follow(item.target, item.wiki, true)
  } catch (reason) {
    if (request === linkRequest && stillCurrent()) error.value = explanation(reason)
  }
}

async function follow(target: string, wiki = false, saved = false) {
  const from = current.value
  if (!from) return
  const request = ++linkRequest
  choices.value = []
  wikiChoice.value = undefined
  const [file, fragment] = target.split('#', 2)
  const ref = store.sessionRef()
  const currentPanel = currentDetails()
  const stillCurrent = () => request === linkRequest && active.value?.sessionId === ref.sessionId &&
    current.value?.key === from.key && (!saved || currentPanel())
  try {
    if (!active.value?.fts5 && !wiki) {
      if (file) {
        const node = await call(() => bindings.ResolveLink({ ...ref, fromId: from.fileId, target }))
        if (!stillCurrent()) return
        await openNode(node)
      }
      if (fragment) {
        await nextTick()
        showHeading(decodeURIComponent(fragment))
      }
      return
    }
    const resolution = await call(() => bindings.ResolveDocumentLink({ ...ref, fromId: from.fileId, target, wiki }))
    if (!stillCurrent()) return
    if (resolution.state === 'ambiguous') {
      choices.value = resolution.candidates
      if (wiki) wikiChoice.value = { tabKey: from.key, fragment: fragment ? '#' + fragment : '', saved }
      return
    }
    const choice = resolution.candidates[0]
    if (choice) {
      if (resolution.state === 'missing_anchor') notice.value = 'Раздел отсутствует. Открыта заметка.'
      await openReference(choice.node.id, choice.revision, choice.line, undefined, false, stillCurrent)
      if (choice.line === 0 && fragment && !choice.revision) {
        await nextTick()
        if (current.value?.fileId === choice.node.id) showHeading(decodeURIComponent(fragment))
      }
    } else {
      notice.value = resolution.state === 'blocked' ? 'Путь недоступен в текущей базе.' : 'Цель ссылки отсутствует.'
    }
  } catch (reason) {
    if (stillCurrent()) error.value = explanation(reason)
  }
}

function showHeading(fragment: string) {
  if (documentMode.value === 'live') editor.value?.heading(fragment)
  else preview.value?.heading(fragment)
}

async function insertExactChoice(choice: app.LinkedTarget) {
  const author = current.value
  const context = wikiChoice.value
  if (!author || !context || author.key !== context.tabKey || !canInsertChoice.value) return
  const parent = author.path.split('/').slice(0, -1)
  const target = choice.node.path.split('/')
  let shared = 0
  while (shared < parent.length && parent[shared] === target[shared]) shared++
  const relative = '../'.repeat(parent.length - shared) + target.slice(shared).map(encodeURIComponent).join('/')
  if (author.mode !== 'live') author.mode = 'edit'
  await nextTick()
  if (current.value?.key !== author.key) return
  editor.value?.insert('[[' + relative + context.fragment + ']]')
  choices.value = []
  wikiChoice.value = undefined
}

async function goToLine(line: number, saved = true) {
  const tab = current.value
  if (!tab || line < 1 || !commitCurrentTable()) return
  if (tab.dirty && saved) notice.value = 'Номер строки относится к сохранённой версии.'
  if (tab.mode !== 'live') tab.mode = 'edit'
  await nextTick()
  if (current.value?.key === tab.key) editor.value?.reveal(line)
}

async function openReference(fileId: string, revision: string, line: number, query?: string, namesOnly = false, stillCurrent = () => true, exactTag = '') {
  const ref = store.sessionRef()
  try {
    const checked = await call(() => bindings.OpenIndexed({
      ...ref, fileId, revision, line, query: query ?? '', namesOnly, searchResult: query !== undefined, exactTag,
    }))
    if (ref.sessionId !== active.value?.sessionId || !stillCurrent()) return
    searchMode.value = undefined
    choices.value = []
    recoveryOpen.value = false
    await openNode(checked.node, checked.line, checked.changed ? '' : revision)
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

async function startDroppedImport(files: File[], placement: AttachmentPlacement) {
  if (gitSettings.value?.readOnly) return
  const tab = current.value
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

function pasteAttachments(files: File[], range: { from: number; to: number }) {
  void startDroppedImport(files, { from: range.from, to: range.to })
}

function dropAttachments(files: File[], position: number) {
  void startDroppedImport(files, position)
}

function attachmentResultItems(batch: AttachmentBatch) {
  return batch.items.filter(item => item.status === 'done' && item.attachment)
}

function recoveryReferencePath(batch: AttachmentBatch) {
  const tab = current.value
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
  const activeTab = current.value
  let contextValid = !batch.stopped && !batch.needsRecovery && !!tab && activeTab?.key === batch.tabKey &&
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
        if (current.value?.key !== batch.tabKey || tab.editSeq !== batch.editSeq ||
          tab.base.revision !== batch.baseRevision || tab.pendingCell || !editor.value) {
          recoveryReason = 'Заметка или буфер изменились во время импорта. Созданные файлы сохранены — получите ссылки заново.'
        } else if (!editor.value.insertLinks(links, batch.placement)) {
          recoveryReason = 'Редактор недоступен для вставки ссылок.'
        } else {
          batch.inserted = true
        }
      }
    }
  }
  if (!batch.inserted) {
    if (!recoveryReason) {
      if (!tab || activeTab?.key !== batch.tabKey) {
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

function updatePendingCell(key: string, cell: PendingTableCell | undefined) {
  const tab = tabs.value.find(candidate => candidate.key === key)
  if (tab) tab.pendingCell = cell
}

function selectTab(tab: Tab) {
  if (!commitCurrentTable()) return
  activeKey.value = tab.key
  inspectedImage.value = undefined
  inspectedAttachment.value = undefined
  attachmentsPanelOpen.value = false
  overview.value = undefined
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

function updateSource(key: string, state: NonNullable<typeof editorState.value>, changed: boolean) {
  const tab = tabs.value.find(candidate => candidate.key === key)
  if (tab) store.updateEditor(tab, state, changed)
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

function keys(event: KeyboardEvent) {
  if (workspaceLocked.value) return
  if (!event.ctrlKey || event.altKey || event.metaKey || event.isComposing || modal.value || gitOpen.value || diagnosticsOpen.value ||
    commandsOpen.value || refactorOpen.value || exportOpen.value || privacySettingsOpen.value || assistant.review || assistant.continuity || assistant.exportPreview) return
  const tab = current.value
  const code = (!event.code || event.code === 'Unidentified') && /^[a-z]$/iu.test(event.key)
    ? 'Key' + event.key.toUpperCase() : event.code
  switch (code) {
    case 'KeyA':
      if (!event.shiftKey || !active.value) break
      event.preventDefault()
      toggleAssistant(!assistantOpen.value)
      break
    case 'KeyG':
      if (!event.shiftKey || !active.value) break
      event.preventDefault()
      gitOpen.value = true
      break
    case 'KeyK':
    case 'KeyP':
    case 'KeyF':
      if (!active.value?.fts5 || (code === 'KeyF' && !event.shiftKey)) break
      event.preventDefault()
      searchMode.value = code === 'KeyP' ? 'names' : code === 'KeyF' ? 'filters' : 'search'
      break
    case 'KeyN':
      event.preventDefault()
      void create(false)
      break
    case 'KeyS':
      if (!tab) break
      event.preventDefault()
      void save()
      break
    case 'KeyE':
      if (!tab) break
      event.preventDefault()
      setMode(tab.mode === 'read' ? 'edit' : 'read')
      break
    case 'KeyW':
      if (!tab) break
      event.preventDefault()
      void closeTab(tab)
      break
  }
}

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
  ticker = setInterval(() => { void store.checkDisk() }, 3500)
  window.addEventListener('keydown', keys, true)
  window.addEventListener('focus', onWindowFocus)
})
onBeforeUnmount(() => {
  unsubscribe?.()
  unsubscribeAnswer?.()
  unsubscribeAutoCommit?.()
  unsubscribeHotkey?.()
  assistant.bind('')
  git.bind('')
  clearInterval(ticker)
  window.removeEventListener('keydown', keys, true)
  window.removeEventListener('focus', onWindowFocus)
  store.clear()
})

</script>

<template>
  <div class="shell">
    <header class="topbar" :inert="workspaceLocked || captureSending">
      <div class="brand"><img class="brand-mark" :src="atlasIcon" alt=""> Атлас</div>
      <span v-if="active" class="vault-name">{{ active.name }}</span>
      <button v-if="active?.fts5" class="button global-search" aria-label="Поиск" title="Ctrl+K" @click="searchMode = 'search'">Поиск <kbd>Ctrl+K</kbd></button>
      <div class="top-actions">
        <button v-if="active" class="ghost" :aria-pressed="explorerOpen" @click="explorerOpen = !explorerOpen">Файлы</button>
        <button v-if="active" class="ghost git-toggle" aria-label="Git" title="Ctrl+Shift+G" @click="gitOpen = true">
          Git<span v-if="gitStatus"> · {{ gitStatus.branch || 'Detached HEAD' }}</span>
        </button>
        <button v-if="active" ref="assistantToggle" class="ghost" title="Ctrl+Shift+A" :aria-expanded="assistantOpen" @click="toggleAssistant(!assistantOpen)">Ассистент</button>
        <button v-if="active" class="ghost refactor-commands-toggle" @click="commandsOpen = true">Операции</button>
        <button v-if="active" class="ghost template-toggle" @click="openTemplate">Создать по шаблону</button>
        <button v-if="active" class="ghost open-today-toggle" @click="openToday">Открыть сегодня</button>
        <button v-if="active" class="ghost capture-toggle" @click="openCapture">Быстрый захват</button>
        <button v-if="active" class="ghost notes-settings-toggle" @click="notesSettingsOpen = true">Заметки</button>
        <button v-if="active" class="ghost export-note-toggle" :disabled="!canExportNote" title="Печать, PDF или автономный HTML текущей заметки" @click="openExport('note')">Экспорт</button>
        <button v-if="active" class="ghost export-site-toggle" title="Автономный сайт из папки или всей базы" @click="openExport('site')">Сайт</button>
        <button v-if="active" class="ghost privacy-settings-toggle" @click="privacySettingsOpen = true">Приватные папки</button>
        <button v-if="active" class="ghost attachment-settings-toggle" @click="attachmentSettingsOpen = true">Настройки вложений</button>
        <button v-if="active" class="ghost attachments-toggle" aria-label="Вложения" @click="showAttachmentPanel">Вложения</button>
        <button v-if="active" class="ghost" @click="autoSaveSettingsOpen = true">Настройки</button>
        <button v-if="active" class="ghost" @click="rendererSettingsOpen = true">Рендереры</button>
        <button v-if="active" class="ghost" :aria-expanded="recoveryOpen" @click="toggleRecovery">
          Восстановление<span v-if="recoveryCount"> · {{ recoveryCount }}</span>
        </button>
        <button v-if="active" class="ghost" :disabled="switching" @click="closeVault()">Закрыть базу</button>
        <button class="button" :disabled="switching || forgetting" @click="choose()">Открыть папку</button>
      </div>
    </header>

    <div v-if="error" class="message error global-message" role="alert">
      <span>{{ error }}</span><button class="ghost" aria-label="Скрыть сообщение" @click="error = ''">×</button>
    </div>
    <div v-if="notice" class="message global-message" role="status">
      <span>{{ notice }}</span><button class="ghost" aria-label="Скрыть уведомление" @click="notice = ''">×</button>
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
        <button ref="chooseFolder" class="button primary" :disabled="switching || forgetting" @click="choose()">Выбрать папку</button>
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
          <button class="ghost" title="Ctrl+N" @click="create(false)">+ Заметка</button>
          <button class="ghost" @click="create(true)">+ Папка</button>
          <button class="ghost" aria-label="Обновить папку" @click="store.loadFolder(selectedFolder)">↻</button>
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
        <nav class="knowledge-nav" aria-label="Обзор базы">
          <button ref="graphToggle" type="button" class="ghost" :aria-pressed="overview === 'graph'" @click="openGraphOverview">
            Граф связей
          </button>
          <button ref="tagToggle" type="button" class="ghost" :aria-pressed="overview === 'tags'" @click="showOverview('tags')">
            Облако тегов
          </button>
          <button ref="collectionsToggle" type="button" class="ghost" :aria-pressed="overview === 'collections'" @click="showOverview('collections')">
            Подборки
          </button>
          <button ref="problemsToggle" type="button" class="ghost" :aria-pressed="overview === 'problems'" @click="showOverview('problems')">
            Проблемы ссылок
          </button>
        </nav>
        <div v-if="tabs.length" class="tabs" aria-label="Открытые вкладки">
          <div v-for="tab in tabs" :key="tab.key" class="tab" :class="{ 'active-tab': activeKey === tab.key && !inspectedImage && !overview }">
            <button
              :title="tab.path" :aria-label="tab.path.split('/').at(-1) + ' — ' + store.statusLabel(tab)"
              :aria-current="activeKey === tab.key && !inspectedImage && !overview ? 'page' : undefined" @click="selectTab(tab)"
            >
              {{ tab.path.split('/').at(-1) }}<span class="save-state" :class="store.tabStatus(tab)" aria-hidden="true">{{ store.tabStatus(tab) === 'saved' ? '✓' : store.tabStatus(tab) === 'external' ? '!' : '●' }}</span>
            </button>
            <button class="close-tab" :aria-label="'Закрыть ' + tab.path" @click="closeTab(tab)">×</button>
          </div>
        </div>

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
          @close="attachmentsPanelOpen = false" @open-file="openAttachmentPath" @open-usage="openAttachmentUsage"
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
          <div class="document-toolbar">
            <span class="document-path">{{ current.path }}</span>
            <div class="row-actions">
              <button v-if="isMarkdown(current.path)" ref="noteLinksToggle" class="ghost" :aria-expanded="noteLinksOpen" @click="noteLinksOpen = !noteLinksOpen">Сведения</button>
              <button v-if="isMarkdown(current.path)" type="button" class="ghost note-graph-button" @click="openNoteGraph">Граф заметки</button>
              <button
                v-if="isMarkdown(current.path)" type="button" class="ghost favorite-toggle"
                :aria-pressed="currentFavorite" @click="toggleCurrentFavorite"
              >{{ currentFavorite ? '★ В избранном' : '☆ В избранное' }}</button>
              <button v-if="askSelection" class="ghost" @click="askAboutSelection">Спросить о выделении</button>
              <div v-if="!current.base.readOnly && !gitSettings?.readOnly" class="segment" aria-label="Режим документа">
                <button :aria-pressed="current.mode === 'read'" @click="setMode('read')">Чтение</button>
                <button :aria-pressed="current.mode === 'edit'" title="Ctrl+E" @click="setMode('edit')">Правка</button>
                <button v-if="isMarkdown(current.path)" :aria-pressed="current.mode === 'live'" @click="setMode('live')">Живой предпросмотр</button>
                <button class="split-mode" :aria-pressed="current.mode === 'split'" @click="setMode('split')">Рядом</button>
              </div>
              <button v-else-if="current.mode !== 'read'" class="ghost" @click="setMode('read')">Чтение</button>
              <button v-if="!current.base.readOnly && !gitSettings?.readOnly && isMarkdown(current.path)" class="ghost attachment-button" @click="importImage()">Вставить изображение</button>
              <button v-if="!current.base.readOnly && !gitSettings?.readOnly && isMarkdown(current.path)" class="ghost attachment-files-button" @click="startPickedImport">Вложить файлы</button>
              <button v-if="!current.base.readOnly && !gitSettings?.readOnly && isMarkdown(current.path)" class="ghost image-params-button" @click="openImageParamsAtSelection">Параметры изображения</button>
              <button v-if="documentMode === 'live' && !current.base.readOnly && !gitSettings?.readOnly" type="button" class="ghost" @click="editor?.createTable()">Вставить таблицу</button>
              <button
                v-if="isMarkdown(current.path) && !current.base.readOnly && !gitSettings?.readOnly"
                ref="basesInsertButton" type="button" class="ghost bases-insert-button" @click="openBasesCreate"
              >Вставить Atlas Bases</button>
              <button
                v-if="!current.base.readOnly && !gitSettings?.readOnly" class="button primary" title="Ctrl+S"
                :disabled="(!current.dirty && !current.pendingCell) || current.saving || !!current.disk || current.missing || current.uncertain"
                @click="save"
              >{{ current.saving ? 'Сохранение…' : 'Сохранить' }}</button>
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
                <button class="link-button" @click="openReference(candidate.node.id, candidate.revision, candidate.line)">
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
          <div class="panes" :class="'mode-' + documentMode">
            <SourceEditor
              v-if="documentMode !== 'read'" :key="current.key" ref="editor"
              :state="editorState" :scroll="current.editorScroll" :tab-key="current.key" :live="documentMode === 'live'"
              :session-id="active.sessionId" :file-id="current.fileId" :revision="current.base.revision"
              :dirty="current.dirty" :edit-seq="current.editSeq" :epoch="previewEpoch"
              :pending-cell="current.pendingCell"
              :attachments="isMarkdown(current.path) && !current.base.readOnly && !gitSettings?.readOnly"
              :read-only="current.base.readOnly || !!gitSettings?.readOnly"
              :allow-cell-edit="!gitSettings?.readOnly"
              @update="updateSource" @pending="updatePendingCell" @message="notice = $event"
              @position="(key, scroll) => store.rememberScroll(key, 'editorScroll', scroll)"
              @paste-files="pasteAttachments" @drop-files="dropAttachments"
              @link="follow" @settings="rendererSettingsOpen = true" @open-resource="openNode"
            />
            <div v-if="showPreview && currentDiagram" class="preview-scroll">
              <article class="document">
                <VisualPreview
                  :key="current.key" :engine="currentDiagram" :source="content" :label="current.path"
                  :session-id="active.sessionId" :file-id="current.fileId" :revision="current.base.revision"
                  :dirty="current.dirty" :edit-seq="current.editSeq" :epoch="previewEpoch"
                  @source="line => goToLine(line, false)" @settings="rendererSettingsOpen = true"
                />
              </article>
            </div>
            <MarkdownPreview
              v-else-if="showPreview" :key="current.key" ref="preview"
              :text="content" :source="!isMarkdown(current.path)"
              :session-id="active.sessionId" :file-id="current.fileId" :scroll="current.previewScroll" :tab-key="current.key"
              :revision="current.base.revision" :dirty="current.dirty" :edit-seq="current.editSeq" :epoch="previewEpoch"
              :read-only="current.base.readOnly || !!gitSettings?.readOnly" :allow-cell-edit="!gitSettings?.readOnly"
              @position="(key, scroll) => store.rememberScroll(key, 'previewScroll', scroll)"
              @link="follow" @source-line="line => goToLine(line, false)" @open-resource="openNode"
              @select-image="openImageParamsFromPreview" @settings="rendererSettingsOpen = true"
            />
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
      <button v-if="active?.fts5 && indexStatus?.running" type="button" class="link-button" @click="indexAction(false)">Отменить индексацию</button>
      <button v-else-if="active?.fts5 && indexStatus?.code !== 'INDEX_SCHEMA'" type="button" class="link-button" @click="indexAction(true)">Перестроить индекс</button>
      <span v-if="current" role="status" :data-save-status="store.tabStatus(current)">{{ store.statusLabel(current) }}</span>
      <button v-if="active" type="button" class="link-button assistant-status" @click="toggleAssistant(true)">
        {{ assistantSettings?.mode === 'OFF' ? 'Ассистент выключен' : assistantSettings?.model || 'Модель не настроена' }}
      </button>
      <span v-if="current" class="encoding">UTF-8{{ current.base.bom ? ' BOM' : '' }} · {{ current.base.eol === 'NONE' ? 'Без переносов' : current.base.eol }}</span>
      <button v-if="active" type="button" class="link-button" @click="diagnosticsOpen = true">Диагностика</button>
    </footer>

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
      v-if="active && commandsOpen" :key="active.sessionId"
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
