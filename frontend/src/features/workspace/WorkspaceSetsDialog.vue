<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { useWorkspace } from './store'

const emit = defineEmits<{
  close: []
  open: [name: string]
}>()

const store = useWorkspace()
const dialog = useTemplateRef<HTMLDialogElement>('dialog')
const nameInput = useTemplateRef<HTMLInputElement>('nameInput')
const name = ref('')
const localError = ref('')
const busy = ref(false)
const renaming = ref('')
const renameValue = ref('')
const notice = ref('')
let returnFocus: HTMLElement | null = null

const errorText = computed(() => localError.value)
const loading = computed(() => busy.value || store.workspacesLoading)

watch(() => store.error, value => {
  if (value) localError.value = value
})

function fail(fallback: string) {
  localError.value = store.error || fallback
}

async function saveNew() {
  if (busy.value) return
  const trimmed = name.value.trim()
  if (!trimmed) {
    localError.value = 'Укажите имя пространства.'
    nameInput.value?.focus()
    return
  }
  busy.value = true
  localError.value = ''
  notice.value = ''
  const saved = await store.saveNamedWorkspace(trimmed)
  busy.value = false
  if (!saved) {
    fail('Не удалось сохранить пространство.')
    nameInput.value?.focus()
    return
  }
  name.value = ''
  notice.value = 'Пространство сохранено.'
}

async function update(item: typeof store.namedWorkspaces[number]) {
  if (busy.value) return
  busy.value = true
  localError.value = ''
  notice.value = ''
  const saved = await store.saveNamedWorkspace(item.name, item.revision)
  busy.value = false
  if (!saved) {
    fail('Не удалось обновить пространство.')
    return
  }
  notice.value = 'Пространство обновлено.'
}

function startRename(item: typeof store.namedWorkspaces[number]) {
  renaming.value = item.name
  renameValue.value = item.name
  localError.value = ''
  notice.value = ''
  void nextTick(() => {
    const input = dialog.value?.querySelector<HTMLInputElement>('input[aria-label="Новое имя пространства"]')
    input?.focus()
    input?.select()
  })
}

function cancelRename() {
  renaming.value = ''
  renameValue.value = ''
}

async function submitRename(item: typeof store.namedWorkspaces[number]) {
  if (busy.value) return
  busy.value = true
  localError.value = ''
  notice.value = ''
  const ok = await store.renameNamedWorkspace(item.name, renameValue.value, item.revision)
  busy.value = false
  if (!ok) {
    fail('Не удалось переименовать пространство.')
    return
  }
  cancelRename()
  notice.value = 'Пространство переименовано.'
}

async function remove(item: typeof store.namedWorkspaces[number]) {
  if (busy.value) return
  busy.value = true
  localError.value = ''
  notice.value = ''
  const ok = await store.deleteNamedWorkspace(item.name, item.revision)
  busy.value = false
  if (!ok) {
    fail('Не удалось удалить пространство.')
    return
  }
  notice.value = 'Пространство удалено.'
}

function close() {
  emit('close')
}

onMounted(async () => {
  returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
  const element = dialog.value
  if (element && !element.open) {
    if (typeof element.showModal === 'function') element.showModal()
    else element.setAttribute('open', '')
  }
  await store.loadNamedWorkspaces()
  nameInput.value?.focus()
})

onBeforeUnmount(() => {
  dialog.value?.close()
  returnFocus?.focus()
  returnFocus = null
})
</script>

<template>
  <dialog ref="dialog" class="dialog workspace-sets-dialog" aria-labelledby="workspace-sets-title" @cancel.prevent="close">
    <div class="section-title">
      <h2 id="workspace-sets-title">Рабочие пространства</h2>
      <button type="button" class="ghost" aria-label="Закрыть рабочие пространства" @click="close">×</button>
    </div>
    <p class="hint">Сохраните состав и расположение открытых документов, чтобы вернуться к ним позже. Текст черновиков и вопрос ассистента в набор не попадают.</p>
    <form class="workspace-set-save" @submit.prevent="saveNew">
      <label class="dialog-field">Имя пространства
        <input ref="nameInput" v-model="name" aria-label="Имя пространства" maxlength="80" autocomplete="off" :disabled="busy">
      </label>
      <button type="submit" class="button primary" :disabled="busy">Сохранить пространство</button>
    </form>
    <p v-if="errorText" class="message error workspace-set-error" role="alert">{{ errorText }}</p>
    <p v-if="notice" role="status">{{ notice }}</p>
    <p v-if="loading" role="status">Загрузка пространств…</p>
    <p v-else-if="!store.namedWorkspaces.length">Сохранённых пространств пока нет.</p>
    <ul v-else class="workspace-set-list" aria-label="Сохранённые пространства">
      <li v-for="item in store.namedWorkspaces" :key="item.name + ':' + item.revision" class="workspace-set-item">
        <strong class="workspace-set-name">{{ item.name }}</strong>
        <span v-if="item.layout.missing?.length" class="workspace-set-missing">
          Недоступные файлы: {{ item.layout.missing.join(', ') }}
        </span>
        <span v-else class="workspace-set-files">Вкладок: {{ item.layout.tabs.length }}</span>
        <div v-if="renaming === item.name" class="workspace-set-rename">
          <input v-model="renameValue" aria-label="Новое имя пространства" maxlength="80" autocomplete="off" :disabled="busy">
          <button type="button" class="ghost" :disabled="busy" @click="submitRename(item)">Сохранить имя</button>
          <button type="button" class="ghost" :disabled="busy" @click="cancelRename">Отмена</button>
        </div>
        <div v-else class="row-actions">
          <button type="button" class="button" :disabled="busy" @click="emit('open', item.name)">Открыть пространство {{ item.name }}</button>
          <button type="button" class="ghost" :disabled="busy" @click="update(item)">Обновить пространство {{ item.name }}</button>
          <button type="button" class="ghost" :disabled="busy" @click="startRename(item)">Переименовать пространство {{ item.name }}</button>
          <button type="button" class="ghost" :disabled="busy" @click="remove(item)">Удалить пространство {{ item.name }}</button>
        </div>
      </li>
    </ul>
  </dialog>
</template>
