<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { BridgeError, explanation, type vault } from '../../bridge'
import {
  captureText, noteOperation, noteResultFromReceipt, prepareCapture,
} from '../notes/api'
import { useWorkspace } from '../workspace/store'

const props = defineProps<{
  sessionId: string
  defaultDestination: string
  settingsProblem?: string
}>()
const emit = defineEmits<{ close: []; sending: [busy: boolean] }>()

const workspace = useWorkspace()
const dialog = useTemplateRef<HTMLDialogElement>('dialog')
const textarea = useTemplateRef<HTMLTextAreaElement>('textarea')
const text = ref('')
const destination = ref(
  props.defaultDestination === 'inbox' || props.defaultDestination === 'today' ? props.defaultDestination : '',
)
const submitting = ref(false)
const problem = ref('')
const normalizePrompt = ref(false)
const reconcileNeeded = ref(false)
const uncertainPath = ref('')
const lastTarget = ref<vault.CaptureTarget>()
let lastNormalize = ''
let operationId = ''
let alive = true
let previous: HTMLElement | null = null

const canSubmit = computed(() => text.value.trim().length > 0 && !!destination.value &&
  !submitting.value && !reconcileNeeded.value && !normalizePrompt.value && !props.settingsProblem)

watch([text, destination], () => {
  if (submitting.value || reconcileNeeded.value) return
  operationId = ''
  normalizePrompt.value = false
})

function destinationHint() {
  if (destination.value === 'today') return 'Текст будет добавлен в конец дневной заметки за сегодня.'
  if (destination.value === 'inbox') return 'Будет создан отдельный файл в папке Inbox.'
  return 'Выберите назначение для этой записи.'
}

async function reconcileOutstanding(opID: string, target: vault.CaptureTarget | undefined) {
  const fallbackTarget = target ?? lastTarget.value
  const fallbackPath = fallbackTarget?.path ?? ''
  try {
    const outcome = await noteOperation(props.sessionId, opID)
    if (!alive) return
    if (outcome.status === 'saved' && outcome.receipt) {
      const result = noteResultFromReceipt(outcome.receipt)
      if (result) {
        await finishSuccess(result, fallbackTarget, text.value, lastNormalize)
        return
      }
    }
    if (outcome.status === 'uncertain') {
      operationId = opID
      reconcileNeeded.value = true
      const path = outcome.receipt?.path || fallbackPath
      uncertainPath.value = path
      problem.value = 'Результат записи не определён.' + (path ? ' Проверьте путь: ' + path : '')
      return
    }
    if (outcome.status === 'failed') {
      reconcileNeeded.value = false
      uncertainPath.value = ''
      operationId = ''
      problem.value = 'Запись не выполнена. Проверьте настройки и повторите отправку.'
      return
    }
    reconcileNeeded.value = false
    uncertainPath.value = fallbackPath
    operationId = opID
    problem.value = 'Результат отправки не подтверждён. Повторите отправку, чтобы сверить его.'
  } catch (reason) {
    if (!alive) return
    operationId = opID
    reconcileNeeded.value = true
    uncertainPath.value = fallbackPath
    problem.value = 'Результат записи не определён.' + (fallbackPath ? ' Проверьте путь: ' + fallbackPath : '') +
      ' ' + explanation(reason)
  }
}

async function finishSuccess(
  result: vault.NoteResult,
  target: vault.CaptureTarget | undefined,
  captured: string,
  normalizeEol: string,
) {
  if (!alive) return
  await workspace.captureApplied(result, target, captured, normalizeEol)
  if (!alive) return
  await workspace.reloadFolders([result.node.path])
  if (!alive) return
  workspace.notice = 'Захват сохранён: ' + result.node.path
  problem.value = ''
  normalizePrompt.value = false
  reconcileNeeded.value = false
  uncertainPath.value = ''
  operationId = ''
  emit('close')
}

async function handleCaptureError(
  reason: unknown,
  opID: string,
  target: vault.CaptureTarget,
) {
  const error = reason instanceof BridgeError ? reason : undefined
  if (error?.code === 'BRIDGE_UNAVAILABLE' || error?.code === 'SAVE_UNCERTAIN') {
    normalizePrompt.value = false
    await reconcileOutstanding(opID, target)
    return
  }
  if (error?.code === 'NORMALIZATION_REQUIRED') {
    operationId = ''
    normalizePrompt.value = true
    problem.value = explanation(reason)
    return
  }
  operationId = ''
  normalizePrompt.value = false
  problem.value = explanation(reason)
}

async function submit(normalizeEol = '') {
  if (submitting.value) return
  if (normalizePrompt.value && !normalizeEol) return
  if (reconcileNeeded.value) {
    await reconcileOutstanding(operationId, lastTarget.value)
    return
  }
  problem.value = ''
  normalizePrompt.value = false
  if (props.settingsProblem) {
    problem.value = props.settingsProblem
    return
  }
  if (!destination.value) {
    problem.value = 'Выберите назначение захвата.'
    return
  }
  if (!text.value.trim()) return
  submitting.value = true
  emit('sending', true)
  const content = text.value
  const targetDestination = destination.value
  const opID = operationId || crypto.randomUUID()
  operationId = opID
  lastNormalize = normalizeEol
  try {
    let target: vault.CaptureTarget
    try {
      target = await prepareCapture(props.sessionId, opID, targetDestination)
    } catch (reason) {
      if (!alive) return
      problem.value = explanation(reason)
      if (!(reason instanceof BridgeError && reason.code === 'BRIDGE_UNAVAILABLE')) operationId = ''
      return
    }
    if (!alive) return
    lastTarget.value = target
    const blocker = workspace.captureBlocker(target)
    if (blocker) {
      operationId = ''
      problem.value = blocker
      return
    }
    let result: vault.NoteResult
    try {
      result = await captureText(props.sessionId, opID, targetDestination, content, normalizeEol)
    } catch (reason) {
      if (!alive) return
      await handleCaptureError(reason, opID, target)
      return
    }
    if (!alive) return
    await finishSuccess(result, target, content, normalizeEol)
  } finally {
    submitting.value = false
    if (alive) emit('sending', false)
  }
}

function cancel() {
  if (submitting.value) return
  emit('close')
}

function onKeydown(event: KeyboardEvent) {
  if (event.isComposing) return
  if (event.key === 'Escape') {
    event.preventDefault()
    cancel()
    return
  }
  if (event.key === 'Enter' && event.ctrlKey && !event.altKey && !event.metaKey) {
    event.preventDefault()
    if (reconcileNeeded.value) void reconcileOutstanding(operationId, lastTarget.value)
    else void submit()
  }
}

function focusInput() {
  textarea.value?.focus()
}

async function reconcileCurrent() {
  await reconcileOutstanding(operationId, lastTarget.value)
}

onMounted(async () => {
  previous = document.activeElement instanceof HTMLElement ? document.activeElement : null
  await nextTick()
  const element = dialog.value
  if (element && !element.open) {
    if (typeof element.show === 'function') element.show()
    else element.setAttribute('open', '')
  }
  await nextTick()
  focusInput()
})

onBeforeUnmount(() => {
  alive = false
  if (submitting.value) emit('sending', false)
  const element = dialog.value
  if (element && element.open) {
    if (typeof element.close === 'function') element.close()
    else element.removeAttribute('open')
  }
  if (previous?.isConnected) previous.focus()
})

defineExpose({
  hasDraft: () => text.value.trim().length > 0,
  isBusy: () => submitting.value,
  focusInput,
})
</script>

<template>
  <dialog ref="dialog" class="dialog capture-dialog" aria-labelledby="capture-dialog-title" @cancel.prevent="cancel">
    <form @submit.prevent="submit()">
      <h2 id="capture-dialog-title">Быстрый захват</h2>
      <p v-if="settingsProblem" class="message error" role="alert">{{ settingsProblem }}</p>
      <label class="dialog-field">
        Назначение
        <select v-model="destination" aria-label="Назначение" :disabled="submitting || reconcileNeeded">
          <option value="" disabled>Выберите назначение</option>
          <option value="inbox">Inbox — отдельный файл</option>
          <option value="today">Сегодня — дневная заметка</option>
        </select>
        <span class="hint">{{ destinationHint() }}</span>
      </label>
      <label class="dialog-field">
        Текст захвата
        <textarea
          ref="textarea" v-model="text" aria-label="Текст захвата" rows="6"
          :readonly="submitting || reconcileNeeded" :disabled="!!settingsProblem"
          placeholder="Введите текст, который нужно сохранить"
          @keydown="onKeydown"
        />
      </label>
      <p class="hint">Enter — новая строка, Ctrl+Enter — сохранить, Esc — отмена.</p>
      <p v-if="problem" class="message error" role="alert">{{ problem }}</p>
      <div v-if="normalizePrompt" class="row-actions">
        <button type="button" class="button" :disabled="submitting" @click="submit('LF')">Сохранить с LF</button>
        <button type="button" class="button" :disabled="submitting" @click="submit('CRLF')">Сохранить с CRLF</button>
      </div>
      <div class="dialog-actions">
        <button type="button" class="button" :disabled="submitting" @click="cancel">Отмена</button>
        <button v-if="reconcileNeeded" type="button" class="button primary" :disabled="submitting" @click="reconcileCurrent">
          {{ submitting ? 'Сверка…' : 'Сверить результат' }}
        </button>
        <button v-else type="submit" class="button primary" :disabled="!canSubmit">
          {{ submitting ? 'Отправка…' : 'Сохранить' }}
        </button>
      </div>
    </form>
  </dialog>
</template>
