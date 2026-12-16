<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, useTemplateRef, watch } from 'vue'
import { bindings, call } from '../../bridge'
import { renderMarkdown, slug } from './markdown'

const props = defineProps<{ text: string; sessionId: string; fileId: string; scroll: number; source: boolean; tabKey: string }>()
const emit = defineEmits<{ link: [target: string, wiki: boolean]; position: [key: string, scroll: number] }>()
const root = useTemplateRef('root')
const html = computed(() => renderMarkdown(props.text))
let generation = 0

async function showImages() {
  const stamp = ++generation
  const from = { sessionId: props.sessionId, fromId: props.fileId }
  await nextTick()
  if (!root.value || stamp !== generation || props.source) return
  const labels = Array.from(root.value.querySelectorAll<HTMLElement>('[data-image]')).slice(0, 30)
  for (const label of labels) {
    if (stamp !== generation) return
    const target = label.dataset.image
    if (!target) continue
    try {
      let node
      if (label.dataset.wiki) {
        const resolved = await call(() => bindings.ResolveDocumentLink({ ...from, target, wiki: true }))
        if (stamp !== generation) return
        if (resolved.state !== 'resolved' || !resolved.candidates[0]) {
          const button = document.createElement('button')
          button.type = 'button'
          button.className = 'document-link'
          button.dataset.target = target
          button.dataset.wiki = '1'
          button.textContent = label.textContent
          label.replaceChildren(button)
          continue
        }
        node = resolved.candidates[0].node
      } else {
        node = await call(() => bindings.ResolveLink({ ...from, target }))
      }
      if (stamp !== generation || node.kind !== 'image') continue
      const asset = await call(() => bindings.ReadAsset({ sessionId: from.sessionId, fileId: node.id, revision: '' }))
      if (stamp !== generation || !label.isConnected ||
        !/^image\/(?:png|jpeg|gif|webp)$/.test(asset.mime) || typeof asset.base64 !== 'string') continue
      const image = document.createElement('img')
      image.alt = label.textContent ?? ''
      image.loading = 'lazy'
      const desired = Number(label.dataset.width)
      image.width = desired > 0 ? Math.min(desired, 1200) : asset.width
      image.height = Math.round(asset.height * image.width / asset.width)
      image.src = 'data:' + asset.mime + ';base64,' + asset.base64
      label.replaceChildren(image)
    } catch {
      if (stamp === generation && label.isConnected) label.append(' · недоступно')
    }
  }
}

onMounted(() => {
  if (root.value) root.value.scrollTop = props.scroll
  void showImages()
})
watch([html, () => props.fileId], () => { void showImages() }, { flush: 'post' })
onBeforeUnmount(() => {
  generation++
  emit('position', props.tabKey, root.value?.scrollTop ?? 0)
})

function navigate(event: MouseEvent) {
  if (!(event.target instanceof Element)) return
  const link = event.target.closest<HTMLElement>('button[data-target]')
  if (link?.dataset.target) emit('link', link.dataset.target, link.dataset.wiki === '1')
}

function heading(fragment: string) {
  const title = slug(fragment)
  for (const element of root.value?.querySelectorAll<HTMLElement>('[data-heading]') ?? []) {
    if (element.dataset.heading === title) {
      element.scrollIntoView({ block: 'start' })
      return
    }
  }
}

defineExpose({ heading })
</script>

<template>
  <div ref="root" class="preview-scroll" @click="navigate" @scroll.passive="emit('position', tabKey, root?.scrollTop ?? 0)">
    <article v-if="source" class="document">
      <pre><code>{{ text }}</code></pre>
    </article>
    <!-- Markdown-It escapes raw HTML. Link and image renderers only emit local data attributes. -->
    <!-- eslint-disable-next-line vue/no-v-html -->
    <article v-else class="document" v-html="html" />
  </div>
</template>
