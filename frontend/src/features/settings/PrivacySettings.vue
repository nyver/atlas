<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, useTemplateRef } from 'vue'
import PrivacyEditor from '../export/PrivacyEditor.vue'

const props = defineProps<{ sessionId: string; selectedFolderId?: string }>()
const emit = defineEmits<{ close: [] }>()

const dialog = useTemplateRef<HTMLDialogElement>('dialog')
let previous: HTMLElement | null = null

function close() {
  emit('close')
}

onMounted(async () => {
  previous = document.activeElement instanceof HTMLElement ? document.activeElement : null
  await nextTick()
  const element = dialog.value
  if (element && !element.open) {
    if (typeof element.showModal === 'function') element.showModal()
    else element.setAttribute('open', '')
  }
  await nextTick()
  dialog.value?.querySelector<HTMLElement>('select, button')?.focus()
})

onBeforeUnmount(() => {
  const element = dialog.value
  if (element && element.open) {
    if (typeof element.close === 'function') element.close()
    else element.removeAttribute('open')
  }
  previous?.focus()
})
</script>

<template>
  <dialog ref="dialog" class="dialog privacy-settings-dialog" aria-labelledby="privacy-settings-title" @cancel.prevent="close">
    <div class="privacy-dialog-content">
      <h2 id="privacy-settings-title">Приватные папки профиля</h2>
      <p class="hint">
        Папки из этого списка исключаются из печати, HTML, PDF и сайта вместе со всем поддеревом. Исключение имеет приоритет над явным выбором заметки или папки; исходные файлы не изменяются.
      </p>
      <PrivacyEditor :selected-folder-id="props.selectedFolderId" />
      <div class="dialog-actions">
        <button type="button" class="button primary" @click="close">Закрыть</button>
      </div>
    </div>
  </dialog>
</template>

<style scoped>
.privacy-dialog-content { display: grid; gap: 12px; }
.privacy-settings-dialog { width: min(720px, calc(100vw - 32px)); }
.hint { margin: 0; color: #4c566b; font-size: 0.92em; }
</style>
