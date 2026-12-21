<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, shallowRef, useTemplateRef } from 'vue'
import { tableCellText, tableCommandAllowed, type MarkdownTable, type TableCommand, type TablePosition } from './markdownTable'

const props = defineProps<{
  table: MarkdownTable
  editing?: TablePosition & { value: string; error?: string; composing: boolean }
}>()
const emit = defineEmits<{
  start: [row: number, column: number]
  input: [value: string]
  compose: [value: boolean]
  finish: [step: number, focus: boolean]
  cancel: []
  command: [command: TableCommand, row: number, column: number]
  source: [row: number, column: number]
  history: [redo: boolean, row: number, column: number]
}>()

type Item = { command: TableCommand; label: string }
type Menu = TablePosition & { kind: 'row' | 'column'; x: number; y: number; anchor: HTMLElement }
const rowItems: Item[] = [
  { command: 'row-before', label: 'Добавить строку сверху' },
  { command: 'row-after', label: 'Добавить строку снизу' },
  { command: 'row-up', label: 'Переместить строку вверх' },
  { command: 'row-down', label: 'Переместить строку вниз' },
  { command: 'row-copy', label: 'Дублировать строку' },
  { command: 'row-delete', label: 'Удалить строку' },
]
const columnItems: Item[] = [
  { command: 'column-before', label: 'Добавить столбец слева' },
  { command: 'column-after', label: 'Добавить столбец справа' },
  { command: 'column-left', label: 'Переместить столбец влево' },
  { command: 'column-right', label: 'Переместить столбец вправо' },
  { command: 'column-copy', label: 'Дублировать столбец' },
  { command: 'column-delete', label: 'Удалить столбец' },
  { command: 'align-left', label: 'Выровнять по левому краю' },
  { command: 'align-center', label: 'Выровнять по центру' },
  { command: 'align-right', label: 'Выровнять по правому краю' },
  { command: 'align-none', label: 'Сбросить выравнивание' },
]
const menu = shallowRef<Menu>()
const menuRoot = useTemplateRef('menuRoot')
const items = computed(() => menu.value?.kind === 'row' ? rowItems : columnItems)

function closeMenu(restore = false) {
  const anchor = menu.value?.anchor
  menu.value = undefined
  if (restore && anchor?.isConnected) anchor.focus()
}

function menuButtons() { return Array.from(menuRoot.value?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)') ?? []) }

async function openMenu(event: MouseEvent | KeyboardEvent, row: number, column: number, kind: Menu['kind']) {
  if (!(event.currentTarget instanceof HTMLElement)) return
  const anchor = event.currentTarget.closest('button') ?? event.currentTarget.querySelector<HTMLElement>('.table-cell-value, .table-cell-input') ?? event.currentTarget
  const rect = anchor.getBoundingClientRect()
  const pointer = event instanceof MouseEvent && event.type === 'contextmenu'
  menu.value = { row, column, kind, anchor, x: pointer ? event.clientX : rect.left, y: pointer ? event.clientY : rect.bottom }
  await nextTick()
  if (!menu.value || !menuRoot.value) return
  const bounds = menuRoot.value.getBoundingClientRect()
  menu.value = { ...menu.value, x: Math.max(4, Math.min(menu.value.x, window.innerWidth - bounds.width - 4)),
    y: Math.max(4, Math.min(menu.value.y, window.innerHeight - bounds.height - 4)) }
  menuButtons()[0]?.focus()
}

function selectCommand(command: TableCommand) {
  const current = menu.value
  if (!current) return
  closeMenu()
  emit('command', command, current.row, current.column)
}

function menuKey(event: KeyboardEvent) {
  if (event.key === 'Escape' || event.key === 'Tab') {
    event.preventDefault()
    closeMenu(true)
    return
  }
  const buttons = menuButtons()
  const focused = buttons.indexOf(document.activeElement as HTMLButtonElement)
  let index: number
  switch (event.key) {
    case 'ArrowDown': index = (focused + 1) % buttons.length; break
    case 'ArrowUp': index = (focused + buttons.length - 1) % buttons.length; break
    case 'Home': index = 0; break
    case 'End': index = buttons.length - 1; break
    default: return
  }
  event.preventDefault()
  buttons[index]?.focus()
}

function outside(event: MouseEvent) {
  if (menu.value && event.target instanceof Node && !menuRoot.value?.contains(event.target) && !menu.value.anchor.contains(event.target)) closeMenu()
}

onMounted(() => document.addEventListener('mousedown', outside, true))
onBeforeUnmount(() => document.removeEventListener('mousedown', outside, true))

function inCell(row: number, column: number) { return props.editing?.row === row && props.editing.column === column }

function preserveSelection(event: MouseEvent) {
  if (event.button === 0 && !event.shiftKey) event.preventDefault()
}

function start(event: MouseEvent, row: number, column: number) {
  if (!event.shiftKey) emit('start', row, column)
}

function cellKey(event: KeyboardEvent, row: number, column: number) {
  if (historyKey(event, row, column)) return
  if (event.key === 'ContextMenu' || (event.shiftKey && event.key === 'F10')) {
    event.preventDefault()
    void openMenu(event, row, column, row === 0 ? 'column' : 'row')
  }
}

function historyKey(event: KeyboardEvent, row: number, column: number) {
  if (!event.ctrlKey || event.altKey || event.metaKey || !['z', 'y'].includes(event.key.toLowerCase())) return false
  event.preventDefault()
  event.stopPropagation()
  emit('history', event.key.toLowerCase() === 'y' || event.shiftKey, row, column)
  return true
}

function inputBlur(event: FocusEvent) {
  if (event.relatedTarget instanceof Element && event.relatedTarget.closest('.table-context-menu, .action-menu, .action-menu-trigger')) return
  emit('finish', 0, false)
}

function inputKey(event: KeyboardEvent) {
  if (event.isComposing || props.editing?.composing) return
  if (event.key === 'Escape') {
    event.preventDefault()
    emit('cancel')
  } else if (event.key === 'Enter' || event.key === 'Tab') {
    event.preventDefault()
    emit('finish', event.key === 'Tab' ? event.shiftKey ? -1 : 1 : 0, true)
  }
}
</script>

<template>
  <div class="table-grid">
    <div class="table-grid-actions">
      <button type="button" class="link-button" @mousedown="preserveSelection" @click="emit('source', 0, 0)">Править Markdown</button>
      <button v-if="table.rows.length === 1" type="button" class="link-button" @mousedown="preserveSelection" @click="emit('command', 'row-after', 0, 0)">Добавить строку</button>
    </div>
    <table>
      <component :is="section === 0 ? 'thead' : 'tbody'" v-for="section in [0, 1]" :key="section">
        <tr v-for="(row, r) in section === 0 ? table.rows.slice(0, 1) : table.rows.slice(1)" :key="r">
          <component
            :is="section === 0 ? 'th' : 'td'" v-for="(cell, c) in row" :key="c" :scope="section === 0 ? 'col' : undefined"
            :style="{ textAlign: table.alignment[c] || 'left' }"
            @contextmenu.prevent="openMenu($event, r + section, c, section === 0 ? 'column' : 'row')"
          >
            <div class="table-cell-inner">
              <button
                v-if="c === 0" type="button" class="table-menu-trigger" :aria-label="section === 0 ? 'Действия заголовка таблицы' : 'Действия строки ' + (r + 1)"
                aria-haspopup="menu" @mousedown="preserveSelection" @click="openMenu($event, r + section, c, 'row')"
                @keydown="historyKey($event, r + section, c)"
              >⋮</button>
              <textarea
                v-if="inCell(r + section, c) && editing" class="table-cell-input" :data-row="r + section" :data-column="c"
                :aria-label="'Правка ячейки ' + (r + section + 1) + ', ' + (c + 1)" :value="editing.value" rows="1"
                :aria-invalid="!!editing.error" @input="emit('input', ($event.target as HTMLTextAreaElement).value)"
                @compositionstart="emit('compose', true)" @compositionend="emit('compose', false)" @keydown="inputKey"
                @blur="inputBlur"
              />
              <button
                v-else type="button" class="table-cell-value" :data-row="r + section" :data-column="c"
                :aria-label="cell.raw ? undefined : 'Пустая ячейка ' + (r + section + 1) + ', ' + (c + 1)"
                @mousedown="preserveSelection" @click="start($event, r + section, c)" @keydown="cellKey($event, r + section, c)"
              >{{ tableCellText(cell.raw) }}</button>
              <button
                v-if="section === 0" type="button" class="table-menu-trigger" :aria-label="'Действия столбца ' + (c + 1)"
                aria-haspopup="menu" @mousedown="preserveSelection" @click="openMenu($event, r, c, 'column')"
                @keydown="historyKey($event, r, c)"
              >▾</button>
            </div>
          </component>
        </tr>
      </component>
    </table>
    <div v-if="editing?.error" class="table-edit-error" role="alert">{{ editing.error }}</div>
  </div>
  <Teleport to="body">
    <div v-if="menu" ref="menuRoot" class="table-context-menu" role="menu" :aria-label="menu.kind === 'row' ? 'Действия строки' : 'Действия столбца'" :style="{ left: menu.x + 'px', top: menu.y + 'px' }" @keydown="menuKey">
      <button v-for="item in items" :key="item.command" type="button" role="menuitem" :disabled="!tableCommandAllowed(table, item.command, menu.row, menu.column)" @click="selectCommand(item.command)">{{ item.label }}</button>
    </div>
  </Teleport>
</template>
