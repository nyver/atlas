<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { bindings, call, explanation, type vault } from '../../bridge'
import { visualEngine } from './formats'
import VisualPreview from './VisualPreview.vue'

const props = defineProps<{ sessionId: string; fromId: string; target: string; wiki: boolean; label: string; caption?: string; width?: number; epoch?: number }>()
const emit = defineEmits<{ open: [node: vault.Node, line: number]; settings: [] }>()
const resolved = ref<{ node: vault.Node; revision: string; source?: string }>()
const error = ref('')
const engine = computed(() => resolved.value && visualEngine(resolved.value.node.path))
const root = useTemplateRef('root')
const visible = ref(false)
let observer: IntersectionObserver | undefined

watch(() => [props.sessionId, props.fromId, props.target, props.wiki, props.epoch, visible.value], (_, old, invalidate) => {
  let valid = true
  invalidate(() => { valid = false })
  const { sessionId, fromId, target, wiki } = props
  if (old && old.slice(0, 4).some((value, i) => value !== [sessionId, fromId, target, wiki][i])) resolved.value = undefined
  if (!visible.value) return
  error.value = ''
  void (async () => {
    try {
      const node = await call(() => bindings.ResolveVisual({ sessionId, fromId, target, wiki }))
      if (!valid) return
      if (node.kind === 'source') {
        const doc = await call(() => bindings.RefreshFile({ sessionId, fileId: node.id }))
        if (valid && doc.fileId === node.id) resolved.value = { node, revision: doc.revision, source: doc.text }
        else if (valid) throw new Error('stale preview source')
      } else {
        resolved.value = { node, revision: '' }
      }
    } catch (reason) {
      if (valid) {
        error.value = explanation(reason)
        resolved.value = undefined
      }
    }
  })()
}, { immediate: true })

onMounted(() => {
  if (!root.value || typeof IntersectionObserver === 'undefined') {
    visible.value = true
    return
  }
  observer = new IntersectionObserver(([entry]) => { visible.value = entry.isIntersecting },
    { root: root.value.closest('.preview-scroll'), rootMargin: '360px' })
  observer.observe(root.value)
})
onBeforeUnmount(() => observer?.disconnect())
</script>

<template>
  <span ref="root" class="visual-embed">
    <VisualPreview
      v-if="resolved && engine" :engine="engine" :session-id="sessionId" :file-id="resolved.node.id"
      :revision="resolved.revision" :source="resolved.source" :label="label" :caption="caption" :width="width" :epoch="epoch"
      @source="line => resolved && emit('open', resolved.node, line)" @settings="emit('settings')"
    />
    <span v-else class="asset-label" :role="error ? 'status' : undefined">{{ label }}<template v-if="error"> · {{ error }}</template></span>
  </span>
</template>
