import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import { BridgeError, explanation, type app } from '../../bridge'
import * as api from './api'
import type { DestinationChoice, ExportPlan, ExportTaskView, ExportWriteResult, PrivacyView } from './api'

function sleep(ms: number) {
  return new Promise<void>(resolve => setTimeout(resolve, ms))
}

function errorCode(reason: unknown) {
  return reason instanceof BridgeError ? reason.code : ''
}

export interface NoteExportStart {
  fileId: string
  format: string
  destinationId?: string
  dirty: boolean
}

export interface SiteExportStart {
  root: boolean
  includeDirIds: string[]
  excludeDirIds: string[]
  includeNoteIds: string[]
  excludeNoteIds: string[]
  destinationId: string
}

export const useExport = defineStore('export', () => {
  const sessionId = ref('')
  const privacy = ref<PrivacyView>()
  const privacyLoading = ref(false)
  const privacyBusy = ref(false)
  const privacyError = ref('')
  const privacyErrorCode = ref('')
  const privacyNotice = ref('')

  const plan = ref<ExportPlan>()
  const task = ref<ExportTaskView>()
  const result = ref<ExportWriteResult>()
  const flowError = ref('')
  const flowErrorCode = ref('')
  const planStale = ref(false)
  let flowEpoch = 0
  let activePoll: Promise<void> | undefined

  const running = computed(() => task.value?.state === 'running')

  function resetFlow() {
    flowEpoch++
    plan.value = undefined
    task.value = undefined
    result.value = undefined
    flowError.value = ''
    flowErrorCode.value = ''
    planStale.value = false
    activePoll = undefined
  }

  function discardFlow() {
    resetFlow()
  }

  function reset() {
    flowEpoch++
    sessionId.value = ''
    privacy.value = undefined
    privacyError.value = ''
    privacyErrorCode.value = ''
    privacyNotice.value = ''
    privacyLoading.value = false
    privacyBusy.value = false
    activePoll = undefined
    resetFlow()
  }

  function bind(id: string) {
    if (id === sessionId.value) return
    reset()
    sessionId.value = id
    if (id) void loadPrivacy()
  }

  async function loadPrivacy() {
    const id = sessionId.value
    if (!id) return
    privacyLoading.value = true
    privacyError.value = ''
    privacyErrorCode.value = ''
    try {
      const value = await api.privacySettings(id)
      if (sessionId.value !== id) return
      privacy.value = value
    } catch (reason) {
      if (sessionId.value !== id) return
      privacy.value = undefined
      privacyError.value = explanation(reason)
      privacyErrorCode.value = errorCode(reason)
    } finally {
      if (sessionId.value === id) privacyLoading.value = false
    }
  }

  async function privacyAction(action: (id: string, revision: string) => Promise<PrivacyView>): Promise<boolean> {
    const id = sessionId.value
    if (!id || privacyBusy.value) return false
    privacyBusy.value = true
    privacyError.value = ''
    privacyErrorCode.value = ''
    privacyNotice.value = ''
    try {
      const value = await action(id, privacy.value?.revision ?? '')
      if (sessionId.value !== id) return false
      privacy.value = value
      if (plan.value) planStale.value = true
      return true
    } catch (reason) {
      if (sessionId.value !== id) return false
      privacyError.value = explanation(reason)
      privacyErrorCode.value = errorCode(reason)
      if (privacyErrorCode.value === 'PRIVACY_DAMAGED') privacy.value = undefined
      return false
    } finally {
      if (sessionId.value === id) privacyBusy.value = false
    }
  }

  async function addPrivateFolder(folderId: string): Promise<boolean> {
    const ok = await privacyAction((id, revision) => api.addPrivateFolder(id, folderId, revision))
    if (ok) privacyNotice.value = 'Папка добавлена в приватные. Исключение действует до явного удаления из списка.'
    return ok
  }

  async function removePrivateFolder(path: string): Promise<boolean> {
    const ok = await privacyAction((id, revision) => api.removePrivateFolder(id, path, revision))
    if (ok) privacyNotice.value = 'Правило приватности удалено. Состав следующего экспорта изменится только после нового просмотра.'
    return ok
  }

  async function rebindPrivateFolder(path: string): Promise<boolean> {
    const ok = await privacyAction((id, revision) => api.rebindPrivateFolder(id, path, revision))
    if (ok) privacyNotice.value = 'Папка привязана заново. Проверьте состав перед следующим экспортом.'
    return ok
  }

  async function resetPrivacySettings(): Promise<boolean> {
    const ok = await privacyAction(id => api.resetPrivacy(id, true))
    if (ok) privacyNotice.value = 'Список приватных папок очищен.'
    return ok
  }

  function setTaskError(current: ExportTaskView, id: string, epoch: number) {
    if (sessionId.value !== id || epoch !== flowEpoch) return false
    task.value = current
    if (current.plan) plan.value = current.plan
    if (current.result) result.value = current.result
    if (current.error) {
      flowError.value = current.error.message
      flowErrorCode.value = current.error.code
    }
    return true
  }

  async function pollTask(id: string, initial: ExportTaskView, epoch: number): Promise<void> {
    let current = initial
    if (!setTaskError(current, id, epoch)) return
    const poll = (async () => {
      while (current.state === 'running') {
        await sleep(50)
        if (sessionId.value !== id || epoch !== flowEpoch) return
        try {
          current = await api.exportTaskStatus(id, current.id)
        } catch (reason) {
          if (sessionId.value !== id || epoch !== flowEpoch) return
          flowError.value = explanation(reason)
          flowErrorCode.value = errorCode(reason)
          return
        }
        if (!setTaskError(current, id, epoch)) return
      }
      if (current.plan) plan.value = current.plan
      if (current.result) result.value = current.result
    })()
    activePoll = poll
    try {
      await poll
    } finally {
      if (activePoll === poll) activePoll = undefined
    }
  }

  async function prepareNote(input: NoteExportStart): Promise<void> {
    const id = sessionId.value
    if (!id) return
    resetFlow()
    const epoch = flowEpoch
    try {
      const started = await api.beginNoteExport({
        sessionId: id, fileId: input.fileId, format: input.format,
        destinationId: input.destinationId ?? '', dirty: input.dirty,
      } as app.ExportNoteRequest)
      if (sessionId.value !== id || epoch !== flowEpoch) return
      await pollTask(id, started, epoch)
    } catch (reason) {
      if (sessionId.value !== id || epoch !== flowEpoch) return
      flowError.value = explanation(reason)
      flowErrorCode.value = errorCode(reason)
    }
  }

  async function prepareSite(input: SiteExportStart): Promise<void> {
    const id = sessionId.value
    if (!id) return
    resetFlow()
    const epoch = flowEpoch
    try {
      const started = await api.beginSiteExport({
        sessionId: id, root: input.root, includeDirIds: input.includeDirIds, excludeDirIds: input.excludeDirIds,
        includeNoteIds: input.includeNoteIds, excludeNoteIds: input.excludeNoteIds, destinationId: input.destinationId,
      } as app.ExportSiteRequest)
      if (sessionId.value !== id || epoch !== flowEpoch) return
      await pollTask(id, started, epoch)
    } catch (reason) {
      if (sessionId.value !== id || epoch !== flowEpoch) return
      flowError.value = explanation(reason)
      flowErrorCode.value = errorCode(reason)
    }
  }

  async function chooseNoteDestination(fileId: string, format: string): Promise<DestinationChoice | undefined> {
    const id = sessionId.value
    if (!id) return undefined
    try {
      return await api.chooseNoteExportDestination(id, fileId, format)
    } catch (reason) {
      if (sessionId.value === id) {
        flowError.value = explanation(reason)
        flowErrorCode.value = errorCode(reason)
      }
      return undefined
    }
  }

  async function chooseSiteDestination(): Promise<DestinationChoice | undefined> {
    const id = sessionId.value
    if (!id) return undefined
    try {
      return await api.chooseSiteExportDestination(id)
    } catch (reason) {
      if (sessionId.value === id) {
        flowError.value = explanation(reason)
        flowErrorCode.value = errorCode(reason)
      }
      return undefined
    }
  }

  async function confirm(): Promise<void> {
    const id = sessionId.value
    const currentPlan = plan.value
    if (!id || !currentPlan || running.value) return
    flowError.value = ''
    flowErrorCode.value = ''
    result.value = undefined
    const epoch = flowEpoch
    try {
      const started = await api.confirmExportPlan(id, currentPlan.id)
      if (sessionId.value !== id || epoch !== flowEpoch) return
      await pollTask(id, started, epoch)
    } catch (reason) {
      if (sessionId.value !== id || epoch !== flowEpoch) return
      flowError.value = explanation(reason)
      flowErrorCode.value = errorCode(reason)
    }
  }

  async function retry(): Promise<void> {
    const id = sessionId.value
    const currentPlan = plan.value
    if (!id || !currentPlan || running.value) return
    flowError.value = ''
    flowErrorCode.value = ''
    result.value = undefined
    const epoch = flowEpoch
    const previousPlan = currentPlan
    try {
      const started = await api.retryExportPlan(id, currentPlan.id)
      if (sessionId.value !== id || epoch !== flowEpoch) return
      await pollTask(id, started, epoch)
    } catch (reason) {
      if (sessionId.value !== id || epoch !== flowEpoch) return
      flowError.value = explanation(reason)
      flowErrorCode.value = errorCode(reason)
      plan.value = previousPlan
    }
  }

  async function skip(issueIds: string[]): Promise<boolean> {
    const id = sessionId.value
    const currentPlan = plan.value
    if (!id || !currentPlan || !issueIds.length || running.value) return false
    flowError.value = ''
    flowErrorCode.value = ''
    try {
      const updated = await api.skipExportIssues(id, currentPlan.id, issueIds)
      if (sessionId.value !== id) return false
      plan.value = updated
      task.value = undefined
      result.value = undefined
      flowEpoch++
      return true
    } catch (reason) {
      if (sessionId.value !== id) return false
      flowError.value = explanation(reason)
      flowErrorCode.value = errorCode(reason)
      return false
    }
  }

  async function cancelCurrent(): Promise<void> {
    const id = sessionId.value
    const current = task.value
    if (!id || !current || current.state !== 'running') return
    try {
      await api.cancelExportTask(id, current.id)
    } catch (reason) {
      if (sessionId.value === id) {
        flowError.value = explanation(reason)
        flowErrorCode.value = errorCode(reason)
      }
    }
    if (activePoll) {
      try {
        await activePoll
      } catch {
        // poll errors are already reflected in flowError
      }
    }
  }

  return {
    sessionId, privacy, privacyLoading, privacyBusy, privacyError, privacyErrorCode, privacyNotice,
    plan, task, result, flowError, flowErrorCode, planStale, running,
    bind, reset, loadPrivacy, resetFlow, discardFlow,
    addPrivateFolder, removePrivateFolder, rebindPrivateFolder, resetPrivacySettings,
    prepareNote, prepareSite, chooseNoteDestination, chooseSiteDestination,
    confirm, retry, skip, cancelCurrent,
  }
})
