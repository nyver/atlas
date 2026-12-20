<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import { explanation, type app, type vault } from '../../bridge'
import { listTemplates, notesSettings, setNotesSettings } from '../notes/api'

const props = defineProps<{ sessionId: string }>()
const emit = defineEmits<{ close: []; saved: [settings: app.NotesSettingsView] }>()

const dialog = useTemplateRef<HTMLDialogElement>('dialog')
const maskInput = useTemplateRef<HTMLInputElement>('maskInput')
const dailyMask = ref('')
const dailyTemplate = ref('')
const captureDestination = ref('inbox')
const hotkey = ref('')
const templates = ref<vault.TemplateInfo[]>([])
const view = ref<app.NotesSettingsView>()
const loading = ref(true)
const pending = ref(false)
const loadProblem = ref('')
const templatesProblem = ref('')
const problem = ref('')
const notice = ref('')
let alive = true
let previous: HTMLElement | null = null

const customTemplates = computed(() => templates.value.filter(item => item.source === 'file'))
const templateOptions = computed(() => {
  const options = customTemplates.value.map(item => ({
    value: item.name, label: item.path ? item.name + ' — ' + item.path : item.name,
  }))
  if (dailyTemplate.value && !options.some(item => item.value === dailyTemplate.value)) {
    options.push({ value: dailyTemplate.value, label: dailyTemplate.value + ' — недоступен' })
  }
  return options
})
const hotkeyLabel = computed(() => {
  const status = view.value?.hotkey
  if (!status || !status.configured) return 'Сочетание не назначено.'
  if (status.registered) return 'Сочетание зарегистрировано: ' + status.configured
  return 'Сочетание не зарегистрировано' + (status.problem ? ': ' + status.problem.message : '.')
})

async function load() {
  loading.value = true
  loadProblem.value = ''
  problem.value = ''
  try {
    const value = await notesSettings(props.sessionId)
    if (!alive) return
    view.value = value
    dailyMask.value = value.settings.dailyMask
    dailyTemplate.value = value.settings.dailyTemplate ?? ''
    captureDestination.value = value.settings.captureDestination
    hotkey.value = value.settings.hotkey ?? ''
  } catch (reason) {
    if (alive) loadProblem.value = explanation(reason)
  } finally {
    if (alive) loading.value = false
  }
}

async function loadTemplates() {
  templatesProblem.value = ''
  try {
    const list = await listTemplates(props.sessionId)
    if (alive) templates.value = list
  } catch (reason) {
    if (alive) templatesProblem.value = explanation(reason)
  }
}

async function save() {
  if (pending.value || loading.value) return
  pending.value = true
  problem.value = ''
  notice.value = ''
  try {
    const value = await setNotesSettings({
      sessionId: props.sessionId,
      dailyMask: dailyMask.value,
      dailyTemplate: dailyTemplate.value,
      captureDestination: captureDestination.value,
      hotkey: hotkey.value.trim(),
    })
    if (!alive) return
    view.value = value
    dailyMask.value = value.settings.dailyMask
    dailyTemplate.value = value.settings.dailyTemplate ?? ''
    captureDestination.value = value.settings.captureDestination
    hotkey.value = value.settings.hotkey ?? ''
    notice.value = 'Настройки заметок сохранены.'
    emit('saved', value)
  } catch (reason) {
    if (alive) problem.value = explanation(reason)
  } finally {
    if (alive) pending.value = false
  }
}

function close() {
  if (!pending.value) emit('close')
}

onMounted(async () => {
  previous = document.activeElement instanceof HTMLElement ? document.activeElement : null
  await nextTick()
  const element = dialog.value
  if (element && !element.open) {
    if (typeof element.showModal === 'function') element.showModal()
    else element.setAttribute('open', '')
  }
  void loadTemplates()
  await load()
  if (alive) {
    await nextTick()
    maskInput.value?.focus()
  }
})

onBeforeUnmount(() => {
  alive = false
  const element = dialog.value
  if (element && element.open) {
    if (typeof element.close === 'function') element.close()
    else element.removeAttribute('open')
  }
  previous?.focus()
})
</script>

<template>
  <dialog ref="dialog" class="dialog notes-settings-dialog" aria-labelledby="notes-settings-title" @cancel.prevent="close">
    <form @submit.prevent="save">
      <h2 id="notes-settings-title">Настройки заметок</h2>
      <p v-if="loading" role="status">Чтение настроек…</p>
      <template v-else>
        <p v-if="loadProblem" class="message error" role="alert">
          <span>{{ loadProblem }}</span>
          <button type="button" class="ghost" @click="load">Повторить</button>
        </p>
        <template v-if="view">
          <label class="dialog-field">
            Маска дневной заметки
            <input
              ref="maskInput" v-model="dailyMask" aria-label="Маска дневной заметки" :disabled="pending"
              placeholder="Daily/YYYY/MM/YYYY-MM-DD.md"
            >
            <span class="hint">Относительный путь внутри базы. Обязательны YYYY, MM, DD, разделитель / и расширение .md.</span>
          </label>
          <label class="dialog-field">
            Шаблон дневной заметки
            <select v-model="dailyTemplate" aria-label="Шаблон дневной заметки" :disabled="pending">
              <option value="">Без шаблона</option>
              <option v-for="item in templateOptions" :key="item.value" :value="item.value">{{ item.label }}</option>
            </select>
            <span class="hint">Файл из папки Templates/ применяется только при первом создании. Доступны <code v-pre>{{date}}</code>, <code v-pre>{{name}}</code> и <code v-pre>{{folder}}</code>.</span>
          </label>
          <p v-if="templatesProblem" class="hint" role="status">Список шаблонов недоступен: {{ templatesProblem }}</p>
          <label class="dialog-field">
            Назначение захвата
            <select v-model="captureDestination" aria-label="Назначение захвата" :disabled="pending">
              <option value="inbox">Inbox</option>
              <option value="today">Сегодня</option>
            </select>
          </label>
          <label class="dialog-field">
            Глобальное сочетание
            <input
              v-model="hotkey" aria-label="Глобальное сочетание" :disabled="pending"
              placeholder="Ctrl+Alt+Shift+N" maxlength="64"
            >
            <span class="hint">Оставьте пустым, чтобы отключить. Формат: модификатор и клавиша A–Z, 0–9 или F1–F24.</span>
          </label>
          <p class="hint" role="status">{{ hotkeyLabel }}</p>
          <p v-if="view.hotkey.problem" class="message error" role="alert">{{ view.hotkey.problem.message }}</p>
        </template>
        <p v-if="problem" class="message error" role="alert">{{ problem }}</p>
        <p v-if="notice" role="status">{{ notice }}</p>
        <div class="dialog-actions">
          <button type="button" class="ghost" :disabled="pending" @click="close">Закрыть</button>
          <button type="submit" class="button primary" :disabled="pending || loading || !view">Сохранить настройки</button>
        </div>
      </template>
    </form>
  </dialog>
</template>
