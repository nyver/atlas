import { reactive } from 'vue'
import type { vault } from '../../bridge'

export type DropStatus = 'idle' | 'loading' | 'valid' | 'invalid'

export interface DropState {
  sourceId: string
  sourcePath: string
  targetId: string
  targetPath: string
  status: DropStatus
  reason: string
  message: string
  linkCount: number
}

export type PreviewFetcher = (source: vault.Node, target: vault.Node, signal: AbortSignal) => Promise<vault.MovePreview>

export interface DropDependencies {
  preview: PreviewFetcher
  move: (source: vault.Node, targetDirId: string) => Promise<boolean>
  invalidReason: (source: vault.Node, target: vault.Node) => string
  describeError: (reason: unknown) => string
}

export function joinDropPath(directory: string, name: string): string {
  const clean = directory.replace(/\\/g, '/').replace(/\/+$/, '')
  return !clean || clean === '.' ? name : `${clean}/${name}`
}

function normalizePath(value: string): string {
  return value.replace(/\\/g, '/').replace(/^\.\//, '').replace(/\/+$/, '').toLowerCase()
}

function baseName(value: string): string {
  const clean = value.replace(/\\/g, '/')
  const at = clean.lastIndexOf('/')
  return at < 0 ? clean : clean.slice(at + 1)
}

// dropInvalidReason implements the local part of target validation: a drop is
// accepted only into another directory whose destination path is free.
export function dropInvalidReason(source: vault.Node, target: vault.Node, occupied: ReadonlySet<string>): string {
  if (target.kind !== 'directory') return 'not-directory'
  const sourcePath = normalizePath(source.path)
  const targetPath = normalizePath(target.path)
  if (targetPath === sourcePath || targetPath.startsWith(sourcePath + '/')) return 'own-subtree'
  const destination = normalizePath(joinDropPath(target.path, source.name || baseName(source.path)))
  if (destination === sourcePath) return 'same-parent'
  if (occupied.has(destination)) return 'occupied'
  return ''
}

// createMovePreviewGate deduplicates in-flight requests for the same target
// and aborts older requests when the hovered target changes or the gesture ends.
export function createMovePreviewGate(fetchPreview: PreviewFetcher) {
  let sequence = 0
  let active: AbortController | undefined
  let pendingKey = ''
  let pending: Promise<vault.MovePreview | undefined> | undefined

  function cancel() {
    sequence++
    pendingKey = ''
    pending = undefined
    active?.abort()
    active = undefined
  }

  function request(source: vault.Node, target: vault.Node): Promise<vault.MovePreview | undefined> {
    const key = source.id + '\0' + target.id
    if (pending && pendingKey === key) return pending
    active?.abort()
    const controller = new AbortController()
    active = controller
    const token = ++sequence
    pendingKey = key
    const task = (async () => {
      try {
        const result = await fetchPreview(source, target, controller.signal)
        if (token !== sequence || controller.signal.aborted) return undefined
        return result
      } catch (error) {
        if (token !== sequence || controller.signal.aborted) return undefined
        throw error
      } finally {
        if (token === sequence) {
          pendingKey = ''
          pending = undefined
          active = undefined
        }
      }
    })()
    pending = task
    return task
  }

  return { request, cancel }
}

export function createDropController(deps: DropDependencies) {
  const state = reactive<DropState>({
    sourceId: '', sourcePath: '', targetId: '', targetPath: '',
    status: 'idle', reason: '', message: '', linkCount: 0,
  })
  const gate = createMovePreviewGate((source, target, signal) => deps.preview(source, target, signal))
  let current: vault.Node | undefined
  let gesture = 0
  let dropping = false

  function update(patch: Partial<DropState>) {
    Object.assign(state, patch)
  }

  function reset() {
    current = undefined
    update({
      sourceId: '', sourcePath: '', targetId: '', targetPath: '',
      status: 'idle', reason: '', message: '', linkCount: 0,
    })
  }

  function start(node: vault.Node) {
    gesture++
    gate.cancel()
    current = node
    update({
      sourceId: node.id, sourcePath: node.path, targetId: '', targetPath: '',
      status: 'idle', reason: '', message: '', linkCount: 0,
    })
  }

  async function hover(target: vault.Node): Promise<void> {
    const source = current
    if (!source) return
    const localReason = deps.invalidReason(source, target)
    if (localReason) {
      gesture++
      gate.cancel()
      update({
        targetId: target.id, targetPath: target.path, status: 'invalid',
        reason: localReason, message: '', linkCount: 0,
      })
      return
    }
    if (state.targetId === target.id && (state.status === 'valid' || state.status === 'loading')) return
    const activeGesture = gesture
    update({
      targetId: target.id, targetPath: target.path, status: 'loading',
      reason: '', message: '', linkCount: 0,
    })
    try {
      const result = await gate.request(source, target)
      if (activeGesture !== gesture || state.targetId !== target.id || state.sourceId !== source.id) return
      if (!result) return
      update({ status: 'valid', reason: '', message: '', linkCount: result.linkCount })
    } catch (error) {
      if (activeGesture !== gesture || state.targetId !== target.id || state.sourceId !== source.id) return
      update({
        status: 'invalid', reason: 'preview', message: deps.describeError(error), linkCount: 0,
      })
    }
  }

  function leave(target?: vault.Node) {
    if (!current) return
    if (target && state.targetId !== target.id) return
    gesture++
    gate.cancel()
    update({
      targetId: '', targetPath: '', status: 'idle', reason: '', message: '', linkCount: 0,
    })
  }

  function cancel() {
    gesture++
    gate.cancel()
    reset()
  }

  async function drop(target: vault.Node): Promise<boolean> {
    const source = current
    if (!source) return false
    dropping = true
    try {
      const reason = deps.invalidReason(source, target)
      if (reason) {
        update({
          targetId: target.id, targetPath: target.path, status: 'invalid',
          reason, message: '', linkCount: 0,
        })
        return false
      }
      if (state.targetId === target.id && state.status === 'invalid') return false
      if (state.targetId !== target.id || state.status === 'idle' || state.status === 'loading') {
        await hover(target)
        if (state.targetId !== target.id || state.status === 'invalid') return false
      }
      const activeGesture = gesture
      const ok = await deps.move(source, target.id)
      if (activeGesture === gesture) cancel()
      return ok
    } finally {
      dropping = false
    }
  }

  function end() {
    if (!dropping) cancel()
  }

  return { state, start, hover, leave, cancel, drop, end }
}
