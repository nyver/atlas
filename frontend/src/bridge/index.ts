import * as bindings from '../../wailsjs/go/app/App'
import type { app, index, session } from '../../wailsjs/go/models'
import { EventsOn } from '../../wailsjs/runtime/runtime'

export { bindings }
export type { app, assistant, bases, gitversion, index, session, vault } from '../../wailsjs/go/models'

export class BridgeError extends Error {
  constructor(readonly code: string, message: string, readonly retryable = false) {
    super(message)
  }
}

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}

export type AutoCommitOutcome = Pick<app.AutoCommitStatus, 'status' | 'oid' | 'staged' | 'failure'>

export function autoCommitOutcome(value: unknown): AutoCommitOutcome | undefined {
  if (!record(value)) return
  const { status, oid, staged, failure } = value
  if (typeof status !== 'string' || !['pending', 'committed', 'skipped', 'failed', 'uncertain'].includes(status) ||
    (status === 'committed' && (typeof oid !== 'string' || !/^(?:[0-9a-f]{40}|[0-9a-f]{64})$/.test(oid))) ||
    (oid !== undefined && typeof oid !== 'string') || (staged !== undefined && typeof staged !== 'boolean')) return
  if (failure === undefined) return { status, oid, staged }
  if (record(failure) && typeof failure.code === 'string' && typeof failure.message === 'string' && typeof failure.retryable === 'boolean') {
    return { status, oid, staged, failure: { code: failure.code, message: failure.message, retryable: failure.retryable } }
  }
}

export async function call<T>(request: () => Promise<{ value?: T }>): Promise<T> {
  let envelope: unknown
  try {
    envelope = await request()
  } catch {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Связь с приложением прервалась.', true)
  }
  if (record(envelope)) {
    if (envelope.ok === true && record(envelope.value)) {
      return envelope.value as T
    }
    if (envelope.ok === false && record(envelope.error)) {
      const { code, message, retryable } = envelope.error
      if (typeof code === 'string' && typeof message === 'string' && typeof retryable === 'boolean') {
        throw new BridgeError(code, message, retryable)
      }
    }
  }
  throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполный ответ.', true)
}

export function explanation(error: unknown): string {
  return error instanceof BridgeError ? error.message : 'Операцию не удалось завершить.'
}

function stringArray(value: unknown): value is string[] {
  return Array.isArray(value) && value.every(item => typeof item === 'string')
}

export async function previewForget(vaultId: string): Promise<app.ForgetPreview> {
  const value: unknown = await call(() => bindings.PreviewForget({ vaultId }))
  if (record(value) && value.vaultId === vaultId && typeof value.name === 'string' &&
    typeof value.confirmationId === 'string' && stringArray(value.drafts) && stringArray(value.recovery) &&
    typeof value.unreadable === 'number' && Number.isSafeInteger(value.unreadable) &&
    typeof value.forgetPending === 'boolean' && typeof value.filesRemain === 'boolean' &&
    typeof value.credentialsRemain === 'boolean') {
    return value as unknown as app.ForgetPreview
  }
  throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполный просмотр очистки.', true)
}

export async function confirmForget(request: app.ForgetRequest): Promise<session.ForgetResult> {
  const value: unknown = await call(() => bindings.ForgetVault(request))
  if (record(value) && typeof value.complete === 'boolean' && stringArray(value.remaining)) {
    return { complete: value.complete, remaining: value.remaining }
  }
  throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение не подтвердило результат очистки.', true)
}

export async function diagnosticSnapshot(sessionId: string): Promise<app.DiagnosticSnapshot> {
  const value: unknown = await call(() => bindings.Diagnostics({ sessionId }))
  if (record(value) && typeof value.application === 'string' &&
    typeof value.cacheBytes === 'number' && typeof value.renderPending === 'number' && stringArray(value.warnings) &&
    Array.isArray(value.engines) && value.engines.every((engine: unknown) =>
      record(engine) && typeof engine.name === 'string' && typeof engine.state === 'string' &&
      (engine.version === undefined || typeof engine.version === 'string')) &&
    isDiagnosticIndex(value.index)) {
    return value as unknown as app.DiagnosticSnapshot
  }
  throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполные данные диагностики.', true)
}

function isDiagnosticIndex(value: unknown): boolean {
  return record(value) && typeof value.lastSuccess === 'string' && typeof value.code === 'string' &&
    ['indexed', 'stale', 'skipped', 'failed', 'pending', 'bytes'].every(key => typeof value[key] === 'number') &&
    Array.isArray(value.issues) && value.issues.every((issue: unknown) =>
      record(issue) && typeof issue.reason === 'string' && (issue.path === undefined || typeof issue.path === 'string'))
}

export async function diagnosticReport(sessionId: string, includePaths: boolean): Promise<app.DiagnosticReport> {
  const value: unknown = await call(() => bindings.PrepareDiagnosticReport({ sessionId, includePaths }))
  if (record(value) && typeof value.id === 'string' && typeof value.text === 'string') {
    return { id: value.id, text: value.text }
  }
  throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполный отчёт.', true)
}

export function onClose(callback: () => void): () => void {
  if (!('runtime' in window)) return () => {}
  return EventsOn('workspace.close', callback)
}

export interface AutoCommitEvent {
  sessionId: string
  operationId?: string
  path: string
  outcome: AutoCommitOutcome
}

export function onAutoCommit(callback: (event: AutoCommitEvent) => void): () => void {
  if (!('runtime' in window)) return () => {}
  return EventsOn('git.autocommit', (value: unknown) => {
    if (!record(value) || typeof value.sessionId !== 'string' || typeof value.path !== 'string' ||
      (value.operationId !== undefined && typeof value.operationId !== 'string')) return
    const outcome = autoCommitOutcome(value.outcome)
    if (!outcome) return
    callback({
      sessionId: value.sessionId,
      operationId: typeof value.operationId === 'string' ? value.operationId : undefined,
      path: value.path,
      outcome,
    })
  })
}

function isIndexStatus(value: unknown): value is index.Status {
  return record(value) && typeof value.jobId === 'string' && typeof value.state === 'string' &&
    typeof value.code === 'string' && typeof value.available === 'boolean' &&
    typeof value.running === 'boolean' && typeof value.partial === 'boolean' &&
    ['scanned', 'indexed', 'skipped', 'failed', 'seq', 'generation'].every(key =>
      typeof value[key] === 'number' && Number.isSafeInteger(value[key]))
}

export function onIndex(callback: (sessionId: string, value: index.Status) => void): () => void {
  if (!('runtime' in window)) return () => {}
  const subscriptions = ['index.progress', 'index.ready', 'job.failed'].map(topic =>
    EventsOn(topic, (event: unknown) => {
      if (record(event) && typeof event.sessionId === 'string' && isIndexStatus(event.data)) {
        callback(event.sessionId, event.data)
      }
    }),
  )
  return () => subscriptions.forEach(unsubscribe => unsubscribe())
}

export interface CaptureHotkeyEvent {
  sessionId: string
  seq: number
}

export function onCaptureHotkey(callback: (event: CaptureHotkeyEvent) => void): () => void {
  if (!('runtime' in window)) return () => {}
  return EventsOn('capture.hotkey', (value: unknown) => {
    if (!record(value) || typeof value.sessionId !== 'string' || value.sessionId.length === 0 ||
      typeof value.seq !== 'number' || !Number.isSafeInteger(value.seq) || value.seq <= 0) return
    callback({ sessionId: value.sessionId, seq: value.seq })
  })
}

export interface AnswerEvent {
  sessionId: string
  requestId: string
  seq: number
  topic: 'answer.delta' | 'answer.done'
  text: string
}

export function onAnswer(callback: (event: AnswerEvent) => void): () => void {
  if (!('runtime' in window)) return () => {}
  const subscriptions = (['answer.delta', 'answer.done'] as const).map(topic =>
    EventsOn(topic, (value: unknown) => {
      if (record(value) && value.topic === topic && typeof value.sessionId === 'string' &&
        typeof value.jobId === 'string' && typeof value.seq === 'number' &&
        Number.isSafeInteger(value.seq) && value.seq > 0 && record(value.data)) {
        const text = value.data.text
        if (topic === 'answer.delta' && typeof text !== 'string') return
        callback({ sessionId: value.sessionId, requestId: value.jobId, seq: value.seq, topic, text: typeof text === 'string' ? text : '' })
      }
    }),
  )
  return () => subscriptions.forEach(unsubscribe => unsubscribe())
}
