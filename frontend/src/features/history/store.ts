import { ref } from 'vue'
import { defineStore } from 'pinia'
import { bindings, call, explanation, type app, type vault } from '../../bridge'

function emptyView(path = ''): vault.HistoryView {
  return {
    path, events: [], incomplete: false,
    limits: { maxEvents: 100, maxBytes: 256 * 1024 * 1024 }, usageBytes: 0,
  } as unknown as vault.HistoryView
}

export const useHistory = defineStore('history', () => {
  const sessionId = ref('')
  const fileId = ref('')
  const path = ref('')
  const view = ref<vault.HistoryView>(emptyView())
  const loading = ref(false)
  const error = ref('')
  const selectedEventId = ref('')
  const compared = ref<vault.HistoryVersionView>()
  const compareLoading = ref(false)
  const compareError = ref('')
  const restoreError = ref('')
  const restoring = ref(false)
  const retrying = ref(false)
  const clearing = ref(false)
  const clearConfirm = ref(false)
  const restoreConfirm = ref(false)
  let loadSeq = 0
  let compareSeq = 0

  function reset() {
    loadSeq++
    compareSeq++
    sessionId.value = ''
    fileId.value = ''
    path.value = ''
    view.value = emptyView()
    loading.value = false
    error.value = ''
    selectedEventId.value = ''
    compared.value = undefined
    compareLoading.value = false
    compareError.value = ''
    restoreError.value = ''
    restoring.value = false
    retrying.value = false
    clearing.value = false
    clearConfirm.value = false
    restoreConfirm.value = false
  }

  function bind(id: string, nextFileId: string, nextPath: string) {
    if (sessionId.value === id && fileId.value === nextFileId) {
      path.value = nextPath
      return
    }
    reset()
    sessionId.value = id
    fileId.value = nextFileId
    path.value = nextPath
    if (id && nextFileId) void load()
  }

  async function load() {
    const id = sessionId.value
    const file = fileId.value
    if (!id || !file) return
    const sequence = ++loadSeq
    loading.value = true
    error.value = ''
    try {
      const result = await call(() => bindings.ListHistory({ sessionId: id, fileId: file }))
      if (sequence !== loadSeq || sessionId.value !== id || fileId.value !== file) return
      view.value = result ?? emptyView(path.value)
      view.value.events = Array.isArray(view.value.events) ? view.value.events : []
    } catch (reason) {
      if (sequence !== loadSeq || sessionId.value !== id) return
      error.value = explanation(reason)
      view.value = emptyView(path.value)
    } finally {
      if (sequence === loadSeq) loading.value = false
    }
  }

  async function compare(eventId: string): Promise<boolean> {
    const id = sessionId.value
    const file = fileId.value
    if (!id || !file || !eventId) return false
    selectedEventId.value = eventId
    restoreError.value = ''
    clearConfirm.value = false
    restoreConfirm.value = false
    const sequence = ++compareSeq
    compareLoading.value = true
    compareError.value = ''
    compared.value = undefined
    try {
      const result = await call(() => bindings.CompareHistory({ sessionId: id, fileId: file, eventId }))
      if (sequence !== compareSeq || sessionId.value !== id || fileId.value !== file) return false
      compared.value = result
      return true
    } catch (reason) {
      if (sequence !== compareSeq || sessionId.value !== id) return false
      compareError.value = explanation(reason)
      return false
    } finally {
      if (sequence === compareSeq) compareLoading.value = false
    }
  }

  async function retry(): Promise<boolean> {
    const id = sessionId.value
    const file = fileId.value
    if (!id || !file || retrying.value) return false
    retrying.value = true
    error.value = ''
    try {
      const result = await call(() => bindings.RetryHistory({ sessionId: id, fileId: file }))
      if (sessionId.value !== id || fileId.value !== file) return false
      view.value = result ?? emptyView(path.value)
      view.value.events = Array.isArray(view.value.events) ? view.value.events : []
      return true
    } catch (reason) {
      if (sessionId.value === id) error.value = explanation(reason)
      return false
    } finally {
      if (sessionId.value === id) retrying.value = false
    }
  }

  async function clear() {
    const id = sessionId.value
    if (!id || clearing.value) return false
    clearing.value = true
    error.value = ''
    try {
      await call(() => bindings.ClearHistory({ sessionId: id }))
      if (sessionId.value !== id) return false
      clearConfirm.value = false
      selectedEventId.value = ''
      compared.value = undefined
      await load()
      return true
    } catch (reason) {
      if (sessionId.value === id) error.value = explanation(reason)
      return false
    } finally {
      if (sessionId.value === id) clearing.value = false
    }
  }

  async function restore(eventId: string, expectedRevision: string, buffers: vault.OpenNoteBuffer[]) {
    const id = sessionId.value
    const file = fileId.value
    if (!id || !file || restoring.value) return
    restoring.value = true
    restoreError.value = ''
    try {
      const receipt = await call(() => bindings.RestoreHistory({
        sessionId: id, fileId: file, eventId, expectedRevision,
        operationId: crypto.randomUUID(), buffers,
      } as unknown as app.HistoryRestoreRequest))
      if (sessionId.value !== id) return
      return receipt
    } catch (reason) {
      if (sessionId.value === id) restoreError.value = explanation(reason)
      return
    } finally {
      if (sessionId.value === id) restoring.value = false
    }
  }

  function resetCompare() {
    compareSeq++
    selectedEventId.value = ''
    compared.value = undefined
    compareLoading.value = false
    compareError.value = ''
    restoreError.value = ''
    restoreConfirm.value = false
  }

  return {
    sessionId, fileId, path, view, loading, error, selectedEventId, compared, compareLoading,
    compareError, restoreError, restoring, retrying, clearing, clearConfirm, restoreConfirm,
    reset, bind, load, compare, retry, clear, restore, resetCompare,
  }
})
