<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { bindings, BridgeError, call, explanation, type app, type assistant } from '../../bridge'
import { useDiagramViewerStore } from '../preview/diagramViewer'
import AssistantEditPreview from './AssistantEditPreview.vue'

const props = defineProps<{ sessionId: string; requestId: string; diagram: assistant.DiagramCode; canStage: boolean }>()
const emit = defineEmits<{
  applied: [results: app.EditApplyResult[]]
  rejected: []
}>()

const picture = ref<{ url: string; width: number; height: number }>()
const issue = ref('')
const loading = ref(false)
const staging = ref(false)
const staged = ref<assistant.FileEdit[]>([])
const stageError = ref('')
let version = 0
let job: { sessionId: string; jobId: string } | undefined
const viewer = useDiagramViewerStore()

function displayAsset(asset: unknown) {
  if (typeof asset !== 'object' || !asset) throw new BridgeError('INVALID_ASSET', 'Приложение вернуло неполное превью.')
  const { mime, base64, width, height } = asset as Record<string, unknown>
  if (typeof mime !== 'string' || !/^image\/(?:png|jpeg|gif|webp)$/.test(mime) || typeof base64 !== 'string' ||
    !base64 || typeof width !== 'number' || typeof height !== 'number' || !Number.isSafeInteger(width) ||
    !Number.isSafeInteger(height) || width < 1 || height < 1) {
    throw new BridgeError('INVALID_ASSET', 'Приложение вернуло неполное превью.')
  }
  return { url: `data:${mime};base64,${base64}`, width, height }
}

async function validate() {
  const stamp = ++version
  issue.value = ''
  picture.value = undefined
  loading.value = true
  if (job) {
    const previous = job
    job = undefined
    void call(() => bindings.CancelPreview(previous)).catch(() => {})
  }
  const request = { sessionId: props.sessionId, jobId: crypto.randomUUID() }
  job = request
  try {
    const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(props.diagram.code))
    const sourceHash = Array.from(new Uint8Array(digest), value => value.toString(16).padStart(2, '0')).join('')
    if (stamp !== version) return
    const response = await call(() => bindings.ValidateDiagram({ ...request, engine: props.diagram.engine, source: props.diagram.code, scale: 1 }))
    if (stamp !== version) return
    if (response.jobId !== request.jobId || response.sourceHash !== sourceHash) {
      throw new BridgeError('INVALID_ASSET', 'Ответ проверки устарел.', true)
    }
    if (response.diagnostic) {
      issue.value = response.diagnostic.message + (response.line > 0 ? ' Строка ' + response.line + '.' : '')
      return
    }
    picture.value = displayAsset(response.asset)
  } catch (reason) {
    if (stamp === version) issue.value = explanation(reason)
  } finally {
    if (stamp === version) {
      job = undefined
      loading.value = false
    }
  }
}

async function stage() {
  if (staging.value || staged.value.length || !picture.value) return
  staging.value = true
  stageError.value = ''
  const ref = { sessionId: props.sessionId, requestId: props.requestId }
  try {
    const edits = await call(() => bindings.StageDiagramEdit(ref))
    if (ref.sessionId === props.sessionId) staged.value = edits
  } catch (reason) {
    if (ref.sessionId === props.sessionId) stageError.value = explanation(reason)
  } finally {
    staging.value = false
  }
}

function openViewer() {
  const shown = picture.value
  if (!shown) return
  const sessionId = props.sessionId
  const source = props.diagram.code
  const engine = props.diagram.engine
  viewer.open({
    label: 'Сгенерированная диаграмма',
    picture: shown,
    rerender: async (scale: number, signal: AbortSignal) => {
      const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(source))
      const sourceHash = Array.from(new Uint8Array(digest), value => value.toString(16).padStart(2, '0')).join('')
      if (signal.aborted) throw new BridgeError('CANCELLED', 'Перерендер отменён.', true)
      const job = { sessionId, jobId: crypto.randomUUID() }
      const cancel = () => { void call(() => bindings.CancelPreview(job)).catch(() => {}) }
      signal.addEventListener('abort', cancel, { once: true })
      try {
        const response = await call(() => bindings.ValidateDiagram({ ...job, engine, source, scale }))
        if (signal.aborted) throw new BridgeError('CANCELLED', 'Перерендер отменён.', true)
        if (response.jobId !== job.jobId || response.sourceHash !== sourceHash) {
          throw new BridgeError('INVALID_ASSET', 'Ответ проверки устарел.', true)
        }
        if (response.diagnostic) {
          const { code, message, retryable } = response.diagnostic
          throw new BridgeError(code, message, retryable)
        }
        return displayAsset(response.asset)
      } finally {
        signal.removeEventListener('abort', cancel)
      }
    },
  })
}

watch(() => [props.sessionId, props.diagram.code, props.diagram.engine], () => { void validate() })
onMounted(() => { void validate() })
onBeforeUnmount(() => {
  version++
  if (job) {
    const active = job
    job = undefined
    void call(() => bindings.CancelPreview(active)).catch(() => {})
  }
})
</script>

<template>
  <section class="assistant-draft" aria-label="Предпросмотр диаграммы">
    <h3>Диаграмма {{ diagram.engine === 'mermaid' ? 'Mermaid' : 'PlantUML' }}</h3>
    <span class="visual-preview" aria-label="Сгенерированная диаграмма">
      <span class="row-actions visual-controls">
        <button type="button" class="link-button" :disabled="!picture" @click="openViewer">Развернуть</button>
      </span>
      <img v-if="picture" :src="picture.url" alt="Сгенерированная диаграмма" :width="picture.width" :height="picture.height">
      <span v-if="loading" class="visual-status" role="status">Проверка синтаксиса…</span>
      <span v-if="issue" class="visual-status" role="status">
        <span>{{ issue }}</span>
        <button type="button" class="link-button" @click="validate">Повторить проверку</button>
      </span>
    </span>
    <details open>
      <summary>Исходник</summary>
      <pre class="diagram-code">{{ diagram.code }}</pre>
    </details>
    <p v-if="issue" class="assistant-muted">Вставка заблокирована: исправьте код у ассистента или вручную.</p>
    <p v-if="stageError" class="message error" role="alert">{{ stageError }}</p>
    <div v-if="canStage && !staged.length" class="row-actions">
      <button type="button" class="button" :disabled="staging || !picture" @click="stage()">
        {{ staging ? 'Подготовка…' : 'Подготовить вставку в документ' }}
      </button>
    </div>
    <AssistantEditPreview
      v-if="staged.length" :session-id="sessionId" :request-id="requestId" :edits="staged"
      @applied="results => emit('applied', results)" @rejected="emit('rejected')"
    />
  </section>
</template>
