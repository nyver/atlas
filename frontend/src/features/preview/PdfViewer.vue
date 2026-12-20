<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import { bindings, BridgeError, call, explanation, type app } from '../../bridge'

const props = defineProps<{ sessionId: string; fileId: string; path: string; revision?: string }>()
const emit = defineEmits<{ close: [] }>()

const dialog = useTemplateRef<HTMLDialogElement>('dialog')
const closeButton = useTemplateRef<HTMLButtonElement>('closeButton')
const revision = ref(props.revision ?? '')
const page = ref(1)
const pages = ref(0)
const picture = ref<{ url: string; width: number; height: number }>()
const loading = ref(true)
const error = ref('')
const errorCode = ref('')
const retryable = ref(true)
let alive = true
let generation = 0
let jobId = ''
let opener: HTMLElement | null = null

const label = computed(() => props.path.split('/').at(-1) ?? props.path)
const canPrevious = computed(() => page.value > 1 && !loading.value)
const canNext = computed(() => pages.value > 0 && page.value < pages.value && !loading.value)

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}

function parseAsset(asset: unknown) {
  if (!record(asset)) throw new BridgeError('INVALID_ASSET', 'Приложение вернуло неполное превью PDF.', true)
  const { mime, base64, width, height } = asset
  if (mime !== 'image/png' || typeof base64 !== 'string' || !base64 ||
    typeof width !== 'number' || typeof height !== 'number' || !Number.isSafeInteger(width) ||
    !Number.isSafeInteger(height) || width < 1 || height < 1) {
    throw new BridgeError('INVALID_ASSET', 'Приложение вернуло неполное превью PDF.', true)
  }
  return { url: `data:${mime};base64,${base64}`, width, height }
}

function cancelActive() {
  if (!jobId) return
  const activeJob = jobId
  jobId = ''
  void call(() => bindings.CancelPDF({ sessionId: props.sessionId, jobId: activeJob } as app.JobRequest)).catch(() => {})
}

async function fetchRevision(): Promise<string> {
  const value: unknown = await call(() => bindings.PreparePDF({ sessionId: props.sessionId, fileId: props.fileId } as app.PDFInfoRequest))
  if (!record(value) || typeof value.fileId !== 'string' || value.fileId !== props.fileId ||
    typeof value.revision !== 'string' || !/^sha256:[0-9a-f]{64}$/.test(value.revision)) {
    throw new BridgeError('INVALID_ASSET', 'Приложение не подтвердило локальный PDF.', true)
  }
  return value.revision
}

async function requestPage(next: number, targetRevision = revision.value) {
  if (!alive || !targetRevision) return
  cancelActive()
  const stamp = ++generation
  page.value = next
  loading.value = true
  error.value = ''
  errorCode.value = ''
  picture.value = undefined
  const currentJob = crypto.randomUUID()
  jobId = currentJob
  try {
    const value: unknown = await call(() => bindings.RenderPDF({
      sessionId: props.sessionId, fileId: props.fileId, revision: targetRevision, page: next, jobId: currentJob,
    } as app.PDFRequest))
    if (!alive || stamp !== generation || jobId !== currentJob || !record(value)) return
    if (value.jobId !== currentJob || value.page !== next || value.revision !== targetRevision) {
      throw new BridgeError('INVALID_ASSET', 'Ответ предпросмотра PDF устарел.', true)
    }
    if (typeof value.pages === 'number' && Number.isSafeInteger(value.pages) && value.pages > 0) pages.value = value.pages
    if (record(value.diagnostic)) {
      const { code, message, retryable: canRetry } = value.diagnostic
      if (typeof code === 'string' && typeof message === 'string' && typeof canRetry === 'boolean') {
        error.value = message
        errorCode.value = code
        retryable.value = canRetry
        return
      }
      throw new BridgeError('INVALID_ASSET', 'Приложение вернуло неполную ошибку PDF.', true)
    }
    picture.value = parseAsset(value.asset)
    if (typeof value.pages !== 'number' || !Number.isSafeInteger(value.pages) || value.pages < 1) {
      throw new BridgeError('INVALID_ASSET', 'Приложение не подтвердило число страниц PDF.', true)
    }
    pages.value = value.pages
  } catch (reason) {
    if (!alive || stamp !== generation) return
    if (reason instanceof BridgeError && reason.code === 'RENDER_CANCELLED') return
    error.value = explanation(reason)
    errorCode.value = reason instanceof BridgeError ? reason.code : ''
    retryable.value = reason instanceof BridgeError ? reason.retryable : true
  } finally {
    if (alive && stamp === generation) {
      loading.value = false
      if (jobId === currentJob) jobId = ''
    }
  }
}

async function prepare(targetPage = 1) {
  loading.value = true
  error.value = ''
  errorCode.value = ''
  picture.value = undefined
  try {
    let nextRevision = props.revision ?? ''
    if (!nextRevision) nextRevision = await fetchRevision()
    if (!alive) return
    revision.value = nextRevision
    await requestPage(targetPage, nextRevision)
  } catch (reason) {
    if (!alive) return
    loading.value = false
    error.value = explanation(reason)
    errorCode.value = reason instanceof BridgeError ? reason.code : ''
    retryable.value = reason instanceof BridgeError ? reason.retryable : true
  }
}

function previous() {
  if (canPrevious.value) void requestPage(page.value - 1)
}

function next() {
  if (canNext.value) void requestPage(page.value + 1)
}

async function retry() {
  if (loading.value) return
  const conflict = ['REVISION_CONFLICT', 'FILE_MISSING', 'SOURCE_CHANGED', 'DELETE_PLAN_UNAVAILABLE'].includes(errorCode.value)
  if (conflict || !revision.value) {
    const target = page.value
    revision.value = ''
    loading.value = true
    error.value = ''
    errorCode.value = ''
    picture.value = undefined
    try {
      const fresh = await fetchRevision()
      if (!alive) return
      revision.value = fresh
      await requestPage(target, fresh)
    } catch (reason) {
      if (!alive) return
      loading.value = false
      error.value = explanation(reason)
      errorCode.value = reason instanceof BridgeError ? reason.code : ''
      retryable.value = reason instanceof BridgeError ? reason.retryable : true
    }
    return
  }
  await requestPage(page.value)
}

function keys(event: KeyboardEvent) {
  if (event.key === 'ArrowLeft' || event.key === 'PageUp') {
    event.preventDefault()
    previous()
  } else if (event.key === 'ArrowRight' || event.key === 'PageDown') {
    event.preventDefault()
    next()
  }
}

function close() {
  emit('close')
}

onMounted(async () => {
  opener = document.activeElement instanceof HTMLElement ? document.activeElement : null
  await nextTick()
  const element = dialog.value
  if (element && !element.open) {
    if (typeof element.showModal === 'function') element.showModal()
    else element.setAttribute('open', '')
  }
  closeButton.value?.focus()
  await prepare(1)
})

onBeforeUnmount(() => {
  alive = false
  generation++
  cancelActive()
  const element = dialog.value
  if (element && element.open) {
    if (typeof element.close === 'function') element.close()
    else element.removeAttribute('open')
  }
  const returnTo = opener
  opener = null
  if (returnTo?.isConnected) returnTo.focus()
})
</script>

<template>
  <dialog ref="dialog" class="dialog pdf-viewer" aria-labelledby="pdf-viewer-title" @cancel.prevent="close" @keydown="keys">
    <div class="pdf-viewer-body">
      <div class="pdf-viewer-toolbar">
        <h2 id="pdf-viewer-title">{{ label }}</h2>
        <span class="pdf-page-counter" role="status">
          Страница {{ page }}<template v-if="pages > 0"> из {{ pages }}</template>
        </span>
        <div class="row-actions">
          <button type="button" class="ghost" aria-label="Предыдущая страница" :disabled="!canPrevious" @click="previous">Назад</button>
          <button type="button" class="ghost" aria-label="Следующая страница" :disabled="!canNext" @click="next">Вперёд</button>
          <button ref="closeButton" type="button" class="ghost" @click="close">Закрыть</button>
        </div>
      </div>
      <div class="pdf-viewer-stage">
        <p v-if="loading" role="status">Загрузка страницы PDF…</p>
        <img
          v-else-if="picture" :src="picture.url" :alt="label + ' — страница ' + page"
          :width="picture.width" :height="picture.height"
        >
        <div v-if="error" class="message error pdf-viewer-error" role="alert">
          <span>{{ error }}</span>
          <button type="button" class="link-button" :disabled="loading" @click="retry">Повторить</button>
        </div>
      </div>
    </div>
  </dialog>
</template>
