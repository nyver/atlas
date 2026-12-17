import * as bindings from '../../wailsjs/go/app/App'
import type { index } from '../../wailsjs/go/models'
import { EventsOn } from '../../wailsjs/runtime/runtime'

export { bindings }
export type { app, assistant, gitversion, index, session, vault } from '../../wailsjs/go/models'

export class BridgeError extends Error {
  constructor(readonly code: string, message: string, readonly retryable = false) {
    super(message)
  }
}

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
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

export function onClose(callback: () => void): () => void {
  if (!('runtime' in window)) return () => {}
  return EventsOn('workspace.close', callback)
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
