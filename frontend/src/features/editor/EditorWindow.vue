<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef } from 'vue'
import type { EditorState } from '@codemirror/state'
import type { editorwindow } from '../../../wailsjs/go/models'
import SourceEditor from './SourceEditor.vue'
import { makeEditorState } from './editorState'
import {
  editorWindowApply, editorWindowHistory, editorWindowInfo, editorWindowReplyInput, editorWindowReportGeometry,
  editorWindowSave, editorWindowSnapshot, onEditorWindowClosed, onEditorWindowInputRequest, onEditorWindowState,
  type EditorWindowInputRequest,
} from '../../bridge/editorWindow'
import { WindowGetPosition, WindowGetSize, WindowIsMaximised } from '../../../wailsjs/runtime/runtime'
import { BridgeError, explanation } from '../../bridge'

const info = shallowRef<editorwindow.EditorInfo>()
const state = shallowRef<EditorState>()
const revision = ref('')
const dirty = ref(false)
const seq = ref(0)
const saving = ref(false)
const disconnected = ref(false)
const error = ref('')
const notice = ref('')
interface ConflictView { local: string; server: string; revision: string; editSeq: number; dirty: boolean }
const conflict = shallowRef<ConflictView>()
let localText = ''
let confirmedText = ''
let pendingSnapshot: editorwindow.Snapshot | undefined
let queue: Promise<void> = Promise.resolve()
let blocked = false
let unsubscribeState: (() => void) | undefined
let unsubscribeClosed: (() => void) | undefined
let unsubscribeInput: (() => void) | undefined
let pendingInputRequests: EditorWindowInputRequest[] = []
let geometryTimer: ReturnType<typeof setInterval> | undefined
let lastGeometry = ''

const readOnly = computed(() => !!info.value?.readOnly || disconnected.value || !!conflict.value)
const status = computed(() => disconnected.value ? 'Связь потеряна' : conflict.value ? 'Конфликт версий' :
  saving.value ? 'Сохранение…' : dirty.value ? 'Есть изменения' : 'Сохранено')

function clamp(value: number, length: number) {
  return Math.max(0, Math.min(length, Number.isFinite(value) ? Math.trunc(value) : 0))
}

function stateFor(text: string, previous?: EditorState) {
  const head = clamp(previous?.selection.main.head ?? 0, text.length)
  const anchor = clamp(previous?.selection.main.anchor ?? head, text.length)
  return makeEditorState(text, readOnly.value, [], head, anchor)
}

function diffSpan(previous: string, next: string): { from: number; to: number; text: string } {
  let start = 0
  const limit = Math.min(previous.length, next.length)
  while (start < limit && previous.charCodeAt(start) === next.charCodeAt(start)) start++
  let endPrevious = previous.length
  let endNext = next.length
  while (endPrevious > start && endNext > start &&
    previous.charCodeAt(endPrevious - 1) === next.charCodeAt(endNext - 1)) {
    endPrevious--
    endNext--
  }
  const isHigh = (code: number) => code >= 0xd800 && code <= 0xdbff
  if (start > 0 && isHigh(previous.charCodeAt(start - 1))) start--
  if (endPrevious < previous.length && endPrevious < next.length &&
    isHigh(previous.charCodeAt(endPrevious - 1)) && previous.charCodeAt(endPrevious) === next.charCodeAt(endNext)) {
    endPrevious++
    endNext++
  }
  return { from: start, to: endPrevious, text: next.slice(start, endNext) }
}

// Compute offsets only against an acknowledged base. While IPC is busy,
// coalesce keystrokes in localText rather than queuing unbounded stale spans.
let sending = false
function enqueue() {
  if (sending || blocked || disconnected.value || conflict.value) return
  sending = true
  queue = (async () => {
    try {
      while (!blocked && !disconnected.value && !conflict.value && localText !== confirmedText) {
        await submitSpan(diffSpan(confirmedText, localText))
      }
    } catch (reason) {
      blocked = true
      fail(reason)
      if (!disconnected.value) {
        try { await reconcile() } catch (error) { fail(error) }
      }
    } finally {
      sending = false
    }
  })()
}

function fail(reason: unknown) {
  error.value = explanation(reason)
  if (reason instanceof BridgeError && (reason.code === 'EDITOR_WINDOW_DISCONNECTED' || reason.code === 'BRIDGE_UNAVAILABLE')) {
    disconnected.value = true
    blocked = true
  }
}

async function submitSpan(span: { from: number; to: number; text: string }) {
  const current = info.value
  if (!current) return
  const actionId = crypto.randomUUID()
  const base = seq.value
  const ack = await editorWindowApply({
    windowId: current.windowId, documentId: current.documentId, actionId, editSeq: seq.value, changes: [span],
  } as unknown as editorwindow.ChangeBatch)
  if (seq.value !== base) return
  if (ack.accepted && ack.editSeq > base) {
    seq.value = ack.editSeq
    confirmedText = confirmedText.slice(0, span.from) + span.text + confirmedText.slice(span.to)
    error.value = ''
    return
  }
  if (ack.reason === 'foreign') throw new BridgeError('FOREIGN_WINDOW', 'Окно редактора больше не привязано к документу.')
  await reconcile()
}

async function reconcile() {
  const current = info.value
  if (!current) return
  const snapshot = await editorWindowSnapshot({
    windowId: current.windowId, documentId: current.documentId,
    actionId: crypto.randomUUID(), afterSeq: seq.value,
  } as unknown as editorwindow.SnapshotRequest)
  applySnapshot(snapshot, true)
}

function applySnapshot(snapshot: editorwindow.Snapshot, rejected = false) {
  if (snapshot.editSeq < seq.value && !snapshot.error) return
  if (snapshot.error) {
    blocked = true
    error.value = 'Основное окно не подтвердило состояние документа: ' + snapshot.error
    return
  }
  const server = snapshot.text ?? ''
  const unconfirmed = localText !== confirmedText || !!conflict.value
  // A save notification for our previous version can arrive during typing.
  if (!rejected && unconfirmed && !conflict.value && server === confirmedText && snapshot.editSeq === seq.value) {
    revision.value = snapshot.revision
    return
  }
  revision.value = snapshot.revision
  seq.value = snapshot.editSeq
  confirmedText = server
  if (server !== localText && (rejected || unconfirmed)) {
    conflict.value = { local: localText, server, revision: snapshot.revision, editSeq: snapshot.editSeq, dirty: snapshot.dirty }
    blocked = true
    dirty.value = true
    return
  }
  conflict.value = undefined
  blocked = disconnected.value
  if (!blocked) error.value = ''
  dirty.value = snapshot.dirty
  if (server !== localText) {
    localText = server
    state.value = stateFor(server, state.value)
  }
}

function acceptServer() {
  const pending = conflict.value
  if (!pending) return
  conflict.value = undefined
  blocked = disconnected.value
  localText = confirmedText = pending.server
  dirty.value = pending.dirty
  state.value = stateFor(pending.server, state.value)
  error.value = ''
}

async function keepLocal() {
  const pending = conflict.value
  const current = info.value
  if (!pending || !current || disconnected.value) return
  const actionId = crypto.randomUUID()
  const length = pending.server.length
  try {
    const ack = await editorWindowApply({
      windowId: current.windowId, documentId: current.documentId, actionId,
      editSeq: pending.editSeq, changes: [{ from: 0, to: length, text: pending.local }],
    } as unknown as editorwindow.ChangeBatch)
    if (conflict.value !== pending) return
    if (!ack.accepted) {
      await reconcile()
      return
    }
    seq.value = ack.editSeq
    confirmedText = pending.local
    revision.value = pending.revision
    dirty.value = true
    conflict.value = undefined
    blocked = disconnected.value
    error.value = ''
  } catch (reason) {
    fail(reason)
  }
}

async function saveNow() {
  const current = info.value
  if (!current || saving.value) return
  if (disconnected.value || conflict.value || blocked) {
    error.value = disconnected.value ? 'Сохранение недоступно без связи с основным окном.' :
      'Сохранение заблокировано до согласования версий.'
    return
  }
  saving.value = true
  error.value = ''
  try {
    await queue
    if (blocked || conflict.value) {
      error.value = 'Сохранение заблокировано до согласования версий.'
      return
    }
    const actionId = crypto.randomUUID()
    const requestedText = localText
    const result = await editorWindowSave({
      windowId: current.windowId, documentId: current.documentId, actionId,
    } as unknown as editorwindow.SaveRequest)
    if (result.editSeq !== seq.value || conflict.value) return
    revision.value = result.revision
    if (result.saved) {
      dirty.value = localText !== requestedText
      notice.value = 'Сохранено'
    } else {
      dirty.value = true
      error.value = result.error || 'Не удалось сохранить документ.'
    }
  } catch (reason) {
    fail(reason)
  } finally {
    saving.value = false
  }
}

async function issueHistory(direction: 'undo' | 'redo') {
  const current = info.value
  if (!current || disconnected.value || conflict.value) return
  await queue
  if (blocked || conflict.value) return
  try {
    const snapshot = await editorWindowHistory({
      windowId: current.windowId, documentId: current.documentId,
      actionId: crypto.randomUUID(), direction,
    } as unknown as editorwindow.HistoryRequest)
    applySnapshot(snapshot, false)
  } catch (reason) {
    fail(reason)
  }
}

function onKeydown(event: KeyboardEvent) {
  if (!event.ctrlKey || event.altKey || event.metaKey) return
  const code = event.code || (event.key ? 'Key' + event.key.toUpperCase() : '')
  if (code === 'KeyS') {
    event.preventDefault()
    event.stopImmediatePropagation()
    void saveNow()
    return
  }
  if (code === 'KeyZ' || code === 'KeyY') {
    event.preventDefault()
    event.stopImmediatePropagation()
    const direction = code === 'KeyY' || event.shiftKey ? 'redo' : 'undo'
    void issueHistory(direction)
  }
}

function onUpdate(_key: string, next: EditorState, changed: boolean) {
  if (!changed) {
    state.value = next
    return
  }
  const nextText = next.doc.toString()
  state.value = next
  localText = nextText
  dirty.value = true
  enqueue()
}

async function replyInput(request: EditorWindowInputRequest) {
  const current = info.value
  if (!current || request.windowId !== current.windowId || request.documentId !== current.documentId) return
  await queue
  const currentInfo = info.value
  if (!currentInfo || request.windowId !== currentInfo.windowId || request.documentId !== currentInfo.documentId) return
  const state = {
    windowId: currentInfo.windowId, documentId: currentInfo.documentId, actionId: request.actionId,
    revision: revision.value, editSeq: seq.value,
    dirty: localText !== confirmedText || !!conflict.value,
    conflict: !!conflict.value,
    error: disconnected.value ? 'disconnected' : (blocked && !conflict.value ? 'unavailable' : undefined),
  } as unknown as editorwindow.InputState
  try {
    await editorWindowReplyInput(state)
  } catch (reason) {
    fail(reason)
  }
}

async function reportGeometry() {
  const current = info.value
  if (!current || !('runtime' in window) || disconnected.value) return
  try {
    const [position, size, maximized] = await Promise.all([
      WindowGetPosition(), WindowGetSize(), WindowIsMaximised(),
    ])
    const nextInfo = info.value
    if (!nextInfo || nextInfo.windowId !== current.windowId) return
    const geometry = {
      windowId: current.windowId, documentId: current.documentId,
      x: Math.round(position.x), y: Math.round(position.y),
      width: Math.round(size.w), height: Math.round(size.h), maximized: !!maximized,
    }
    if (geometry.width < 200 || geometry.height < 120) return
    const key = `${geometry.x},${geometry.y},${geometry.width},${geometry.height},${geometry.maximized}`
    if (key === lastGeometry) return
    lastGeometry = key
    await editorWindowReportGeometry(geometry as unknown as editorwindow.Geometry)
  } catch {
    // Geometry polling is best-effort; editing and saving remain available.
  }
}

function handleInputRequest(request: EditorWindowInputRequest) {
  if (!info.value) {
    if (pendingInputRequests.length < 16) pendingInputRequests.push(request)
    return
  }
  void replyInput(request)
}

async function copyUnconfirmed() {
  try {
    await navigator.clipboard.writeText(localText)
    notice.value = 'Текст скопирован.'
  } catch {
    error.value = 'Не удалось скопировать текст. Выделите и скопируйте его вручную.'
  }
}

onMounted(async () => {
  unsubscribeState = onEditorWindowState(snapshot => {
    if (!info.value) {
      if (!pendingSnapshot || pendingSnapshot.editSeq <= snapshot.editSeq) pendingSnapshot = snapshot
      return
    }
    if (snapshot.windowId !== info.value.windowId || snapshot.documentId !== info.value.documentId) return
    applySnapshot(snapshot, false)
  })
  unsubscribeClosed = onEditorWindowClosed(windowId => {
    if (info.value?.windowId !== windowId) return
    disconnected.value = true
    blocked = true
    error.value = 'Связь с основным окном потеряна. Текст сохранён для копирования.'
  })
  unsubscribeInput = onEditorWindowInputRequest(handleInputRequest)
  window.addEventListener('keydown', onKeydown, true)
  try {
    const loaded = await editorWindowInfo()
    info.value = loaded
    localText = loaded.text
    confirmedText = loaded.text
    revision.value = loaded.revision
    seq.value = loaded.editSeq
    dirty.value = loaded.dirty
    state.value = makeEditorState(loaded.text, loaded.readOnly, [], 0, 0)
    if (pendingSnapshot?.windowId === loaded.windowId && pendingSnapshot.documentId === loaded.documentId) {
      applySnapshot(pendingSnapshot)
    }
    pendingSnapshot = undefined
    if ('runtime' in window) {
      void reportGeometry()
      geometryTimer = setInterval(() => { void reportGeometry() }, 600)
    }
    const queued = pendingInputRequests
    pendingInputRequests = []
    for (const request of queued) handleInputRequest(request)
  } catch (reason) {
    error.value = explanation(reason)
  }
})

onBeforeUnmount(() => {
  if (geometryTimer !== undefined) clearInterval(geometryTimer)
  geometryTimer = undefined
  window.removeEventListener('keydown', onKeydown, true)
  unsubscribeState?.()
  unsubscribeClosed?.()
  unsubscribeInput?.()
})
</script>

<template>
  <div class="editor-window-shell">
    <header class="document-toolbar editor-window-toolbar">
      <span class="document-path">{{ info?.path || 'Окно редактора' }}</span>
      <span class="editor-window-status" role="status" :data-save-status="dirty ? 'modified' : 'saved'">{{ status }}</span>
      <div class="row-actions">
        <button type="button" class="button primary" title="Ctrl+S" :disabled="saving || disconnected || !!conflict" @click="saveNow">
          {{ saving ? 'Сохранение…' : 'Сохранить' }}
        </button>
      </div>
    </header>
    <div v-if="error" class="message editor-window-message" role="alert">
      <span>{{ error }}</span>
      <button v-if="disconnected" type="button" class="ghost" @click="copyUnconfirmed">Скопировать текст</button>
    </div>
    <div v-if="conflict" class="message editor-window-conflict" role="region" aria-label="Конфликт версий">
      <strong>Версия в окне отличается от основного документа</strong>
      <details><summary>Сравнить версии</summary>
        <div class="comparison">
          <div><h3>Основное окно</h3><pre>{{ conflict.server }}</pre></div>
          <div><h3>Это окно</h3><pre>{{ conflict.local }}</pre></div>
        </div>
      </details>
      <div class="row-actions">
        <button type="button" class="button" @click="keepLocal">Оставить текст этого окна</button>
        <button type="button" class="ghost" @click="acceptServer">Принять версию основного окна</button>
      </div>
    </div>
    <div v-if="notice" class="message" role="status"><span>{{ notice }}</span></div>
    <div v-if="state && info" class="editor-window-body">
      <SourceEditor
        :state="state" :scroll="0" tab-key="editor-window" :live="false"
        :session-id="info.sessionId" :file-id="info.fileId" :revision="revision"
        :dirty="dirty" :edit-seq="seq" :epoch="0"
        :attachments="false" :read-only="readOnly" :allow-cell-edit="false"
        @update="onUpdate"
        @pending="() => undefined" @message="notice = $event" @position="() => undefined"
        @paste-files="() => undefined" @drop-files="() => undefined" @link="() => undefined"
        @settings="() => undefined" @open-resource="() => undefined"
      />
    </div>
  </div>
</template>

<style scoped>
.editor-window-shell { display: flex; flex-direction: column; height: 100vh; min-height: 0; }
.editor-window-body { flex: 1; min-height: 0; display: flex; flex-direction: column; }
.editor-window-body :deep(.source-editor) { flex: 1; min-height: 0; }
.editor-window-toolbar { display: flex; align-items: center; gap: 12px; padding: 8px 12px; }
.editor-window-status { color: var(--muted, #666); font-size: 12px; }
</style>
