<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { bindings, BridgeError, call, explanation } from '../../bridge'

const props = defineProps<{ sessionId: string; source: string; label: string }>()
const picture = ref<{ url: string; width: number; height: number }>()
const issue = ref('')
const loading = ref(false)
let version = 0
let job: { sessionId: string; jobId: string } | undefined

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

async function load() {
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
    const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(props.source))
    const sourceHash = Array.from(new Uint8Array(digest), value => value.toString(16).padStart(2, '0')).join('')
    if (stamp !== version) return
    const response = await call(() => bindings.RenderSnippet({ ...request, engine: 'mermaid', source: props.source }))
    if (stamp !== version) return
    if (response.jobId !== request.jobId || response.sourceHash !== sourceHash) {
      throw new BridgeError('INVALID_ASSET', 'Ответ предпросмотра устарел.', true)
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

watch(() => [props.sessionId, props.source], () => { void load() })
onMounted(() => { void load() })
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
  <span class="visual-preview" :aria-label="label">
    <img v-if="picture" :src="picture.url" :alt="label" :width="picture.width" :height="picture.height">
    <span v-if="loading" class="visual-status" role="status">Построение предпросмотра…</span>
    <span v-if="issue" class="visual-status" role="status">
      <span>{{ issue }}</span>
      <button type="button" class="link-button" @click="load">Повторить</button>
    </span>
    <code v-if="issue" class="diagram-code">{{ source }}</code>
  </span>
</template>
