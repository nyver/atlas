import { computed, reactive, ref, shallowReactive, watch } from 'vue'
import { defineStore } from 'pinia'
import type { EditorState } from '@codemirror/state'
import { isolateHistory } from '@codemirror/commands'
import { bindings, BridgeError, call, explanation, type app, type session, type vault } from '../../bridge'
import { makeEditorState } from '../editor/editorState'
import type { PendingTableCell } from '../editor/markdownTable'
import { isMarkdown } from '../preview/formats'
import { app as models } from '../../../wailsjs/go/models'
import { useGit } from '../git/store'
import { useAssistant } from '../assistant/store'
import { notesSettings as fetchNotesSettings } from '../notes/api'
import { attachmentSettings as fetchAttachmentSettings, type AttachmentSettingsView } from '../attachments/api'

export interface Tab {
  key: string
  path: string
  fileId: string
  base: vault.Document
  editSeq: number
  dirty: boolean
  mode: 'read' | 'edit' | 'split' | 'live'
  saving: boolean
  missing: boolean
  uncertain: boolean
  external: boolean
  disk?: vault.Document
  error?: string
  draftError?: string
  previewScroll: number
  editorScroll: number
  cursor: number
  selectionAnchor: number
  pendingCell?: PendingTableCell
}

export type TabStatus = 'saved' | 'modified' | 'external'

function canWriteBuffer(tab: Tab) {
  return tab.dirty && !tab.saving && !tab.disk && !tab.missing && !tab.uncertain && !tab.base.readOnly && !tab.pendingCell
}

export function tabSaveStatus(tab: Tab): TabStatus {
  if (tab.disk || tab.missing || tab.external) return 'external'
  if (tab.dirty || tab.saving || tab.pendingCell || tab.uncertain) return 'modified'
  return 'saved'
}

export function tabStatusLabel(status: TabStatus): string {
  if (status === 'external') return 'Файл изменён извне'
  if (status === 'modified') return 'Есть изменения'
  return 'Сохранено'
}

export interface Folder {
  items: vault.Node[]
  next: string
  skipped: number
  expanded: boolean
  loading: boolean
  loaded: boolean
  error: string
}

export interface UndoPrompt {
  entryId: string
  last: boolean
  conflict: vault.UndoConflict
  preview?: vault.DeletePreview
  confirmChangedCopy?: boolean
}

export interface UndoOptions {
  acceptAlternative?: boolean
  confirmChangedCopy?: boolean
  planId?: string
  acceptRisk?: boolean
}

function openNoteBuffers(): vault.OpenNoteBuffer[] {
  const store = useWorkspace()
  return store.tabs
    .filter(tab => tab.dirty && !tab.base.readOnly && !tab.missing && isMarkdown(tab.path))
    .map(tab => ({
      tabId: tab.key, fileId: tab.fileId, baseRevision: tab.base.revision, editSeq: tab.editSeq, text: store.text(tab),
    } as unknown as vault.OpenNoteBuffer))
}

export const useWorkspace = defineStore('workspace', () => {
  const git = useGit()
  const assistant = useAssistant()
  const active = ref<app.SessionInfo>()
  const recent = ref<session.Recent[]>([])
  const tabs = ref<Tab[]>([])
  const activeKey = ref('')
  const current = computed(() => tabs.value.find(tab => tab.key === activeKey.value))
  const folders = reactive<Record<string, Folder>>({})
  const journal = ref<vault.JournalEntry[]>([])
  const clipboard = ref<vault.Node>()
  const undoPrompt = ref<UndoPrompt>()
  const selectedFolder = ref('')
  const sidebarWidth = ref(280)
  const assistantWidth = ref(360)
  const error = ref('')
  const notice = ref('')
  const switching = ref(false)
  let autoSavePaused = false
  const autoSave = ref<vault.AutoSaveSettings>({ enabled: false, delaySeconds: 5 })
  const notesSettings = ref<app.NotesSettingsView>()
  const notesSettingsError = ref('')
  const attachmentSettings = ref<AttachmentSettingsView>()
  const attachmentSettingsError = ref('')
  const recovery = ref<vault.RecoverySnapshot>()
  const states = shallowReactive(new Map<string, EditorState>())
  const cellLocks = new Map<string, number>()
  const timers = new Map<string, ReturnType<typeof setTimeout>>()
  const autoTimers = new Map<string, ReturnType<typeof setTimeout>>()
  let reading: Promise<void> | undefined
  let opening = 0
  let editSequence = 0
  let layoutTimer: ReturnType<typeof setTimeout> | undefined
  let layoutQueue: Promise<void> = Promise.resolve()
  let lastLayoutSnapshot = ''
  const layoutSnapshot = computed(() => JSON.stringify(layoutPayload()))

  function sessionRef() {
    return { sessionId: active.value?.sessionId ?? '' }
  }

  function live(tab: Tab) {
    return tabs.value.some(item => item.key === tab.key)
  }

  function state(tab: Tab) {
    return states.get(tab.key)
  }

  function text(tab: Tab) {
    return state(tab)?.doc.toString() ?? tab.base.text
  }

  function stopTimer(key: string) {
    clearTimeout(timers.get(key))
    timers.delete(key)
  }

  function stopAutoTimer(key: string) {
    clearTimeout(autoTimers.get(key))
    autoTimers.delete(key)
  }

  function stopAllAutoTimers() {
    for (const key of autoTimers.keys()) stopAutoTimer(key)
  }

  function setAutoSavePaused(paused: boolean) {
    autoSavePaused = paused
    if (paused) stopAllAutoTimers()
    else resumeDrafts()
  }

  function stopLayoutTimer() {
    if (layoutTimer !== undefined) clearTimeout(layoutTimer)
    layoutTimer = undefined
  }

  function clear() {
    opening++
    stopLayoutTimer()
    lastLayoutSnapshot = ''
    for (const key of timers.keys()) stopTimer(key)
    stopAllAutoTimers()
    states.clear()
    tabs.value = []
    activeKey.value = ''
    for (const id of Object.keys(folders)) delete folders[id]
    recovery.value = undefined
    journal.value = []
    clipboard.value = undefined
    undoPrompt.value = undefined
    selectedFolder.value = ''
    active.value = undefined
    notice.value = ''
    autoSave.value = { enabled: false, delaySeconds: 5 }
    notesSettings.value = undefined
    notesSettingsError.value = ''
    attachmentSettings.value = undefined
    attachmentSettingsError.value = ''
    editSequence = 0
  }

  async function loadAutoSaveSettings() {
    const ref = sessionRef()
    if (!ref.sessionId) return
    try {
      const settings = await call(() => bindings.AutoSaveSettings(ref))
      if (ref.sessionId !== active.value?.sessionId) return
      if (typeof settings?.enabled === 'boolean' && Number.isInteger(settings.delaySeconds)) {
        autoSave.value = { enabled: settings.enabled, delaySeconds: settings.delaySeconds }
      }
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId && !(reason instanceof BridgeError && reason.code === 'BRIDGE_UNAVAILABLE')) {
        error.value = explanation(reason)
      }
    }
  }

  async function loadNotesSettings() {
    const ref = sessionRef()
    if (!ref.sessionId) return
    notesSettingsError.value = ''
    try {
      const settings = await fetchNotesSettings(ref.sessionId)
      if (ref.sessionId !== active.value?.sessionId) return
      notesSettings.value = settings
    } catch (reason) {
      if (ref.sessionId !== active.value?.sessionId) return
      if (reason instanceof BridgeError && reason.code === 'BRIDGE_UNAVAILABLE') return
      notesSettings.value = undefined
      notesSettingsError.value = explanation(reason)
      error.value = notesSettingsError.value
    }
  }

  function applyNotesSettings(settings: app.NotesSettingsView) {
    notesSettings.value = settings
    notesSettingsError.value = ''
  }

  async function loadAttachmentSettings() {
    const ref = sessionRef()
    if (!ref.sessionId) return
    attachmentSettingsError.value = ''
    try {
      const settings = await fetchAttachmentSettings(ref.sessionId)
      if (ref.sessionId !== active.value?.sessionId) return
      attachmentSettings.value = settings
    } catch (reason) {
      if (ref.sessionId !== active.value?.sessionId) return
      if (reason instanceof BridgeError && reason.code === 'BRIDGE_UNAVAILABLE') return
      attachmentSettings.value = undefined
      attachmentSettingsError.value = explanation(reason)
    }
  }

  function applyAttachmentSettings(settings: AttachmentSettingsView) {
    attachmentSettings.value = settings
    attachmentSettingsError.value = ''
  }

  function applyAutoSaveSettings(settings: { enabled: boolean; delaySeconds: number }) {
    autoSave.value = { enabled: settings.enabled, delaySeconds: settings.delaySeconds }
    if (!settings.enabled) {
      stopAllAutoTimers()
      return
    }
    for (const tab of tabs.value) {
      if (tab.dirty && !tab.saving && !autoTimers.has(tab.key)) scheduleAutoSave(tab)
    }
  }

  async function loadRecent() {
    try {
      recent.value = await call(bindings.RecentProfiles)
    } catch (reason) {
      error.value = explanation(reason)
    }
  }

  async function setWorkspace(request: () => ReturnType<typeof bindings.ChooseVault>, beforeSwitch: () => Promise<boolean>) {
    if (switching.value) return
    switching.value = true
    error.value = ''
    try {
      if (!(await beforeSwitch())) return
      await saveLayout()
      const response = await call(request)
      if (response.cancelled || !response.session) return
      clear()
      active.value = response.session
      assistant.bind(response.session.sessionId, response.session.layout.assistantDraft)
      selectedFolder.value = response.session.rootId
      sidebarWidth.value = response.session.layout.sidebarWidth
      assistantWidth.value = response.session.layout.assistantWidth ?? 360
      await Promise.all([loadFolder(response.session.rootId), loadRecovery(), loadRecent(), loadJournal(), loadAutoSaveSettings(), loadNotesSettings(), loadAttachmentSettings()])
      for (const saved of response.session.layout.tabs) {
        const tab = await openFile(saved.fileId)
        if (!tab) continue
        if (!tab.base.readOnly && (saved.mode === 'edit' || saved.mode === 'split' ||
          (saved.mode === 'live' && isMarkdown(tab.path)))) tab.mode = saved.mode
        tab.editorScroll = nonNegative(saved.editorScroll)
        tab.previewScroll = nonNegative(saved.previewScroll)
        tab.cursor = nonNegative(saved.cursor)
        tab.selectionAnchor = nonNegative(saved.selectionAnchor ?? saved.cursor)
        applySavedSelection(tab)
      }
      if (response.session.initialFileId) await openFile(response.session.initialFileId)
      if (response.session.layout.missing.length) {
        notice.value = 'Недоступные вкладки: ' + response.session.layout.missing.join(', ')
      }
    } catch (reason) {
      error.value = explanation(reason)
      throw reason
    } finally {
      switching.value = false
      stopLayoutTimer()
      lastLayoutSnapshot = layoutSnapshot.value
      resumeDrafts()
    }
  }

  function nonNegative(value: unknown): number {
    return typeof value === 'number' && Number.isFinite(value) ? Math.max(0, Math.round(value)) : 0
  }

  function clampPosition(value: number, length: number): number {
    return Math.max(0, Math.min(length, Number.isFinite(value) ? Math.trunc(value) : 0))
  }

  function applySavedSelection(tab: Tab) {
    const currentState = state(tab)
    if (!currentState) return
    const head = clampPosition(tab.cursor, currentState.doc.length)
    const anchor = clampPosition(tab.selectionAnchor, currentState.doc.length)
    states.set(tab.key, currentState.update({ selection: { anchor, head } }).state)
  }

  function layoutPayload() {
    const sessionId = active.value?.sessionId
    const sameAssistant = !!sessionId && assistant.sessionId === sessionId
    return {
      tabs: tabs.value.slice(0, 40).map(tab => ({
        fileId: tab.fileId, mode: tab.mode,
        editorScroll: nonNegative(tab.editorScroll),
        previewScroll: nonNegative(tab.previewScroll),
        cursor: nonNegative(tab.cursor),
        selectionAnchor: nonNegative(tab.selectionAnchor),
      })),
      activeId: current.value?.fileId ?? '',
      sidebarWidth: sidebarWidth.value,
      assistantWidth: assistantWidth.value,
      assistantDraft: {
        question: sameAssistant ? assistant.persistedQuestion : '',
        mode: sameAssistant ? assistant.mode : 'question',
      },
    }
  }

  function scheduleLayout(delay = 5000) {
    if (!active.value || switching.value) return
    stopLayoutTimer()
    layoutTimer = setTimeout(() => {
      layoutTimer = undefined
      void saveLayout()
    }, delay)
  }

  async function saveLayout() {
    stopLayoutTimer()
    const session = active.value
    if (!session) return
    const ref = sessionRef()
    const layout = layoutPayload()
    const snapshot = JSON.stringify(layout)
    const run = async () => {
      try {
        await call(() => bindings.SaveLayout(new models.LayoutRequest({ ...ref, layout })))
        if (active.value?.sessionId === ref.sessionId && layoutSnapshot.value === snapshot) {
          lastLayoutSnapshot = snapshot
          stopLayoutTimer()
        }
      } catch (reason) {
        if (active.value?.sessionId === ref.sessionId) error.value = explanation(reason)
      }
    }
    layoutQueue = layoutQueue.then(run, run)
    await layoutQueue
  }

  function rememberScroll(key: string, pane: 'editorScroll' | 'previewScroll', scroll: number) {
    const tab = tabs.value.find(item => item.key === key)
    if (tab) tab[pane] = nonNegative(scroll)
  }

  async function loadFolder(id: string, append = false) {
    const ref = sessionRef()
    folders[id] ??= { items: [], next: '', skipped: 0, expanded: true, loading: false, loaded: false, error: '' }
    const folder = folders[id]
    if (folder.loading) return
    folder.loading = true
    folder.error = ''
    try {
      const page = await call(() => bindings.ListDir({ ...ref, dirId: id, limit: 100, cursor: append ? folder.next : '' }))
      if (ref.sessionId !== active.value?.sessionId) return
      folder.items = append ? [...folder.items, ...page.items] : page.items
      folder.next = page.nextCursor
      folder.skipped = append ? folder.skipped + page.skipped : page.skipped
      folder.loaded = true
    } catch (reason) {
      folder.error = explanation(reason)
    } finally {
      folder.loading = false
    }
  }

  function selectDocument(doc: vault.Document): Tab {
    const existing = tabs.value.find(tab => tab.path === doc.path)
    if (existing) {
      activeKey.value = existing.key
      return existing
    }
    const key = crypto.randomUUID()
    states.set(key, makeEditorState(doc.text, doc.readOnly))
    tabs.value.push({
      key, path: doc.path, fileId: doc.fileId, base: doc, editSeq: 0, dirty: false,
      mode: 'read', saving: false, missing: false, uncertain: false, external: false,
      editorScroll: 0, previewScroll: 0, cursor: 0, selectionAnchor: 0,
    })
    activeKey.value = key
    return tabs.value[tabs.value.length - 1]
  }

  async function openFile(fileId: string, beforeSelect = () => true): Promise<Tab | undefined> {
    const ref = sessionRef()
    const request = ++opening
    error.value = ''
    try {
      const doc = await call(() => bindings.ReadFile({ ...ref, fileId }))
      if (ref.sessionId !== active.value?.sessionId || request !== opening || !beforeSelect()) return
      return selectDocument(doc)
    } catch (reason) {
      if (request === opening) error.value = explanation(reason)
    }
  }

  function scheduleDraft(tab: Tab) {
    stopTimer(tab.key)
    timers.set(tab.key, setTimeout(() => {
      timers.delete(tab.key)
      void putDraft(tab)
    }, 2000))
  }

  function scheduleAutoSave(tab: Tab) {
    stopAutoTimer(tab.key)
    if (autoSavePaused || switching.value || !autoSave.value.enabled) return
    const delay = Math.min(60, Math.max(2, autoSave.value.delaySeconds)) * 1000
    autoTimers.set(tab.key, setTimeout(() => {
      autoTimers.delete(tab.key)
      void runAutoSave(tab)
    }, delay))
  }

  async function runAutoSave(tab: Tab) {
    if (autoSavePaused || switching.value || !live(tab) || !autoSave.value.enabled || !canWriteBuffer(tab)) return
    await save(tab, '', true)
  }

  function cellLocked(path: string) {
    return cellLocks.has(path.toLowerCase())
  }

  function lockCell(path: string): boolean {
    const key = path.toLowerCase()
    if (!key || cellLocks.has(key)) return false
    cellLocks.set(key, 1)
    return true
  }

  function unlockCell(path: string) {
    cellLocks.delete(path.toLowerCase())
  }

  function applyQueryBlock(tabKey: string, from: number, to: number, oldText: string, insert: string): boolean {
    const tab = tabs.value.find(item => item.key === tabKey)
    const currentState = states.get(tabKey)
    if (!tab || !live(tab) || !currentState || currentState.readOnly || tab.pendingCell || tab.base.readOnly) return false
    const length = currentState.doc.length
    const start = Math.max(0, Math.min(length, Math.trunc(from)))
    const end = Math.max(start, Math.min(length, Math.trunc(to)))
    if (currentState.sliceDoc(start, end) !== oldText) return false
    if (oldText === insert) return true
    const next = currentState.update({
      changes: { from: start, to: end, insert },
      annotations: isolateHistory.of('full'),
    }).state
    updateEditor(tab, next, true)
    return true
  }

  function insertQueryBlock(tabKey: string, blockText: string): boolean {
    const tab = tabs.value.find(item => item.key === tabKey)
    const currentState = states.get(tabKey)
    if (!tab || !live(tab) || !currentState || currentState.readOnly || tab.pendingCell || tab.base.readOnly) return false
    const length = currentState.doc.length
    let from = Math.max(0, Math.min(length, Math.trunc(currentState.selection.main.from)))
    let to = Math.max(from, Math.min(length, Math.trunc(currentState.selection.main.to)))
    const before = currentState.sliceDoc(0, from)
    const after = currentState.sliceDoc(to)
    const prefix = before.length === 0 ? '' : before.endsWith('\n\n') ? '' : before.endsWith('\n') ? '\n' : '\n\n'
    const suffix = after.length === 0 ? '' : after.startsWith('\n') ? '' : '\n'
    const insert = prefix + blockText + suffix
    from = to = currentState.selection.main.from
    const next = currentState.update({
      changes: { from, to, insert },
      selection: { anchor: from + insert.length - suffix.length },
      annotations: isolateHistory.of('full'),
    }).state
    updateEditor(tab, next, true)
    return true
  }

  async function refreshAfterCellSave(fileId: string, path: string, revision?: string) {
    const targetPath = path.toLowerCase()
    for (const tab of tabs.value.slice()) {
      if (tab.fileId !== fileId && tab.path.toLowerCase() !== targetPath) continue
      if (tab.saving) continue
      try {
        const disk = await call(() => bindings.RefreshFile({ ...sessionRef(), fileId: tab.fileId }))
        if (!live(tab)) continue
        if (revision && disk.revision !== revision) {
          // Another write happened after the cell save; keep the latest disk
          // snapshot for the conflict view instead of overwriting it blindly.
          if (tab.dirty || tab.pendingCell) tab.disk = disk
          else applyDisk(tab, disk)
          continue
        }
        applyDisk(tab, disk)
      } catch (reason) {
        if (tab.fileId === fileId && reason instanceof BridgeError && ['FILE_MISSING', 'OUTSIDE_VAULT'].includes(reason.code)) {
          tab.missing = true
        }
      }
    }
  }

  async function putDraft(tab: Tab) {
    if (!live(tab) || !tab.dirty || tab.saving || tab.base.readOnly || cellLocked(tab.path)) return
    const ref = sessionRef()
    const editSeq = tab.editSeq
    try {
      await call(() => bindings.PutDraft({
        ...ref, fileId: tab.fileId, baseRevision: tab.base.revision, editSeq, text: text(tab),
      }))
      if (live(tab) && editSeq === tab.editSeq) tab.draftError = undefined
    } catch (reason) {
      if (live(tab) && editSeq === tab.editSeq) tab.draftError = 'Черновик не записан. ' + explanation(reason)
    }
  }

  function updateEditor(tab: Tab, next: EditorState, changed: boolean) {
    if (!live(tab)) return
    const previous = states.get(tab.key)?.selection.main
    const selection = next.selection.main
    states.set(tab.key, next)
    if (changed || previous?.head !== selection.head || previous?.anchor !== selection.anchor) {
      tab.cursor = selection.head
      tab.selectionAnchor = selection.anchor
      scheduleLayout()
    }
    if (!changed) return
    tab.external = false
    tab.editSeq = ++editSequence
    tab.dirty = true
    scheduleDraft(tab)
    scheduleAutoSave(tab)
  }

  function replaceRange(tab: Tab, from: number, to: number, insert: string): boolean {
    const currentState = states.get(tab.key)
    if (!live(tab) || !currentState || currentState.readOnly || tab.pendingCell || tab.base.readOnly) return false
    const length = currentState.doc.length
    const start = Math.max(0, Math.min(length, Math.trunc(from)))
    const end = Math.max(start, Math.min(length, Math.trunc(to)))
    if (currentState.sliceDoc(start, end) === insert) return true
    const next = currentState.update({
      changes: { from: start, to: end, insert },
      annotations: isolateHistory.of('full'),
    }).state
    updateEditor(tab, next, true)
    return true
  }

  function replaceBuffer(tab: Tab, value: string) {
    const next = makeEditorState(value, tab.base.readOnly, [], tab.cursor, tab.selectionAnchor)
    tab.cursor = next.selection.main.head
    tab.selectionAnchor = next.selection.main.anchor
    states.set(tab.key, next)
  }

  function applyDisk(tab: Tab, doc: vault.Document) {
    tab.fileId = doc.fileId
    tab.missing = false
    if (doc.revision === tab.base.revision) {
      if (!tab.dirty && !tab.pendingCell && tab.base.readOnly !== doc.readOnly) {
        tab.base = doc
        replaceBuffer(tab, doc.text)
      }
      return
    }
    if (tab.dirty || tab.pendingCell) {
      tab.disk = doc
      if (tab.mode === 'read') tab.mode = 'edit'
    } else {
      tab.base = doc
      replaceBuffer(tab, doc.text)
      tab.external = true
      notice.value = 'Версия на диске изменилась. Заметка обновлена.'
    }
  }

  async function refreshTab(tab: Tab, allowSaving = false) {
    const ref = sessionRef()
    const before = tab.base.revision
    if (tab.saving && !allowSaving) return
    try {
      const disk = await call(() => bindings.RefreshFile({ ...ref, fileId: tab.fileId }))
      if (live(tab) && tab.base.revision === before && (!tab.saving || allowSaving)) applyDisk(tab, disk)
    } catch (reason) {
      if (live(tab) && tab.base.revision === before && reason instanceof BridgeError &&
        ['FILE_MISSING', 'OUTSIDE_VAULT'].includes(reason.code)) {
        tab.missing = true
      }
    }
  }

  async function refreshMissingUnder(path: string) {
    if (!path) return
    const prefix = path.toLowerCase()
    for (const tab of tabs.value.slice()) {
      const key = tab.path.toLowerCase()
      if ((key === prefix || key.startsWith(prefix + '/')) && tab.missing && !tab.dirty && !tab.pendingCell) {
        await refreshTab(tab)
      }
    }
  }

  async function checkDisk() {
    if (reading) return reading
    if (switching.value || !active.value) return
    reading = refreshOpenTabs()
    try {
      await reading
    } finally {
      reading = undefined
    }
  }

  async function refreshOpenTabs() {
    for (const tab of tabs.value.slice()) {
      if (live(tab)) await refreshTab(tab)
    }
  }

  async function reconcileAfterGit() {
    const ref = active.value
    if (!ref) return
    await reading
    if (active.value?.sessionId !== ref.sessionId) return
    const openFolders = Object.keys(folders).filter(id => id !== ref.rootId && folders[id]?.expanded)
    await Promise.all([checkDisk(), loadFolder(ref.rootId), ...openFolders.map(id => loadFolder(id))])
  }

  async function save(tab: Tab, normalizeEol = '', auto = false): Promise<boolean> {
    if (!auto) stopAutoTimer(tab.key)
    if (tab.pendingCell) return false
    if (cellLocked(tab.path)) {
      tab.error = 'Свойство этой заметки сохраняется. Повторите после завершения операции.'
      return false
    }
    if (!tab.dirty) return true
    if (!canWriteBuffer(tab)) return false
    tab.saving = true
    tab.error = undefined
    const request = {
      ...sessionRef(), fileId: tab.fileId, expectedRevision: tab.base.revision, text: text(tab),
      editSeq: tab.editSeq, operationId: crypto.randomUUID(), normalizeEol, auto,
    }
    try {
      let receipt: app.SaveReceipt | undefined
      try {
        receipt = await call(() => bindings.SaveFile(request))
      } catch (reason) {
        if (!(reason instanceof BridgeError) || reason.code !== 'BRIDGE_UNAVAILABLE') throw reason
        try {
          const outcome = await call(() => bindings.GetOperation({ sessionId: request.sessionId, operationId: request.operationId }))
          if (outcome.status === 'saved') receipt = outcome.receipt
          if (outcome.status === 'failed') {
            throw new BridgeError('SAVE_FAILED', 'Запись не подтверждена. Сверьте версию на диске и повторите.')
          }
        } catch (statusError) {
          if (statusError instanceof BridgeError && statusError.code === 'SAVE_FAILED') throw statusError
        }
        if (!receipt) throw new BridgeError('SAVE_UNCERTAIN', 'Результат сохранения неизвестен. Сверьте версию на диске.')
      }
      if (!live(tab)) return false
      tab.fileId = receipt.fileId
      tab.base = {
        ...tab.base, fileId: receipt.fileId, text: request.text, revision: receipt.revision,
        finalNewline: request.text.endsWith('\n'), eol: normalizeEol || tab.base.eol,
      }
      tab.dirty = tab.editSeq !== receipt.editSeq
      tab.external = false
      tab.draftError = undefined
      if (!tab.dirty) stopTimer(tab.key)
      git.observeAutoCommit(request.sessionId, request.operationId, tab.path, receipt.autoCommit, auto)
      return !tab.dirty
    } catch (reason) {
      if (!live(tab)) return false
      tab.error = explanation(reason)
      if (reason instanceof BridgeError) {
        if (reason.code === 'SAVE_UNCERTAIN') tab.uncertain = true
        if (['REVISION_CONFLICT', 'FILE_MISSING', 'SAVE_UNCERTAIN', 'SAVE_FAILED'].includes(reason.code)) await refreshTab(tab, true)
      }
      return false
    } finally {
      if (live(tab)) {
        tab.saving = false
        if (tab.dirty) {
          scheduleDraft(tab)
          scheduleAutoSave(tab)
        }
      }
    }
  }

  function appendCaptureBlock(previous: string, addition: string): string {
    if (!previous) return addition
    if (previous.endsWith('\n\n')) return previous + addition
    if (previous.endsWith('\n')) return previous + '\n' + addition
    return previous + '\n\n' + addition
  }

  function captureTab(target: vault.CaptureTarget): Tab | undefined {
    const path = target.path.toLowerCase()
    return tabs.value.find(tab => tab.path.toLowerCase() === path ||
      (!!target.fileId && tab.fileId === target.fileId))
  }

  function captureBlocker(target: vault.CaptureTarget): string {
    const tab = captureTab(target)
    if (!tab) return ''
    if (tab.pendingCell) return 'В целевой вкладке есть неподтверждённая правка ячейки. Подтвердите или отмените её и повторите.'
    if (tab.saving) return 'Дождитесь завершения сохранения целевой вкладки и повторите.'
    if (tab.uncertain) return 'В целевой вкладке есть незавершённое сохранение. Сверьте версию и повторите.'
    if (tab.disk) return 'В целевой вкладке есть конфликт версий. Разрешите его и повторите.'
    if (tab.dirty) return 'В целевой вкладке есть несохранённые правки. Сохраните или отмените их и повторите.'
    if (tab.missing && target.exists) return 'Целевая вкладка устарела. Обновите её и повторите.'
    return ''
  }

  async function captureApplied(
    result: vault.NoteResult,
    target: vault.CaptureTarget | undefined,
    captured: string,
    normalizeEol: string,
  ) {
    if (!target) return
    const tab = captureTab(target)
    if (!tab || !live(tab)) return
    stopAutoTimer(tab.key)
    const expected = target.exists ? target.revision ?? '' : ''
    const clean = !tab.dirty && !tab.saving && !tab.pendingCell && !tab.uncertain && !tab.disk && !tab.missing
    if (target.exists && clean && tab.base.revision === expected) {
      const nextText = appendCaptureBlock(tab.base.text, captured)
      tab.fileId = result.node.id || tab.fileId
      tab.base = {
        ...tab.base, fileId: tab.fileId, path: result.node.path, text: nextText, revision: result.revision,
        eol: normalizeEol || tab.base.eol, finalNewline: nextText.endsWith('\n'),
      }
      tab.dirty = false
      tab.external = false
      tab.error = undefined
      tab.draftError = undefined
      tab.disk = undefined
      tab.uncertain = false
      tab.missing = false
      stopTimer(tab.key)
      replaceBuffer(tab, nextText)
      return
    }
    if (target.exists || tab.missing) await refreshTab(tab)
  }

  async function discard(tab: Tab): Promise<boolean> {
    stopTimer(tab.key)
    stopAutoTimer(tab.key)
    try {
      await call(() => bindings.DiscardBuffer({ ...sessionRef(), fileId: tab.fileId, editSeq: tab.editSeq }))
      // If the enclosing close or switch is cancelled, keep protecting the
      // still-open buffer with a sequence newer than the discarded draft.
      if (live(tab) && tab.dirty) {
        tab.editSeq = ++editSequence
      }
      return true
    } catch (reason) {
      tab.error = explanation(reason)
      if (tab.dirty) {
        scheduleDraft(tab)
        scheduleAutoSave(tab)
      }
      return false
    }
  }

  function resumeDrafts() {
    for (const tab of tabs.value) {
      if (tab.dirty && !timers.has(tab.key)) scheduleDraft(tab)
      if (tab.dirty && !autoTimers.has(tab.key) && autoSave.value.enabled) scheduleAutoSave(tab)
    }
  }

  function closeTab(tab: Tab) {
    stopTimer(tab.key)
    stopAutoTimer(tab.key)
    const index = tabs.value.findIndex(item => item.key === tab.key)
    if (index < 0) return
    tabs.value.splice(index, 1)
    states.delete(tab.key)
    if (activeKey.value === tab.key) activeKey.value = tabs.value[Math.max(0, index - 1)]?.key ?? ''
  }

  async function useDisk(tab: Tab, keepBuffer: boolean) {
    if (!tab.disk) return
    if (!keepBuffer && !(await discard(tab))) return
    const disk = tab.disk
    tab.base = disk
    tab.fileId = disk.fileId
    tab.disk = undefined
    tab.external = false
    tab.error = undefined
    tab.dirty = keepBuffer
    if (keepBuffer) {
      tab.editSeq = ++editSequence
      scheduleDraft(tab)
      scheduleAutoSave(tab)
    } else {
      stopAutoTimer(tab.key)
      replaceBuffer(tab, disk.text)
    }
  }

  async function loadRecovery() {
    const ref = sessionRef()
    if (!ref.sessionId) return
    try {
      const snapshot = await call(() => bindings.ListDrafts(ref))
      if (ref.sessionId === active.value?.sessionId) recovery.value = snapshot
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
    }
  }

  async function loadJournal() {
    const ref = sessionRef()
    if (!ref.sessionId) return
    try {
      const entries = await call(() => bindings.OperationsJournal(ref))
      if (ref.sessionId === active.value?.sessionId) journal.value = Array.isArray(entries) ? entries : []
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
    }
  }

  async function restoreDraft(entry: vault.DraftEntry): Promise<boolean> {
    const ref = sessionRef()
    const existing = tabs.value.find(tab => tab.path === entry.draft.path)
    const observedRevision = existing?.base.revision
    if (existing?.dirty || existing?.pendingCell || existing?.saving) {
      error.value = 'Сначала сохраните или закройте текущие правки этой заметки.'
      return false
    }
    try {
      const restored = await call(() => bindings.RestoreDraft({ ...ref, draftId: entry.draft.id, checksum: entry.draft.checksum }))
      if (ref.sessionId !== active.value?.sessionId || !restored.disk) return false
      const tab = selectDocument(restored.disk)
      if (tab.dirty || tab.pendingCell || tab.saving) return false
      // The backend has re-read the document. Prefer any newer observation
      // made by the polling loop while the restore request was in flight.
      const disk = existing && existing.base.revision !== observedRevision &&
        existing.base.revision !== restored.disk.revision ? existing.base : restored.disk
      tab.base = disk
      tab.fileId = disk.fileId
      tab.disk = undefined
      tab.external = false
      if (tab.mode !== 'live') tab.mode = 'edit'
      editSequence = Math.max(editSequence, restored.draft.editSeq) + 1
      tab.editSeq = editSequence
      tab.dirty = true
      if (disk.revision !== restored.draft.baseRevision) {
        tab.base = { ...disk, revision: restored.draft.baseRevision, text: '' }
        tab.disk = disk
      }
      replaceBuffer(tab, restored.draft.text)
      scheduleDraft(tab)
      scheduleAutoSave(tab)
      return true
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
      return false
    }
  }

  async function copy(value: string) {
    try {
      const response = await call(() => bindings.SaveCopy({ ...sessionRef(), text: value }))
      if (!response.cancelled) notice.value = 'Копия сохранена.'
    } catch (reason) {
      error.value = explanation(reason)
    }
  }

  function operationBlockers(node: vault.Node): Tab[] {
    const prefix = node.path.toLowerCase()
    return tabs.value.filter(tab => {
      const path = tab.path.toLowerCase()
      return (path === prefix || path.startsWith(prefix + '/')) &&
        (tab.dirty || tab.saving || tab.uncertain || !!tab.pendingCell)
    })
  }

  function blockerMessage(blockers: Tab[]): string {
    return 'Сохраните или отмените несохранённые правки: ' + blockers.map(tab => tab.path).join(', ')
  }

  async function previewDelete(node: vault.Node, permanent = false): Promise<vault.DeletePreview> {
    const blockers = operationBlockers(node)
    if (blockers.length) throw new BridgeError('NODE_BUSY', blockerMessage(blockers))
    return call(() => bindings.DeletePreview({
      ...sessionRef(), nodeId: node.id, permanent, buffers: openNoteBuffers(),
    } as unknown as models.NodeRequest))
  }

  function folderIdFor(path: string): string {
    if (path === '.') return active.value?.rootId ?? ''
    const key = path.toLowerCase()
    for (const folder of Object.values(folders)) {
      const found = folder.items.find(item => item.kind === 'directory' && item.path.toLowerCase() === key)
      if (found) return found.id
    }
    return ''
  }

  function parentPath(path: string): string {
    return path.includes('/') ? path.slice(0, path.lastIndexOf('/')) : '.'
  }

  async function reloadFolders(paths: string[]) {
    const ids = new Set<string>()
    const rootId = active.value?.rootId
    if (rootId) ids.add(rootId)
    for (const path of paths) {
      const id = folderIdFor(parentPath(path))
      if (id) ids.add(id)
    }
    await Promise.all([...ids].map(id => loadFolder(id)))
  }

  // adoptMovedNode keeps open tabs attached to their files: the moved root gets
  // a new session ID, rebased descendants keep theirs but change path.
  function adoptMovedNode(oldNode: vault.Node, fresh: vault.Node) {
    const prefix = oldNode.path.toLowerCase()
    for (const tab of tabs.value) {
      const path = tab.path.toLowerCase()
      if (tab.fileId === oldNode.id) {
        tab.fileId = fresh.id
        tab.path = fresh.path
        tab.base = { ...tab.base, fileId: fresh.id, path: fresh.path }
      } else if (path.startsWith(prefix + '/')) {
        const next = fresh.path + tab.path.slice(oldNode.path.length)
        tab.path = next
        tab.base = { ...tab.base, path: next }
      }
    }
  }

  function adoptMovedByPath(fromPath: string, fresh: vault.Node) {
    if (!fromPath) return
    const prefix = fromPath.toLowerCase()
    for (const tab of tabs.value) {
      const key = tab.path.toLowerCase()
      if (key === prefix) {
        tab.fileId = fresh.id
        tab.path = fresh.path
        tab.base = { ...tab.base, fileId: fresh.id, path: fresh.path }
      } else if (key.startsWith(prefix + '/')) {
        const next = fresh.path + tab.path.slice(fromPath.length)
        tab.path = next
        tab.base = { ...tab.base, path: next }
      }
    }
  }

  function linkNotice(links: vault.LinkReport) {
    const updated = links.updated?.length ?? 0
    const skipped = links.skipped ?? []
    if (!updated && !skipped.length) return
    let message = `Ссылки обновлены: ${updated}.`
    if (skipped.length) {
      message += ` Пропущено: ${skipped.length} — ` +
        skipped.slice(0, 5).map(item => `${item.path} (${item.reason})`).join(', ')
      if (skipped.length > 5) message += '…'
    }
    notice.value = message
  }

  async function renameNode(node: vault.Node, newName: string): Promise<boolean> {
    const blockers = operationBlockers(node)
    if (blockers.length) {
      error.value = blockerMessage(blockers)
      return false
    }
    const ref = sessionRef()
    try {
      const result = await call(() => bindings.RenameNode({ ...ref, nodeId: node.id, name: newName, operationId: crypto.randomUUID() }))
      if (ref.sessionId !== active.value?.sessionId) return false
      adoptMovedNode(node, result.node)
      await reloadFolders([node.path, result.node.path])
      linkNotice(result.links)
      await loadJournal()
      return true
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
      return false
    }
  }

  async function moveNode(node: vault.Node, targetDirId: string): Promise<boolean> {
    const blockers = operationBlockers(node)
    if (blockers.length) {
      error.value = blockerMessage(blockers)
      return false
    }
    const ref = sessionRef()
    try {
      const result = await call(() => bindings.MoveNode({ ...ref, nodeId: node.id, targetDirId, operationId: crypto.randomUUID() }))
      if (ref.sessionId !== active.value?.sessionId) return false
      adoptMovedNode(node, result.node)
      await reloadFolders([node.path, result.node.path])
      linkNotice(result.links)
      await loadJournal()
      return true
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
      return false
    }
  }

  async function deleteNode(
    node: vault.Node, permanent = false, options: { planId?: string; acceptRisk?: boolean } = {},
  ): Promise<boolean> {
    const blockers = operationBlockers(node)
    if (blockers.length) {
      error.value = blockerMessage(blockers)
      return false
    }
    const ref = sessionRef()
    try {
      await call(() => bindings.DeleteNode({
        ...ref, nodeId: node.id, operationId: crypto.randomUUID(), permanent,
        ...(options.planId !== undefined ? { planId: options.planId } : {}),
        ...(options.acceptRisk !== undefined ? { acceptRisk: options.acceptRisk } : {}),
        buffers: openNoteBuffers(),
      } as unknown as models.DeleteNodeRequest))
      if (ref.sessionId !== active.value?.sessionId) return false
      const prefix = node.path.toLowerCase()
      for (const tab of tabs.value) {
        const path = tab.path.toLowerCase()
        if (path === prefix || path.startsWith(prefix + '/')) tab.missing = true
      }
      if (selectedFolder.value === node.id) {
        selectedFolder.value = folderIdFor(parentPath(node.path)) || active.value?.rootId || ''
      }
      await reloadFolders([node.path])
      await loadJournal()
      return true
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
      return false
    }
  }

  function copyToClipboard(node: vault.Node) {
    clipboard.value = node
    notice.value = `Скопировано: ${node.path}`
  }

  async function previewMove(node: vault.Node, target: vault.Node | string, _signal?: AbortSignal): Promise<vault.MovePreview> {
    void _signal
    const targetDirId = typeof target === 'string' ? target : target.id
    return call(() => bindings.MovePreview({ ...sessionRef(), nodeId: node.id, targetDirId }))
  }

  async function copyNode(node: vault.Node, targetDirId: string): Promise<boolean> {
    const blockers = operationBlockers(node)
    if (blockers.length) {
      error.value = blockerMessage(blockers)
      return false
    }
    const ref = sessionRef()
    try {
      const result = await call(() => bindings.CopyNode({
        ...ref, nodeId: node.id, targetDirId, operationId: crypto.randomUUID(),
      }))
      if (ref.sessionId !== active.value?.sessionId) return false
      await reloadFolders([result.node.path])
      notice.value = `Копия создана: ${result.node.path}`
      await loadJournal()
      return true
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
      return false
    }
  }

  async function duplicateNode(node: vault.Node): Promise<boolean> {
    const blockers = operationBlockers(node)
    if (blockers.length) {
      error.value = blockerMessage(blockers)
      return false
    }
    const ref = sessionRef()
    try {
      const result = await call(() => bindings.DuplicateNode({ ...ref, nodeId: node.id, operationId: crypto.randomUUID() }))
      if (ref.sessionId !== active.value?.sessionId) return false
      await reloadFolders([node.path, result.node.path])
      notice.value = `Копия создана: ${result.node.path}`
      await loadJournal()
      return true
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
      return false
    }
  }

  async function pasteInto(target?: vault.Node): Promise<boolean> {
    const source = clipboard.value
    if (!source) {
      notice.value = 'Буфер копирования пуст.'
      return false
    }
    let targetDirId: string
    if (target) {
      targetDirId = target.kind === 'directory' ? target.id : (folderIdFor(parentPath(target.path)) || active.value?.rootId || '')
    } else {
      targetDirId = selectedFolder.value || active.value?.rootId || ''
    }
    if (!targetDirId) return false
    return copyNode(source, targetDirId)
  }

  async function applyUndoReport(report: vault.UndoReport) {
    const previous = report.previousPath ?? ''
    const nextPath = report.path ?? ''
    if (report.kind === 'refactor') {
      const files = report.files ?? []
      await reloadFolders(files)
      for (const tab of tabs.value.slice()) {
        if (!tab.dirty && files.some(path => path.toLowerCase() === tab.path.toLowerCase())) await refreshTab(tab)
      }
      notice.value = 'Операция рефакторинга отменена.'
      return
    }
    if (report.kind === 'rename' || report.kind === 'move') {
      if (report.node) adoptMovedByPath(previous, report.node)
      await reloadFolders([previous, nextPath])
      const links = report.links
      if (links?.updated?.length || links?.skipped?.length) linkNotice(links)
      else notice.value = 'Операция отменена.'
      return
    }
    if (report.kind === 'delete') {
      if (nextPath) await refreshMissingUnder(nextPath)
      await reloadFolders([previous, nextPath])
      notice.value = previous && nextPath && previous !== nextPath
        ? `Объект восстановлен как ${nextPath}.`
        : 'Объект восстановлен из корзины.'
      return
    }
    if (report.kind === 'copy') {
      if (previous) {
        const prefix = previous.toLowerCase()
        for (const tab of tabs.value) {
          const key = tab.path.toLowerCase()
          if (key === prefix || key.startsWith(prefix + '/')) tab.missing = true
        }
        await reloadFolders([previous])
      }
      notice.value = 'Копия удалена в корзину.'
      return
    }
    await reloadFolders([previous, nextPath].filter(Boolean))
    notice.value = 'Операция отменена.'
  }

  async function requestUndo(entryId: string | undefined, options: UndoOptions, last: boolean): Promise<boolean> {
    const ref = sessionRef()
    try {
      const request = { ...ref, ...options, buffers: openNoteBuffers() } as unknown as models.UndoOperationRequest
      const report = await call(() => last
        ? bindings.UndoLastOperation(request)
        : bindings.UndoOperation({ ...request, entryId } as models.UndoOperationRequest))
      if (ref.sessionId !== active.value?.sessionId) return false
      if (report.conflict) {
        undoPrompt.value = {
          entryId: report.entryId || entryId || '', last, conflict: report.conflict,
          preview: report.deletePreview, confirmChangedCopy: options.confirmChangedCopy === true,
        }
        if (report.kind === 'refactor') {
          const files = report.files ?? []
          await reloadFolders(files)
          for (const tab of tabs.value.slice()) {
            if (!tab.dirty && files.some(path => path.toLowerCase() === tab.path.toLowerCase())) await refreshTab(tab)
          }
          await loadJournal()
        }
        return false
      }
      undoPrompt.value = undefined
      await applyUndoReport(report)
      await loadJournal()
      return true
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
      return false
    }
  }

  async function undoLast(options: UndoOptions = {}): Promise<boolean> {
    if (!journal.value.length) {
      notice.value = 'Отменять нечего.'
      return false
    }
    return requestUndo(undefined, options, true)
  }

  async function undoEntry(entryId: string, options: UndoOptions = {}): Promise<boolean> {
    return requestUndo(entryId, options, false)
  }

  async function acceptUndoPrompt(): Promise<boolean> {
    const prompt = undoPrompt.value
    if (!prompt) return false
    const options: UndoOptions = prompt.conflict.kind === 'name'
      ? { acceptAlternative: true }
      : prompt.conflict.kind === 'delete_risk'
        ? { acceptRisk: true, planId: prompt.preview?.planId, confirmChangedCopy: prompt.confirmChangedCopy === true }
        : { confirmChangedCopy: true }
    return requestUndo(prompt.last ? undefined : prompt.entryId, options, prompt.last)
  }

  function cancelUndoPrompt() {
    undoPrompt.value = undefined
  }

  watch(layoutSnapshot, next => {
    if (!active.value || switching.value || next === lastLayoutSnapshot) return
    scheduleLayout()
  })

  watch(() => assistant.persistedQuestion, (next, previous) => {
    if (!active.value || switching.value || assistant.sessionId !== active.value.sessionId) return
    if (previous && next === '') void saveLayout()
  })

  return {
    active, recent, tabs, activeKey, current, folders, selectedFolder, sidebarWidth, assistantWidth, error, notice, switching, recovery,
    autoSave, notesSettings, notesSettingsError, attachmentSettings, attachmentSettingsError, journal, clipboard, undoPrompt, buffers: openNoteBuffers,
    sessionRef, clear, loadRecent, loadAutoSaveSettings, applyAutoSaveSettings, loadNotesSettings, applyNotesSettings,
    loadAttachmentSettings, applyAttachmentSettings, setWorkspace, loadFolder, reloadFolders, openFile, state, text, updateEditor, replaceRange,
    applyQueryBlock, insertQueryBlock, lockCell, unlockCell, cellLocked, refreshAfterCellSave,
    save, checkDisk, reconcileAfterGit, discard, setAutoSavePaused, closeTab, useDisk, loadRecovery, loadJournal, restoreDraft, copy, saveLayout, rememberScroll,
    tabStatus: (tab: Tab) => tabSaveStatus(tab),
    statusLabel: (tab: Tab) => tabStatusLabel(tabSaveStatus(tab)),
    operationBlockers, previewDelete, renameNode, moveNode, deleteNode, copyToClipboard, previewMove, copyNode, duplicateNode, pasteInto,
    captureBlocker, captureApplied,
    undoLast, undoEntry, acceptUndoPrompt, cancelUndoPrompt,
  }
})
