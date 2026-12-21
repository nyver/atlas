import { ref } from 'vue'
import { defineStore } from 'pinia'
import { BridgeError, bindings, call, explanation, type app } from '../../bridge'

export type RefactorStatus = 'idle' | 'loading' | 'ready' | 'applying' | 'result' | 'conflict'

export interface RefactorFileView {
  path: string
  revision: string
  state: string
  reason?: string
  editCount: number
}

export interface RefactorCreateView {
  path: string
  content: string
  revision?: string
  state: string
  reason?: string
}

export interface RefactorIssueView {
  sourcePath: string
  line: number
  raw: string
  message: string
  reason: string
}

export interface RefactorPlanView {
  planId: string
  operation: string
  files: RefactorFileView[]
  create?: RefactorCreateView
  issues?: RefactorIssueView[]
  targetDir?: string
  fileCount: number
  readyCount: number
  unavailableCount: number
  editCount: number
}

export interface RefactorSourceInput {
  nodeId?: string
  path?: string
  revision?: string
}

export interface RefactorFixInput {
  sourcePath: string
  line: number
  raw: string
  wiki?: boolean
  relation?: string
  newTarget: string
}

export interface RefactorPreviewInput {
  operation: string
  pattern?: string
  replacement?: string
  oldTag?: string
  newTag?: string
  path?: string
  headingLine?: number
  oldHeading?: string
  newHeading?: string
  paths?: string[]
  property?: string
  value?: string
  remove?: boolean
  fixes?: RefactorFixInput[]
  nodeId?: string
  targetDirId?: string
  name?: string
  start?: number
  end?: number
  sources?: RefactorSourceInput[]
}

export interface RefactorDiffView {
  path: string
  diff: string
  offset: number
  limit: number
  totalLines: number
  nextOffset: number
  more: boolean
}

export interface RefactorSkippedView {
  path: string
  reason: string
}

export interface RefactorReportView {
  planId?: string
  operation: string
  state: string
  applied: string[]
  created?: string
  skipped: RefactorSkippedView[]
  failed?: RefactorSkippedView
  rolledBack: string[]
}

export interface BrokenLinkView {
  sourcePath: string
  revision: string
  line: number
  raw: string
  anchor?: string
  label?: string
  relation: string
  wiki: boolean
  state: string
}

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}

function asPlanView(value: unknown): RefactorPlanView | undefined {
  if (!record(value) || typeof value.planId !== 'string' || typeof value.operation !== 'string' || !Array.isArray(value.files)) return
  const files: RefactorFileView[] = []
  for (const item of value.files) {
    if (!record(item) || typeof item.path !== 'string' || typeof item.revision !== 'string' ||
      typeof item.state !== 'string' || typeof item.editCount !== 'number') return
    if (item.reason !== undefined && typeof item.reason !== 'string') return
    files.push(item as unknown as RefactorFileView)
  }
  if (!['fileCount', 'readyCount', 'unavailableCount', 'editCount'].every(key =>
    typeof value[key] === 'number' && Number.isSafeInteger(value[key]))) return
  const view = { ...(value as unknown as RefactorPlanView), files }
  if (view.create !== undefined) {
    const create = value.create
    if (!record(create) || typeof create.path !== 'string' || typeof create.content !== 'string' ||
      typeof create.state !== 'string') return
    if (create.reason !== undefined && typeof create.reason !== 'string') return
    view.create = create as unknown as RefactorCreateView
  }
  if (view.issues !== undefined) {
    if (!Array.isArray(value.issues)) return
    const issues: RefactorIssueView[] = []
    for (const item of value.issues) {
      if (!record(item) || typeof item.sourcePath !== 'string' || typeof item.line !== 'number' ||
        typeof item.raw !== 'string' || typeof item.message !== 'string' || typeof item.reason !== 'string') return
      issues.push(item as unknown as RefactorIssueView)
    }
    view.issues = issues
  }
  return view
}

function asDiffPage(value: unknown): RefactorDiffView | undefined {
  if (!record(value) || typeof value.path !== 'string' || typeof value.diff !== 'string' ||
    !['offset', 'limit', 'totalLines', 'nextOffset'].every(key => typeof value[key] === 'number') ||
    typeof value.more !== 'boolean') return
  return value as unknown as RefactorDiffView
}

function asReport(value: unknown): RefactorReportView | undefined {
  if (!record(value) || typeof value.operation !== 'string' || typeof value.state !== 'string' ||
    !Array.isArray(value.applied) || !Array.isArray(value.skipped) || !Array.isArray(value.rolledBack)) return
  if (value.failed !== undefined && !record(value.failed)) return
  return value as unknown as RefactorReportView
}

export const useRefactor = defineStore('refactor', () => {
  const plan = ref<RefactorPlanView>()
  const planId = ref('')
  const status = ref<RefactorStatus>('idle')
  const report = ref<RefactorReportView>()
  const error = ref('')
  const diffPath = ref('')
  const diffText = ref('')
  const diffTotal = ref(0)
  const diffNextOffset = ref(0)
  const diffMore = ref(false)
  const diffLoading = ref(false)
  const diffError = ref('')
  let previewSequence = 0
  let diffSequence = 0

  function clearDiff() {
    diffSequence++
    diffPath.value = ''
    diffText.value = ''
    diffTotal.value = 0
    diffNextOffset.value = 0
    diffMore.value = false
    diffLoading.value = false
    diffError.value = ''
  }

  function reset() {
    previewSequence++
    plan.value = undefined
    planId.value = ''
    status.value = 'idle'
    report.value = undefined
    error.value = ''
    clearDiff()
  }

  async function preview(sessionId: string, request: RefactorPreviewInput): Promise<boolean> {
    const sequence = ++previewSequence
    const previous = planId.value
    planId.value = ''
    plan.value = undefined
    report.value = undefined
    error.value = ''
    clearDiff()
    status.value = 'loading'
    if (previous) {
      try {
        await call(() => bindings.RefactorCancel({ sessionId, planId: previous }))
      } catch {
        // The old plan may already be gone; the preview request below is independent.
      }
    }
    try {
      const value: unknown = await call(() => bindings.RefactorPreview({ ...request, sessionId } as app.RefactorPreviewRequest))
      if (sequence !== previewSequence) return false
      const view = asPlanView(value)
      if (!view) throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполный план рефакторинга.', true)
      plan.value = view
      planId.value = view.planId
      status.value = 'ready'
      return true
    } catch (reason) {
      if (sequence !== previewSequence) return false
      error.value = explanation(reason)
      status.value = 'idle'
      return false
    }
  }

  async function loadDiff(sessionId: string, path: string, offset = 0, limit = 2000): Promise<boolean> {
    if (!planId.value) return false
    const sequence = ++diffSequence
    if (offset === 0 || path !== diffPath.value) {
      diffPath.value = path
      diffText.value = ''
      diffTotal.value = 0
      diffMore.value = false
    }
    diffLoading.value = true
    diffError.value = ''
    try {
      const value: unknown = await call(() => bindings.RefactorDiff({
        sessionId, planId: planId.value, path, offset, limit,
      } as app.RefactorDiffRequest))
      if (sequence !== diffSequence) return false
      const page = asDiffPage(value)
      if (!page) throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполный diff рефакторинга.', true)
      diffText.value = offset === 0 ? page.diff : (diffText.value && page.diff ? diffText.value + '\n' + page.diff : diffText.value + page.diff)
      diffTotal.value = page.totalLines
      diffNextOffset.value = page.nextOffset
      diffMore.value = page.more
      return true
    } catch (reason) {
      if (sequence !== diffSequence) return false
      diffError.value = explanation(reason)
      return false
    } finally {
      if (sequence === diffSequence) diffLoading.value = false
    }
  }

  async function loadMoreDiff(sessionId: string): Promise<boolean> {
    return loadDiff(sessionId, diffPath.value, diffNextOffset.value)
  }

  async function apply(sessionId: string, exclude: string[] = []): Promise<boolean> {
    if (!planId.value || status.value === 'applying') return false
    status.value = 'applying'
    error.value = ''
    try {
      const value: unknown = await call(() => bindings.RefactorApply({ sessionId, planId: planId.value, exclude } as app.RefactorApplyRequest))
      const result = asReport(value)
      if (!result) throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполный отчёт рефакторинга.', true)
      report.value = result
      if (result.state === 'applied') {
        planId.value = ''
        status.value = 'result'
      } else if (result.state === 'partial') {
        status.value = 'conflict'
      } else {
        planId.value = ''
        status.value = 'result'
      }
      return true
    } catch (reason) {
      error.value = explanation(reason)
      status.value = 'ready'
      return false
    }
  }

  async function resume(sessionId: string, fromPath = '', exclude: string[] = []): Promise<boolean> {
    if (!planId.value || status.value === 'applying') return false
    status.value = 'applying'
    error.value = ''
    try {
      const value: unknown = await call(() => bindings.RefactorResume({
        sessionId, planId: planId.value, fromPath, exclude,
      } as app.RefactorResumeRequest))
      const result = asReport(value)
      if (!result) throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполный отчёт рефакторинга.', true)
      report.value = result
      if (result.state === 'applied') {
        planId.value = ''
        status.value = 'result'
      } else if (result.state === 'partial') {
        status.value = 'conflict'
      } else {
        planId.value = ''
        status.value = 'result'
      }
      return true
    } catch (reason) {
      error.value = explanation(reason)
      status.value = 'ready'
      return false
    }
  }

  async function rollback(sessionId: string): Promise<boolean> {
    if (!planId.value || status.value === 'applying') return false
    status.value = 'applying'
    error.value = ''
    try {
      const value: unknown = await call(() => bindings.RefactorRollback({ sessionId, planId: planId.value } as app.RefactorPlanRequest))
      const result = asReport(value)
      if (!result) throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполный отчёт отката.', true)
      report.value = result
      planId.value = ''
      status.value = 'result'
      return true
    } catch (reason) {
      error.value = explanation(reason)
      status.value = 'conflict'
      return false
    }
  }

  async function discard(sessionId: string) {
    const activePlan = planId.value
    reset()
    if (activePlan) {
      try {
        await call(() => bindings.RefactorCancel({ sessionId, planId: activePlan }))
      } catch {
        // Closing a dialog must not surface cancellation errors for an expired plan.
      }
    }
  }

  return {
    plan, planId, status, report, error,
    diffPath, diffText, diffTotal, diffNextOffset, diffMore, diffLoading, diffError,
    reset, preview, loadDiff, loadMoreDiff, apply, resume, rollback, discard, clearDiff,
  }
})
