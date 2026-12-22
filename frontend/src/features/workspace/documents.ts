import { shallowReactive, type Ref } from 'vue'
import type { EditorState } from '@codemirror/state'
import { isolateHistory } from '@codemirror/commands'
import type { app, vault } from '../../bridge'
import { makeEditorState } from '../editor/editorState'
import type { PendingTableCell } from '../editor/markdownTable'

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

export function keyOf(tab: Tab): string {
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

export function clampPosition(value: number, length: number): number {
  return Math.max(0, Math.min(length, Number.isFinite(value) ? Math.trunc(value) : 0))
}

interface DocumentContext {
  active: Ref<app.SessionInfo | undefined>
  tabs: Ref<Tab[]>
  notice: Ref<string>
  scheduleLayout(): void
  scheduleDraft(tab: Tab): void
  scheduleAutoSave(tab: Tab): void
  syncEditorWindows(document: Document, except?: string): void
}

export function createDocuments(context: DocumentContext) {
  const { active, tabs, notice, scheduleLayout, scheduleDraft, scheduleAutoSave, syncEditorWindows } = context
  const documents = new Map<string, Document>()
  const viewStates = new Map<string, { source: EditorState; anchor: number; head: number; state: EditorState }>()
  let editSequence = 0

  function nextSequence(floor = 0) {
    editSequence = Math.max(editSequence, floor) + 1
    return editSequence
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

  function findDocument(doc: vault.Document): Document | undefined {
    for (const document of documents.values()) {
      if (document.fileId === doc.fileId || document.path === doc.path) return document
    }
    return undefined
  }

  function documentByFileId(fileId: string): Document | undefined {
    for (const document of documents.values()) {
      if (document.fileId === fileId) return document
    }
    return undefined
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

  function updateEditor(tab: Tab, next: EditorState, changed: boolean, changes?: readonly RangeMapping[], origin?: string) {
    const document = documentOf(tab)
    if (!document) {
      if (!live(tab)) return
      legacyStates.set(tab.key, next)
      const main = next.selection.main
      tab.cursor = main.head
      tab.selectionAnchor = main.anchor
      if (changed) {
        tab.external = false
        tab.editSeq = nextSequence()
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
    if (!changed && !next.doc.eq(previousDocumentState.doc)) return
    document.state = next
    viewStates.delete(tab.key)
    if (changed || previousView?.head !== selection.head || previousView?.anchor !== selection.anchor) {
      tab.cursor = selection.head
      tab.selectionAnchor = selection.anchor
      scheduleLayout()
    }
    if (!changed) return
    document.external = false
    document.editSeq = nextSequence()
    document.dirty = true
    scheduleDraft(tab)
    scheduleAutoSave(tab)
    syncEditorWindows(document, origin)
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

  function replaceBuffer(tab: Tab, value: string, floor = 0) {
    const document = documentOf(tab)
    if (!document) return
    const head = Math.min(tab.cursor, value.length)
    const anchor = Math.min(tab.selectionAnchor, value.length)
    const next = makeEditorState(value, document.base.readOnly, [], head, anchor)
    document.state = next
    tab.cursor = next.selection.main.head
    tab.selectionAnchor = next.selection.main.anchor
    viewStates.clear()
    document.editSeq = nextSequence(floor)
    syncEditorWindows(document)
  }

  function applyDisk(tab: Tab, doc: vault.Document) {
    const document = documentOf(tab)
    if (!document) return
    const replaced = document.fileId !== doc.fileId
    document.fileId = doc.fileId
    document.path = doc.path
    document.missing = false
    if (doc.revision === document.base.revision) {
      if (!document.dirty && !hasPendingCell(document.key) && (replaced || document.base.readOnly !== doc.readOnly)) {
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

  return {
    documents, viewStates, legacyStates, legacyState, live, documentOf, documentViews, hasPendingCell, state, text,
    createDocument, findDocument, documentByFileId, updateEditor, replaceRange, replaceBuffer, applyDisk, nextSequence,
  }
}

export type Documents = ReturnType<typeof createDocuments>
