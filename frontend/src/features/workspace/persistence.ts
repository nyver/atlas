import { ref, type Ref } from 'vue'
import { bindings, BridgeError, call, explanation, type app, type vault } from '../../bridge'
import { historyWarningMessage } from '../history/warning'
import { keyOf, type Documents, type Document, type Tab } from './documents'
import type { EditorWindows } from './editorWindows'
import type { useGit } from '../git/store'

export type SaveDocument = (tab: Tab, normalizeEol?: string, auto?: boolean, options?: { skipWindowId?: string }) => Promise<boolean>

interface PersistenceContext {
  tabs: Ref<Tab[]>
  notice: Ref<string>
  switching: Ref<boolean>
  git: ReturnType<typeof useGit>
  cellLocked(path: string): boolean
  sessionRef(): { sessionId: string }
  refreshTab(tab: Tab, allowSaving?: boolean): Promise<void>
}

function canWriteDocument(document: Document, pending: boolean) {
  return document.dirty && !document.saving && !document.disk && !document.missing && !document.uncertain && !document.base.readOnly && !pending
}

export function createPersistence(docs: Documents, windows: EditorWindows, context: PersistenceContext) {
  const { documents, live, documentOf, documentViews, hasPendingCell, legacyState, replaceBuffer, nextSequence } = docs
  const { settleDocumentInput, syncEditorWindows } = windows
  const { tabs, notice, switching, git, cellLocked, sessionRef, refreshTab } = context
  const historyWarning = ref<{ fileId: string; path: string; message: string }>()
  let autoSavePaused = false
  const autoSave = ref<vault.AutoSaveSettings>({ enabled: false, delaySeconds: 5 })
  const timers = new Map<string, ReturnType<typeof setTimeout>>()
  const autoTimers = new Map<string, ReturnType<typeof setTimeout>>()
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

  function scheduleDraft(tab: Tab) {
    stopTimer(keyOf(tab))
    timers.set(keyOf(tab), setTimeout(() => {
      timers.delete(keyOf(tab))
      void putDraft(documentViews(keyOf(tab))[0] ?? tab)
    }, 2000))
  }

  function scheduleAutoSave(tab: Tab) {
    stopAutoTimer(keyOf(tab))
    if (autoSavePaused || switching.value || !autoSave.value.enabled) return
    const delay = Math.min(60, Math.max(2, autoSave.value.delaySeconds)) * 1000
    autoTimers.set(keyOf(tab), setTimeout(() => {
      autoTimers.delete(keyOf(tab))
      void runAutoSave(documentViews(keyOf(tab))[0] ?? tab)
    }, delay))
  }

  async function runAutoSave(tab: Tab) {
    const document = documentOf(tab)
    if (!document || autoSavePaused || switching.value || !live(tab) || !autoSave.value.enabled ||
      !canWriteDocument(document, hasPendingCell(document.key))) return
    await save(tab, '', true)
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
    if ((auto && (autoSavePaused || switching.value || !autoSave.value.enabled)) ||
      !canWriteDocument(document, hasPendingCell(document.key)) || cellLocked(document.path)) return false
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
      const message = historyWarningMessage(receipt.historyWarning)
      if (message) {
        historyWarning.value = { fileId: document.fileId, path: document.path, message }
        notice.value = message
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
      void syncEditorWindows(document)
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

  function acceptDisk(document: Document, disk: vault.Document) {
    document.base = disk
    document.fileId = disk.fileId
    document.path = disk.path
    document.disk = undefined
    document.external = false
    document.error = undefined
  }

  async function useDisk(tab: Tab, keepBuffer: boolean) {
    const document = documentOf(tab)
    if (!document?.disk) return
    if (!keepBuffer) {
      await discard(tab)
      return
    }
    acceptDisk(document, document.disk)
    document.dirty = true
    document.editSeq = nextSequence()
    void syncEditorWindows(document)
    scheduleDraft(tab)
    scheduleAutoSave(tab)
  }

  async function discard(tab: Tab): Promise<boolean> {
    const document = documentOf(tab)
    if (!document) return true
    stopTimer(document.key)
    stopAutoTimer(document.key)
    const editSeq = document.editSeq
    try {
      await call(() => bindings.DiscardBuffer({ ...sessionRef(), fileId: document.fileId, editSeq }))
      if (documents.get(document.key) !== document || editSeq !== document.editSeq) return false
      if (document.dirty || document.disk) {
        if (document.disk) acceptDisk(document, document.disk)
        document.dirty = false
        document.draftError = undefined
        document.error = undefined
        replaceBuffer(tab, document.base.text)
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

  function resetTimers() {
    for (const key of timers.keys()) stopTimer(key)
    stopAllAutoTimers()
  }

  return {
    autoSave, historyWarning, stopTimer, stopAutoTimer, resetTimers, scheduleDraft, scheduleAutoSave,
    resumeDrafts, setAutoSavePaused, applyAutoSaveSettings, save, discard, useDisk,
  }
}
