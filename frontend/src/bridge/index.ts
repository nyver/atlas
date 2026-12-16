import * as bindings from '../../wailsjs/go/app/App'
import { EventsOn } from '../../wailsjs/runtime/runtime'

export { bindings }
export type { app, session, vault } from '../../wailsjs/go/models'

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
