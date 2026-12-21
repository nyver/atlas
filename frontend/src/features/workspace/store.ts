import { computed, reactive, ref, shallowReactive, watch } from 'vue'
import { defineStore } from 'pinia'
import type { EditorState, Transaction } from '@codemirror/state'
import { isolateHistory, redo, undo } from '@codemirror/commands'
import { bindings, BridgeError, call, explanation, type app, type EditorWindowEvent, type editorwindow, type session, type vault } from '../../bridge'
import { makeEditorState } from '../editor/editorState'
import type { PendingTableCell } from '../editor/markdownTable'
import { isMarkdown } from '../preview/formats'
import { app as models } from '../../../wailsjs/go/models'
import { ScreenGetAll } from '../../../wailsjs/runtime/runtime'
import {
  defaultWindowGeometry, normalizeWindowGeometry, sanitizeWindowGeometry,
  type ScreenArea, type WindowGeometry,
} from './windowGeometry'
import { useGit } from '../git/store'
import { useAssistant } from '../assistant/store'
import { useBookmarks } from '../navigation/bookmarks'
import { notesSettings as fetchNotesSettings } from '../notes/api'
import { attachmentSettings as fetchAttachmentSettings, type AttachmentSettingsView } from '../attachments/api'

export interface RangeMapping {
  mapPos(position: number, assoc?: number): number
}

export interface Document {
  key: string
  path: string
  fileId: string
  base: vault.Document
  state: EditorState
  editSeq: number
  dirty: boolean
  saving: boolean
  missing: boolean
  uncertain: boolean
  external: boolean
  disk?: vault.Document
  error?: string
  draftError?: string
}

export interface HistoryEntry {
  viewKey: string
  docKey: string
  fileId: string
  path: string
  mode: Tab['mode']
  cursor: number
  selectionAnchor: number
  previewScroll: number
  editorScroll: number
  fragment?: string
  line?: number
}

export interface Area {
  id: string
  viewKeys: string[]
  activeKey: string
  size: number
  history?: HistoryEntry[]
  historyIndex?: number
}

export interface TabGroup {
  id: string
  areaId: string
  name: string
  collapsed: boolean
}

export interface EditorWindowBinding extends WindowGeometry {
  windowId: string
  documentId: string
  fileId: string
  path: string
  editSeq: number
}

export interface Tab {
  key: string
  docKey?: string
  areaId?: string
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
  groupId?: string
}

export type TabStatus = 'saved' | 'modified' | 'external'

function keyOf(tab: Tab): string {
  return tab.docKey ?? 'legacy-view:' + tab.key
}

// uniqueDocumentViews returns one representative view per open document so a
// confirmation is asked once even when several panes or a child window show
// the same buffer.
export function uniqueDocumentViews(list: readonly Tab[]): Tab[] {
  const seen = new Set<string>()
  const result: Tab[] = []
  for (const tab of list) {
    const key = keyOf(tab)
    if (seen.has(key)) continue
    seen.add(key)
    result.push(tab)
  }
  return result
}

export interface InputSettlement {
  ok: boolean
  reason?: 'conflict' | 'unavailable'
  windowId?: string
  path?: string
}

function canWriteDocument(document: Document, pending: boolean) {
  return document.dirty && !document.saving && !document.disk && !document.missing && !document.uncertain && !document.base.readOnly && !pending
}

export function tabSaveStatus(tab: Tab, pending = !!tab.pendingCell): TabStatus {
  if (tab.disk || tab.missing || tab.external) return 'external'
  if (tab.dirty || tab.saving || pending || tab.uncertain) return 'modified'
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

function mapPosition(oldText: string, newText: string, position: number): number {
  const limit = Math.min(oldText.length, newText.length)
  let prefix = 0
  while (prefix < limit && oldText.charCodeAt(prefix) === newText.charCodeAt(prefix)) prefix++
  const maxSuffix = limit - prefix
  let suffix = 0
  while (suffix < maxSuffix &&
    oldText.charCodeAt(oldText.length - 1 - suffix) === newText.charCodeAt(newText.length - 1 - suffix)) suffix++
  const oldEnd = oldText.length - suffix
  const newEnd = newText.length - suffix
  if (position <= prefix) return position
  if (position >= oldEnd) return Math.max(prefix, position + (newEnd - oldEnd))
  return prefix + Math.min(position - prefix, Math.max(0, newEnd - prefix))
}

export const useWorkspace = defineStore('workspace', () => {
  const git = useGit()
  const assistant = useAssistant()
  const bookmarks = useBookmarks()
  const active = ref<app.SessionInfo>()
  const recent = ref<session.Recent[]>([])
  const editorWindows = reactive<Record<string, EditorWindowBinding>>({})
  const tabs = ref<Tab[]>([])
  const areas = reactive<Area[]>([{ id: 'main', viewKeys: [], activeKey: '', size: 1 }])
  const groups = reactive<Record<string, TabGroup>>({})
  const focusedAreaId = ref('main')
  const activeKey = ref('')
  const focusedArea = computed(() => areas.find(area => area.id === focusedAreaId.value) ?? areas[0])
  const current = computed(() => tabs.value.find(tab => tab.key === activeKey.value) ??
    tabs.value.find(tab => tab.key === focusedArea.value?.activeKey))
  const folders = reactive<Record<string, Folder>>({})
  const journal = ref<vault.JournalEntry[]>([])
  const clipboard = ref<vault.Node>()
  const undoPrompt = ref<UndoPrompt>()
  const selectedFolder = ref('')
  const sidebarWidth = ref(280)
  const assistantWidth = ref(360)
  const error = ref('')
  const notice = ref('')
  const historyWarning = ref<{ fileId: string; path: string; message: string }>()
  const switching = ref(false)
  let autoSavePaused = false
  const autoSave = ref<vault.AutoSaveSettings>({ enabled: false, delaySeconds: 5 })
  const notesSettings = ref<app.NotesSettingsView>()
  const notesSettingsError = ref('')
  const attachmentSettings = ref<AttachmentSettingsView>()
  const attachmentSettingsError = ref('')
  const recovery = ref<vault.RecoverySnapshot>()
  const namedWorkspaces = ref<vault.NamedWorkspace[]>([])
  const workspacesLoading = ref(false)
  const documents = new Map<string, Document>()
  const viewStates = new Map<string, { source: EditorState; anchor: number; head: number; state: EditorState }>()
  const cellLocks = new Map<string, number>()
  const timers = new Map<string, ReturnType<typeof setTimeout>>()
  const autoTimers = new Map<string, ReturnType<typeof setTimeout>>()
  let reading: Promise<void> | undefined
  let opening = 0
  let editSequence = 0
  let layoutTimer: ReturnType<typeof setTimeout> | undefined
  let layoutQueue: Promise<void> = Promise.resolve()
  let lastLayoutSnapshot = ''
  let restoringLayout = false
  let applyingHistory = false
  const inputWaiters = new Map<string, {
    windowId: string
    resolve: (state: editorwindow.InputState | undefined) => void
    timer: ReturnType<typeof setTimeout>
  }>()
  const inputSettleTimeout = 5000
  const layoutSnapshot = computed(() => JSON.stringify(layoutPayload()))

  function sessionRef() {
    return { sessionId: active.value?.sessionId ?? '' }
  }

  function live(tab: Tab) {
    return tabs.value.some(item => item.key === tab.key)
  }

  function documentOf(tab: Tab): Document | undefined {
    return keyOf(tab) ? documents.get(keyOf(tab)) : undefined
  }

  function documentViews(docKey: string): Tab[] {
    return tabs.value.filter(item => keyOf(item) === docKey)
  }

  function hasPendingCell(docKey: string): boolean {
    return tabs.value.some(item => keyOf(item) === docKey && !!item.pendingCell)
  }

  function canonicalState(tab: Tab) {
    return documentOf(tab)?.state
  }

  function state(tab: Tab): EditorState | undefined {
    const document = documentOf(tab)
    if (!document) return legacyState(tab)
    const length = document.state.doc.length
    const head = clampPosition(tab.cursor, length)
    const anchor = clampPosition(tab.selectionAnchor, length)
    if (document.state.selection.main.head === head && document.state.selection.main.anchor === anchor) return document.state
    const cached = viewStates.get(tab.key)
    if (cached && cached.source === document.state && cached.head === head && cached.anchor === anchor) return cached.state
    const derived = document.state.update({ selection: { anchor, head } }).state
    viewStates.set(tab.key, { source: document.state, anchor, head, state: derived })
    return derived
  }

  const legacyStates = new Map<string, EditorState>()
  function legacyState(tab: Tab) {
    let existing = legacyStates.get(tab.key)
    if (!existing) {
      existing = makeEditorState(tab.base.text, tab.base.readOnly, [], tab.cursor, tab.selectionAnchor)
      legacyStates.set(tab.key, existing)
    }
    return existing
  }

  function text(tab: Tab) {
    return canonicalState(tab)?.doc.toString() ?? tab.base.text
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

  function createDocument(doc: vault.Document): Document {
    const document: Document = shallowReactive({
      key: 'document:' + (active.value?.sessionId ?? '') + ':' + doc.fileId,
      path: doc.path,
      fileId: doc.fileId,
      base: doc,
      state: makeEditorState(doc.text, doc.readOnly),
      editSeq: 0,
      dirty: false,
      saving: false,
      missing: false,
      uncertain: false,
      external: false,
      disk: undefined,
      error: undefined,
      draftError: undefined,
    }) as Document
    documents.set(document.key, document)
    return document
  }

  function areaById(id: string): Area | undefined {
    return areas.find(area => area.id === id)
  }

  function ensureArea(id?: string): Area {
    const found = id ? areaById(id) : focusedArea.value
    if (found) return found
    const created: Area = { id: id || crypto.randomUUID(), viewKeys: [], activeKey: '', size: 1 }
    areas.push(created)
    return created
  }

  function addView(document: Document, options: { mode?: Tab['mode']; activate?: boolean; areaId?: string } = {}): Tab {
    const key = crypto.randomUUID()
    const documentProxy = document
    const area = ensureArea(options.areaId)
    const view = {
      key,
      docKey: documentProxy.key,
      areaId: area.id,
      mode: options.mode ?? 'read',
      previewScroll: 0,
      editorScroll: 0,
      cursor: documentProxy.state.selection.main.head,
      selectionAnchor: documentProxy.state.selection.main.anchor,
      pendingCell: undefined,
    } as Tab
    area.viewKeys.push(key)
    area.activeKey = key
    const fields: (keyof Tab)[] = [
      'path', 'fileId', 'base', 'editSeq', 'dirty', 'saving', 'missing', 'uncertain', 'external',
      'disk', 'error', 'draftError',
    ]
    for (const field of fields) {
      Object.defineProperty(view, field, {
        enumerable: true,
        configurable: true,
        get: () => documentProxy[field as keyof Document],
        set: (value: unknown) => { (documentProxy as unknown as Record<string, unknown>)[field] = value },
      })
    }
    tabs.value.push(view)
    if (options.activate !== false) {
      focusedAreaId.value = area.id
      activeKey.value = key
    }
    return tabs.value[tabs.value.length - 1]
  }

  function areaGroups(areaId: string): TabGroup[] {
    return Object.values(groups).filter(group => group.areaId === areaId)
  }

  function groupNameTaken(areaId: string, name: string, exceptId = ''): boolean {
    const key = name.trim().toLocaleLowerCase('ru-RU')
    return areaGroups(areaId).some(group => group.id !== exceptId &&
      group.name.toLocaleLowerCase('ru-RU') === key)
  }

  function createGroup(areaId: string, name: string): TabGroup | undefined {
    const area = areaById(areaId)
    const trimmed = name.trim()
    if (!area || !trimmed) {
      if (!trimmed) error.value = 'Укажите имя группы вкладок.'
      return undefined
    }
    if (trimmed.length > 80) {
      error.value = 'Имя группы вкладок слишком длинное.'
      return undefined
    }
    if (groupNameTaken(areaId, trimmed)) {
      error.value = 'Группа вкладок с таким именем уже существует.'
      return undefined
    }
    const group: TabGroup = { id: 'group-' + crypto.randomUUID(), areaId, name: trimmed, collapsed: false }
    groups[group.id] = group
    error.value = ''
    return group
  }

  function renameGroup(groupId: string, name: string): boolean {
    const group = groups[groupId]
    const trimmed = name.trim()
    if (!group) return false
    if (!trimmed || trimmed.length > 80) {
      error.value = 'Укажите имя группы вкладок.'
      return false
    }
    if (groupNameTaken(group.areaId, trimmed, groupId)) {
      error.value = 'Группа вкладок с таким именем уже существует.'
      return false
    }
    group.name = trimmed
    error.value = ''
    return true
  }

  function collapseGroup(groupId: string, collapsed: boolean) {
    const group = groups[groupId]
    if (!group) return
    group.collapsed = collapsed
    if (!collapsed) return
    const area = areaById(group.areaId)
    if (!area) return
    const active = tabs.value.find(view => view.key === area.activeKey)
    if (!active || active.groupId !== groupId) return
    const visible = area.viewKeys
      .map(key => tabs.value.find(view => view.key === key))
      .find(view => view && (!view.groupId || !groups[view.groupId]?.collapsed))
    if (visible) {
      area.activeKey = visible.key
      if (focusedAreaId.value === area.id) activeKey.value = visible.key
    }
  }

  function dissolveGroup(groupId: string) {
    const group = groups[groupId]
    if (!group) return
    for (const view of tabs.value) {
      if (view.groupId === groupId) view.groupId = undefined
    }
    delete groups[groupId]
  }

  function moveTabToGroup(viewKey: string, groupId?: string): boolean {
    const view = tabs.value.find(tab => tab.key === viewKey)
    if (!view) return false
    if (!groupId) {
      view.groupId = undefined
      return true
    }
    const group = groups[groupId]
    if (!group || group.areaId !== view.areaId) return false
    view.groupId = group.id
    return true
  }

  function moveTabBy(viewKey: string, delta: number): boolean {
    const view = tabs.value.find(tab => tab.key === viewKey)
    const area = view?.areaId ? areaById(view.areaId) : undefined
    if (!view || !area || !Number.isFinite(delta)) return false
    const from = area.viewKeys.indexOf(viewKey)
    if (from < 0) return false
    const to = Math.max(0, Math.min(area.viewKeys.length - 1, from + Math.trunc(delta)))
    if (to === from) return false
    area.viewKeys.splice(from, 1)
    area.viewKeys.splice(to, 0, viewKey)
    return true
  }

  function focusArea(areaId: string) {
    const area = areaById(areaId)
    if (!area) return
    focusedAreaId.value = area.id
    activeKey.value = area.activeKey && tabs.value.some(tab => tab.key === area.activeKey)
      ? area.activeKey
      : area.viewKeys.find(key => tabs.value.some(tab => tab.key === key)) ?? ''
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

  function activateTab(tab: Tab) {
    const area = tab.areaId ? areaById(tab.areaId) : undefined
    if (area) {
      area.activeKey = tab.key
      focusedAreaId.value = area.id
    }
    activeKey.value = tab.key
    recordHistory(tab)
  }

  function openAreaWithView(source?: Tab, options: { mode?: Tab['mode']; activate?: boolean } = {}): Area {
    const area: Area = { id: crypto.randomUUID(), viewKeys: [], activeKey: '', size: 1 }
    areas.push(area)
    for (const existing of areas) existing.size = 1
    if (source) {
      const document = documentOf(source)
      if (document) addView(document, { mode: options.mode ?? source.mode, activate: options.activate !== false, areaId: area.id })
    } else {
      focusArea(area.id)
    }
    if (options.activate !== false) focusedAreaId.value = area.id
    return area
  }

  function closeArea(areaId: string): boolean {
    if (areas.length <= 1) return false
    const index = areas.findIndex(area => area.id === areaId)
    if (index < 0) return false
    const closing = areas[index]!
    const target = areas[index > 0 ? index - 1 : index + 1]
    if (!target) return false
    for (const key of closing.viewKeys) {
      const view = tabs.value.find(tab => tab.key === key)
      if (!view) continue
      target.viewKeys.push(key)
      view.areaId = target.id
      if (view.groupId) {
        const group = groups[view.groupId]
        if (group && group.areaId === closing.id) {
          const existing = areaGroups(target.id).find(candidate => candidate.name === group.name)
          if (existing) view.groupId = existing.id
          else group.areaId = target.id
        }
      }
      if (!target.activeKey) target.activeKey = key
    }
    for (const group of areaGroups(closing.id)) delete groups[group.id]
    areas.splice(index, 1)
    if (focusedAreaId.value === areaId) focusArea(target.id)
    else if (activeKey.value && !tabs.value.some(tab => tab.key === activeKey.value)) focusArea(target.id)
    return true
  }

  function moveTab(viewKey: string, targetAreaId: string, index?: number): boolean {
    const view = tabs.value.find(tab => tab.key === viewKey)
    const target = areaById(targetAreaId)
    if (!view || !target) return false
    const source = view.areaId ? areaById(view.areaId) : undefined
    if (source) {
      const position = source.viewKeys.indexOf(viewKey)
      if (position >= 0) source.viewKeys.splice(position, 1)
      if (source.activeKey === viewKey) source.activeKey = source.viewKeys[Math.max(0, position - 1)] ?? ''
      if (source.id === target.id) {
        const insert = Math.max(0, Math.min(index ?? target.viewKeys.length, target.viewKeys.length))
        target.viewKeys.splice(insert, 0, viewKey)
        target.activeKey = viewKey
        activateTab(view)
        return true
      }
      if (!source.viewKeys.length && areas.length > 1) {
        const areaIndex = areas.findIndex(area => area.id === source.id)
        if (areaIndex >= 0) areas.splice(areaIndex, 1)
      }
    }
    const insert = Math.max(0, Math.min(index ?? target.viewKeys.length, target.viewKeys.length))
    target.viewKeys.splice(insert, 0, viewKey)
    view.areaId = target.id
    if (view.groupId) {
      const group = groups[view.groupId]
      if (group) {
        const existing = areaGroups(target.id).find(candidate => candidate.name === group.name)
        const remaining = source ? source.viewKeys.some(key => tabs.value.find(tab => tab.key === key)?.groupId === group.id) : false
        if (existing) view.groupId = existing.id
        else if (!remaining) group.areaId = target.id
        else view.groupId = undefined
      } else {
        view.groupId = undefined
      }
    }
    target.activeKey = viewKey
    activateTab(view)
    return true
  }

  function resizeArea(areaId: string, size: number) {
    const area = areaById(areaId)
    if (!area) return
    area.size = Math.max(0.25, Math.min(4, Number.isFinite(size) ? size : 1))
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

  function resolveInputWaiter(actionId: string, state: editorwindow.InputState | undefined) {
    const waiter = inputWaiters.get(actionId)
    if (!waiter) return
    inputWaiters.delete(actionId)
    clearTimeout(waiter.timer)
    waiter.resolve(state)
  }

  function clear() {
    opening++
    stopLayoutTimer()
    lastLayoutSnapshot = ''
    for (const actionId of [...inputWaiters.keys()]) resolveInputWaiter(actionId, undefined)
    for (const key of timers.keys()) stopTimer(key)
    stopAllAutoTimers()
    documents.clear()
    viewStates.clear()
    legacyStates.clear()
    tabs.value = []
    for (const id of Object.keys(groups)) delete groups[id]
    for (const id of Object.keys(editorWindows)) delete editorWindows[id]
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
    editSequence = 0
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

  function applyAutoSaveSettings(settings: { enabled: boolean; delaySeconds: number }) {
    autoSave.value = { enabled: settings.enabled, delaySeconds: settings.delaySeconds }
    if (!settings.enabled) {
      stopAllAutoTimers()
      return
    }
    for (const tab of tabs.value) {
      if (tab.dirty && !tab.saving && !autoTimers.has(keyOf(tab))) scheduleAutoSave(tab)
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

  function clampPosition(value: number, length: number): number {
    return Math.max(0, Math.min(length, Number.isFinite(value) ? Math.trunc(value) : 0))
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
    for (const key of timers.keys()) stopTimer(key)
    stopAllAutoTimers()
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

  function mapOtherSelections(source: Tab, document: Document, previous: EditorState, next: EditorState, changes?: readonly RangeMapping[]) {
    const oldText = previous.doc.toString()
    const newText = next.doc.toString()
    const map = (position: number, assoc: number) => {
      const length = newText.length
      let result = position
      if (changes?.length) {
        for (const change of changes) result = change.mapPos(result, assoc)
      } else {
        result = mapPosition(oldText, newText, position)
      }
      return clampPosition(result, length)
    }
    for (const view of documentViews(document.key)) {
      if (view.key === source.key) continue
      view.cursor = map(view.cursor, 1)
      view.selectionAnchor = map(view.selectionAnchor, -1)
      viewStates.delete(view.key)
    }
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

  function findDocument(doc: vault.Document): Document | undefined {
    for (const document of documents.values()) {
      if (document.fileId === doc.fileId || document.path === doc.path) return document
    }
    return undefined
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

  function scheduleDraft(tab: Tab) {
    stopTimer(keyOf(tab))
    timers.set(keyOf(tab), setTimeout(() => {
      timers.delete(keyOf(tab))
      void putDraft(tab)
    }, 2000))
  }

  function scheduleAutoSave(tab: Tab) {
    stopAutoTimer(keyOf(tab))
    if (autoSavePaused || switching.value || !autoSave.value.enabled) return
    const delay = Math.min(60, Math.max(2, autoSave.value.delaySeconds)) * 1000
    autoTimers.set(keyOf(tab), setTimeout(() => {
      autoTimers.delete(keyOf(tab))
      void runAutoSave(tab)
    }, delay))
  }

  async function runAutoSave(tab: Tab) {
    const document = documentOf(tab)
    if (!document || autoSavePaused || switching.value || !live(tab) || !autoSave.value.enabled ||
      !canWriteDocument(document, hasPendingCell(document.key))) return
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

  async function putDraft(tab: Tab) {
    const document = documentOf(tab)
    if (!document) {
      if (!live(tab) || !tab.dirty || tab.saving || tab.base.readOnly || cellLocked(tab.path)) return
      const ref = sessionRef()
      const editSeq = tab.editSeq
      try {
        await call(() => bindings.PutDraft({
          ...ref, fileId: tab.fileId, baseRevision: tab.base.revision, editSeq, text: legacyState(tab).doc.toString(),
        }))
        if (live(tab) && editSeq === tab.editSeq) tab.draftError = undefined
      } catch (reason) {
        if (live(tab) && editSeq === tab.editSeq) tab.draftError = 'Черновик не записан. ' + explanation(reason)
      }
      return
    }
    if (!live(tab) || !document.dirty || document.saving || document.base.readOnly ||
      cellLocked(document.path) || documentDraftLocked(document.key)) return
    const ref = sessionRef()
    const editSeq = document.editSeq
    try {
      await call(() => bindings.PutDraft({
        ...ref, fileId: document.fileId, baseRevision: document.base.revision, editSeq, text: document.state.doc.toString(),
      }))
      if (documents.get(document.key) === document && editSeq === document.editSeq) document.draftError = undefined
    } catch (reason) {
      if (documents.get(document.key) === document && editSeq === document.editSeq) {
        document.draftError = 'Черновик не записан. ' + explanation(reason)
      }
    }
  }

  function documentDraftLocked(docKey: string) {
    const document = documents.get(docKey)
    return !document || !document.dirty || document.saving || document.base.readOnly || cellLocked(document.path)
  }

  function updateEditor(tab: Tab, next: EditorState, changed: boolean, changes?: readonly RangeMapping[]) {
    const document = documentOf(tab)
    if (!document) {
      if (!live(tab)) return
      legacyStates.set(tab.key, next)
      const main = next.selection.main
      tab.cursor = main.head
      tab.selectionAnchor = main.anchor
      if (changed) {
        tab.external = false
        tab.editSeq = ++editSequence
        tab.dirty = true
        scheduleDraft(tab)
        scheduleAutoSave(tab)
      }
      return
    }
    if (!live(tab)) return
    const previousDocumentState = document.state
    const previousView = state(tab)?.selection.main
    const selection = next.selection.main
    if (changed) {
      mapOtherSelections(tab, document, previousDocumentState, next, changes)
    }
    document.state = next
    viewStates.delete(tab.key)
    if (changed || previousView?.head !== selection.head || previousView?.anchor !== selection.anchor) {
      tab.cursor = selection.head
      tab.selectionAnchor = selection.anchor
      scheduleLayout()
    }
    if (!changed) return
    document.external = false
    document.editSeq = ++editSequence
    document.dirty = true
    scheduleDraft(tab)
    scheduleAutoSave(tab)
    void syncEditorWindows(document.fileId)
  }

  function replaceRange(tab: Tab, from: number, to: number, insert: string): boolean {
    const document = documentOf(tab)
    const currentState = state(tab)
    if (!document || !live(tab) || !currentState || currentState.readOnly || hasPendingCell(document.key) || document.base.readOnly) return false
    const length = currentState.doc.length
    const start = Math.max(0, Math.min(length, Math.trunc(from)))
    const end = Math.max(start, Math.min(length, Math.trunc(to)))
    if (currentState.sliceDoc(start, end) === insert) return true
    const transaction = currentState.update({
      changes: { from: start, to: end, insert },
      annotations: isolateHistory.of('full'),
    })
    updateEditor(tab, transaction.state, true, [transaction.changes])
    return true
  }

  function replaceBuffer(tab: Tab, value: string) {
    const document = documentOf(tab)
    if (!document) return
    const head = Math.min(tab.cursor, value.length)
    const anchor = Math.min(tab.selectionAnchor, value.length)
    const next = makeEditorState(value, document.base.readOnly, [], head, anchor)
    document.state = next
    tab.cursor = next.selection.main.head
    tab.selectionAnchor = next.selection.main.anchor
    viewStates.clear()
  }

  function applyDisk(tab: Tab, doc: vault.Document) {
    const document = documentOf(tab)
    if (!document) return
    document.fileId = doc.fileId
    document.path = doc.path
    document.missing = false
    if (doc.revision === document.base.revision) {
      if (!document.dirty && !hasPendingCell(document.key) && document.base.readOnly !== doc.readOnly) {
        document.base = doc
        replaceBuffer(tab, doc.text)
      }
      return
    }
    if (document.dirty || hasPendingCell(document.key)) {
      document.disk = doc
      for (const view of documentViews(document.key)) if (view.mode === 'read') view.mode = 'edit'
    } else {
      document.base = doc
      replaceBuffer(tab, doc.text)
      document.external = true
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

  async function save(tab: Tab, normalizeEol = '', auto = false, options: { skipWindowId?: string } = {}): Promise<boolean> {
    const document = documentOf(tab)
    if (!document) return false
    if (!auto) stopAutoTimer(document.key)
    if (hasPendingCell(document.key)) return false
    if (cellLocked(document.path)) {
      document.error = 'Свойство этой заметки сохраняется. Повторите после завершения операции.'
      return false
    }
    if (document.saving) return false
    const canContinue = () => documents.get(document.key) === document
    // Settle unconfirmed input in every child representation before taking the
    // buffer snapshot. A conflict or an unreachable window must not be written.
    if (!document.base.readOnly && !document.missing && !document.uncertain && !document.disk) {
      const settled = await settleDocumentInput(document, auto ? 'autosave' : 'save', options.skipWindowId ?? '')
      if (!canContinue()) return false
      if (!settled.ok) {
        document.error = settled.reason === 'conflict'
          ? 'Сохранение заблокировано: согласуйте версии в отдельном окне редактора.'
          : 'Окно редактора не подтвердило ввод. Повторите сохранение или скопируйте текст из отдельного окна.'
        return false
      }
    }
    if (!document.dirty) {
      stopAutoTimer(document.key)
      return true
    }
    if (!canWriteDocument(document, false)) return false
    document.saving = true
    document.error = undefined
    const request = {
      ...sessionRef(), fileId: document.fileId, expectedRevision: document.base.revision, text: document.state.doc.toString(),
      editSeq: document.editSeq, operationId: crypto.randomUUID(), normalizeEol, auto,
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
      if (!canContinue()) return false
      document.fileId = receipt.fileId
      document.base = {
        ...document.base, fileId: receipt.fileId, text: request.text, revision: receipt.revision,
        finalNewline: request.text.endsWith('\n'), eol: normalizeEol || document.base.eol,
      }
      document.dirty = document.editSeq !== receipt.editSeq
      document.external = false
      document.draftError = undefined
      const warning = (receipt as unknown as {
        historyWarning?: { message?: string; retryable?: boolean }
      }).historyWarning
      if (warning?.message) {
        historyWarning.value = {
          fileId: document.fileId, path: document.path,
          message: warning.message,
        }
        notice.value = warning.message
      } else if (historyWarning.value &&
        (historyWarning.value.fileId === document.fileId ||
          historyWarning.value.path.toLowerCase() === document.path.toLowerCase())) {
        historyWarning.value = undefined
      }
      if (!document.dirty) {
        stopTimer(document.key)
        stopAutoTimer(document.key)
      }
      git.observeAutoCommit(request.sessionId, request.operationId, document.path, receipt.autoCommit, auto)
      void syncEditorWindows(document.fileId)
      return !document.dirty
    } catch (reason) {
      if (!canContinue()) return false
      document.error = explanation(reason)
      if (reason instanceof BridgeError) {
        if (reason.code === 'SAVE_UNCERTAIN') document.uncertain = true
        if (['REVISION_CONFLICT', 'FILE_MISSING', 'SAVE_UNCERTAIN', 'SAVE_FAILED'].includes(reason.code)) await refreshTab(tab, true)
      }
      return false
    } finally {
      if (canContinue()) {
        document.saving = false
        if (document.dirty) {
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

  async function discard(tab: Tab): Promise<boolean> {
    const document = documentOf(tab)
    if (!document) return true
    stopTimer(document.key)
    stopAutoTimer(document.key)
    try {
      await call(() => bindings.DiscardBuffer({ ...sessionRef(), fileId: document.fileId, editSeq: document.editSeq }))
      // If the enclosing close or switch is cancelled, keep protecting the
      // still-open buffer with a sequence newer than the discarded draft.
      if (documents.get(document.key) === document && document.dirty) {
        document.editSeq = ++editSequence
      }
      return true
    } catch (reason) {
      if (documents.get(document.key) === document) {
        document.error = explanation(reason)
        if (document.dirty) {
          scheduleDraft(tab)
          scheduleAutoSave(tab)
        }
      }
      return false
    }
  }

  function resumeDrafts() {
    const seen = new Set<string>()
    for (const tab of tabs.value) {
      if (seen.has(keyOf(tab))) continue
      seen.add(keyOf(tab))
      if (tab.dirty && !timers.has(keyOf(tab))) scheduleDraft(tab)
      if (tab.dirty && !autoTimers.has(keyOf(tab)) && autoSave.value.enabled) scheduleAutoSave(tab)
    }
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
    }
    if (activeKey.value === tab.key) {
      activeKey.value = area?.activeKey || tabs.value[Math.max(0, index - 1)]?.key || ''
      if (area && areaById(area.id)) focusedAreaId.value = area.id
    }
  }

  async function useDisk(tab: Tab, keepBuffer: boolean) {
    const document = documentOf(tab)
    if (!document || !document.disk) return
    if (!keepBuffer && !(await discard(tab))) return
    const disk = document.disk
    document.base = disk
    document.fileId = disk.fileId
    document.path = disk.path
    document.disk = undefined
    document.external = false
    document.error = undefined
    document.dirty = keepBuffer
    if (keepBuffer) {
      document.editSeq = ++editSequence
      scheduleDraft(tab)
      scheduleAutoSave(tab)
    } else {
      stopAutoTimer(document.key)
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
    const seen = new Set<string>()
    return tabs.value.filter(tab => {
      const path = tab.path.toLowerCase()
      const blocked = (path === prefix || path.startsWith(prefix + '/')) &&
        (tab.dirty || tab.saving || tab.uncertain || hasPendingCell(keyOf(tab)))
      if (!blocked || seen.has(keyOf(tab))) return false
      seen.add(keyOf(tab))
      return true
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
    const seen = new Set<string>()
    for (const tab of tabs.value) {
      if (seen.has(keyOf(tab))) continue
      seen.add(keyOf(tab))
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
    const seen = new Set<string>()
    for (const tab of tabs.value) {
      if (seen.has(keyOf(tab))) continue
      seen.add(keyOf(tab))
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
      reloadBookmarks()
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
      reloadBookmarks()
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
      reloadBookmarks()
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
    reloadBookmarks()
    const previous = report.previousPath ?? ''
    const nextPath = report.path ?? ''
    if (report.kind === 'refactor') {
      const files = report.files ?? []
      const removed = (report as unknown as { removed?: string[] }).removed ?? []
      await reloadFolders([...files, ...removed])
      const removedKeys = removed.map(path => path.toLowerCase())
      for (const tab of tabs.value.slice()) {
        const path = tab.path.toLowerCase()
        if (removedKeys.some(item => path === item || path.startsWith(item + '/'))) {
          tab.missing = true
          continue
        }
        if (!tab.dirty && files.some(item => item.toLowerCase() === path)) await refreshTab(tab)
      }
      notice.value = removed.length
        ? 'Результат рефакторинга отменён, созданная заметка перемещена в корзину.'
        : 'Операция рефакторинга отменена.'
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
          const removed = (report as unknown as { removed?: string[] }).removed ?? []
          await reloadFolders([...files, ...removed])
          const removedKeys = removed.map(path => path.toLowerCase())
          for (const tab of tabs.value.slice()) {
            const path = tab.path.toLowerCase()
            if (removedKeys.some(item => path === item || path.startsWith(item + '/'))) {
              tab.missing = true
              continue
            }
            if (!tab.dirty && files.some(item => item.toLowerCase() === path)) await refreshTab(tab)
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

  function documentByFileId(fileId: string): Document | undefined {
    for (const document of documents.values()) {
      if (document.fileId === fileId) return document
    }
    return undefined
  }

  async function settleDocumentInput(document: Document, reason: string, skipWindowId = ''): Promise<InputSettlement> {
    const session = active.value
    if (!session) return { ok: true }
    const windows = Object.values(editorWindows).filter(binding =>
      binding.windowId !== skipWindowId && binding.fileId === document.fileId)
    for (const binding of windows) {
      const actionId = 'settle-' + crypto.randomUUID()
      let resolveWaiter: (state: editorwindow.InputState | undefined) => void = () => undefined
      const pending = new Promise<editorwindow.InputState | undefined>(resolve => { resolveWaiter = resolve })
      const timer = setTimeout(() => { resolveInputWaiter(actionId, undefined) }, inputSettleTimeout)
      inputWaiters.set(actionId, { windowId: binding.windowId, resolve: resolveWaiter, timer })
      try {
        await call(() => bindings.RequestEditorWindowInput({
          sessionId: session.sessionId, windowId: binding.windowId, documentId: binding.documentId, actionId, reason,
        } as unknown as models.EditorWindowInputRequest))
      } catch {
        resolveInputWaiter(actionId, undefined)
      }
      const state = await pending
      if (active.value?.sessionId !== session.sessionId) return { ok: false, reason: 'unavailable', windowId: binding.windowId, path: document.path }
      if (!state || state.error) return { ok: false, reason: 'unavailable', windowId: binding.windowId, path: document.path }
      if (state.conflict) return { ok: false, reason: 'conflict', windowId: binding.windowId, path: document.path }
      if (state.dirty) return { ok: false, reason: 'unavailable', windowId: binding.windowId, path: document.path }
    }
    return { ok: true }
  }

  async function settleInput(list: readonly Tab[], reason: string): Promise<InputSettlement> {
    const seen = new Set<string>()
    for (const tab of uniqueDocumentViews(list)) {
      const document = documentOf(tab)
      if (!document || seen.has(document.key)) continue
      seen.add(document.key)
      const settled = await settleDocumentInput(document, reason)
      if (!settled.ok) return settled
    }
    return { ok: true }
  }

  function windowSnapshot(binding: EditorWindowBinding, document: Document, actionId?: string): editorwindow.Snapshot {
    return {
      windowId: binding.windowId, documentId: binding.documentId, actionId,
      revision: document.base.revision, editSeq: binding.editSeq, dirty: document.dirty,
      text: document.state.doc.toString(),
    } as unknown as editorwindow.Snapshot
  }

  async function currentScreens(): Promise<ScreenArea[]> {
    if (typeof window !== 'undefined' && 'runtime' in window) {
      try {
        const screens = await ScreenGetAll()
        if (Array.isArray(screens) && screens.length) {
          const result: ScreenArea[] = []
          for (const screen of screens) {
            const raw = screen as unknown as Record<string, unknown>
            const size = raw.size as { width?: unknown; height?: unknown } | undefined
            const physical = raw.physicalSize as { width?: unknown; height?: unknown } | undefined
            const width = typeof size?.width === 'number' && size.width > 0
              ? size.width : Number(raw.width ?? 0)
            const height = typeof size?.height === 'number' && size.height > 0
              ? size.height : Number(raw.height ?? 0)
            if (!(width > 0 && height > 0)) continue
            const scale = typeof physical?.width === 'number' && physical.width > 0 && width > 0
              ? physical.width / width : (typeof raw.scale === 'number' ? raw.scale : 1)
            result.push({
              x: typeof raw.x === 'number' ? raw.x : 0,
              y: typeof raw.y === 'number' ? raw.y : 0,
              width, height,
              primary: raw.isPrimary === true, current: raw.isCurrent === true, scale,
            })
          }
          if (result.length) return result
        }
      } catch {
        // Fall back to the browser window screen when the runtime is unavailable.
      }
    }
    if (typeof window !== 'undefined' && window.screen) {
      const width = window.screen.availWidth || window.screen.width || 1280
      const height = window.screen.availHeight || window.screen.height || 800
      if (width >= 320 && height >= 200) {
        return [{
          x: 0, y: 0, width, height, primary: true, current: true,
          scale: typeof window.devicePixelRatio === 'number' ? window.devicePixelRatio : 1,
        }]
      }
    }
    return []
  }

  async function launchEditorWindow(
    tab: Tab | undefined,
    geometry: WindowGeometry,
    restoring: boolean,
  ): Promise<{ ok: boolean; message?: string }> {
    const document = tab ? documentOf(tab) : undefined
    if (!tab || !document || !live(tab)) {
      return { ok: false, message: 'Откройте заметку для отдельного окна.' }
    }
    if (document.missing || document.disk || document.uncertain || hasPendingCell(document.key)) {
      return { ok: false, message: 'Сначала разрешите конфликт или незавершённую правку ячейки.' }
    }
    const ref = sessionRef()
    try {
      const info = await call(() => bindings.OpenEditorWindow({
        ...ref, fileId: document.fileId, revision: document.base.revision,
        text: document.state.doc.toString(), editSeq: document.editSeq,
        x: geometry.x, y: geometry.y, width: geometry.width, height: geometry.height,
        maximized: geometry.maximized === true,
      } as unknown as models.OpenEditorWindowRequest))
      if (ref.sessionId !== active.value?.sessionId) return { ok: false, message: 'Сессия изменилась.' }
      editorWindows[info.windowId] = {
        windowId: info.windowId, documentId: info.documentId, fileId: info.fileId ?? document.fileId,
        path: info.path ?? document.path, editSeq: 0,
        x: geometry.x, y: geometry.y, width: geometry.width, height: geometry.height,
        maximized: geometry.maximized === true,
      }
      if (!restoring) notice.value = `Документ открыт в отдельном окне: ${document.path}`
      return { ok: true }
    } catch (reason) {
      return { ok: false, message: explanation(reason) }
    }
  }

  async function openEditorWindow(tab: Tab | undefined, requested?: Partial<WindowGeometry>): Promise<boolean> {
    const screens = await currentScreens()
    const geometry = requested
      ? normalizeWindowGeometry(requested, screens)
      : defaultWindowGeometry(screens)
    const result = await launchEditorWindow(tab, geometry, false)
    if (!result.ok) {
      if (active.value) error.value = result.message ?? 'Не удалось открыть отдельное окно.'
      return false
    }
    return true
  }

  async function restoreEditorWindows(windows: readonly vault.LayoutWindow[]): Promise<string[]> {
    if (!windows?.length) return []
    const screens = await currentScreens()
    const failures: string[] = []
    for (const saved of windows) {
      const session = active.value
      if (!session) break
      const tab = tabs.value.find(view => view.fileId === saved.fileId)
      if (!tab) {
        failures.push('Не удалось восстановить отдельное окно: документ не открыт в основной раскладке.')
        continue
      }
      const geometry = normalizeWindowGeometry({
        x: saved.x, y: saved.y, width: saved.width, height: saved.height, maximized: saved.maximized === true,
      }, screens)
      const launched = await launchEditorWindow(tab, geometry, true)
      if (!launched.ok) {
        failures.push(`Не удалось восстановить отдельное окно (${tab.path}): ${launched.message ?? 'окно недоступно'} Документ остаётся в главном окне.`)
      }
    }
    return failures
  }

  async function syncEditorWindows(fileId: string) {
    const session = active.value
    if (!session) return
    const document = documentByFileId(fileId)
    if (!document) return
    for (const binding of Object.values(editorWindows)) {
      if (binding.fileId !== fileId) continue
      try {
        await call(() => bindings.PushEditorWindowState({
          sessionId: session.sessionId, windowId: binding.windowId, documentId: binding.documentId,
          snapshot: windowSnapshot(binding, document),
        } as unknown as models.EditorWindowPush))
      } catch {
        // A closed or busy window is reported by its own event stream.
      }
    }
  }

  async function closeEditorWindows() {
    const session = active.value
    if (!session) return
    const bindingsList = Object.values(editorWindows)
    for (const binding of bindingsList) delete editorWindows[binding.windowId]
    for (const binding of bindingsList) {
      try {
        await call(() => bindings.CloseEditorWindow({ sessionId: session.sessionId, windowId: binding.windowId }))
      } catch {
        // The session shutdown already stopped child processes.
      }
    }
  }

  function applyDocumentHistory(document: Document, direction: 'undo' | 'redo'): EditorState | undefined {
    let next: EditorState | undefined
    const changes: Transaction['changes'][] = []
    const target = {
      state: document.state,
      dispatch: (transaction: Transaction) => {
        next = transaction.state
        changes.push(transaction.changes)
      },
    }
    const applied = direction === 'undo' ? undo(target) : redo(target)
    if (!applied || !next || next.doc.toString() === document.state.doc.toString()) return undefined
    const view = documentViews(document.key)[0]
    if (!view) return undefined
    updateEditor(view, next, true, changes)
    return next
  }

  async function replyEditorWindow(request: models.EditorWindowReply) {
    try {
      await call(() => bindings.ReplyEditorWindow(request))
    } catch {
      // The window may have closed while the main window was processing.
    }
  }

  async function receiveEditorWindowEvent(event: EditorWindowEvent): Promise<void> {
    const session = active.value
    if (!session || event.sessionId !== session.sessionId) return
    const binding = editorWindows[event.windowId]
    if (event.topic === 'editorwindow.closed') {
      for (const [actionId, waiter] of [...inputWaiters]) {
        if (waiter.windowId === event.windowId) resolveInputWaiter(actionId, undefined)
      }
      delete editorWindows[event.windowId]
      if (event.error) notice.value = 'Окно редактора закрылось. Документ остался в основном окне.'
      return
    }
    if (!binding || binding.documentId !== event.documentId) return
    if (event.topic === 'editorwindow.geometry') {
      const geometry = event.geometry
      if (!geometry || geometry.windowId !== binding.windowId || geometry.documentId !== binding.documentId) return
      const sane = sanitizeWindowGeometry(geometry)
      binding.x = sane.x
      binding.y = sane.y
      binding.width = sane.width
      binding.height = sane.height
      binding.maximized = sane.maximized === true
      return
    }
    if (event.topic === 'editorwindow.inputstate') {
      const state = event.inputState
      if (!state || state.windowId !== binding.windowId || state.documentId !== binding.documentId) return
      const waiter = inputWaiters.get(state.actionId)
      if (!waiter || waiter.windowId !== binding.windowId) return
      resolveInputWaiter(state.actionId, state)
      return
    }
    const document = documentByFileId(binding.fileId)
    const base = { sessionId: session.sessionId, windowId: binding.windowId, documentId: binding.documentId }
    if (event.topic === 'editorwindow.change') {
      const change = event.change
      if (!change || change.windowId !== binding.windowId || change.documentId !== binding.documentId) return
      const actionId = change.actionId
      const reject = async (reason: string) => {
        await replyEditorWindow({
          ...base, actionId,
          ack: {
            windowId: binding.windowId, documentId: binding.documentId, actionId,
            editSeq: binding.editSeq, accepted: false, reason,
            text: document?.state.doc.toString() ?? '',
          },
        } as unknown as models.EditorWindowReply)
      }
      if (!document || document.missing || document.disk || document.uncertain) {
        await reject('snapshot')
        return
      }
      if (document.base.readOnly || document.state.readOnly) {
        await reject('readonly')
        return
      }
      if (change.editSeq !== binding.editSeq) {
        await reject('snapshot')
        return
      }
      const length = document.state.doc.length
      const spans = [...change.changes].sort((left, right) => left.from - right.from)
      let lastTo = -1
      for (const span of spans) {
        if (span.from < lastTo || span.to > length || span.from > span.to) {
          await reject('range')
          return
        }
        lastTo = span.to
      }
      let transaction: ReturnType<EditorState['update']>
      try {
        transaction = document.state.update({
          changes: spans.map(span => ({ from: span.from, to: span.to, insert: span.text })),
          annotations: isolateHistory.of('full'),
        })
      } catch {
        await reject('range')
        return
      }
      const view = documentViews(document.key)[0]
      if (!view) {
        await reject('snapshot')
        return
      }
      binding.editSeq += 1
      updateEditor(view, transaction.state, true, [transaction.changes])
      await replyEditorWindow({
        ...base, actionId,
        ack: {
          windowId: binding.windowId, documentId: binding.documentId, actionId,
          editSeq: binding.editSeq, accepted: true,
        },
      } as unknown as models.EditorWindowReply)
      return
    }
    if (event.topic === 'editorwindow.snapshot') {
      const request = event.snapshotRequest
      if (!request || request.windowId !== binding.windowId || request.documentId !== binding.documentId) return
      const actionId = request.actionId ?? event.actionId ?? ''
      const snapshot = document
        ? windowSnapshot(binding, document, actionId)
        : {
          windowId: binding.windowId, documentId: binding.documentId, actionId, revision: '',
          editSeq: binding.editSeq, error: 'missing', text: '',
        }
      await replyEditorWindow({ ...base, actionId, snapshot } as unknown as models.EditorWindowReply)
      return
    }
    if (event.topic === 'editorwindow.history') {
      const request = event.history
      if (!request || request.windowId !== binding.windowId || request.documentId !== binding.documentId) return
      const actionId = request.actionId
      if (document) applyDocumentHistory(document, request.direction === 'redo' ? 'redo' : 'undo')
      const snapshot = document
        ? windowSnapshot(binding, document, actionId)
        : {
          windowId: binding.windowId, documentId: binding.documentId, actionId, revision: '',
          editSeq: binding.editSeq, error: 'missing', text: '',
        }
      await replyEditorWindow({ ...base, actionId, snapshot } as unknown as models.EditorWindowReply)
      return
    }
    if (event.topic === 'editorwindow.save') {
      const request = event.saveRequest
      if (!request || request.windowId !== binding.windowId || request.documentId !== binding.documentId) return
      const actionId = request.actionId
      let saved = false
      let message = ''
      if (!document) {
        message = 'Документ больше не открыт в основном окне.'
      } else if (document.missing || document.disk || document.uncertain) {
        message = 'Сохранение заблокировано: сначала разрешите конфликт документа.'
      } else if (hasPendingCell(document.key)) {
        message = 'Завершите правку ячейки таблицы.'
      } else {
        const view = documentViews(document.key)[0]
        if (view) {
          const ok = await save(view, '', false, { skipWindowId: binding.windowId })
          saved = ok && !document.dirty
          if (!saved) message = document.error || (ok ? 'Текст изменился во время сохранения.' : 'Не удалось сохранить документ.')
        } else {
          message = 'Документ больше не открыт в основном окне.'
        }
      }
      await replyEditorWindow({
        ...base, actionId,
        saveResult: {
          windowId: binding.windowId, documentId: binding.documentId, actionId,
          revision: document?.base.revision ?? '', editSeq: binding.editSeq, saved, error: message || undefined,
        },
      } as unknown as models.EditorWindowReply)
      return
    }
  }

  watch(activeKey, key => {
    if (!key) return
    const view = tabs.value.find(tab => tab.key === key)
    if (!view) return
    const area = view.areaId ? areaById(view.areaId) : undefined
    if (area) {
      area.activeKey = key
      if (focusedAreaId.value !== area.id) focusedAreaId.value = area.id
    }
  }, { flush: 'sync' })

  watch(focusedAreaId, id => {
    const area = areaById(id)
    if (!area) return
    const key = area.activeKey && tabs.value.some(tab => tab.key === area.activeKey)
      ? area.activeKey
      : area.viewKeys.find(candidate => tabs.value.some(tab => tab.key === candidate)) ?? ''
    if (activeKey.value !== key) activeKey.value = key
  }, { flush: 'sync' })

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
