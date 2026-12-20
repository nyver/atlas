import { bindings, BridgeError, call, type app, type vault } from '../../bridge'

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}

function stringArray(value: unknown): value is string[] {
  return Array.isArray(value) && value.every(item => typeof item === 'string')
}

function isFailure(value: unknown): boolean {
  return record(value) && typeof value.code === 'string' && typeof value.message === 'string' &&
    typeof value.retryable === 'boolean'
}

function isTemplateInfo(value: unknown): value is vault.TemplateInfo {
  return record(value) && typeof value.id === 'string' && typeof value.name === 'string' &&
    typeof value.title === 'string' && (value.source === 'builtin' || value.source === 'file') &&
    (value.path === undefined || typeof value.path === 'string') &&
    (value.revision === undefined || typeof value.revision === 'string')
}

function isTemplateInspection(value: unknown): boolean {
  return record(value) && stringArray(value.variables) && stringArray(value.yamlKeys) &&
    typeof value.usesSelection === 'boolean' && typeof value.usesDate === 'boolean' &&
    typeof value.usesName === 'boolean' && typeof value.usesFolder === 'boolean'
}

function isTemplateField(value: unknown): boolean {
  return record(value) && typeof value.key === 'string' && typeof value.value === 'string' &&
    typeof value.available === 'boolean' && (value.reason === undefined || typeof value.reason === 'string')
}

function isNoteResult(value: unknown): value is vault.NoteResult {
  if (!record(value) || !record(value.node) || typeof value.node.id !== 'string' ||
    typeof value.node.path !== 'string' || typeof value.node.kind !== 'string' ||
    typeof value.node.name !== 'string' || typeof value.revision !== 'string' ||
    typeof value.created !== 'boolean') return false
  return true
}

function isNotesSettingsView(value: unknown): value is app.NotesSettingsView {
  if (!record(value) || !record(value.settings) || !record(value.hotkey)) return false
  const settings = value.settings
  const hotkey = value.hotkey
  return typeof settings.dailyMask === 'string' &&
    (settings.dailyTemplate === undefined || typeof settings.dailyTemplate === 'string') &&
    typeof settings.captureDestination === 'string' &&
    (settings.hotkey === undefined || typeof settings.hotkey === 'string') &&
    typeof hotkey.configured === 'string' && typeof hotkey.registered === 'boolean' &&
    (hotkey.problem === undefined || isFailure(hotkey.problem))
}

export interface PreparedTemplate {
  template: vault.TemplateInfo
  inspection: vault.TemplateInspection
  fields: vault.TemplateField[]
}

export async function listTemplates(sessionId: string): Promise<vault.TemplateInfo[]> {
  const value: unknown = await call(() => bindings.ListTemplates({ sessionId }))
  if (!Array.isArray(value) || !value.every(isTemplateInfo)) {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполный список шаблонов.', true)
  }
  return value
}

export async function prepareTemplate(
  sessionId: string,
  templateId: string,
  sourceText: string,
  expectedRevision?: string,
): Promise<PreparedTemplate> {
  const value: unknown = await call(() => bindings.PrepareTemplate({
    sessionId, templateId, sourceText, ...(expectedRevision ? { expectedRevision } : {}),
  }))
  if (!record(value) || !isTemplateInfo(value.template) || !isTemplateInspection(value.inspection) ||
    !Array.isArray(value.fields) || !value.fields.every(isTemplateField)) {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполные данные шаблона.', true)
  }
  return value as unknown as PreparedTemplate
}

export async function copyTemplate(
  sessionId: string,
  templateId: string,
  operationId: string,
  name = '',
): Promise<vault.NoteResult> {
  const value: unknown = await call(() => bindings.CopyTemplate({
    sessionId, templateId, operationId, ...(name ? { name } : {}),
  }))
  if (!isNoteResult(value)) {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение не подтвердило копию шаблона.', true)
  }
  return value
}

export interface CreateTemplateRequest {
  sessionId: string
  operationId: string
  templateId: string
  expectedRevision?: string
  parentPath: string
  name: string
  selection: string
  yamlValues: Record<string, string>
}

export async function createFromTemplate(request: CreateTemplateRequest): Promise<vault.NoteResult> {
  const value: unknown = await call(() => bindings.CreateFromTemplate(request))
  if (!isNoteResult(value)) {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение не подтвердило создание заметки.', true)
  }
  return value
}

export async function notesSettings(sessionId: string): Promise<app.NotesSettingsView> {
  const value: unknown = await call(() => bindings.NotesSettings({ sessionId }))
  if (!isNotesSettingsView(value)) {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполные настройки заметок.', true)
  }
  return value
}

export interface NotesSettingsInput {
  sessionId: string
  dailyMask: string
  dailyTemplate: string
  captureDestination: string
  hotkey: string
}

export async function setNotesSettings(input: NotesSettingsInput): Promise<app.NotesSettingsView> {
  const value: unknown = await call(() => bindings.SetNotesSettings(input))
  if (!isNotesSettingsView(value)) {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение не подтвердило настройки заметок.', true)
  }
  return value
}

export async function openToday(sessionId: string, operationId: string): Promise<vault.NoteResult> {
  const value: unknown = await call(() => bindings.OpenToday({ sessionId, operationId }))
  if (!isNoteResult(value)) {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение не подтвердило открытие дневной заметки.', true)
  }
  return value
}

function isCaptureTarget(value: unknown): value is vault.CaptureTarget {
  return record(value) && typeof value.destination === 'string' && typeof value.path === 'string' &&
    typeof value.exists === 'boolean' &&
    (value.fileId === undefined || typeof value.fileId === 'string') &&
    (value.revision === undefined || typeof value.revision === 'string')
}

export async function prepareCapture(sessionId: string, operationId: string, destination: string): Promise<vault.CaptureTarget> {
  const value: unknown = await call(() => bindings.PrepareCapture({ sessionId, operationId, destination }))
  if (!isCaptureTarget(value)) {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение не подтвердило назначение захвата.', true)
  }
  return value
}

export async function captureText(
  sessionId: string,
  operationId: string,
  destination: string,
  text: string,
  normalizeEol = '',
): Promise<vault.NoteResult> {
  const value: unknown = await call(() => bindings.CaptureText({
    sessionId, operationId, destination, text, ...(normalizeEol ? { normalizeEol } : {}),
  }))
  if (!isNoteResult(value)) {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение не подтвердило запись захвата.', true)
  }
  return value
}

export interface NoteOperationReceipt {
  fileId: string
  revision: string
  editSeq?: number
  indexState?: string
  path?: string
  created?: boolean
}

export interface NoteOperationOutcome {
  status: 'unknown' | 'saved' | 'failed' | 'uncertain'
  receipt?: NoteOperationReceipt
}

function isOperationReceipt(value: unknown): value is NoteOperationReceipt {
  if (!record(value) || typeof value.fileId !== 'string' || typeof value.revision !== 'string') return false
  if (value.editSeq !== undefined && typeof value.editSeq !== 'number') return false
  if (value.indexState !== undefined && typeof value.indexState !== 'string') return false
  if (value.path !== undefined && typeof value.path !== 'string') return false
  if (value.created !== undefined && typeof value.created !== 'boolean') return false
  return true
}

export async function noteOperation(sessionId: string, operationId: string): Promise<NoteOperationOutcome> {
  const value: unknown = await call(() => bindings.GetOperation({ sessionId, operationId }))
  if (!record(value) || !['unknown', 'saved', 'failed', 'uncertain'].includes(String(value.status))) {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполное состояние операции.', true)
  }
  if (value.receipt !== undefined && !isOperationReceipt(value.receipt)) {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполную квитанцию операции.', true)
  }
  return { status: value.status as NoteOperationOutcome['status'], receipt: value.receipt as NoteOperationReceipt | undefined }
}

export interface CaptureCall {
  pending: boolean
  sessionId?: string
  seq?: number
}

export async function captureCall(sessionId: string): Promise<CaptureCall> {
  const value: unknown = await call(() => bindings.CaptureCall({ sessionId }))
  if (!record(value) || typeof value.pending !== 'boolean') {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполный снимок ожидающего вызова.', true)
  }
  if (!value.pending) return { pending: false }
  if (typeof value.sessionId !== 'string' || typeof value.seq !== 'number' ||
    !Number.isSafeInteger(value.seq) || value.seq <= 0) {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло некорректный ожидающий вызов.', true)
  }
  return { pending: true, sessionId: value.sessionId, seq: value.seq }
}

export async function acknowledgeCapture(sessionId: string, seq: number): Promise<void> {
  const value: unknown = await call(() => bindings.AcknowledgeCapture({ sessionId, seq }))
  if (!record(value)) {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение не подтвердило получение вызова захвата.', true)
  }
}

export function noteResultFromReceipt(receipt: NoteOperationReceipt): vault.NoteResult | undefined {
  if (!receipt.fileId || !receipt.path || !receipt.revision) return undefined
  const name = receipt.path.split('/').at(-1) ?? receipt.path
  return {
    node: { id: receipt.fileId, name, path: receipt.path, kind: 'note', readOnly: false },
    revision: receipt.revision,
    created: receipt.created === true,
  } as vault.NoteResult
}
