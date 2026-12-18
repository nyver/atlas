import { onBeforeUnmount } from 'vue'
import { bindings, BridgeError, call, type app } from '../../bridge'

export function useOverviewRead() {
  let pending: app.OverviewRequest | undefined

  function stop() {
    const request = pending
    pending = undefined
    if (request) void call(() => bindings.CancelOverview(request)).catch(() => undefined)
  }

  async function run<T>(
    sessionId: string,
    load: (req: app.OverviewRequest) => Promise<T>,
    accept: (result: T) => void,
    report: (reason: unknown) => void,
  ) {
    stop()
    const request = { sessionId, requestId: crypto.randomUUID() }
    pending = request
    try {
      const result = await load(request)
      if (pending === request) accept(result)
    } catch (reason) {
      if (pending === request) report(reason)
    } finally {
      if (pending === request) pending = undefined
    }
  }

  onBeforeUnmount(stop)
  return { run, stop }
}

export function record(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}

export function fields(value: unknown, ...keys: string[]): value is Record<string, unknown> {
  return record(value) && keys.every(key => typeof value[key] === 'string')
}

export function whole(value: unknown): boolean {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0
}

export function snapshot(value: unknown): value is Record<string, unknown> {
  return record(value) && whole(value.generation) && typeof value.partial === 'boolean'
}

export function invalidOverview(): never {
  throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполные данные индекса.', true)
}
