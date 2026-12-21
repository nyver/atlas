<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, shallowRef, useTemplateRef, watch } from 'vue'
import type { vault } from '../../bridge'
import { markdownDocument, slug } from './markdown'
import VisualPreview from './VisualPreview.vue'
import VisualEmbed from './VisualEmbed.vue'
import AtlasQueryBlock from '../bases/AtlasQueryBlock.vue'
import type { BaseRow } from '../bases/format'
import { useLinkPreview } from '../navigation/linkPreview'

const props = defineProps<{
  text: string; sessionId: string; fileId: string; scroll: number; source: boolean; tabKey: string
  revision: string; dirty: boolean; editSeq: number; epoch: number
  readOnly?: boolean; allowCellEdit?: boolean
}>()
const emit = defineEmits<{
  link: [target: string, wiki: boolean]; position: [key: string, scroll: number]; sourceLine: [line: number]
  openResource: [node: vault.Node, line: number]; settings: []; selectImage: [order: number]
}>()
type Attachment = {
  element: HTMLElement; key: string; target: string; wiki: boolean; label: string; caption?: string
  width?: number; order: number
}
type Block = { element: HTMLElement; key: number; position: number }

const root = useTemplateRef('root')
const linkPreview = useLinkPreview()

function linkFromEvent(event: Event): HTMLElement | null {
  if (!(event.target instanceof Element)) return null
  const link = event.target.closest<HTMLElement>('button[data-target]')
  return link && root.value?.contains(link) ? link : null
}

function hoverLink(event: MouseEvent) {
  const link = linkFromEvent(event)
  if (!link?.dataset.target) return
  void linkPreview.requestAt({
    sessionId: props.sessionId, fromId: props.fileId, target: link.dataset.target,
    wiki: link.dataset.wiki === '1', x: event.clientX, y: event.clientY,
  })
}

function leaveLink(event: MouseEvent) {
  const link = linkFromEvent(event)
  if (!link) return
  const related = event.relatedTarget instanceof Node ? event.relatedTarget : null
  if (related && link.contains(related)) return
  linkPreview.hide()
}

function focusLink(event: FocusEvent) {
  const link = linkFromEvent(event)
  if (!link?.dataset.target) return
  const rect = link.getBoundingClientRect()
  void linkPreview.requestAt({
    sessionId: props.sessionId, fromId: props.fileId, target: link.dataset.target,
    wiki: link.dataset.wiki === '1', x: rect.left, y: rect.bottom + 4,
  })
}

function blurLink(event: FocusEvent) {
  const link = linkFromEvent(event)
  if (!link) return
  const related = event.relatedTarget instanceof Node ? event.relatedTarget : null
  if (related && link.contains(related)) return
  linkPreview.hide()
}

const documentPreview = computed(() => markdownDocument(props.text))
const attachments = shallowRef<Attachment[]>([])
const blocks = shallowRef<Block[]>([])
const queryBlocks = shallowRef<Block[]>([])
const diagrams = computed(() => blocks.value.flatMap(block => {
  const descriptor = documentPreview.value.diagrams[block.position]
  return descriptor ? [{ ...block, ...descriptor }] : []
}))
const queries = computed(() => queryBlocks.value.flatMap(block => {
  const descriptor = documentPreview.value.queries[block.position]
  return descriptor ? [{ ...block, ...descriptor }] : []
}))
let generation = 0

function openQueryRow(row: BaseRow) {
  if (!row.fileId) return
  emit('openResource', {
    id: row.fileId,
    name: row.title || row.path.split('/').at(-1) || row.path,
    path: row.path,
    kind: 'note',
    readOnly: false,
  }, 0)
}

async function findTargets() {
  const stamp = ++generation
  await nextTick()
  if (!root.value || stamp !== generation) return
  const assets = Array.from(root.value.querySelectorAll<HTMLElement>('[data-image],[data-embed]'))
  const points = Array.from(root.value.querySelectorAll<HTMLElement>('[data-diagram]'))
  const queryPoints = Array.from(root.value.querySelectorAll<HTMLElement>('[data-atlas-query]'))
  attachments.value = assets.map((element, index) => {
    const target = element.dataset.image ?? element.dataset.embed ?? ''
    const width = Number(element.dataset.width)
    const label = element.dataset.label ?? element.textContent ?? ''
    const caption = element.dataset.caption ?? ''
    const order = Number(element.dataset.order)
    if (element.dataset.label === undefined) {
      element.dataset.label = label
      element.textContent = ''
    }
    return { element, key: index + ':' + target, target, wiki: element.dataset.wiki === '1', label,
      caption: caption || undefined, order: Number.isSafeInteger(order) ? order : -1,
      width: Number.isSafeInteger(width) && width > 0 ? Math.min(width, 1200) : undefined }
  })
  blocks.value = points.map((element, index) => ({ element, key: index, position: Number(element.dataset.diagram) }))
  queryBlocks.value = queryPoints.map((element, index) => ({ element, key: index, position: Number(element.dataset.atlasQuery) }))
}

onMounted(() => {
  if (root.value) root.value.scrollTop = props.scroll
  void findTargets()
})
watch([() => documentPreview.value.html, () => props.source, () => props.fileId, () => props.text], () => { void findTargets() }, { flush: 'post' })
onBeforeUnmount(() => {
  generation++
  emit('position', props.tabKey, root.value?.scrollTop ?? 0)
})

function navigate(event: MouseEvent) {
  if (!(event.target instanceof Element)) return
  const link = event.target.closest<HTMLElement>('button[data-target]')
  if (link?.dataset.target) {
    linkPreview.hide()
    emit('link', link.dataset.target, link.dataset.wiki === '1')
  }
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

defineExpose({
  heading,
  scrollTo: (top: number) => { if (root.value) root.value.scrollTop = Math.max(0, top) },
})
</script>

<template>
  <div ref="root" class="preview-scroll" @click="navigate" @mouseover="hoverLink" @mouseout="leaveLink" @focusin="focusLink" @focusout="blurLink" @scroll.passive="emit('position', tabKey, root?.scrollTop ?? 0)">
    <article v-if="source" class="document">
      <pre><code>{{ text }}</code></pre>
    </article>
    <!-- Markdown-It escapes raw HTML. Link, asset and diagram renderers emit only local data attributes. -->
    <!-- eslint-disable-next-line vue/no-v-html -->
    <article v-else class="document" v-html="documentPreview.html" />
    <Teleport v-for="entry in attachments" :key="entry.key" :to="entry.element">
      <VisualEmbed
        :from-id="fileId" :session-id="sessionId" :target="entry.target" :wiki="entry.wiki"
        :label="entry.label" :caption="entry.caption" :width="entry.width" :epoch="epoch"
        @click="entry.order >= 0 && emit('selectImage', entry.order)"
        @open="(node, line) => emit('openResource', node, line)" @settings="emit('settings')"
      />
    </Teleport>
    <Teleport v-for="block in diagrams" :key="block.key" :to="block.element">
      <VisualPreview
        :engine="block.engine" :source="block.source" :first-line="block.firstLine"
        :session-id="sessionId" :file-id="fileId" :revision="revision"
        :edit-seq="editSeq" :dirty="dirty" :epoch="epoch" :label="'Схема ' + (block.position + 1)"
        @settings="emit('settings')" @source="line => emit('sourceLine', line)"
      />
    </Teleport>
    <Teleport v-for="block in queries" :key="'query-' + block.key" :to="block.element">
      <AtlasQueryBlock
        :session-id="sessionId" :query="block.source" :first-line="block.firstLine"
        :from="block.from" :to="block.to" :block-text="block.blockText" :tab-key="tabKey"
        :read-only="readOnly" :allow-cell-edit="allowCellEdit" :epoch="epoch" :live="false"
        @open="openQueryRow" @source="line => emit('sourceLine', line)"
      />
    </Teleport>
  </div>
</template>
