<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import { bindings, call, explanation, type app } from '../../bridge'

const props = defineProps<{ sessionId: string }>()
const emit = defineEmits<{ close: []; changed: [] }>()
const dialog = useTemplateRef('dialog')
const tools = ref<app.RendererSettings>()
const pending = ref(true)
const problem = ref('')
const entries = [
  { kind: 'java', title: 'Java' }, { kind: 'jar', title: 'PlantUML JAR' }, { kind: 'graphviz', title: 'Graphviz' },
] as const
let previous: HTMLElement | null = null
let live = true

async function update(action: () => Promise<app.RendererSettings>, changed = true) {
  pending.value = true
  problem.value = ''
  try {
    const result = await action()
    if (!live) return
    tools.value = result
    if (changed) emit('changed')
  } catch (reason) {
    if (live) problem.value = explanation(reason)
  } finally {
    if (live) pending.value = false
  }
}

function select(kind: (typeof entries)[number]['kind'], clear = false) {
  void update(() => call(() => bindings.ChooseRendererTool({ sessionId: props.sessionId, kind, clear })))
}

function verify() {
  void update(() => call(() => bindings.VerifyRendererTools({ sessionId: props.sessionId })))
}

function mode(value: 'bundled' | 'external') {
  void update(() => call(() => bindings.SetRendererMode({ sessionId: props.sessionId, mode: value })))
}

function close() {
  if (!pending.value) emit('close')
}

onMounted(() => {
  previous = document.activeElement instanceof HTMLElement ? document.activeElement : null
  dialog.value?.showModal()
  void update(() => call(() => bindings.RendererSettings({ sessionId: props.sessionId })), false)
})
onBeforeUnmount(() => {
  live = false
  dialog.value?.close()
  previous?.focus()
})
</script>

<template>
  <dialog ref="dialog" class="dialog" aria-labelledby="renderer-settings-title" @cancel.prevent="close">
    <h2 id="renderer-settings-title">Настройки рендереров</h2>
    <p v-if="tools?.unavailable" role="status">Версия настроек недоступна.</p>
    <fieldset class="renderer-choice" :disabled="pending || tools?.unavailable">
      <legend>PlantUML</legend>
      <label><input type="radio" name="renderer-mode" :checked="tools?.mode === 'bundled'" @change="mode('bundled')"> Встроенный комплект</label>
      <label><input type="radio" name="renderer-mode" :checked="tools?.mode === 'external'" @change="mode('external')"> Внешние инструменты</label>
    </fieldset>
    <div v-if="tools?.mode === 'bundled' && tools.available" class="renderer-option">
      <strong>PlantUML {{ tools.version }}</strong>
      <span>Java {{ tools.javaVersion }} · Graphviz {{ tools.graphvizVersion }}</span>
    </div>
    <template v-if="tools?.mode === 'external'">
      <div v-for="entry in entries" :key="entry.kind" class="renderer-option">
        <strong>{{ entry.title }}</strong>
        <span class="renderer-path">{{ tools?.[entry.kind] || 'Файл не выбран' }}</span>
        <div class="row-actions">
          <button type="button" class="button" :disabled="pending || tools?.unavailable" @click="select(entry.kind)">Выбрать {{ entry.title }}</button>
          <button v-if="tools?.[entry.kind]" type="button" class="ghost" :disabled="pending" @click="select(entry.kind, true)">Сбросить {{ entry.title }}</button>
        </div>
      </div>
    </template>
    <p v-if="pending" role="status">Проверка…</p>
    <p v-else-if="problem" role="alert">{{ problem }}</p>
    <p v-else-if="tools?.problem" role="alert">{{ tools.problem }}</p>
    <p v-else-if="tools?.mode === 'external' && tools.version" role="status">PlantUML {{ tools.version }} проверен.</p>
    <div class="dialog-actions">
      <button type="button" class="button" :disabled="pending || !tools || tools.unavailable || (tools.mode === 'external' && (!tools.java || !tools.jar))" @click="verify">Проверить инструменты</button>
      <button type="button" class="ghost" :disabled="pending" @click="close">Закрыть</button>
    </div>
  </dialog>
</template>
