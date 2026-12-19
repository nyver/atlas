<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import { app as modelsDTO } from '../../../wailsjs/go/models'
import { bindings, BridgeError, call, explanation } from '../../bridge'

interface Settings {
  enabled: boolean
  delaySeconds: number
}

const props = defineProps<{ sessionId: string }>()
const emit = defineEmits<{ close: []; saved: [settings: Settings] }>()
const dialog = useTemplateRef('dialog')
const enabled = ref(false)
const delay = ref(5)
const loading = ref(true)
const pending = ref(false)
const problem = ref('')
const notice = ref('')
let alive = true
let previous: HTMLElement | null = null

function validSettings(value: unknown): value is Settings {
  if (typeof value !== 'object' || value === null) return false
  const { enabled: checked, delaySeconds } = value as Record<string, unknown>
  return typeof checked === 'boolean' && typeof delaySeconds === 'number' && Number.isInteger(delaySeconds)
}

async function load() {
  loading.value = true
  problem.value = ''
  try {
    const value: unknown = await call(() => bindings.AutoSaveSettings({ sessionId: props.sessionId }))
    if (!validSettings(value)) throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполные настройки автосохранения.', true)
    if (!alive) return
    enabled.value = value.enabled
    delay.value = value.delaySeconds
  } catch (reason) {
    if (alive) problem.value = explanation(reason)
  } finally {
    if (alive) loading.value = false
  }
}

async function save() {
  if (pending.value || loading.value) return
  pending.value = true
  problem.value = ''
  notice.value = ''
  try {
    const value: unknown = await call(() => bindings.SetAutoSaveSettings(new modelsDTO.AutoSaveSettingsRequest({
      sessionId: props.sessionId, enabled: enabled.value, delaySeconds: Number(delay.value),
    })))
    if (!validSettings(value)) throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение не подтвердило настройки автосохранения.', true)
    if (!alive) return
    enabled.value = value.enabled
    delay.value = value.delaySeconds
    emit('saved', { enabled: value.enabled, delaySeconds: value.delaySeconds })
    notice.value = 'Настройки автосохранения сохранены.'
  } catch (reason) {
    if (alive) problem.value = explanation(reason)
  } finally {
    if (alive) pending.value = false
  }
}

function close() {
  if (!pending.value) emit('close')
}

onMounted(() => {
  previous = document.activeElement instanceof HTMLElement ? document.activeElement : null
  dialog.value?.showModal()
  void load()
  void nextTick(() => dialog.value?.querySelector<HTMLInputElement>('input')?.focus())
})
onBeforeUnmount(() => {
  alive = false
  dialog.value?.close()
  previous?.focus()
})
</script>

<template>
  <dialog ref="dialog" class="dialog" aria-labelledby="auto-save-settings-title" @cancel.prevent="close">
    <form @submit.prevent="save">
      <h2 id="auto-save-settings-title">Настройки автосохранения</h2>
      <p v-if="loading" role="status">Чтение настроек…</p>
      <template v-else>
        <label class="git-checkbox">
          <input v-model="enabled" type="checkbox" :disabled="pending"> Автосохранение после паузы ввода
        </label>
        <p class="git-help">Черновики продолжают записываться по действующим правилам.</p>
        <label for="auto-save-delay">Задержка, с</label>
        <input
          id="auto-save-delay" v-model.number="delay" type="number" min="2" max="60" step="1"
          :disabled="pending" required aria-describedby="auto-save-delay-help"
        >
        <p id="auto-save-delay-help" class="git-help">Допустимая задержка от 2 до 60 секунд.</p>
      </template>
      <p v-if="problem" class="message error" role="alert">{{ problem }}</p>
      <p v-if="notice" role="status">{{ notice }}</p>
      <div class="dialog-actions">
        <button type="button" class="ghost" :disabled="pending" @click="close">Закрыть</button>
        <button type="submit" class="button primary" :disabled="pending || loading">Сохранить настройки</button>
      </div>
    </form>
  </dialog>
</template>
