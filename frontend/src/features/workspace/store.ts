import { computed, reactive, ref, watch } from 'vue'
import { defineStore } from 'pinia'
import { bindings, BridgeError, call, explanation, type app, type session, type vault } from '../../bridge'
import { isolateHistory } from '@codemirror/commands'
import { uniqueDocumentViews, createDocuments, clampPosition, keyOf, tabSaveStatus, tabStatusLabel, type Document, type Tab } from './documents'
import { createLayout, type Area, type HistoryEntry } from './layout'
import { createPersistence } from './persistence'
import { createFileOperations } from './fileOperations'
import { createEditorWindows } from './editorWindows'
import { isMarkdown } from '../preview/formats'
import { app as models } from '../../../wailsjs/go/models'
import { useGit } from '../git/store'
import { useAssistant } from '../assistant/store'
import { useBookmarks } from '../navigation/bookmarks'
import { notesSettings as fetchNotesSettings } from '../notes/api'
import { attachmentSettings as fetchAttachmentSettings, type AttachmentSettingsView } from '../attachments/api'

export { uniqueDocumentViews, tabSaveStatus, tabStatusLabel, type Document, type Tab, type RangeMapping, type TabStatus } from './documents'
export type { Area, HistoryEntry, TabGroup } from './layout'
export type { EditorWindowBinding, InputSettlement } from './editorWindows'
export type { UndoOptions, UndoPrompt } from './fileOperations'

export interface Folder {
  items: vault.Node[]
  next: string
  skipped: number
  expanded: boolean
  loading: boolean
  loaded: boolean
  error: string
}

function openNoteBuffers(): vault.OpenNoteBuffer[] {
  const store = useWorkspace()
  const seen = new Set<string>()
  const result: vault.OpenNoteBuffer[] = []
  for (const tab of store.tabs) {
    if (seen.has(keyOf(tab)) || !tab.dirty || tab.base.readOnly || tab.missing || !isMarkdown(tab.path)) continue
    seen.add(keyOf(tab))
    result.push({
      tabId: tab.key, fileId: tab.fileId, baseRevision: tab.base.revision, editSeq: tab.editSeq, text: store.text(tab),
    } as unknown as vault.OpenNoteBuffer)
  }
  return result
}

export const useWorkspace = defineStore('workspace', () => {
  const git = useGit()
  const assistant = useAssistant()
  const bookmarks = useBookmarks()
  const active = ref<app.SessionInfo>()
  const recent = ref<session.Recent[]>([])
  const tabs = ref<Tab[]>([])
  const folders = reactive<Record<string, Folder>>({})
  const journal = ref<vault.JournalEntry[]>([])
  const selectedFolder = ref('')
  const sidebarWidth = ref(280)
  const assistantWidth = ref(360)
  const error = ref('')
  const notice = ref('')
  const switching = ref(false)
  const notesSettings = ref<app.NotesSettingsView>()
  const notesSettingsError = ref('')
  const attachmentSettings = ref<AttachmentSettingsView>()
  const attachmentSettingsError = ref('')
  const recovery = ref<vault.RecoverySnapshot>()
  const namedWorkspaces = ref<vault.NamedWorkspace[]>([])
  const workspacesLoading = ref(false)
  const cellLocks = new Map<string, number>()
  let reading: Promise<void> | undefined
  let opening = 0
  let layoutTimer: ReturnType<typeof setTimeout> | undefined
  let layoutQueue: Promise<void> = Promise.resolve()
  let lastLayoutSnapshot = ''
  let restoringLayout = false
  let applyingHistory = false
  const docs = createDocuments({
    active, tabs, notice, scheduleLayout,
    scheduleDraft: tab => scheduleDraft(tab),
    scheduleAutoSave: tab => scheduleAutoSave(tab),
    syncEditorWindows: (document, except) => { void windows.syncEditorWindows(document, except) },
  })
  const {
    documents, viewStates, legacyStates, live, documentOf, documentViews, hasPendingCell, state, text,
    createDocument, findDocument, documentByFileId, updateEditor, replaceRange, replaceBuffer, applyDisk,
  } = docs
  const {
    areas, groups, focusedAreaId, activeKey, focusedArea, current, areaById, addView, areaGroups, createGroup,
    renameGroup, collapseGroup, dissolveGroup, moveTabToGroup, moveTabBy, focusArea, activateTab, openAreaWithView,
    closeArea, moveTab, resizeArea,
  } = createLayout(tabs, error, documentOf, recordHistory)
  const windows = createEditorWindows(docs, {
    active, tabs, notice, error, sessionRef, save: (...args) => save(...args),
  })
  const {
    editorWindows, resetWindows, settleInput, settleDocumentInput, openEditorWindow, restoreEditorWindows,
    closeEditorWindows, receiveEditorWindowEvent,
  } = windows
  const {
    autoSave, historyWarning, stopTimer, stopAutoTimer, resetTimers, scheduleDraft, scheduleAutoSave, resumeDrafts,
    setAutoSavePaused, applyAutoSaveSettings, save, discard, useDisk,
  } = createPersistence(docs, windows, {
    tabs, notice, switching, git, cellLocked, sessionRef, refreshTab,
  })
  const {
    clipboard, undoPrompt, reloadFolders, operationBlockers, previewDelete, renameNode, moveNode, deleteNode,
    copyToClipboard, previewMove, copyNode, duplicateNode, pasteInto, undoLast, undoEntry, acceptUndoPrompt,
    cancelUndoPrompt,
  } = createFileOperations({
    tabs, notice, error, active, selectedFolder, journal, folders, sessionRef, hasPendingCell,
    loadFolder, loadJournal, refreshTab, refreshMissingUnder, reloadBookmarks, openNoteBuffers,
  })
  const layoutSnapshot = computed(() => JSON.stringify(layoutPayload()))

  function sessionRef() {
    return { sessionId: active.value?.sessionId ?? '' }
  }

  function ensureHistory(area: Area): { entries: HistoryEntry[]; index: number } {
    if (!area.history) area.history = []
    if (typeof area.historyIndex !== 'number') area.historyIndex = -1
    return { entries: area.history, get index() { return area.historyIndex ?? -1 }, set index(value) { area.historyIndex = value } }
  }

  function historySnapshot(tab: Tab, extra?: { line?: number; fragment?: string }): HistoryEntry {
    return {
      viewKey: tab.key, docKey: keyOf(tab), fileId: tab.fileId, path: tab.path, mode: tab.mode,
      cursor: nonNegative(tab.cursor), selectionAnchor: nonNegative(tab.selectionAnchor),
      previewScroll: nonNegative(tab.previewScroll), editorScroll: nonNegative(tab.editorScroll),
      fragment: extra?.fragment, line: extra?.line,
    }
  }

  function sameHistoryEntry(left: HistoryEntry, right: HistoryEntry): boolean {
    return left.viewKey === right.viewKey && left.fileId === right.fileId && left.path === right.path &&
      left.mode === right.mode && left.cursor === right.cursor && left.selectionAnchor === right.selectionAnchor &&
      left.previewScroll === right.previewScroll && left.editorScroll === right.editorScroll &&
      (left.fragment ?? '') === (right.fragment ?? '') && (left.line ?? 0) === (right.line ?? 0)
  }

  function recordHistory(tab: Tab | undefined = undefined, extra?: { line?: number; fragment?: string }) {
    if (restoringLayout || applyingHistory) return
    const view = tab ?? (current.value ?? tabs.value.find(item => item.key === focusedArea.value?.activeKey))
    if (!view || !live(view)) return
    const area = view.areaId ? areaById(view.areaId) : undefined
    if (!area) return
    const history = ensureHistory(area)
    const entry = historySnapshot(view, extra)
    const last = history.index >= 0 ? history.entries[history.index] : undefined
    if (last && sameHistoryEntry(last, entry)) return
    const lastHasExtra = !!(last?.fragment || (last?.line && last.line > 0))
    const entryHasExtra = !!(entry.fragment || (entry.line && entry.line > 0))
    if (last && !lastHasExtra && entryHasExtra && last.viewKey === entry.viewKey &&
      last.fileId === entry.fileId && last.path === entry.path && history.index === history.entries.length - 1) {
      history.entries[history.index] = entry
      return
    }
    if (history.index >= 0 && history.index < history.entries.length - 1) {
      history.entries.splice(history.index + 1)
    }
    history.entries.push(entry)
    if (history.entries.length > 200) history.entries.shift()
    history.index = history.entries.length - 1
  }

  function recordNavigation(extra?: { line?: number; fragment?: string }, tab?: Tab, areaId?: string) {
    if (restoringLayout || applyingHistory) return
    let view = tab
    if (!view && areaId) {
      const area = areaById(areaId)
      view = area ? tabs.value.find(item => item.key === area.activeKey && item.areaId === area.id) ??
        tabs.value.find(item => item.areaId === area.id) : undefined
    }
    recordHistory(view ?? current.value, extra)
  }

  function canGoBack(areaId: string): boolean {
    const area = areaById(areaId)
    const history = area ? ensureHistory(area) : undefined
    return !!history && history.index > 0
  }

  function canGoForward(areaId: string): boolean {
    const area = areaById(areaId)
    const history = area ? ensureHistory(area) : undefined
    return !!history && history.index >= 0 && history.index < history.entries.length - 1
  }

  async function navigateHistory(
    areaId: string, direction: -1 | 1, options: { skipMissing?: boolean } = {},
  ): Promise<{ ok: boolean; entry?: HistoryEntry; tab?: Tab; message?: string }> {
    const area = areaById(areaId)
    if (!area) return { ok: false, message: 'Область недоступна.' }
    const history = ensureHistory(area)
    let index = history.index
    for (;;) {
      const next = index + direction
      if (next < 0 || next >= history.entries.length) {
        return { ok: false, message: direction < 0 ? 'История назад пуста.' : 'История вперёд пуста.' }
      }
      const entry = history.entries[next]!
      index = next
      if (options.skipMissing) history.index = index
      let document = documentByFileId(entry.fileId)
      if (!document || document.missing) {
        const ref = sessionRef()
        try {
          const disk = await call(() => bindings.ReadFile({ ...ref, fileId: entry.fileId }))
          if (ref.sessionId !== active.value?.sessionId) return { ok: false, message: 'Сессия изменилась.' }
          document = findDocument(disk) ?? createDocument(disk)
        } catch (reason) {
          if (options.skipMissing) continue
          return {
            ok: false, entry,
            message: `Документ из истории недоступен: ${entry.path}.${reason instanceof BridgeError ? ' ' + reason.message : ''}`,
          }
        }
      }
      applyingHistory = true
      try {
        let tab = tabs.value.find(item => item.areaId === area.id && keyOf(item) === document!.key)
        if (!tab) tab = addView(document, { mode: entry.mode, activate: false, areaId: area.id })
        area.activeKey = tab.key
        tab.mode = document.base.readOnly ? 'read'
          : entry.mode === 'live' && !isMarkdown(tab.path) ? 'edit' : entry.mode
        const length = document.state.doc.length
        tab.cursor = clampPosition(entry.cursor, length)
        tab.selectionAnchor = clampPosition(entry.selectionAnchor, length)
        tab.previewScroll = nonNegative(entry.previewScroll)
        tab.editorScroll = nonNegative(entry.editorScroll)
        viewStates.delete(tab.key)
        if (documentViews(document.key).length === 1) {
          document.state = document.state.update({
            selection: { anchor: tab.selectionAnchor, head: tab.cursor },
          }).state
        }
        focusedAreaId.value = area.id
        activeKey.value = tab.key
        history.index = next
        return { ok: true, entry, tab }
      } finally {
        applyingHistory = false
      }
    }
  }

  function stopLayoutTimer() {
    if (layoutTimer !== undefined) clearTimeout(layoutTimer)
    layoutTimer = undefined
  }

  function clear() {
    opening++
    stopLayoutTimer()
    lastLayoutSnapshot = ''
    resetWindows()
    resetTimers()
    documents.clear()
    viewStates.clear()
    legacyStates.clear()
    tabs.value = []
    for (const id of Object.keys(groups)) delete groups[id]
    areas.splice(0, areas.length, { id: 'main', viewKeys: [], activeKey: '', size: 1 })
    focusedAreaId.value = 'main'
    activeKey.value = ''
    for (const id of Object.keys(folders)) delete folders[id]
    recovery.value = undefined
    journal.value = []
    clipboard.value = undefined
    undoPrompt.value = undefined
    selectedFolder.value = ''
    active.value = undefined
    notice.value = ''
    historyWarning.value = undefined
    autoSave.value = { enabled: false, delaySeconds: 5 }
    notesSettings.value = undefined
    notesSettingsError.value = ''
    attachmentSettings.value = undefined
    attachmentSettingsError.value = ''
    bookmarks.reset()
  }

  function reloadBookmarks() {
    const id = active.value?.sessionId
    if (id && bookmarks.sessionId === id) void bookmarks.load()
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
      await restoreLayout(response.session.layout)
      if (!tabs.value.length && response.session.initialFileId) await openFile(response.session.initialFileId)
      const windowFailures = await restoreEditorWindows(response.session.layout.windows ?? [])
      const messages: string[] = []
      if (response.session.layout.missing.length) {
        messages.push('Недоступные вкладки: ' + response.session.layout.missing.join(', '))
      }
      messages.push(...windowFailures)
      if (messages.length) notice.value = messages.join(' ')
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

  function applySavedSelection(tab: Tab) {
    const document = documentOf(tab)
    if (!document) return
    const length = document.state.doc.length
    if (documentViews(document.key).length === 1) {
      const head = clampPosition(tab.cursor, length)
      const anchor = clampPosition(tab.selectionAnchor, length)
      document.state = document.state.update({ selection: { anchor, head } }).state
    }
    viewStates.delete(tab.key)
  }

  async function restoreLayout(layout: vault.Layout) {
    const session = active.value
    if (!session) return
    restoringLayout = true
    try {
    resetTimers()
    documents.clear()
    viewStates.clear()
    legacyStates.clear()
    tabs.value = []
    for (const id of Object.keys(groups)) delete groups[id]
    areas.splice(0, areas.length)
    focusedAreaId.value = ''
    activeKey.value = ''
    const viewConfigs: vault.LayoutView[] = []
    if (layout.views?.length) {
      for (const view of layout.views) viewConfigs.push(view)
    } else {
      for (const [index, tab] of (layout.tabs ?? []).entries()) {
        viewConfigs.push({
          id: 'view-' + (index + 1), fileId: tab.fileId, mode: tab.mode,
          previewScroll: tab.previewScroll, editorScroll: tab.editorScroll,
          cursor: tab.cursor ?? 0, selectionAnchor: tab.selectionAnchor ?? tab.cursor ?? 0,
        } as unknown as vault.LayoutView)
      }
    }
    const loaded = new Map<string, vault.Document>()
    for (const config of viewConfigs) {
      if (!config.fileId || loaded.has(config.fileId)) continue
      try {
        const doc = await call(() => bindings.ReadFile({ ...sessionRef(), fileId: config.fileId }))
        if (session.sessionId !== active.value?.sessionId) return
        if (doc && doc.fileId) loaded.set(config.fileId, doc)
      } catch (reason) {
        if (session.sessionId !== active.value?.sessionId) return
        if (!(reason instanceof BridgeError && ['FILE_MISSING', 'OUTSIDE_VAULT'].includes(reason.code))) {
          error.value = explanation(reason)
        }
      }
    }
    const viewById = new Map(viewConfigs.map(view => [view.id, view]))
    let areaConfigs: vault.LayoutArea[] = layout.areas?.length ? [...layout.areas] : []
    if (!areaConfigs.length && viewConfigs.length) {
      areaConfigs = [{
        id: 'main', viewKeys: viewConfigs.map(view => view.id),
        activeKey: viewConfigs[0]?.id ?? '', size: 1,
      } as unknown as vault.LayoutArea]
    }
    const builtAreas: Area[] = []
    const builtTabs = new Map<string, Tab>()
    for (const areaConfig of areaConfigs) {
      const area: Area = {
        id: areaConfig.id || crypto.randomUUID(), viewKeys: [], activeKey: '',
        size: Number.isFinite(areaConfig.size) && areaConfig.size > 0 ? areaConfig.size : 1,
      }
      for (const configKey of areaConfig.viewKeys ?? []) {
        const config = viewById.get(configKey)
        if (!config) continue
        const doc = loaded.get(config.fileId)
        if (!doc) continue
        let document = findDocument(doc)
        if (!document) document = createDocument(doc)
        const key = configKey && !builtTabs.has(configKey) && !tabs.value.some(tab => tab.key === configKey)
          ? configKey : crypto.randomUUID()
        let mode: Tab['mode'] = config.mode === 'edit' || config.mode === 'split' || config.mode === 'live'
          ? config.mode : 'read'
        if (document.base.readOnly) mode = 'read'
        if (mode === 'live' && !isMarkdown(document.path)) mode = 'edit'
        const cursor = nonNegative(config.cursor)
        const anchor = nonNegative(config.selectionAnchor ?? config.cursor)
        const view = {
          key, docKey: document.key, areaId: area.id, mode,
          previewScroll: nonNegative(config.previewScroll),
          editorScroll: nonNegative(config.editorScroll),
          cursor, selectionAnchor: anchor, pendingCell: undefined,
          groupId: config.groupId || undefined,
        } as Tab
        const fields: (keyof Tab)[] = [
          'path', 'fileId', 'base', 'editSeq', 'dirty', 'saving', 'missing', 'uncertain', 'external',
          'disk', 'error', 'draftError',
        ]
        for (const field of fields) {
          Object.defineProperty(view, field, {
            enumerable: true,
            configurable: true,
            get: () => document[field as keyof Document],
            set: (value: unknown) => { (document as unknown as Record<string, unknown>)[field] = value },
          })
        }
        area.viewKeys.push(key)
        tabs.value.push(view)
        builtTabs.set(configKey, view)
      }
      if (!area.viewKeys.length) continue
      area.activeKey = areaConfig.activeKey && area.viewKeys.includes(areaConfig.activeKey)
        ? areaConfig.activeKey : area.viewKeys[0]!
      builtAreas.push(area)
    }
    if (!builtAreas.length) {
      builtAreas.push({ id: 'main', viewKeys: [], activeKey: '', size: 1 })
    }
    areas.splice(0, areas.length, ...builtAreas)
    const areaIds = new Set(areas.map(area => area.id))
    for (const config of layout.groups ?? []) {
      if (!config.id || groups[config.id] || !areaIds.has(config.areaId) || !config.name?.trim()) continue
      groups[config.id] = {
        id: config.id, areaId: config.areaId, name: config.name.trim().slice(0, 80), collapsed: !!config.collapsed,
      }
    }
    for (const tab of tabs.value) {
      if (!tab.groupId) continue
      const group = groups[tab.groupId]
      if (!group || group.areaId !== tab.areaId) tab.groupId = undefined
    }
    const focused = areas.find(area => area.id === layout.focusedAreaId) ??
      areas.find(area => area.viewKeys.length) ?? areas[0]!
    focusedAreaId.value = focused.id
    const selected = layout.activeViewId ? builtTabs.get(layout.activeViewId) : undefined
    const currentView = selected ??
      tabs.value.find(tab => tab.areaId === focused.id && tab.fileId === layout.activeId) ??
      tabs.value.find(tab => tab.key === focused.activeKey) ??
      tabs.value.find(tab => tab.fileId === layout.activeId) ??
      tabs.value[0]
    if (currentView) {
      const area = areas.find(item => item.id === currentView.areaId)
      if (area) area.activeKey = currentView.key
      activateTab(currentView)
    } else {
      activeKey.value = focused.activeKey ?? ''
    }
    // Keep single-representation documents aligned with the restored caret.
    const seen = new Set<string>()
    for (const tab of tabs.value) {
      if (seen.has(tab.docKey ?? tab.key)) continue
      seen.add(tab.docKey ?? tab.key)
      applySavedSelection(tab)
    }
    } finally {
      restoringLayout = false
    }
  }

  function layoutPayload() {
    const sessionId = active.value?.sessionId
    const sameAssistant = !!sessionId && assistant.sessionId === sessionId
    const flatViews = uniqueDocumentViews(tabs.value)
    return {
      tabs: flatViews.slice(0, 40).map(tab => ({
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
      areas: areas.map(area => ({
        id: area.id,
        viewKeys: area.viewKeys.filter(key => tabs.value.some(tab => tab.key === key)),
        activeKey: area.activeKey,
        size: area.size,
      })),
      views: tabs.value.map(tab => ({
        id: tab.key,
        fileId: tab.fileId,
        areaId: tab.areaId ?? areas[0]?.id ?? 'main',
        mode: tab.mode,
        previewScroll: nonNegative(tab.previewScroll),
        editorScroll: nonNegative(tab.editorScroll),
        cursor: nonNegative(tab.cursor),
        selectionAnchor: nonNegative(tab.selectionAnchor),
        groupId: tab.groupId ?? '',
      })),
      groups: Object.values(groups).map(group => ({
        id: group.id, areaId: group.areaId, name: group.name, collapsed: group.collapsed,
      })),
      windows: Object.values(editorWindows).map(binding => ({
        id: binding.windowId, fileId: binding.fileId,
        x: binding.x, y: binding.y, width: binding.width, height: binding.height,
        maximized: binding.maximized === true,
      })),
      focusedAreaId: focusedAreaId.value,
      activeViewId: activeKey.value,
    }
  }

  function uniqueDocumentCount(): number {
    return uniqueDocumentViews(tabs.value).length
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
    if (uniqueDocumentCount() > 40) {
      error.value = 'Открыто больше 40 уникальных вкладок. Закройте лишние вкладки, чтобы сохранить раскладку.'
      return
    }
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

  async function loadNamedWorkspaces() {
    const ref = sessionRef()
    if (!ref.sessionId) return
    workspacesLoading.value = true
    try {
      const list = await call(() => bindings.NamedWorkspaces(ref))
      if (ref.sessionId !== active.value?.sessionId) return
      namedWorkspaces.value = Array.isArray(list) ? list : []
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
    } finally {
      if (ref.sessionId === active.value?.sessionId) workspacesLoading.value = false
    }
  }

  async function prepareNamedWorkspace(name: string): Promise<vault.NamedWorkspace | undefined> {
    const ref = sessionRef()
    if (!ref.sessionId) return undefined
    error.value = ''
    try {
      const workspace = await call(() => bindings.OpenNamedWorkspace({
        ...ref, name,
      } as unknown as models.NamedWorkspaceOpenRequest))
      if (ref.sessionId !== active.value?.sessionId) return undefined
      return workspace
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
      return undefined
    }
  }

  async function applyPreparedNamedWorkspace(workspace: vault.NamedWorkspace) {
    await closeEditorWindows()
    await restoreLayout(workspace.layout)
    const failures = await restoreEditorWindows(workspace.layout.windows ?? [])
    const messages: string[] = []
    if (workspace.layout.missing?.length) {
      messages.push('Недоступные вкладки: ' + workspace.layout.missing.join(', '))
    }
    messages.push(...failures)
    if (messages.length) notice.value = messages.join(' ')
  }

  async function saveNamedWorkspace(name: string, expectedRevision = ''): Promise<vault.NamedWorkspace | undefined> {
    if (uniqueDocumentCount() > 40) {
      error.value = 'Открыто больше 40 уникальных вкладок. Закройте лишние вкладки перед сохранением пространства.'
      return undefined
    }
    const ref = sessionRef()
    if (!ref.sessionId) return undefined
    error.value = ''
    try {
      const layout = layoutPayload() as unknown as vault.Layout
      const saved = await call(() => bindings.SaveNamedWorkspace({
        ...ref, name, expectedRevision, layout,
      } as unknown as models.NamedWorkspaceSaveRequest))
      if (ref.sessionId !== active.value?.sessionId) return undefined
      await loadNamedWorkspaces()
      return saved
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
      return undefined
    }
  }

  async function renameNamedWorkspace(name: string, newName: string, expectedRevision: string): Promise<boolean> {
    const ref = sessionRef()
    if (!ref.sessionId) return false
    error.value = ''
    try {
      await call(() => bindings.RenameNamedWorkspace({
        ...ref, name, newName, expectedRevision,
      } as unknown as models.NamedWorkspaceRenameRequest))
      if (ref.sessionId !== active.value?.sessionId) return false
      await loadNamedWorkspaces()
      return true
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
      return false
    }
  }

  async function deleteNamedWorkspace(name: string, expectedRevision: string): Promise<boolean> {
    const ref = sessionRef()
    if (!ref.sessionId) return false
    error.value = ''
    try {
      await call(() => bindings.DeleteNamedWorkspace({
        ...ref, name, expectedRevision,
      } as unknown as models.NamedWorkspaceDeleteRequest))
      if (ref.sessionId !== active.value?.sessionId) return false
      await loadNamedWorkspaces()
      return true
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
      return false
    }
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

  function selectDocument(doc: vault.Document, newView = false, areaId?: string, activate = true): Tab {
    const targetAreaId = areaId ?? focusedAreaId.value
    let document = findDocument(doc)
    if (!document) {
      document = createDocument(doc)
      const created = addView(document, { areaId: targetAreaId, activate: activate && targetAreaId === focusedAreaId.value })
      recordHistory(created)
      return created
    }
    if (!newView) {
      const existing = tabs.value.find(tab => keyOf(tab) === document!.key && tab.areaId === targetAreaId)
      if (existing) {
        const area = areaById(targetAreaId)
        if (area) area.activeKey = existing.key
        if (activate) activateTab(existing)
        else recordHistory(existing)
        return existing
      }
    }
    const created = addView(document, { areaId: targetAreaId, activate: activate && targetAreaId === focusedAreaId.value })
    recordHistory(created)
    return created
  }

  function openView(tab: Tab, options: { mode?: Tab['mode']; activate?: boolean } = {}): Tab | undefined {
    const document = documentOf(tab)
    if (!document || !live(tab)) return undefined
    return addView(document, options)
  }

  async function openFile(fileId: string, beforeSelect = () => true, newView = false): Promise<Tab | undefined> {
    const ref = sessionRef()
    const request = ++opening
    error.value = ''
    try {
      const doc = await call(() => bindings.ReadFile({ ...ref, fileId }))
      if (ref.sessionId !== active.value?.sessionId || request !== opening || !beforeSelect()) return
      return selectDocument(doc, newView)
    } catch (reason) {
      if (request === opening) error.value = explanation(reason)
    }
  }

  async function openFileInArea(fileId: string, areaId: string, beforeSelect = () => true): Promise<Tab | undefined> {
    const ref = sessionRef()
    const request = ++opening
    error.value = ''
    try {
      const doc = await call(() => bindings.ReadFile({ ...ref, fileId }))
      if (ref.sessionId !== active.value?.sessionId || request !== opening || !beforeSelect()) return
      return selectDocument(doc, false, areaId, areaId === focusedAreaId.value)
    } catch (reason) {
      if (request === opening) error.value = explanation(reason)
    }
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
    const document = tab && documentOf(tab)
    const currentState = tab && state(tab)
    if (!tab || !document || !live(tab) || !currentState || currentState.readOnly || hasPendingCell(document.key) || tab.base.readOnly) return false
    const length = currentState.doc.length
    const start = Math.max(0, Math.min(length, Math.trunc(from)))
    const end = Math.max(start, Math.min(length, Math.trunc(to)))
    if (currentState.sliceDoc(start, end) !== oldText) return false
    if (oldText === insert) return true
    const transaction = currentState.update({
      changes: { from: start, to: end, insert },
      annotations: isolateHistory.of('full'),
    })
    updateEditor(tab, transaction.state, true, [transaction.changes])
    return true
  }

  function insertQueryBlock(tabKey: string, blockText: string): boolean {
    const tab = tabs.value.find(item => item.key === tabKey)
    const document = tab && documentOf(tab)
    const currentState = tab && state(tab)
    if (!tab || !document || !live(tab) || !currentState || currentState.readOnly || hasPendingCell(document.key) || tab.base.readOnly) return false
    const length = currentState.doc.length
    let from = Math.max(0, Math.min(length, Math.trunc(currentState.selection.main.from)))
    let to = Math.max(from, Math.min(length, Math.trunc(currentState.selection.main.to)))
    const before = currentState.sliceDoc(0, from)
    const after = currentState.sliceDoc(to)
    const prefix = before.length === 0 ? '' : before.endsWith('\n\n') ? '' : before.endsWith('\n') ? '\n' : '\n\n'
    const suffix = after.length === 0 ? '' : after.startsWith('\n') ? '' : '\n'
    const insert = prefix + blockText + suffix
    from = to = currentState.selection.main.from
    const transaction = currentState.update({
      changes: { from, to, insert },
      selection: { anchor: from + insert.length - suffix.length },
      annotations: isolateHistory.of('full'),
    })
    updateEditor(tab, transaction.state, true, [transaction.changes])
    return true
  }

  async function refreshAfterRefactor(paths: string[]) {
    const files = [...new Set(paths.filter(Boolean))]
    if (!files.length) return
    await reloadFolders(files)
    await loadJournal()
    const targets = new Set(files.map(item => item.toLowerCase()))
    for (const tab of tabs.value.slice()) {
      if (!targets.has(tab.path.toLowerCase())) continue
      const document = documentOf(tab)
      if (tab.saving || document?.saving || document?.dirty || hasPendingCell(keyOf(tab))) continue
      await refreshTab(tab)
    }
  }

  async function refreshAfterCellSave(fileId: string, path: string, revision?: string) {
    const targetPath = path.toLowerCase()
    const seen = new Set<string>()
    for (const tab of tabs.value.slice()) {
      if (seen.has(keyOf(tab))) continue
      seen.add(keyOf(tab))
      if (tab.fileId !== fileId && tab.path.toLowerCase() !== targetPath) continue
      if (tab.saving) continue
      try {
        const disk = await call(() => bindings.RefreshFile({ ...sessionRef(), fileId: tab.fileId }))
        if (!live(tab)) continue
        if (revision && disk.revision !== revision) {
          // Another write happened after the cell save; keep the latest disk
          // snapshot for the conflict view instead of overwriting it blindly.
          if (tab.dirty || hasPendingCell(keyOf(tab))) tab.disk = disk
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
    const seen = new Set<string>()
    for (const tab of tabs.value.slice()) {
      if (seen.has(keyOf(tab))) continue
      seen.add(keyOf(tab))
      const key = tab.path.toLowerCase()
      if ((key === prefix || key.startsWith(prefix + '/')) && tab.missing && !tab.dirty && !hasPendingCell(keyOf(tab))) {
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
    const seen = new Set<string>()
    for (const tab of tabs.value.slice()) {
      if (seen.has(keyOf(tab))) continue
      seen.add(keyOf(tab))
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
    if (hasPendingCell(keyOf(tab))) return 'В целевой вкладке есть неподтверждённая правка ячейки. Подтвердите или отмените её и повторите.'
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
    stopAutoTimer(keyOf(tab))
    const expected = target.exists ? target.revision ?? '' : ''
    const clean = !tab.dirty && !tab.saving && !hasPendingCell(keyOf(tab)) && !tab.uncertain && !tab.disk && !tab.missing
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
      stopTimer(keyOf(tab))
      replaceBuffer(tab, nextText)
      return
    }
    if (target.exists || tab.missing) await refreshTab(tab)
  }

  function closeTab(tab: Tab) {
    const index = tabs.value.findIndex(item => item.key === tab.key)
    if (index < 0) return
    const docKey = keyOf(tab)
    const area = tab.areaId ? areaById(tab.areaId) : undefined
    viewStates.delete(tab.key)
    legacyStates.delete(tab.key)
    tabs.value.splice(index, 1)
    if (area) {
      const position = area.viewKeys.indexOf(tab.key)
      if (position >= 0) area.viewKeys.splice(position, 1)
      if (area.activeKey === tab.key) area.activeKey = area.viewKeys[Math.max(0, position - 1)] ?? area.viewKeys[0] ?? ''
      if (!area.viewKeys.length && areas.length > 1) {
        const areaIndex = areas.findIndex(item => item.id === area.id)
        if (areaIndex >= 0) areas.splice(areaIndex, 1)
        if (focusedAreaId.value === area.id) focusArea(areas[Math.max(0, areaIndex - 1)]?.id ?? areas[0]!.id)
      }
    }
    const remaining = documentViews(docKey)
    if (!remaining.length) {
      stopTimer(docKey)
      stopAutoTimer(docKey)
      documents.delete(docKey)
      void closeEditorWindows(docKey)
    }
    if (activeKey.value === tab.key) {
      activeKey.value = area?.activeKey || tabs.value[Math.max(0, index - 1)]?.key || ''
      if (area && areaById(area.id)) focusedAreaId.value = area.id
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
    if (existing && (existing.dirty || hasPendingCell(keyOf(existing)) || existing.saving)) {
      error.value = 'Сначала сохраните или закройте текущие правки этой заметки.'
      return false
    }
    try {
      const restored = await call(() => bindings.RestoreDraft({ ...ref, draftId: entry.draft.id, checksum: entry.draft.checksum }))
      if (ref.sessionId !== active.value?.sessionId || !restored.disk) return false
      const tab = selectDocument(restored.disk)
      if (tab.dirty || hasPendingCell(keyOf(tab)) || tab.saving) return false
      // The backend has re-read the document. Prefer any newer observation
      // made by the polling loop while the restore request was in flight.
      const disk = existing && existing.base.revision !== observedRevision &&
        existing.base.revision !== restored.disk.revision ? existing.base : restored.disk
      tab.base = disk
      tab.fileId = disk.fileId
      tab.disk = undefined
      tab.external = false
      if (tab.mode !== 'live') tab.mode = 'edit'
      tab.dirty = true
      if (disk.revision !== restored.draft.baseRevision) {
        tab.base = { ...disk, revision: restored.draft.baseRevision, text: '' }
        tab.disk = disk
      }
      replaceBuffer(tab, restored.draft.text, restored.draft.editSeq)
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

  watch(layoutSnapshot, next => {
    if (!active.value || switching.value || next === lastLayoutSnapshot) return
    scheduleLayout()
  })

  watch(() => assistant.persistedQuestion, (next, previous) => {
    if (!active.value || switching.value || assistant.sessionId !== active.value.sessionId) return
    if (previous && next === '') void saveLayout()
  })

  return {
    active, recent, tabs, areas, groups, focusedAreaId, focusedArea, activeKey, current, folders, selectedFolder, sidebarWidth, assistantWidth, error, notice, historyWarning, switching, recovery,
    namedWorkspaces, workspacesLoading, areaGroups, createGroup, renameGroup, collapseGroup, dissolveGroup, moveTabToGroup, moveTabBy,
    recordNavigation, recordHistory, canGoBack, canGoForward, navigateHistory,
    loadNamedWorkspaces, prepareNamedWorkspace, applyPreparedNamedWorkspace, saveNamedWorkspace, renameNamedWorkspace, deleteNamedWorkspace, restoreLayout,
    autoSave, notesSettings, notesSettingsError, attachmentSettings, attachmentSettingsError, journal, clipboard, undoPrompt, buffers: openNoteBuffers,
    sessionRef, clear, loadRecent, loadAutoSaveSettings, applyAutoSaveSettings, loadNotesSettings, applyNotesSettings,
    loadAttachmentSettings, applyAttachmentSettings, setWorkspace, loadFolder, reloadFolders, openFile, openFileInArea, openView, documentOf, documentViews,
    hasPendingCell, state, text, updateEditor, replaceRange, focusArea, activateTab, openAreaWithView, closeArea, moveTab, resizeArea,
    applyQueryBlock, insertQueryBlock, lockCell, unlockCell, cellLocked, refreshAfterCellSave, refreshAfterRefactor,
    save, checkDisk, reconcileAfterGit, discard, setAutoSavePaused, closeTab, useDisk, loadRecovery, loadJournal, restoreDraft, copy, saveLayout, rememberScroll,
    settleInput, settleDocumentInput,
    tabStatus: (tab: Tab) => tabSaveStatus(tab, hasPendingCell(keyOf(tab))),
    statusLabel: (tab: Tab) => tabStatusLabel(tabSaveStatus(tab, hasPendingCell(keyOf(tab)))),
    operationBlockers, previewDelete, renameNode, moveNode, deleteNode, copyToClipboard, previewMove, copyNode, duplicateNode, pasteInto,
    captureBlocker, captureApplied,
    undoLast, undoEntry, acceptUndoPrompt, cancelUndoPrompt,
    editorWindows, openEditorWindow, restoreEditorWindows, closeEditorWindows, receiveEditorWindowEvent,
  }
})
