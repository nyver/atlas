<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { explanation } from '../../bridge'
import {
  attachmentSettings, previewAttachmentSettings, resetAttachmentSettings, setAttachmentSettings,
  type AttachmentSettingsView,
} from '../attachments/api'

const props = defineProps<{ sessionId: string }>()
const emit = defineEmits<{ close: []; saved: [view: AttachmentSettingsView] }>()

const dialog = useTemplateRef<HTMLDialogElement>('dialog')
const folderInput = useTemplateRef<HTMLInputElement>('folderInput')
const folder = ref('')
const template = ref('')
const view = ref<AttachmentSettingsView>()
const example = ref('')
const exampleProblem = ref('')
const loading = ref(true)
const pending = ref(false)
const loadProblem = ref('')
const problem = ref('')
const notice = ref('')
let alive = true
let previous: HTMLElement | null = null
let previewRequest = 0
let previewTimer: ReturnType<typeof setTimeout> | undefined

function apply(viewValue: AttachmentSettingsView) {
  view.value = viewValue
  folder.value = viewValue.settings.folder
  template.value = viewValue.settings.template
  example.value = viewValue.example
  exampleProblem.value = ''
}

async function load() {
  loading.value = true
  loadProblem.value = ''
  problem.value = ''
  notice.value = ''
  try {
    const value = await attachmentSettings(props.sessionId)
    if (!alive) return
    apply(value)
  } catch (reason) {
    if (alive) loadProblem.value = explanation(reason)
  } finally {
    if (alive) loading.value = false
  }
}

async function refreshExample() {
  const sessionId = props.sessionId
  const request = ++previewRequest
  try {
    const result = await previewAttachmentSettings(sessionId, folder.value, template.value)
    if (!alive || request !== previewRequest || sessionId !== props.sessionId) return
    example.value = result
    exampleProblem.value = ''
  } catch (reason) {
    if (!alive || request !== previewRequest || sessionId !== props.sessionId) return
    exampleProblem.value = explanation(reason)
  }
}

watch([folder, template], () => {
  if (loading.value) return
  clearTimeout(previewTimer)
  previewTimer = setTimeout(() => { void refreshExample() }, 80)
})

async function save() {
  if (pending.value || loading.value) return
  pending.value = true
  problem.value = ''
  notice.value = ''
  try {
    const value = await setAttachmentSettings(props.sessionId, folder.value, template.value)
    if (!alive) return
    apply(value)
    notice.value = 'Настройки вложений сохранены.'
    emit('saved', value)
  } catch (reason) {
    if (alive) problem.value = explanation(reason)
  } finally {
    if (alive) pending.value = false
  }
}

async function reset() {
  if (pending.value || loading.value) return
  pending.value = true
  problem.value = ''
  notice.value = ''
  try {
    const value = await resetAttachmentSettings(props.sessionId)
    if (!alive) return
    apply(value)
    notice.value = 'Настройки вложений сброшены.'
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
  await load()
  if (alive) {
    await nextTick()
    folderInput.value?.focus()
  }
})

onBeforeUnmount(() => {
  alive = false
  previewRequest++
  clearTimeout(previewTimer)
  const element = dialog.value
  if (element && element.open) {
    if (typeof element.close === 'function') element.close()
    else element.removeAttribute('open')
  }
  previous?.focus()
})
</script>

<template>
  <dialog ref="dialog" class="dialog attachment-settings-dialog" aria-labelledby="attachment-settings-title" @cancel.prevent="close">
    <form @submit.prevent="save">
      <h2 id="attachment-settings-title">Настройки вложений</h2>
      <p v-if="loading" role="status">Чтение настроек…</p>
      <template v-else>
        <p v-if="loadProblem" class="message error" role="alert">
          <span>{{ loadProblem }}</span>
          <button type="button" class="ghost" @click="load">Повторить</button>
        </p>
        <template v-if="view">
          <label class="dialog-field">
            Папка вложений
            <input
              ref="folderInput" v-model="folder" aria-label="Папка вложений" :disabled="pending"
              placeholder="98 Вложения" maxlength="1024"
            >
            <span class="hint">Относительная папка внутри базы. Можно указать подпапки через <code>/</code>.</span>
          </label>
          <label class="dialog-field">
            Шаблон имени
            <input
              v-model="template" aria-label="Шаблон имени" :disabled="pending"
              placeholder="{date}-{id}" maxlength="180"
            >
            <span class="hint">
              Основа имени без расширения. Доступны <code v-pre>{date}</code>, <code v-pre>{id}</code>,
              <code v-pre>{note}</code> и <code v-pre>{name}</code>.
            </span>
          </label>
          <p class="hint attachment-example" role="status">
            <template v-if="example">Пример: {{ example }}</template>
            <template v-else-if="exampleProblem">Пример недоступен: {{ exampleProblem }}</template>
          </p>
          <p class="hint">По умолчанию: папка «98 Вложения», шаблон «{date}-{id}».</p>
          <p v-if="view.settings.folders?.length" class="hint">
            Учитываемые папки: {{ view.settings.folders.join(', ') }}.
          </p>
        </template>
        <p v-if="problem" class="message error" role="alert">{{ problem }}</p>
        <p v-if="notice" role="status">{{ notice }}</p>
        <div class="dialog-actions">
          <button type="button" class="ghost" :disabled="pending || loading" @click="reset">Сбросить</button>
          <button type="button" class="ghost" :disabled="pending" @click="close">Закрыть</button>
          <button type="submit" class="button primary" :disabled="pending || loading || !view">Сохранить настройки</button>
        </div>
      </template>
    </form>
  </dialog>
</template>
