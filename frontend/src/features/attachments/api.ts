import { bindings, BridgeError, call, type app } from '../../bridge'
import { EventsOn } from '../../../wailsjs/runtime/runtime'

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}

function isStringArray(value: unknown): value is string[] {
  return Array.isArray(value) && value.every(item => typeof item === 'string')
}

export interface PickedFileView {
  id: string
  name: string
  size: number
}

export interface PickFilesResult {
  cancelled: boolean
  items: PickedFileView[]
}

function isPickedFile(value: unknown): value is PickedFileView {
  return record(value) && typeof value.id === 'string' && value.id.length > 0 &&
    typeof value.name === 'string' && typeof value.size === 'number' && Number.isFinite(value.size) && value.size >= 0
}

export async function chooseAttachmentFiles(sessionId: string): Promise<PickFilesResult> {
  const value: unknown = await call(() => bindings.ChooseAttachmentFiles({ sessionId }))
  if (!record(value) || typeof value.cancelled !== 'boolean' || !Array.isArray(value.items) ||
    !value.items.every(isPickedFile)) {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполный список выбранных файлов.', true)
  }
  const result = value as unknown as PickFilesResult
  if (result.cancelled && result.items.length) {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло противоречивый результат выбора файлов.', true)
  }
  return result
}

export interface AttachmentView {
  path: string
  link: string
  revision?: string
  kind?: string
  mime?: string
  width?: number
  height?: number
}

export function isAttachment(value: unknown): value is AttachmentView {
  if (!record(value) || typeof value.path !== 'string' || !value.path || typeof value.link !== 'string' || !value.link) return false
  if (value.revision !== undefined && typeof value.revision !== 'string') return false
  if (value.kind !== undefined && typeof value.kind !== 'string') return false
  if (value.mime !== undefined && typeof value.mime !== 'string') return false
  for (const key of ['width', 'height'] as const) {
    if (value[key] !== undefined && (typeof value[key] !== 'number' || !Number.isSafeInteger(value[key]))) return false
  }
  return true
}

export interface PlanView {
  operationId: string
  fromId: string
  folder: string
  template: string
  base: string
  name: string
  path: string
  link: string
  kind: string
  mime?: string
  width?: number
  height?: number
}

function isPlan(value: unknown): value is PlanView {
  return record(value) && typeof value.operationId === 'string' && typeof value.fromId === 'string' &&
    typeof value.folder === 'string' && typeof value.template === 'string' && typeof value.base === 'string' &&
    typeof value.name === 'string' && typeof value.path === 'string' && typeof value.link === 'string' &&
    typeof value.kind === 'string'
}

export async function prepareAttachment(input: {
  sessionId: string; fromId: string; operationId: string; sourceName?: string; pickedId?: string
}): Promise<PlanView> {
  const value: unknown = await call(() => bindings.PrepareAttachment({
    sessionId: input.sessionId, fromId: input.fromId, operationId: input.operationId,
    ...(input.sourceName !== undefined ? { sourceName: input.sourceName } : {}),
    ...(input.pickedId !== undefined ? { pickedId: input.pickedId } : {}),
  }))
  if (!isPlan(value)) throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполный план вложения.', true)
  return value
}

export async function importAttachment(input: {
  sessionId: string
  fromId: string
  operationId: string
  sourceName?: string
  base64?: string
  pickedId?: string
  expectedNoteRevision?: string
  confirmed: boolean
}): Promise<AttachmentView | undefined> {
  const value: unknown = await call(() => bindings.ImportAttachment(input as app.AttachmentImportRequest))
  if (!record(value) || typeof value.cancelled !== 'boolean') {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполный результат импорта вложения.', true)
  }
  if (value.cancelled) return undefined
  if (!isAttachment(value.attachment)) {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение не подтвердило импорт вложения.', true)
  }
  return value.attachment
}

export async function attachmentOperation(sessionId: string, operationId: string): Promise<{
  status: 'unknown' | 'saved' | 'failed' | 'uncertain'
  attachment?: AttachmentView
}> {
  const value: unknown = await call(() => bindings.GetOperation({ sessionId, operationId }))
  if (!record(value) || !['unknown', 'saved', 'failed', 'uncertain'].includes(String(value.status))) {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполное состояние операции.', true)
  }
  let attachment: AttachmentView | undefined
  if (value.receipt !== undefined) {
    if (!record(value.receipt)) throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполную квитанцию операции.', true)
    if (value.receipt.attachment !== undefined) {
      if (!isAttachment(value.receipt.attachment)) {
        throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполное вложение в квитанции.', true)
      }
      attachment = value.receipt.attachment as AttachmentView
    }
  }
  return { status: value.status as 'unknown' | 'saved' | 'failed' | 'uncertain', attachment }
}

export interface AttachmentSettingsView {
  settings: { folder: string; template: string; folders?: string[] }
  example: string
  defaults: { folder: string; template: string; folders?: string[] }
}

function isSettingsView(value: unknown): value is AttachmentSettingsView {
  if (!record(value) || !record(value.settings) || !record(value.defaults)) return false
  const settings = value.settings
  const defaults = value.defaults
  return typeof settings.folder === 'string' && typeof settings.template === 'string' &&
    (settings.folders === undefined || isStringArray(settings.folders)) &&
    typeof defaults.folder === 'string' && typeof defaults.template === 'string' &&
    typeof value.example === 'string'
}

export async function attachmentSettings(sessionId: string): Promise<AttachmentSettingsView> {
  const value: unknown = await call(() => bindings.AttachmentSettings({ sessionId }))
  if (!isSettingsView(value)) throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполные настройки вложений.', true)
  return value
}

export async function previewAttachmentSettings(sessionId: string, folder: string, template: string, sourceName = ''): Promise<string> {
  const value: unknown = await call(() => bindings.PreviewAttachmentSettings({
    sessionId, folder, template, ...(sourceName ? { sourceName } : {}),
  }))
  if (!record(value) || typeof value.example !== 'string') {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполный пример имени вложения.', true)
  }
  return value.example
}

export async function setAttachmentSettings(sessionId: string, folder: string, template: string): Promise<AttachmentSettingsView> {
  const value: unknown = await call(() => bindings.SetAttachmentSettings({
    sessionId, folder, template,
  } as app.AttachmentSettingsRequest))
  if (!isSettingsView(value)) throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение не подтвердило настройки вложений.', true)
  return value
}

export async function resetAttachmentSettings(sessionId: string): Promise<AttachmentSettingsView> {
  const value: unknown = await call(() => bindings.ResetAttachmentSettings({ sessionId }))
  if (!isSettingsView(value)) throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение не подтвердило сброс настроек вложений.', true)
  return value
}

export function encodePathSegment(segment: string): string {
  return encodeURIComponent(segment)
    .replace(/[!'()*]/g, character => '%' + character.charCodeAt(0).toString(16).toUpperCase())
    .replace(/%2B/g, '+').replace(/%26/g, '&').replace(/%3D/g, '=').replace(/%24/g, '$')
    .replace(/%40/g, '@').replace(/%3A/g, ':')
}

// attachmentLink mirrors vault.AttachmentLink so recovered results can be
// recalculated for the note that is active now.
export function attachmentLink(fromPath: string, targetPath: string): string {
  const fromParts = fromPath.split('/').slice(0, -1).filter(Boolean)
  const targetParts = targetPath.split('/')
  let common = 0
  while (common < fromParts.length && common < targetParts.length - 1 &&
    fromParts[common].toLocaleLowerCase() === targetParts[common].toLocaleLowerCase()) common++
  const prefix = '../'.repeat(fromParts.length - common)
  return prefix + targetParts.slice(common).map(encodePathSegment).join('/')
}

export function escapeMarkdownLabel(label: string): string {
  return label.replace(/\\/g, '\\\\').replace(/\[/g, '\\[').replace(/\]/g, '\\]').replace(/[\r\n]+/g, ' ')
}

export function isImageAttachment(item: { kind?: string; path?: string }): boolean {
  if (item.kind === 'image') return true
  if (item.kind === 'file') return false
  return /\.(?:png|jpe?g|gif|webp|svg)$/i.test(item.path ?? '')
}

export function markdownAttachmentLink(item: { path: string; name?: string; kind?: string; link?: string }, fromPath?: string): string {
  const target = fromPath ? attachmentLink(fromPath, item.path) : item.link ?? attachmentLink('', item.path)
  if (isImageAttachment(item)) return '![Изображение](' + target + ')'
  const label = item.name ?? item.path.split('/').at(-1) ?? item.path
  return '[' + escapeMarkdownLabel(label) + '](' + target + ')'
}

export async function readFileBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => {
      if (typeof reader.result === 'string') resolve(reader.result.slice(reader.result.indexOf(',') + 1))
      else reject(new Error('Не удалось прочитать файл.'))
    }
    reader.onerror = () => reject(reader.error ?? new Error('Не удалось прочитать файл.'))
    reader.readAsDataURL(file)
  })
}

export function attachmentSourceName(file: File): string {
  if (file.name) return file.name
  switch (file.type) {
    case 'image/png': return 'clipboard.png'
    case 'image/jpeg': return 'clipboard.jpg'
    case 'image/gif': return 'clipboard.gif'
    case 'image/webp': return 'clipboard.webp'
  }
  return ''
}

export interface AttachmentScanBuffer {
  tabId?: string
  fileId: string
  baseRevision?: string
  editSeq?: number
  text: string
}

export interface AttachmentScanStatus {
  jobId: string
  state: string
  running: boolean
  available: boolean
  stale: boolean
  partial: boolean
  phase?: string
  scannedNotes: number
  scannedFiles: number
  buffers: number
  seq: number
  code?: string
}

function isScanStatus(value: unknown): value is AttachmentScanStatus {
  return record(value) && typeof value.jobId === 'string' && typeof value.state === 'string' &&
    typeof value.running === 'boolean' && typeof value.available === 'boolean' &&
    typeof value.stale === 'boolean' && typeof value.partial === 'boolean' &&
    (value.phase === undefined || typeof value.phase === 'string') &&
    ['scannedNotes', 'scannedFiles', 'buffers', 'seq'].every(key =>
      typeof value[key] === 'number' && Number.isSafeInteger(value[key])) &&
    (value.code === undefined || typeof value.code === 'string')
}

export interface AttachmentUsageView {
  target: string
  expectedPath?: string
  sourcePath: string
  sourceRevision: string
  bufferBaseRevision?: string
  sourceKind: string
  unsaved: boolean
  tabId?: string
  editSeq?: number
  line: number
  raw: string
  label?: string
  wiki: boolean
  relation: string
  state: string
  candidates?: string[]
}

function isUsage(value: unknown): value is AttachmentUsageView {
  return record(value) && typeof value.target === 'string' && typeof value.sourcePath === 'string' &&
    typeof value.sourceRevision === 'string' && typeof value.sourceKind === 'string' &&
    typeof value.unsaved === 'boolean' && typeof value.line === 'number' && Number.isSafeInteger(value.line) &&
    typeof value.raw === 'string' && typeof value.wiki === 'boolean' && typeof value.relation === 'string' &&
    typeof value.state === 'string' &&
    (value.expectedPath === undefined || typeof value.expectedPath === 'string') &&
    (value.bufferBaseRevision === undefined || typeof value.bufferBaseRevision === 'string') &&
    (value.tabId === undefined || typeof value.tabId === 'string') &&
    (value.editSeq === undefined || typeof value.editSeq === 'number') &&
    (value.label === undefined || typeof value.label === 'string') &&
    (value.candidates === undefined || isStringArray(value.candidates))
}

export interface AttachmentPageItem {
  type: 'file' | 'missing'
  path: string
  expectedPath?: string
  kind?: string
  revision?: string
  used: boolean
  unused?: boolean
  ambiguous?: boolean
  usages: AttachmentUsageView[]
}

export interface AttachmentPage {
  jobId: string
  kind: string
  items: AttachmentPageItem[]
  nextCursor: string
  partial: boolean
  stale: boolean
  folders: string[]
  buffers: number
  scannedNotes: number
  scannedFiles: number
  skipped: { path: string; reason: string }[]
}

function isPageItem(value: unknown): value is AttachmentPageItem {
  return record(value) && (value.type === 'file' || value.type === 'missing') &&
    typeof value.path === 'string' && typeof value.used === 'boolean' &&
    (value.kind === undefined || typeof value.kind === 'string') &&
    (value.expectedPath === undefined || typeof value.expectedPath === 'string') &&
    (value.revision === undefined || typeof value.revision === 'string') &&
    (value.unused === undefined || typeof value.unused === 'boolean') &&
    (value.ambiguous === undefined || typeof value.ambiguous === 'boolean') &&
    Array.isArray(value.usages) && value.usages.every(isUsage)
}

export async function startAttachmentScan(sessionId: string, buffers: AttachmentScanBuffer[]): Promise<AttachmentScanStatus> {
  const value: unknown = await call(() => bindings.StartAttachmentScan({ sessionId, buffers } as unknown as app.AttachmentScanRequest))
  if (!isScanStatus(value)) throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение не запустило проверку вложений.', true)
  return value
}

export async function cancelAttachmentScan(sessionId: string, jobId: string): Promise<void> {
  await call(() => bindings.CancelAttachmentScan({ sessionId, jobId } as app.JobRequest))
}

export async function attachmentScanStatus(sessionId: string, jobId = ''): Promise<AttachmentScanStatus> {
  const value: unknown = await call(() => bindings.AttachmentScanStatus({ sessionId, jobId } as app.JobRequest))
  if (!isScanStatus(value)) throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполное состояние проверки вложений.', true)
  return value
}

export async function attachmentPage(input: {
  sessionId: string; jobId: string; kind: 'files' | 'unused' | 'missing'; cursor?: string; limit?: number
}): Promise<AttachmentPage> {
  const value: unknown = await call(() => bindings.AttachmentPage({
    sessionId: input.sessionId, jobId: input.jobId, kind: input.kind,
    cursor: input.cursor ?? '', limit: input.limit ?? 50,
  } as app.AttachmentPageRequest))
  if (!record(value) || typeof value.jobId !== 'string' || typeof value.kind !== 'string' ||
    !Array.isArray(value.items) || !value.items.every(isPageItem) || typeof value.nextCursor !== 'string' ||
    typeof value.partial !== 'boolean' || typeof value.stale !== 'boolean' ||
    !isStringArray(value.folders) || !Array.isArray(value.skipped) || !value.skipped.every(item =>
      record(item) && typeof item.path === 'string' && typeof item.reason === 'string')) {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполную страницу проверки вложений.', true)
  }
  return value as unknown as AttachmentPage
}

export interface AttachmentScanEvent {
  sessionId: string
  jobId: string
  topic: string
  seq: number
  status: AttachmentScanStatus
}

export function onAttachmentScan(callback: (event: AttachmentScanEvent) => void): () => void {
  if (!('runtime' in window)) return () => {}
  const subscriptions = ['attachments.progress', 'attachments.ready', 'attachments.failed'].map(topic =>
    EventsOn(topic, (value: unknown) => {
      if (record(value) && typeof value.sessionId === 'string' && typeof value.jobId === 'string' &&
        typeof value.topic === 'string' && typeof value.seq === 'number' && isScanStatus(value.data)) {
        callback({ sessionId: value.sessionId, jobId: value.jobId, topic: value.topic, seq: value.seq, status: value.data })
      }
    }),
  )
  return () => subscriptions.forEach(unsubscribe => unsubscribe())
}

export async function resolveVaultPath(sessionId: string, path: string): Promise<vaultNodeView> {
  const value: unknown = await call(() => bindings.ResolveVaultPath({ sessionId, path }))
  if (!record(value) || typeof value.id !== 'string' || typeof value.path !== 'string' ||
    typeof value.name !== 'string' || typeof value.kind !== 'string' || typeof value.readOnly !== 'boolean') {
    throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение не нашло объект базы.', true)
  }
  return value as unknown as vaultNodeView
}

export interface vaultNodeView {
  id: string
  name: string
  path: string
  kind: string
  readOnly: boolean
}
