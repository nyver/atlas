import * as child from '../../wailsjs/go/editorwindow/Facade'
import type { editorwindow } from '../../wailsjs/go/models'
import { EventsOn } from '../../wailsjs/runtime/runtime'
import { BridgeError, call } from './index'

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}

export async function editorWindowInfo(): Promise<editorwindow.EditorInfo> {
  const value: unknown = await call(() => child.GetInfo())
  if (record(value) && typeof value.windowId === 'string' && typeof value.sessionId === 'string' &&
    typeof value.documentId === 'string' && typeof value.fileId === 'string' &&
    typeof value.path === 'string' && typeof value.title === 'string' &&
    typeof value.revision === 'string' && typeof value.editSeq === 'number' &&
    typeof value.dirty === 'boolean' && typeof value.readOnly === 'boolean' && typeof value.text === 'string') {
    return value as unknown as editorwindow.EditorInfo
  }
  throw new BridgeError('BRIDGE_UNAVAILABLE', 'Окно редактора не вернуло сведения о документе.', true)
}

export async function editorWindowApply(change: editorwindow.ChangeBatch): Promise<editorwindow.Ack> {
  const value: unknown = await call(() => child.ApplyChange(change))
  if (record(value) && typeof value.windowId === 'string' && typeof value.documentId === 'string' &&
    typeof value.actionId === 'string' && typeof value.editSeq === 'number' &&
    typeof value.accepted === 'boolean') {
    return value as unknown as editorwindow.Ack
  }
  throw new BridgeError('BRIDGE_UNAVAILABLE', 'Основное окно вернуло неполное подтверждение.', true)
}

export async function editorWindowSnapshot(request: editorwindow.SnapshotRequest): Promise<editorwindow.Snapshot> {
  const value: unknown = await call(() => child.RequestSnapshot(request))
  return validateSnapshot(value)
}

export async function editorWindowHistory(request: editorwindow.HistoryRequest): Promise<editorwindow.Snapshot> {
  const value: unknown = await call(() => child.History(request))
  return validateSnapshot(value)
}

export interface EditorWindowInputRequest {
  windowId: string
  documentId: string
  actionId: string
  reason?: string
}

export async function editorWindowReplyInput(state: editorwindow.InputState): Promise<void> {
  await call(() => child.ReplyInputState(state))
}

export async function editorWindowReportGeometry(geometry: editorwindow.Geometry): Promise<void> {
  await call(() => child.ReportGeometry(geometry))
}

export function onEditorWindowInputRequest(callback: (request: EditorWindowInputRequest) => void): () => void {
  if (!('runtime' in window)) return () => {}
  return EventsOn('editorwindow.inputRequest', (value: unknown) => {
    if (record(value) && typeof value.windowId === 'string' && typeof value.documentId === 'string' &&
      typeof value.actionId === 'string' && value.actionId.length > 0 &&
      (value.reason === undefined || typeof value.reason === 'string')) {
      callback(value as unknown as EditorWindowInputRequest)
    }
  })
}

export async function editorWindowSave(request: editorwindow.SaveRequest): Promise<editorwindow.SaveResult> {
  const value: unknown = await call(() => child.Save(request))
  if (record(value) && typeof value.windowId === 'string' && typeof value.documentId === 'string' &&
    typeof value.actionId === 'string' && typeof value.revision === 'string' &&
    typeof value.editSeq === 'number' && typeof value.saved === 'boolean') {
    return value as unknown as editorwindow.SaveResult
  }
  throw new BridgeError('BRIDGE_UNAVAILABLE', 'Основное окно вернуло неполный результат сохранения.', true)
}

function validateSnapshot(value: unknown): editorwindow.Snapshot {
  if (record(value) && typeof value.windowId === 'string' && typeof value.documentId === 'string' &&
    typeof value.revision === 'string' && typeof value.editSeq === 'number' &&
    typeof value.dirty === 'boolean' && (value.text === undefined || typeof value.text === 'string') &&
    (value.error === undefined || typeof value.error === 'string')) {
    return value as unknown as editorwindow.Snapshot
  }
  throw new BridgeError('BRIDGE_UNAVAILABLE', 'Основное окно вернуло неполный снимок документа.', true)
}

export function onEditorWindowState(callback: (snapshot: editorwindow.Snapshot) => void): () => void {
  if (!('runtime' in window)) return () => {}
  return EventsOn('editorwindow.state', (value: unknown) => {
    try {
      callback(validateSnapshot(value))
    } catch {
      // Ignore malformed state events from a stale or foreign window.
    }
  })
}

export function onEditorWindowClosed(callback: (windowId: string) => void): () => void {
  if (!('runtime' in window)) return () => {}
  return EventsOn('editorwindow.closed', (value: unknown) => {
    if (record(value) && typeof value.windowId === 'string') callback(value.windowId)
  })
}
