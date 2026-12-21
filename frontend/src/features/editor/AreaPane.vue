<script setup lang="ts">
import { computed, nextTick, ref, useTemplateRef } from 'vue'
import { storeToRefs } from 'pinia'
import { useWorkspace, type Tab, type TabGroup } from '../workspace/store'
import { useGit } from '../git/store'
import { diagramEngine, isMarkdown } from '../preview/formats'
import SourceEditor from './SourceEditor.vue'
import MarkdownPreview from '../preview/MarkdownPreview.vue'
import VisualPreview from '../preview/VisualPreview.vue'
import type { EditorState } from '@codemirror/state'
import type { ChangeDesc } from '@codemirror/state'
import type { PendingTableCell } from './markdownTable'
import type { vault } from '../../bridge'

const props = defineProps<{
  areaId: string
  sessionId: string
  epoch: number
  allowCellEdit?: boolean
}>()

const emit = defineEmits<{
  link: [target: string, wiki: boolean]
  openResource: [node: vault.Node, line: number]
  pasteFiles: [tabKey: string, files: File[], range: { from: number; to: number }]
  dropFiles: [tabKey: string, files: File[], position: number]
  message: [message: string]
  settings: []
  closeTab: [tabKey: string]
  sourceLine: [tabKey: string, line: number]
  selectImage: [tabKey: string, order: number]
  navigate: [areaId: string, direction: -1 | 1]
}>()

const store = useWorkspace()
const git = useGit()
const { tabs, areas, activeKey, focusedAreaId } = storeToRefs(store)
const { settings: gitSettings } = storeToRefs(git)
const editorRef = useTemplateRef<InstanceType<typeof SourceEditor>>('editor')
const previewRef = useTemplateRef<InstanceType<typeof MarkdownPreview>>('preview')
const dragKey = ref('')
const dropTarget = ref('')

const groupFormOpen = ref(false)
const renamingGroup = ref('')
const groupName = ref('')
const groupInput = useTemplateRef<HTMLInputElement>('groupInput')
const area = computed(() => areas.value.find(item => item.id === props.areaId))
const areaViews = computed(() => {
  const byKey = new Map(tabs.value.map(item => [item.key, item]))
  return (area.value?.viewKeys ?? []).map(key => byKey.get(key)).filter((item): item is Tab => !!item)
})
const areaGroups = computed<TabGroup[]>(() => store.areaGroups(props.areaId))
const visibleViews = computed(() => areaViews.value.filter(view =>
  !view.groupId || !store.groups[view.groupId]?.collapsed))
const focused = computed(() => focusedAreaId.value === props.areaId)
const tab = computed<Tab | undefined>(() => {
  const areaValue = area.value
  if (!areaValue) return undefined
  return visibleViews.value.find(item => item.key === activeKey.value) ??
    visibleViews.value.find(item => item.key === areaValue.activeKey) ??
    visibleViews.value[0] ??
    areaViews.value.find(item => item.key === activeKey.value) ??
    areaViews.value.find(item => item.key === areaValue.activeKey) ??
    areaViews.value[0]
})

function openCreateGroup() {
  renamingGroup.value = ''
  groupName.value = ''
  groupFormOpen.value = true
  void nextTick(() => groupInput.value?.focus())
}

function openRenameGroup(group: TabGroup) {
  groupFormOpen.value = false
  renamingGroup.value = group.id
  groupName.value = group.name
  void nextTick(() => {
    groupInput.value?.focus()
    groupInput.value?.select()
  })
}

function closeGroupForm() {
  groupFormOpen.value = false
  renamingGroup.value = ''
  groupName.value = ''
}

function submitGroupForm() {
  if (renamingGroup.value) {
    if (!store.renameGroup(renamingGroup.value, groupName.value)) return
  } else if (!store.createGroup(props.areaId, groupName.value)) {
    return
  }
  closeGroupForm()
}

function assignGroup(view: Tab, event: Event) {
  const value = (event.target as HTMLSelectElement).value
  store.moveTabToGroup(view.key, value || undefined)
}

function effectiveMode(value: Tab | undefined) {
  if (!value) return undefined
  if (gitSettings.value?.readOnly || (value.mode === 'live' && (value.base.readOnly || !isMarkdown(value.path)))) return 'read'
  return value.mode
}

const mode = computed(() => effectiveMode(tab.value))
const showPreview = computed(() => mode.value === 'read' || mode.value === 'split')
const editorState = computed<EditorState | undefined>(() => tab.value ? store.state(tab.value) : undefined)
const content = computed(() => editorState.value?.doc.toString() ?? '')
const diagram = computed(() => tab.value ? diagramEngine(tab.value.path) : undefined)
const tabKey = computed(() => tab.value?.key ?? '')
const tabPath = computed(() => tab.value?.path ?? '')
const readOnly = computed(() => !!gitSettings.value?.readOnly || !!tab.value?.base.readOnly)
const attachments = computed(() => !!tab.value && isMarkdown(tab.value.path) && !readOnly.value)
const allowCellEdit = computed(() => props.allowCellEdit !== false && !gitSettings.value?.readOnly)

function focus() {
  if (!focused.value) store.focusArea(props.areaId)
}

function activate(value: Tab) {
  store.activateTab(value)
}

function close(value: Tab) {
  emit('closeTab', value.key)
}

function onDragStart(event: DragEvent, value: Tab) {
  dragKey.value = value.key
  if (event.dataTransfer) {
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('text/plain', value.key)
  }
}

function onDragOver(event: DragEvent, target = '') {
  if (!dragKey.value) return
  event.preventDefault()
  if (event.dataTransfer) event.dataTransfer.dropEffect = 'move'
  dropTarget.value = target
}

function onDrop(event: DragEvent, index?: number) {
  event.preventDefault()
  event.stopPropagation()
  const key = dragKey.value || event.dataTransfer?.getData('text/plain') || ''
  dragKey.value = ''
  dropTarget.value = ''
  if (!key) return
  store.moveTab(key, props.areaId, index)
}

function onDragEnd() {
  dragKey.value = ''
  dropTarget.value = ''
}

function updateSource(key: string, next: EditorState, changed: boolean, changes?: readonly ChangeDesc[]) {
  const view = tabs.value.find(item => item.key === key)
  if (view) store.updateEditor(view, next, changed, changes)
}

function updatePendingCell(key: string, cell: PendingTableCell | undefined) {
  const view = tabs.value.find(item => item.key === key)
  if (view) view.pendingCell = cell
}

function rememberScroll(key: string, pane: 'editorScroll' | 'previewScroll', scroll: number) {
  store.rememberScroll(key, pane, scroll)
}

function followLink(target: string, wiki: boolean) {
  emit('link', target, wiki)
}

function openResource(node: vault.Node, line: number) {
  emit('openResource', node, line)
}

function pasteFiles(key: string, files: File[], range: { from: number; to: number }) {
  emit('pasteFiles', key, files, range)
}

function dropFiles(key: string, files: File[], position: number) {
  emit('dropFiles', key, files, position)
}

function message(value: string) {
  emit('message', value)
}

async function focusEditor() {
  await nextTick()
  editorRef.value?.focus()
}

function forward(name: string, ...args: unknown[]) {
  const target = editorRef.value as unknown as Record<string, (...values: unknown[]) => unknown> | undefined
  if (target && typeof target[name] === 'function') return target[name](...args)
  return undefined
}

defineExpose({
  focusEditor,
  focus: () => { void focusEditor() },
  commitTableCell: () => editorRef.value?.commitTableCell() ?? true,
  reveal: (line: number) => { forward('reveal', line) },
  revealRange: (line: number, column: number, text: string) => forward('revealRange', line, column, text),
  heading: (fragment: string) => {
    if (mode.value === 'live') forward('heading', fragment)
    else previewRef.value?.heading(fragment)
  },
  insert: (value: string) => forward('insert', value),
  insertLinks: (links: string[], placement?: number | { from: number; to: number }) => forward('insertLinks', links, placement),
  createTable: () => forward('createTable'),
  restoreScroll: (editorTop: number, previewTop: number) => {
    editorRef.value?.scrollTo(editorTop)
    previewRef.value?.scrollTo(previewTop)
  },
  previewLinkAtCursor: () => {
    const target = editorRef.value as unknown as { previewLinkAtCursor?: () => boolean } | undefined
    return target?.previewLinkAtCursor?.() ?? false
  },
  updateTableOfContents: () => {
    const target = editorRef.value as unknown as { updateTableOfContents?: () => Promise<boolean> } | undefined
    return target?.updateTableOfContents?.() ?? Promise.resolve(false)
  },
  replaceTextRange: (from: number, to: number, insert: string, expectedText: string) => {
    const target = editorRef.value as unknown as {
      replaceTextRange?: (from: number, to: number, insert: string, expectedText: string) => boolean
    } | undefined
    return target?.replaceTextRange?.(from, to, insert, expectedText) ?? false
  },
  applyTextEdits: (edits: readonly { start: number; end: number; newText: string }[], expectedText: string) => {
    const target = editorRef.value as unknown as {
      applyTextEdits?: (edits: readonly { start: number; end: number; newText: string }[], expectedText: string) => boolean
    } | undefined
    return target?.applyTextEdits?.(edits, expectedText) ?? false
  },
})
</script>

<template>
  <section
    class="editor-area" :class="{ 'focused-area': focused, 'drop-target': dropTarget === areaId }"
    aria-label="Панель документа" :data-area-id="areaId"
    @pointerdown.capture="focus" @focusin="focus"
    @dragover="onDragOver($event)" @drop="onDrop($event)" @dragleave="dropTarget === '' ? undefined : dropTarget = ''"
  >
    <div v-if="areaViews.length" class="tabs area-tabs" aria-label="Открытые вкладки">
      <div class="tab-groups" role="group" aria-label="Группы вкладок">
        <div
          v-for="group in areaGroups" :key="group.id" class="tab-group" :class="{ 'tab-group-collapsed': group.collapsed }"
        >
          <button
            type="button" class="ghost tab-group-toggle"
            :aria-expanded="!group.collapsed"
            :aria-label="(group.collapsed ? 'Развернуть группу ' : 'Свернуть группу ') + group.name"
            @click.stop="store.collapseGroup(group.id, !group.collapsed)"
          >{{ group.collapsed ? '▸' : '▾' }} {{ group.name }}</button>
          <button
            type="button" class="ghost tab-group-rename" :aria-label="'Переименовать группу ' + group.name"
            @click.stop="openRenameGroup(group)"
          >✎</button>
          <button
            type="button" class="ghost tab-group-dissolve" :aria-label="'Распустить группу ' + group.name"
            @click.stop="store.dissolveGroup(group.id)"
          >Распустить</button>
        </div>
        <form v-if="groupFormOpen || renamingGroup" class="tab-group-form" @submit.prevent="submitGroupForm">
          <input
            ref="groupInput" v-model="groupName" aria-label="Имя группы вкладок" maxlength="80"
            autocomplete="off" placeholder="Имя группы"
            @keydown.esc.stop.prevent="closeGroupForm"
          >
          <button type="submit" class="ghost">{{ renamingGroup ? 'Сохранить' : 'Создать' }}</button>
          <button type="button" class="ghost" @click="closeGroupForm">Отмена</button>
        </form>
        <button
          v-else type="button" class="ghost create-group-button" aria-label="Создать группу вкладок"
          @click.stop="openCreateGroup"
        >+ Группа</button>
      </div>
      <div
        v-for="view in visibleViews" :key="view.key" class="tab"
        :class="{ 'active-tab': tab?.key === view.key && focused }" draggable="true"
        @dragstart="onDragStart($event, view)" @dragend="onDragEnd"
        @dragover.stop="onDragOver($event, view.key)" @drop.stop="onDrop($event, areaViews.indexOf(view))"
      >
        <button
          :title="view.path" :aria-label="view.path.split('/').at(-1) + ' — ' + store.statusLabel(view)"
          :aria-current="tab?.key === view.key && focused ? 'page' : undefined" @click="activate(view)"
        >
          {{ view.path.split('/').at(-1) }}<span class="save-state" :class="store.tabStatus(view)" aria-hidden="true">{{ store.tabStatus(view) === 'saved' ? '✓' : store.tabStatus(view) === 'external' ? '!' : '●' }}</span>
        </button>
        <select
          v-if="areaGroups.length" class="tab-group-select" :aria-label="'Группа вкладки ' + view.path.split('/').at(-1)"
          :value="view.groupId ?? ''" @click.stop @change="assignGroup(view, $event)"
        >
          <option value="">Без группы</option>
          <option v-for="group in areaGroups" :key="group.id" :value="group.id">{{ group.name }}</option>
        </select>
        <button class="close-tab" :aria-label="'Закрыть ' + view.path" @click.stop="close(view)">×</button>
      </div>
      <div class="area-history-buttons">
        <button
          type="button" class="ghost area-history-back" aria-label="Назад" title="Назад"
          :disabled="!store.canGoBack(areaId)" @click.stop="emit('navigate', areaId, -1)"
        >←</button>
        <button
          type="button" class="ghost area-history-forward" aria-label="Вперёд" title="Вперёд"
          :disabled="!store.canGoForward(areaId)" @click.stop="emit('navigate', areaId, 1)"
        >→</button>
      </div>
      <button
        v-if="areas.length > 1" type="button" class="ghost area-close-button" aria-label="Закрыть область"
        title="Закрыть область" @click.stop="store.closeArea(areaId)"
      >Закрыть область</button>
    </div>
    <div v-if="tab && editorState" class="panes" :class="'mode-' + mode">
      <SourceEditor
        v-if="mode !== 'read'" :key="tab.key" ref="editor"
        :state="editorState" :scroll="tab.editorScroll" :tab-key="tab.key" :live="mode === 'live'"
        :session-id="sessionId" :file-id="tab.fileId" :revision="tab.base.revision"
        :dirty="tab.dirty" :edit-seq="tab.editSeq" :epoch="epoch"
        :pending-cell="tab.pendingCell"
        :attachments="attachments"
        :read-only="readOnly"
        :allow-cell-edit="allowCellEdit"
        @update="updateSource" @pending="updatePendingCell" @message="message"
        @position="(key, scroll) => rememberScroll(key, 'editorScroll', scroll)"
        @paste-files="(files, range) => pasteFiles(tabKey, files, range)"
        @drop-files="(files, position) => dropFiles(tabKey, files, position)"
        @link="followLink" @settings="emit('settings')" @open-resource="openResource"
      />
      <div v-if="showPreview && diagram" class="preview-scroll">
        <article class="document">
          <VisualPreview
            :key="tab.key" :engine="diagram" :source="content" :label="tabPath"
            :session-id="sessionId" :file-id="tab.fileId" :revision="tab.base.revision"
            :dirty="tab.dirty" :edit-seq="tab.editSeq" :epoch="epoch"
            @source="line => emit('sourceLine', tabKey, line)"
            @settings="emit('settings')"
          />
        </article>
      </div>
      <MarkdownPreview
        v-else-if="showPreview" :key="tab.key" ref="preview"
        :text="content" :source="!isMarkdown(tabPath)"
        :session-id="sessionId" :file-id="tab.fileId" :scroll="tab.previewScroll" :tab-key="tabKey"
        :revision="tab.base.revision" :dirty="tab.dirty" :edit-seq="tab.editSeq" :epoch="epoch"
        :read-only="readOnly" :allow-cell-edit="allowCellEdit"
        @position="(key, scroll) => rememberScroll(key, 'previewScroll', scroll)"
        @link="followLink" @source-line="line => emit('sourceLine', tabKey, line)"
        @open-resource="openResource"
        @select-image="(order: number) => emit('selectImage', tabKey, order)"
        @settings="emit('settings')"
      />
    </div>
    <div v-else class="empty-document area-empty"><p>Выберите файл для этой области.</p></div>
  </section>
</template>
