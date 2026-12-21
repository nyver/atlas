<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import type { CommandResult, PaletteCommand } from './catalog'

const props = defineProps<{
  items: PaletteCommand[]
  contextToken: string
  run: (id: string, token: string) => Promise<CommandResult>
}>()
const emit = defineEmits<{ close: [] }>()

const dialog = useTemplateRef<HTMLDialogElement>('dialog')
const input = useTemplateRef<HTMLInputElement>('input')
const options = useTemplateRef<HTMLUListElement>('options')
const query = ref('')
const selected = ref(0)
const error = ref('')
const running = ref(false)
let returnFocus: HTMLElement | null = null
let alive = true

function normalize(value: string) {
  return value.toLocaleLowerCase('ru-RU').replace(/ё/g, 'е')
}

const filtered = computed(() => {
  const needle = normalize(query.value.trim())
  if (!needle) return props.items
  const words = needle.split(/\s+/).filter(Boolean)
  return props.items.filter(item => {
    const haystack = normalize([item.title, item.keywords, item.id, item.shortcut ?? '', item.category ?? ''].join(' '))
    return words.every(word => haystack.includes(word))
  })
})

watch(filtered, () => {
  selected.value = 0
})
watch(query, () => { error.value = '' })

function move(by: number) {
  const count = filtered.value.length
  if (!count) return
  selected.value = Math.max(0, Math.min(count - 1, selected.value + by))
  options.value?.children[selected.value]?.scrollIntoView({ block: 'nearest' })
}

async function submit(command?: PaletteCommand) {
  const item = command ?? filtered.value[selected.value]
  if (!item || running.value) return
  if (!item.available) {
    error.value = item.reason ?? 'Команда недоступна.'
    return
  }
  running.value = true
  error.value = ''
  try {
    const result = await props.run(item.id, props.contextToken)
    if (!alive) return
    if (result.ok) {
      emit('close')
      return
    }
    error.value = result.message ?? 'Не удалось выполнить команду.'
  } finally {
    running.value = false
  }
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
  input.value?.focus()
  await nextTick()
})

onBeforeUnmount(() => {
  alive = false
  dialog.value?.close()
  if (returnFocus?.isConnected) returnFocus.focus()
  returnFocus = null
})
</script>

<template>
  <dialog ref="dialog" class="dialog command-palette" aria-labelledby="command-palette-title" @cancel.prevent="close">
    <div class="section-title">
      <h2 id="command-palette-title">Команды</h2>
      <button type="button" class="ghost" aria-label="Закрыть палитру команд" @click="close">×</button>
    </div>
    <input
      ref="input" v-model="query" class="search-input command-palette-input"
      aria-label="Поиск команд" placeholder="Название команды" autocomplete="off" maxlength="200"
      :aria-controls="'command-palette-list'" :aria-activedescendant="filtered[selected] ? 'command-' + filtered[selected]!.id : undefined"
      @keydown.down.prevent="move(1)" @keydown.up.prevent="move(-1)"
      @keydown.enter.prevent="event => { if (!event.isComposing) void submit() }"
      @keydown.esc.stop.prevent="close"
    >
    <p v-if="error" class="message error command-palette-error" role="alert">{{ error }}</p>
    <p v-if="!filtered.length" class="search-message command-palette-empty" role="status">Команды не найдены.</p>
    <ul v-else id="command-palette-list" ref="options" class="command-palette-list" role="listbox" aria-label="Команды">
      <li v-for="(item, index) in filtered" :key="item.id" role="none">
        <button
          :id="'command-' + item.id" type="button" role="option" class="command-palette-item"
          :class="{ 'command-palette-selected': index === selected, 'command-palette-disabled': !item.available }"
          :aria-selected="index === selected" :aria-disabled="!item.available"
          :disabled="!item.available"
          @click="submit(item)"
        >
          <span class="command-palette-title">{{ item.title }}</span>
          <span v-if="item.category" class="command-palette-category">{{ item.category }}</span>
          <kbd v-if="item.shortcut" class="command-palette-shortcut">{{ item.shortcut }}</kbd>
          <span v-if="!item.available && item.reason" class="command-palette-reason">{{ item.reason }}</span>
        </button>
      </li>
    </ul>
  </dialog>
</template>
