<script setup lang="ts">
import { nextTick, ref, useTemplateRef, watch } from 'vue'
import { bindings, call, explanation, type app } from '../../bridge'
import { useWorkspace } from '../workspace/store'
import BasesBuilder from './BasesBuilder.vue'
import BasesView from './BasesView.vue'
import { formatQueryBlock } from './block'
import type { BaseDefinition, BasePageResponse, BaseRow } from './format'

const props = defineProps<{
  sessionId: string
  query: string
  firstLine: number
  from: number
  to: number
  blockText: string
  tabKey: string
  readOnly?: boolean
  allowCellEdit?: boolean
  epoch?: number
  live?: boolean
}>()
const emit = defineEmits<{
  open: [row: BaseRow]
  source: [line: number]
  saved: [detail: { path: string; key: string }]
}>()

const store = useWorkspace()
const root = useTemplateRef<HTMLElement>('root')
const configureButton = useTemplateRef<HTMLButtonElement>('configureButton')
const builderOpen = ref(false)
const builderDefinition = ref<BaseDefinition>()
const builderInitialError = ref('')
const builderPreview = ref<{ definition: BaseDefinition; text: string; valid: boolean; error: string }>()
const openingBuilder = ref(false)
const switchingView = ref(false)
const openError = ref('')
const sourceOpen = ref(false)
const currentView = ref('TABLE')
let builderOriginal: { from: number; to: number; text: string } | undefined

const views = [
  { type: 'TABLE', label: 'Table' },
  { type: 'KANBAN', label: 'Kanban' },
  { type: 'CALENDAR', label: 'Calendar' },
  { type: 'GALLERY', label: 'Gallery' },
] as const

function formatError(message: string) {
  if (!props.firstLine) return message
  const match = message.match(/^(.*) \((\d+):(\d+)\)$/s)
  if (!match) return message
  return `${match[1]} (строка ${props.firstLine + Number(match[2]) - 1}, столбец ${match[3]})`
}

function clone<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T
}

async function parseDefinition(definition: BaseDefinition) {
  return call(() => bindings.ParseBases({ definition } as unknown as app.BasesParseRequest))
}

async function parseQueryText(text: string) {
  return call(() => bindings.ParseBases({ text } as unknown as app.BasesParseRequest))
}

async function openBuilder(override?: BaseDefinition) {
  if (props.readOnly || openingBuilder.value || builderOpen.value) return
  openError.value = ''
  openingBuilder.value = true
  try {
    let definition: BaseDefinition
    if (override) {
      definition = override
    } else {
      const parsed = await parseQueryText(props.query)
      definition = clone(parsed.definition)
      currentView.value = definition.view?.type || 'TABLE'
    }
    builderOriginal = { from: props.from, to: props.to, text: props.blockText }
    builderDefinition.value = definition
    builderInitialError.value = ''
    builderPreview.value = { definition, text: override ? '' : props.query, valid: true, error: '' }
    builderOpen.value = true
  } catch (reason) {
    openError.value = 'Не удалось открыть конструктор: ' + formatError(explanation(reason)) + ' Исправьте запрос в исходнике.'
  } finally {
    openingBuilder.value = false
  }
}

function onBuilderPreview(payload: { definition: BaseDefinition; text: string; valid: boolean; error: string }) {
  builderPreview.value = payload
  if (payload.valid) currentView.value = payload.definition.view?.type || currentView.value
}

async function applyDefinitionText(text: string): Promise<boolean> {
  if (props.readOnly) {
    openError.value = 'Документ доступен только для чтения — изменение определения заблокировано.'
    return false
  }
  const original = builderOriginal ?? { from: props.from, to: props.to, text: props.blockText }
  const replacement = formatQueryBlock(text)
  const applied = store.applyQueryBlock(props.tabKey, original.from, original.to, original.text, replacement)
  if (!applied) {
    openError.value = 'Исходный блок или буфер заметки изменился. Настройки сохранены в форме — сверьте их с текущим текстом и примените снова или отмените.'
    return false
  }
  return true
}

async function onBuilderApply(payload: { definition: BaseDefinition; text: string }) {
  openError.value = ''
  const applied = await applyDefinitionText(payload.text)
  if (!applied) return
  builderOpen.value = false
  builderDefinition.value = undefined
  builderOriginal = undefined
  currentView.value = payload.definition.view?.type || 'TABLE'
}

function closeBuilder() {
  builderOpen.value = false
  builderDefinition.value = undefined
  builderInitialError.value = ''
  builderOriginal = undefined
  openError.value = ''
  void nextTick(() => configureButton.value?.focus())
}

async function switchView(type: string) {
  if (props.readOnly || builderOpen.value || switchingView.value || type === currentView.value) return
  openError.value = ''
  switchingView.value = true
  try {
    let definition: BaseDefinition
    if (builderPreview.value?.valid && builderOpen.value) {
      definition = clone(builderPreview.value.definition)
    } else {
      const parsed = await parseQueryText(props.query)
      definition = clone(parsed.definition)
    }
    definition.view = { ...(definition.view ?? { type: 'TABLE' }), type }
    if ((type === 'KANBAN' || type === 'CALENDAR') && !definition.view.field?.trim()) {
      switchingView.value = false
      await openBuilder(definition)
      builderInitialError.value = 'Выберите поле раскладки BY для этого вида.'
      return
    }
    if (type === 'TABLE' || type === 'GALLERY') delete definition.view.field
    const parsed = await parseDefinition(definition)
    const applied = await applyDefinitionText(parsed.text)
    if (applied) currentView.value = type
  } catch (reason) {
    openError.value = 'Не удалось изменить вид: ' + formatError(explanation(reason))
  } finally {
    switchingView.value = false
  }
}

function toggleSource() {
  if (props.live) {
    emit('source', Math.max(1, props.firstLine - 1))
    return
  }
  sourceOpen.value = !sourceOpen.value
}

function onLoaded(response: BasePageResponse) {
  if (!builderOpen.value && response.view?.type) currentView.value = response.view.type
}

watch(() => props.query, () => {
  openError.value = ''
})

watch(() => props.readOnly, value => {
  if (value && builderOpen.value) closeBuilder()
})

defineExpose({ openBuilder, switchView, closeBuilder })
</script>

<template>
  <div ref="root" class="atlas-query-block" :class="{ 'is-building': builderOpen }">
    <div class="atlas-query-toolbar">
      <span class="atlas-query-badge">Atlas Bases</span>
      <div v-if="!builderOpen" class="bases-view-switch" role="group" aria-label="Вид представления">
        <button
          v-for="view in views" :key="view.type" type="button" class="ghost bases-view-button"
          :aria-pressed="currentView === view.type" :disabled="readOnly || switchingView"
          :title="readOnly ? 'Документ доступен только для чтения' : undefined"
          @click="switchView(view.type)"
        >{{ view.label }}</button>
      </div>
      <div class="atlas-query-actions">
        <button
          v-if="!builderOpen" ref="configureButton" type="button" class="ghost bases-configure-button"
          :disabled="readOnly || openingBuilder" :title="readOnly ? 'Документ доступен только для чтения' : undefined"
          @click="openBuilder()"
        >{{ openingBuilder ? 'Открытие…' : 'Настроить' }}</button>
        <button v-if="!builderOpen" type="button" class="ghost bases-source-button" :aria-expanded="sourceOpen" @click="toggleSource">
          {{ live ? 'Показать в исходнике' : (sourceOpen ? 'Скрыть исходник' : 'Исходник') }}
        </button>
      </div>
    </div>
    <p v-if="openError" class="atlas-query-block-error" role="alert">
      <span>{{ openError }}</span>
      <button type="button" class="link-button" @click="emit('source', Math.max(1, firstLine - 1))">К исходнику</button>
    </p>
    <details v-if="!live && !builderOpen" class="bases-source-details" :open="sourceOpen">
      <summary @click.prevent="sourceOpen = !sourceOpen">Исходник запроса</summary>
      <pre v-if="sourceOpen"><code>{{ query }}</code></pre>
    </details>

    <BasesBuilder
      v-if="builderOpen && builderDefinition"
      :session-id="sessionId" :definition="builderDefinition" :first-line="firstLine" :initial-error="builderInitialError"
      @preview="onBuilderPreview" @apply="onBuilderApply" @cancel="closeBuilder"
    >
      <template #preview="{ definition, valid }">
        <BasesView
          v-if="valid" :session-id="sessionId" :definition="definition" :epoch="epoch" :first-line="firstLine"
          :allow-edit="false" @open="row => emit('open', row)"
        />
      </template>
    </BasesBuilder>

    <BasesView
      v-else :session-id="sessionId" :query="query" :epoch="epoch" :first-line="firstLine"
      :allow-edit="allowCellEdit !== false" @open="row => emit('open', row)" @loaded="onLoaded"
      @saved="detail => emit('saved', detail)"
    />
  </div>
</template>
