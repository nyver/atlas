<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { MAX_IMAGE_WIDTH, type ImageParams } from './imageParams'

const props = defineProps<{
  initialWidth: number
  initialCaption: string
  error?: string
}>()
const emit = defineEmits<{ close: []; apply: [params: ImageParams] }>()

const dialog = useTemplateRef<HTMLDialogElement>('dialog')
const widthInput = useTemplateRef<HTMLInputElement>('widthInput')
const width = ref('')
const caption = ref(props.initialCaption)
const problem = ref('')
let previous: HTMLElement | null = null

watch(() => props.initialWidth, value => { width.value = value > 0 ? String(value) : '' })
watch(() => props.initialCaption, value => { caption.value = value })

function reset() {
  width.value = ''
  caption.value = ''
  problem.value = ''
  void nextTick(() => widthInput.value?.focus())
}

function apply() {
  problem.value = ''
  const raw = width.value.trim()
  let parsed = 0
  if (raw !== '') {
    if (!/^[1-9][0-9]*$/.test(raw)) {
      problem.value = 'Ширина должна быть целым числом от 1 до 1200.'
      return
    }
    parsed = Number(raw)
    if (!Number.isSafeInteger(parsed) || parsed < 1 || parsed > MAX_IMAGE_WIDTH) {
      problem.value = 'Ширина должна быть целым числом от 1 до 1200.'
      return
    }
  }
  emit('apply', { width: parsed || undefined, caption: caption.value })
}

function close() {
  emit('close')
}

onMounted(async () => {
  previous = document.activeElement instanceof HTMLElement ? document.activeElement : null
  width.value = props.initialWidth > 0 ? String(props.initialWidth) : ''
  await nextTick()
  const element = dialog.value
  if (element && !element.open) {
    if (typeof element.showModal === 'function') element.showModal()
    else element.setAttribute('open', '')
  }
  widthInput.value?.focus()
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
  <dialog ref="dialog" class="dialog image-params-dialog" aria-labelledby="image-params-title" @cancel.prevent="close">
    <form @submit.prevent="apply">
      <h2 id="image-params-title">Параметры изображения</h2>
      <p class="hint">Изменяется только это вхождение. Файл изображения и исходная разметка ссылки сохраняются.</p>
      <label class="dialog-field">
        Ширина, px
        <input
          ref="widthInput" v-model="width" aria-label="Ширина, px" inputmode="numeric"
          :disabled="false" placeholder="Авто" autocomplete="off"
        >
        <span class="hint">Целое число от 1 до 1200. Пустое поле — автоматическая ширина.</span>
      </label>
      <label class="dialog-field">
        Подпись
        <input v-model="caption" aria-label="Подпись" placeholder="Без подписи" autocomplete="off">
        <span class="hint">Видимый текст под изображением. Пустое поле скрывает подпись.</span>
      </label>
      <p v-if="problem" class="message error" role="alert">{{ problem }}</p>
      <p v-if="error" class="message error" role="alert">{{ error }}</p>
      <div class="dialog-actions">
        <button type="button" class="ghost" @click="reset">Сбросить</button>
        <button type="button" class="ghost" @click="close">Отмена</button>
        <button type="submit" class="button primary">Применить</button>
      </div>
    </form>
  </dialog>
</template>
