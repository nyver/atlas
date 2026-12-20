<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { bindings, BridgeError, call, explanation } from '../../bridge'
import type { VisualEngine } from './formats'
import type { DiagramPreviewCache, PreviewPicture } from './diagramCache'
import { useDiagramViewerStore } from './diagramViewer'

const props = defineProps<{
  engine: VisualEngine
  sessionId: string
  fileId: string
  revision: string
  label: string
  caption?: string
  source?: string
  firstLine?: number
  editSeq?: number
  dirty?: boolean
  width?: number
  epoch?: number
  compact?: boolean
  diagramCache?: DiagramPreviewCache
}>()
const emit = defineEmits<{ source: [line: number]; settings: []; resize: [] }>()
const root = useTemplateRef('root')
const visible = ref(false)
const mode = ref<'picture' | 'code'>('picture')
const diagram = computed(() => props.engine === 'mermaid' || props.engine === 'plantuml')
const diagramKey = computed(() => diagram.value && props.source ? JSON.stringify([
  props.sessionId, props.fileId, props.engine, props.revision, props.source, props.epoch, props.width,
]) : undefined)
const picture = ref<PreviewPicture>()
let pictureKey: string | undefined
const issue = ref<{ text: string; line: number; settings: boolean; retryable: boolean }>()
const loading = ref(false)
const stale = ref(false)
let timer: ReturnType<typeof setTimeout> | undefined
let observer: IntersectionObserver | undefined
let sizeObserver: ResizeObserver | undefined
let job: { sessionId: string; jobId: string } | undefined
let version = 0
const viewer = useDiagramViewerStore()

function openViewer() {
  const shown = picture.value
  if (!shown) return
  const snapshot = {
    sessionId: props.sessionId, fileId: props.fileId, revision: props.revision, engine: props.engine,
    source: props.source ?? '', firstLine: props.firstLine ?? 0, editSeq: props.editSeq ?? 0, dirty: props.dirty ?? false,
  }
  viewer.open({
    label: props.label,
    picture: shown,
    rerender: async (scale: number, signal: AbortSignal) => {
      const sourceHash = snapshot.source ? Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(snapshot.source))),
        value => value.toString(16).padStart(2, '0')).join('') : ''
      if (signal.aborted) throw new BridgeError('CANCELLED', 'Перерендер отменён.', true)
      const nextJob = { sessionId: snapshot.sessionId, jobId: crypto.randomUUID() }
      const cancel = () => { void call(() => bindings.CancelPreview(nextJob)).catch(() => {}) }
      signal.addEventListener('abort', cancel, { once: true })
      try {
        const response = await call(() => bindings.RenderDiagram({ ...nextJob, fileId: snapshot.fileId,
          revision: snapshot.dirty ? '' : snapshot.revision, engine: snapshot.engine, source: snapshot.source,
          sourceHash, firstLine: snapshot.firstLine, editSeq: snapshot.editSeq, dirty: snapshot.dirty, theme: 'default', scale }))
        if (signal.aborted) throw new BridgeError('CANCELLED', 'Перерендер отменён.', true)
        if (response.jobId !== nextJob.jobId || response.editSeq !== snapshot.editSeq || (sourceHash && response.sourceHash !== sourceHash)) {
          throw new BridgeError('INVALID_ASSET', 'Ответ предпросмотра устарел.', true)
        }
        if (response.diagnostic) {
          const { code, message, retryable } = response.diagnostic
          throw new BridgeError(code, message, retryable)
        }
        return parseAsset(response.asset)
      } finally {
        signal.removeEventListener('abort', cancel)
      }
    },
  })
}

function parseAsset(asset: unknown): PreviewPicture {
  if (typeof asset !== 'object' || !asset) throw new BridgeError('INVALID_ASSET', 'Приложение вернуло неполное превью.')
  const { mime, base64, width, height } = asset as Record<string, unknown>
  if (typeof mime !== 'string' || !/^image\/(?:png|jpeg|gif|webp)$/.test(mime) || typeof base64 !== 'string' ||
      !base64 || typeof width !== 'number' || typeof height !== 'number' || !Number.isSafeInteger(width) ||
      !Number.isSafeInteger(height) || width < 1 || height < 1) {
    throw new BridgeError('INVALID_ASSET', 'Приложение вернуло неполное превью.')
  }
  return { url: `data:${mime};base64,${base64}`, width, height }
}

function displayAsset(asset: unknown) {
  const parsed = parseAsset(asset)
  const displayWidth = props.width ? Math.min(props.width, 1200) : parsed.width
  return { url: parsed.url, width: displayWidth, height: Math.max(1, Math.round(parsed.height * displayWidth / parsed.width)) }
}

function cancel() {
  version++
  clearTimeout(timer)
  timer = undefined
  if (job) {
    const active = job
    job = undefined
    void call(() => bindings.CancelPreview(active)).catch(() => {})
  }
  loading.value = false
}

function failure(cause: unknown, line = 0) {
  if (props.compact) picture.value = undefined
  const bridgeError = cause instanceof BridgeError ? cause : undefined
  issue.value = { text: explanation(cause), line, retryable: bridgeError?.retryable ?? false,
    settings: ['JAVA_UNAVAILABLE', 'PLANTUML_UNAVAILABLE', 'GRAPHVIZ_UNAVAILABLE', 'RENDER_CONFIG', 'RENDER_BUNDLE'].includes(bridgeError?.code ?? '') }
}

async function load(stamp: number) {
  const { sessionId, fileId, revision, engine } = props
  const key = diagramKey.value
  try {
    if (engine === 'image') {
      const asset = await call(() => bindings.ReadAsset({ sessionId, fileId, revision }))
      if (stamp === version) picture.value = displayAsset(asset)
    } else {
      const source = props.source ?? ''
      const editSeq = props.editSeq ?? 0
      const sourceHash = source ? Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(source))),
        value => value.toString(16).padStart(2, '0')).join('') : ''
      if (stamp !== version) return
      const nextJob = { sessionId, jobId: crypto.randomUUID() }
      job = nextJob
      const response = await call(() => bindings.RenderDiagram({ ...nextJob, fileId, revision: props.dirty ? '' : revision,
        engine, source, sourceHash, firstLine: props.firstLine ?? 0, editSeq, dirty: props.dirty ?? false, theme: 'default', scale: 1 }))
      if (stamp !== version) return
      if (response.jobId !== nextJob.jobId || response.editSeq !== editSeq || (sourceHash && response.sourceHash !== sourceHash)) {
        throw new BridgeError('INVALID_ASSET', 'Ответ предпросмотра устарел.', true)
      }
      if (response.diagnostic) {
        const { code, message, retryable } = response.diagnostic
        failure(new BridgeError(code, message, retryable), response.line)
        return
      }
      const rendered = displayAsset(response.asset)
      picture.value = rendered
      pictureKey = key
      if (key) props.diagramCache?.set(key, rendered)
    }
    if (stamp === version) stale.value = false
  } catch (reason) {
    if (stamp === version) failure(reason)
  } finally {
    if (stamp === version) {
      job = undefined
      loading.value = false
    }
  }
}

function schedule(delay = 500) {
  cancel()
  if (!visible.value || mode.value !== 'picture') return
  issue.value = undefined
  const key = diagramKey.value
  if (key) {
    const cached = props.diagramCache?.get(key) ?? (pictureKey === key ? picture.value : undefined)
    if (cached) {
      picture.value = cached
      pictureKey = key
      stale.value = false
      return
    }
  }
  loading.value = true
  const stamp = version
  timer = setTimeout(() => { void load(stamp) }, delay)
}

watch(() => [props.sessionId, props.fileId, props.engine], () => {
  picture.value = undefined
  pictureKey = undefined
  stale.value = false
  issue.value = undefined
})
watch(() => [props.revision, props.source, props.editSeq, props.firstLine, props.epoch], () => {
  stale.value = Boolean(picture.value)
})
watch(() => [visible.value, mode.value, props.sessionId, props.fileId, props.engine, props.revision,
  props.source, props.firstLine, props.editSeq, props.dirty, props.width, props.epoch], () => schedule())
onMounted(() => {
  if (props.compact && root.value && typeof ResizeObserver !== 'undefined') {
    sizeObserver = new ResizeObserver(() => emit('resize'))
    sizeObserver.observe(root.value)
  }
  if (!root.value || typeof IntersectionObserver === 'undefined') {
    visible.value = true
    return
  }
  observer = new IntersectionObserver(([entry]) => { visible.value = entry.isIntersecting },
    { root: root.value.closest('.preview-scroll, .cm-scroller'), rootMargin: '360px' })
  observer.observe(root.value)
})
onBeforeUnmount(() => { observer?.disconnect(); sizeObserver?.disconnect(); cancel() })
</script>

<template>
  <span ref="root" class="visual-preview" :aria-label="label">
    <span v-if="compact" class="row-actions visual-controls">
      <button type="button" class="link-button" @click="emit('source', firstLine || 1)">Править {{ engine === 'plantuml' ? 'PlantUML' : 'Mermaid' }}</button>
      <button type="button" class="link-button" :disabled="!picture" @click="openViewer">Развернуть</button>
    </span>
    <span v-else-if="diagram" class="row-actions visual-controls">
      <button type="button" class="ghost" :aria-pressed="mode === 'code'" @click="mode = 'code'">Код</button>
      <button type="button" class="ghost" :aria-pressed="mode === 'picture'" @click="mode = 'picture'">Схема</button>
      <button type="button" class="link-button" @click="emit('source', issue?.line || firstLine || 1)">К исходнику</button>
      <button type="button" class="link-button" :disabled="!picture" @click="openViewer">Развернуть</button>
    </span>
    <code v-if="diagram && (mode === 'code' || (issue && !picture))" class="diagram-code">{{ source }}</code>
    <img
      v-if="mode === 'picture' && picture" :src="picture.url" :alt="label" :width="picture.width" :height="picture.height"
      @click="compact && emit('source', firstLine || 1)"
    >
    <span v-if="caption" class="visual-caption">{{ caption }}</span>
    <span v-if="mode === 'picture' && stale && picture" class="visual-status" role="status">Предпросмотр устарел</span>
    <span v-if="loading" class="visual-status" role="status">Построение предпросмотра…</span>
    <span v-if="issue" class="visual-status" role="status">
      <span>{{ issue.text }}</span>
      <button v-if="issue.line" type="button" class="link-button" @click="emit('source', issue.line)">Строка {{ issue.line }}</button>
      <button v-if="issue.settings" type="button" class="link-button" @click="emit('settings')">Настройки рендереров</button>
      <button v-if="issue.retryable" type="button" class="link-button" @click="schedule(0)">Повторить</button>
    </span>
  </span>
</template>
