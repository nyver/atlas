<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, useTemplateRef, watch } from 'vue'
import { bindings, call, explanation, type app, type assistant } from '../../bridge'
import { useAssistant, type Exchange } from './store'
import { useWorkspace } from '../workspace/store'

const props = defineProps<{ sessionId: string; requestId: string; exchange: Exchange }>()
const store = useAssistant()
const workspace = useWorkspace()
const dialog = useTemplateRef<HTMLDialogElement>('undoDialog')
const preview = ref<assistant.EditUndoPreview>()
const busy = ref(false)
const error = ref('')
const result = ref<assistant.EditUndoResult>()

const operations = computed(() => props.exchange.operations ?? [])

function operationLabel(status: string) {
  if (status === 'undone') return 'Отменено'
  if (status === 'partial') return 'Отменено частично'
  if (status === 'uncertain') return 'Требует сверки'
  if (status === 'preparing') return 'Запись не завершена'
  return 'Применено'
}

function fileLabel(file: assistant.EditOperationFile) {
  if (file.status === 'uncertain' || file.undoStatus === 'uncertain') return 'Требует сверки'
  if (file.status === 'applied') {
    if (file.undoStatus === 'undone') return 'Отменено'
    if (file.undoStatus === 'skipped') return 'Пропущено при отмене'
    return 'Изменён'
  }
  if (file.status === 'prepared') return 'Запись не завершена'
  return file.status
}

function canUndo(operation: assistant.EditOperation) {
  return operation.status !== 'preparing' && operation.status !== 'uncertain' &&
    (operation.files ?? []).some(file => file.status === 'applied' && file.undoStatus !== 'undone')
}

function isEligible(operation: assistant.EditOperation) {
  return (operation.files ?? []).some(file => file.status === 'applied' && file.undoStatus !== 'undone')
}

async function openPreview(operation: assistant.EditOperation) {
  if (busy.value || !canUndo(operation)) return
  busy.value = true
  error.value = ''
  result.value = undefined
  const ref = { sessionId: props.sessionId, operationId: operation.id, buffers: workspace.buffers() }
  try {
    const response = await call(() => bindings.PreviewEditUndo(ref as unknown as app.EditUndoPreviewRequest))
    if (ref.sessionId !== props.sessionId) return
    preview.value = response
  } catch (reason) {
    if (ref.sessionId === props.sessionId) error.value = explanation(reason)
  } finally {
    busy.value = false
  }
}

async function closePreview(cancelled = true) {
  const current = preview.value
  preview.value = undefined
  if (cancelled && current && !busy.value) {
    const ref = { sessionId: props.sessionId, previewId: current.previewId }
    void call(() => bindings.CancelEditUndo(ref)).catch(() => {})
  }
}

async function confirmUndo() {
  const current = preview.value
  if (!current || busy.value || !current.files.some(file => file.eligible)) return
  busy.value = true
  error.value = ''
  store.setAnswerWriting(props.requestId, true)
  const ref = {
    sessionId: props.sessionId,
    operationId: current.operationId,
    previewId: current.previewId,
    buffers: workspace.buffers(),
  }
  try {
    const outcome = await call(() => bindings.ConfirmEditUndo(ref as unknown as app.EditUndoRequest))
    if (ref.sessionId !== props.sessionId) return
    result.value = outcome
    preview.value = undefined
    await store.refreshOperations(props.requestId)
    if (outcome.restored?.length) await workspace.reconcileAfterGit()
  } catch (reason) {
    if (ref.sessionId === props.sessionId) error.value = explanation(reason)
  } finally {
    store.setAnswerWriting(props.requestId, false)
    busy.value = false
  }
}

watch(() => !!preview.value, async (open, wasOpen) => {
  await nextTick()
  if (open && preview.value && !dialog.value?.open) dialog.value?.showModal()
  if (!open && wasOpen && dialog.value?.open) dialog.value?.close()
})

onBeforeUnmount(() => {
  if (preview.value && !busy.value) {
    const ref = { sessionId: props.sessionId, previewId: preview.value.previewId }
    void call(() => bindings.CancelEditUndo(ref)).catch(() => {})
  }
})
</script>

<template>
  <section v-if="operations.length" class="assistant-draft assistant-operations" aria-label="Применённые правки">
    <h3>Применённые правки</h3>
    <article v-for="operation in operations" :key="operation.id" class="assistant-operation">
      <header>
        <span>{{ operationLabel(operation.status) }}</span>
        <button
          v-if="isEligible(operation)" type="button" class="ghost" :disabled="busy || !canUndo(operation)"
          :aria-label="'Отменить правку: ' + operation.files.map(file => file.path).join(', ')"
          @click="openPreview(operation)"
        >{{ busy ? 'Проверка…' : 'Отменить правку' }}</button>
      </header>
      <ul>
        <li v-for="file in operation.files" :key="file.path">
          {{ file.path }} — {{ fileLabel(file) }}
          <span v-if="file.error || file.undoError" class="assistant-muted"> · {{ file.undoError || file.error }}</span>
        </li>
      </ul>
    </article>
    <p v-if="error" class="message error" role="alert">{{ error }}</p>
    <div v-if="result" role="status" class="assistant-muted">
      <p v-if="result.restored.length">Восстановлены исходные версии: {{ result.restored.join(', ') }}.</p>
      <ul v-if="result.files.some(file => file.reason)">
        <li v-for="file in result.files.filter(item => item.reason)" :key="file.path">{{ file.path }} — {{ file.reason }}</li>
      </ul>
    </div>
  </section>
  <Teleport to="body">
    <dialog
      v-if="preview" ref="undoDialog" class="dialog assistant-review" aria-labelledby="edit-undo-title"
      @cancel.prevent="closePreview()"
    >
      <h2 id="edit-undo-title">Отмена применённой правки</h2>
      <p>Будут восстановлены исходные версии согласованных файлов. Последующие изменения и несохранённые вкладки сохраняются и пропускаются.</p>
      <ul class="assistant-undo-files">
        <li v-for="file in preview.files" :key="file.path" :class="{ 'message error': !file.eligible }">
          <strong>{{ file.path }}</strong> — {{ file.eligible ? 'будет восстановлен' : (file.reason || 'пропущен') }}
        </li>
      </ul>
      <p v-if="error" class="message error" role="alert">{{ error }}</p>
      <div class="dialog-actions">
        <button type="button" class="button" :disabled="busy" @click="closePreview()">Отмена</button>
        <button
          type="button" class="button primary" :disabled="busy || !preview.files.some(file => file.eligible)"
          @click="confirmUndo()"
        >{{ busy ? 'Восстановление…' : 'Подтвердить отмену' }}</button>
      </div>
    </dialog>
  </Teleport>
</template>
