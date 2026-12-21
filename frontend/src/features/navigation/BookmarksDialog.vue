<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import { useWorkspace } from '../workspace/store'
import { useBookmarks } from './bookmarks'
import type { vault } from '../../bridge'

const emit = defineEmits<{
  close: []
  open: [bookmark: vault.BookmarkView]
}>()

const workspace = useWorkspace()
const bookmarks = useBookmarks()
const dialog = useTemplateRef<HTMLDialogElement>('dialog')
const notice = ref('')
let returnFocus: HTMLElement | null = null

const currentPosition = computed(() => {
  const tab = workspace.current
  if (!tab) return undefined
  const state = workspace.state(tab)
  if (!state) return undefined
  const offset = Math.max(0, Math.min(state.doc.length, tab.cursor))
  return { fileId: tab.fileId, line: state.doc.lineAt(offset).number }
})

function statusLabel(bookmark: vault.BookmarkView) {
  switch (bookmark.state) {
    case 'resolved': return 'Найдена'
    case 'file_missing': return 'Файл недоступен'
    case 'ambiguous': return 'Неоднозначное совпадение'
    default: return 'Цель не найдена'
  }
}

function targetLabel(bookmark: vault.BookmarkView) {
  return bookmark.kind === 'heading'
    ? `раздел «${bookmark.heading}»`
    : `строка ${bookmark.currentLine || bookmark.line}`
}

async function add(kind: 'line' | 'heading') {
  const position = currentPosition.value
  notice.value = ''
  if (!position) {
    bookmarks.error = 'Откройте заметку и установите курсор.'
    return
  }
  if (await bookmarks.add(position.fileId, kind, position.line)) {
    notice.value = kind === 'heading' ? 'Закладка раздела добавлена.' : 'Закладка строки добавлена.'
  }
}

async function remove(bookmark: vault.BookmarkView) {
  notice.value = ''
  if (await bookmarks.remove(bookmark.id)) notice.value = 'Закладка удалена.'
}

async function rebind(bookmark: vault.BookmarkView) {
  const position = currentPosition.value
  notice.value = ''
  if (!position) {
    bookmarks.error = 'Откройте заметку и установите курсор.'
    return
  }
  const kind: 'line' | 'heading' = bookmark.kind === 'heading' ? 'heading' : 'line'
  if (await bookmarks.rebind(bookmark.id, position.fileId, kind, position.line)) {
    notice.value = 'Закладка привязана заново.'
  }
}

function open(bookmark: vault.BookmarkView) {
  if (bookmark.state !== 'resolved') return
  emit('open', bookmark)
}

onMounted(async () => {
  returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
  const element = dialog.value
  if (element && !element.open) {
    if (typeof element.showModal === 'function') element.showModal()
    else element.setAttribute('open', '')
  }
  if (!bookmarks.sessionId && workspace.active?.sessionId) await bookmarks.bind(workspace.active.sessionId)
  else await bookmarks.load()
  await nextTick()
  dialog.value?.querySelector<HTMLButtonElement>('button')?.focus()
})

onBeforeUnmount(() => {
  dialog.value?.close()
  returnFocus?.focus()
  returnFocus = null
})
</script>

<template>
  <dialog ref="dialog" class="dialog bookmarks-dialog" aria-labelledby="bookmarks-title" @cancel.prevent="emit('close')">
    <div class="section-title">
      <h2 id="bookmarks-title">Закладки</h2>
      <button type="button" class="ghost" aria-label="Закрыть закладки" @click="emit('close')">×</button>
    </div>
    <div class="row-actions bookmarks-add">
      <button type="button" class="button" :disabled="bookmarks.loading || !currentPosition" @click="add('line')">Добавить закладку строки</button>
      <button type="button" class="ghost" :disabled="bookmarks.loading || !currentPosition" @click="add('heading')">Добавить закладку раздела</button>
    </div>
    <p v-if="bookmarks.error" class="message error" role="alert">{{ bookmarks.error }}</p>
    <p v-if="notice" role="status">{{ notice }}</p>
    <p v-if="bookmarks.loading" role="status">Загрузка закладок…</p>
    <p v-else-if="!bookmarks.catalog.bookmarks.length">Закладок пока нет.</p>
    <ul v-else class="bookmark-list" aria-label="Список закладок">
      <li v-for="bookmark in bookmarks.catalog.bookmarks" :key="bookmark.id" class="bookmark-item">
        <div class="bookmark-heading">
          <strong>{{ bookmark.path }}</strong>
          <span>{{ targetLabel(bookmark) }}</span>
          <span class="bookmark-state" :data-state="bookmark.state">{{ statusLabel(bookmark) }}</span>
        </div>
        <p v-if="bookmark.excerpt" class="bookmark-excerpt">{{ bookmark.excerpt }}</p>
        <p v-if="bookmark.state === 'ambiguous' && bookmark.candidateLines?.length" class="bookmark-candidates">
          Кандидаты: {{ bookmark.candidateLines.map(line => 'строка ' + line).join(', ') }}
        </p>
        <div class="row-actions">
          <button type="button" class="button" :disabled="bookmark.state !== 'resolved'" @click="open(bookmark)">Открыть закладку {{ bookmark.path }}</button>
          <button type="button" class="ghost" :disabled="bookmarks.loading || !currentPosition" @click="rebind(bookmark)">Перепривязать закладку {{ bookmark.path }}</button>
          <button type="button" class="ghost" :disabled="bookmarks.loading" @click="remove(bookmark)">Удалить закладку {{ bookmark.path }}</button>
        </div>
      </li>
    </ul>
  </dialog>
</template>
