import { reactive, type Ref } from 'vue'
import type { EditorState, Transaction } from '@codemirror/state'
import { isolateHistory, redo, undo } from '@codemirror/commands'
import { bindings, call, explanation, type app, type EditorWindowEvent, type editorwindow, type vault } from '../../bridge'
import { app as models } from '../../../wailsjs/go/models'
import { uniqueDocumentViews, type Document, type Documents, type Tab } from './documents'
import type { SaveDocument } from './persistence'
import { ScreenGetAll } from '../../../wailsjs/runtime/runtime'
import {
  defaultWindowGeometry, normalizeWindowGeometry, sanitizeWindowGeometry,
  type ScreenArea, type WindowGeometry,
} from './windowGeometry'

export interface EditorWindowBinding extends WindowGeometry {
  windowId: string
  documentId: string
  fileId: string
  path: string
  docKey: string
}

export interface InputSettlement {
  ok: boolean
  reason?: 'conflict' | 'unavailable'
  windowId?: string
  path?: string
}

interface WindowContext {
  active: Ref<app.SessionInfo | undefined>
  tabs: Ref<Tab[]>
  notice: Ref<string>
  error: Ref<string>
  sessionRef(): { sessionId: string }
  save: SaveDocument
}

export function createEditorWindows(docs: Documents, context: WindowContext) {
  const { documents, live, documentOf, documentViews, hasPendingCell, updateEditor } = docs
  const { active, tabs, notice, error, sessionRef, save } = context
  const editorWindows = reactive<Record<string, EditorWindowBinding>>({})
  const inputWaiters = new Map<string, {
    windowId: string
    resolve: (state: editorwindow.InputState | undefined) => void
    timer: ReturnType<typeof setTimeout>
  }>()
  const inputSettleTimeout = 5000
  function resolveInputWaiter(actionId: string, state: editorwindow.InputState | undefined) {
    const waiter = inputWaiters.get(actionId)
    if (!waiter) return
    inputWaiters.delete(actionId)
    clearTimeout(waiter.timer)
    waiter.resolve(state)
  }

  function resetWindows() {
    for (const actionId of [...inputWaiters.keys()]) resolveInputWaiter(actionId, undefined)
    for (const id of Object.keys(editorWindows)) delete editorWindows[id]
  }

  async function settleDocumentInput(document: Document, reason: string, skipWindowId = ''): Promise<InputSettlement> {
    const session = active.value
    if (!session) return { ok: true }
    const windows = Object.values(editorWindows).filter(binding =>
      binding.windowId !== skipWindowId && (binding.docKey ? binding.docKey === document.key : binding.fileId === document.fileId))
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
      revision: document.base.revision, editSeq: document.editSeq, dirty: document.dirty,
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
    const { editSeq, dirty } = document
    try {
      const info = await call(() => bindings.OpenEditorWindow({
        ...ref, fileId: document.fileId, revision: document.base.revision,
        text: document.state.doc.toString(), editSeq: document.editSeq, dirty: document.dirty,
        x: geometry.x, y: geometry.y, width: geometry.width, height: geometry.height,
        maximized: geometry.maximized === true,
      } as unknown as models.OpenEditorWindowRequest))
      if (ref.sessionId !== active.value?.sessionId) return { ok: false, message: 'Сессия изменилась.' }
      if (documents.get(document.key) !== document) {
        await call(() => bindings.CloseEditorWindow({ ...ref, windowId: info.windowId }))
        return { ok: false, message: 'Документ уже закрыт.' }
      }
      editorWindows[info.windowId] = {
        windowId: info.windowId, documentId: info.documentId, fileId: info.fileId ?? document.fileId,
        path: document.path, docKey: document.key,
        x: geometry.x, y: geometry.y, width: geometry.width, height: geometry.height,
        maximized: geometry.maximized === true,
      }
      if (document.editSeq !== editSeq || document.dirty !== dirty) void syncEditorWindows(document)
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

  async function syncEditorWindows(document: Document, except = '') {
    const session = active.value
    if (!session) return
    for (const binding of Object.values(editorWindows)) {
      if (binding.docKey !== document.key) continue
      binding.fileId = document.fileId
      binding.path = document.path
      if (binding.windowId === except) continue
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

  async function closeEditorWindows(docKey?: string) {
    const session = active.value
    if (!session) return
    const bindingsList = Object.values(editorWindows).filter(binding => !docKey || binding.docKey === docKey)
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
    const document = documents.get(binding.docKey)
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
            editSeq: document?.editSeq ?? 0, accepted: false, reason,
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
      if (change.editSeq !== document.editSeq) {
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
      updateEditor(view, transaction.state, true, [transaction.changes], binding.windowId)
      await replyEditorWindow({
        ...base, actionId,
        ack: {
          windowId: binding.windowId, documentId: binding.documentId, actionId,
          editSeq: document.editSeq, accepted: true,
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
          editSeq: 0, error: 'missing', text: '',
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
          editSeq: 0, error: 'missing', text: '',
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
          revision: document?.base.revision ?? '', editSeq: document?.editSeq ?? 0, saved, error: message || undefined,
        },
      } as unknown as models.EditorWindowReply)
      return
    }
  }

  return {
    editorWindows, resetWindows, settleInput, settleDocumentInput, openEditorWindow, restoreEditorWindows,
    syncEditorWindows, closeEditorWindows, receiveEditorWindowEvent,
  }
}

export type EditorWindows = ReturnType<typeof createEditorWindows>
