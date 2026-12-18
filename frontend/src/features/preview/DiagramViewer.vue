<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, useTemplateRef, watch } from 'vue'
import { storeToRefs } from 'pinia'
import { useDiagramViewerStore, ZOOM_MAX, ZOOM_MIN, ZOOM_STEP } from './diagramViewer'

const store = useDiagramViewerStore()
const { view, zoom, tx, ty, rendering, renderIssue } = storeToRefs(store)
const opened = computed(() => !!view.value)
const dialog = useTemplateRef('dialog')
const stage = useTemplateRef('stage')
let returnFocus: HTMLElement | null = null
let drag: { id: number; x: number; y: number } | undefined

watch(opened, async value => {
  if (value) {
    returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
    await nextTick()
    if (!opened.value) return
    dialog.value?.showModal()
    fit()
  } else {
    dialog.value?.close()
    drag = undefined
    const opener = returnFocus
    returnFocus = null
    if (opener?.isConnected) opener.focus()
    else if (opener) document.querySelector<HTMLElement>('.source-editor .cm-content')?.focus()
  }
})

onBeforeUnmount(() => {
  store.close()
  dialog.value?.close()
})

function fit() {
  const area = stage.value
  if (area) store.fit(area.clientWidth, area.clientHeight)
}

function actualSize() {
  const area = stage.value
  if (area) store.actualSize(area.clientWidth, area.clientHeight)
}

function step(factor: number) {
  const area = stage.value
  if (area) store.zoomAt(factor, area.clientWidth / 2, area.clientHeight / 2)
}

function wheel(event: WheelEvent) {
  const area = stage.value
  if (!area) return
  const rect = area.getBoundingClientRect()
  store.zoomAt(event.deltaY < 0 ? ZOOM_STEP : 1 / ZOOM_STEP, event.clientX - rect.left, event.clientY - rect.top)
}

function keys(event: KeyboardEvent) {
  switch (event.key) {
    case '+':
    case '=':
      event.preventDefault()
      step(ZOOM_STEP)
      break
    case '-':
    case '_':
      event.preventDefault()
      step(1 / ZOOM_STEP)
      break
    case '0':
      event.preventDefault()
      actualSize()
      break
    case 'ArrowLeft':
      event.preventDefault()
      store.pan(40, 0)
      break
    case 'ArrowRight':
      event.preventDefault()
      store.pan(-40, 0)
      break
    case 'ArrowUp':
      event.preventDefault()
      store.pan(0, 40)
      break
    case 'ArrowDown':
      event.preventDefault()
      store.pan(0, -40)
      break
  }
}

function dragStart(event: PointerEvent) {
  if (event.button !== 0 || !(event.currentTarget instanceof HTMLElement)) return
  event.currentTarget.setPointerCapture(event.pointerId)
  drag = { id: event.pointerId, x: event.clientX, y: event.clientY }
}

function dragMove(event: PointerEvent) {
  if (!drag || event.pointerId !== drag.id) return
  store.pan(event.clientX - drag.x, event.clientY - drag.y)
  drag = { id: drag.id, x: event.clientX, y: event.clientY }
}

function dragEnd(event: PointerEvent) {
  if (drag?.id === event.pointerId) drag = undefined
}
</script>

<template>
  <dialog
    ref="dialog" class="dialog diagram-viewer" aria-labelledby="diagram-viewer-title"
    @cancel.prevent="store.close()" @keydown="keys"
  >
    <div v-if="view" class="diagram-viewer-body">
      <div class="diagram-viewer-toolbar">
        <h2 id="diagram-viewer-title">{{ view.label }}</h2>
        <div class="row-actions">
          <button type="button" class="ghost" aria-label="Уменьшить" title="−" :disabled="zoom <= ZOOM_MIN" @click="step(1 / ZOOM_STEP)">−</button>
          <button type="button" class="ghost" aria-label="Увеличить" title="+" :disabled="zoom >= ZOOM_MAX" @click="step(ZOOM_STEP)">+</button>
          <button type="button" class="ghost" @click="fit">По размеру окна</button>
          <button type="button" class="ghost" @click="actualSize">100%</button>
          <button type="button" class="ghost" @click="store.close()">Закрыть</button>
        </div>
      </div>
      <div
        ref="stage" class="diagram-viewer-stage"
        @wheel.prevent="wheel" @pointerdown="dragStart" @pointermove="dragMove" @pointerup="dragEnd" @pointercancel="dragEnd"
      >
        <img
          :src="view.picture.url" :alt="view.label" :width="view.picture.width" :height="view.picture.height" draggable="false"
          :style="{ transform: `translate(${tx}px, ${ty}px) scale(${zoom})` }"
        >
      </div>
      <div v-if="rendering || renderIssue" class="diagram-viewer-status" role="status">
        <span v-if="rendering">Обновление изображения…</span>
        <template v-else>
          <span>{{ renderIssue }}</span>
          <button type="button" class="link-button" @click="store.retry()">Повторить</button>
        </template>
      </div>
    </div>
  </dialog>
</template>