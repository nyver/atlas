<script setup lang="ts">
import { computed, nextTick, ref, useTemplateRef, watch } from 'vue'
import type { gitversion } from '../../bridge'
import { formatBytes, mergeConflictCount, mergeStatusLabel } from './merge'

const props = defineProps<{
  plan: gitversion.MergePlan
  pending: boolean
}>()
const emit = defineEmits<{
  select: [fileId: string, blockId: string, side: 'local' | 'remote']
  confirm: []
  cancel: []
}>()

const selectedId = ref('')
const columnView = ref<'all' | 'local' | 'remote' | 'result'>('all')
const confirmOpen = ref(false)
const view = useTemplateRef('view')

const files = computed(() => props.plan.files ?? [])
const selectedFile = computed(() => files.value.find(file => file.id === selectedId.value) ?? files.value[0])
const conflictCount = computed(() => mergeConflictCount(props.plan))

watch(() => props.plan.id, () => {
  selectedId.value = files.value[0]?.id ?? ''
  columnView.value = 'all'
  confirmOpen.value = false
})
watch(() => files.value.map(file => file.id).join(','), () => {
  if (!files.value.some(file => file.id === selectedId.value)) selectedId.value = files.value[0]?.id ?? ''
}, { immediate: true })
// Any change to a block decision revokes the pending confirmation.
watch(() => props.plan.generation, () => { confirmOpen.value = false })

function sideDisplay(file: gitversion.MergeFile, side: 'local' | 'remote'): string {
  const value = file[side]
  if (!value?.exists) return 'Файл отсутствует'
  if (value.binary) return `Двоичный файл · ${formatBytes(value.size)}`
  return value.text ?? ''
}

function resultDisplay(file: gitversion.MergeFile): string {
  if (file.kind === 'whole' && !file.resultKnown) return 'Выберите сторону'
  if (!file.resultExists) return file.resultKnown ? 'Файл будет удалён' : 'Результат не определён'
  if (file.resultBinary) return 'Двоичный файл (без текстового объединения)'
  return file.result ?? ''
}

function choose(block: gitversion.MergeBlock, side: 'local' | 'remote') {
  const file = selectedFile.value
  if (!file || props.pending) return
  emit('select', file.id, block.id, side)
}

async function nextConflict() {
  if (!files.value.length || !conflictCount.value) return
  const currentIndex = Math.max(0, files.value.findIndex(file => file.id === selectedFile.value?.id))
  let targetIndex = -1
  for (let step = 1; step <= files.value.length; step++) {
    const index = (currentIndex + step) % files.value.length
    if (files.value[index].blocks.some(block => block.choice === '')) {
      targetIndex = index
      break
    }
  }
  if (targetIndex < 0) {
    for (let step = 1; step <= files.value.length; step++) {
      const index = (currentIndex + step) % files.value.length
      if (files.value[index].blocks.length) {
        targetIndex = index
        break
      }
    }
  }
  if (targetIndex < 0) return
  selectedId.value = files.value[targetIndex].id
  await nextTick()
  const root = view.value
  if (!root) return
  const block = root.querySelector<HTMLElement>('.merge-block.unresolved') ?? root.querySelector<HTMLElement>('.merge-block')
  const radio = block?.querySelector<HTMLInputElement>('input[type="radio"]')
  radio?.focus()
  block?.scrollIntoView({ block: 'nearest' })
}

const confirmDisabled = computed(() => props.pending || props.plan.blocked || props.plan.truncated ||
  props.plan.unresolved > 0 || files.value.some(file => !file.resolved))
</script>

<template>
  <section ref="view" class="git-section merge-review" aria-label="Разрешение расхождения">
    <h3>Разрешение расхождения</h3>
    <p class="git-help">{{ plan.branch }} · {{ plan.remote }} · <code>{{ plan.target }}</code></p>
    <p class="merge-counter" role="status">
      Файлов: {{ files.length }} · Конфликтов: {{ conflictCount }} · Не решено: {{ plan.unresolved }}
    </p>
    <p class="git-help">Сообщение локального коммита слияния: <code>{{ plan.message }}</code></p>
    <p v-if="plan.blocked" class="message error" role="alert">
      Слияние заблокировано: {{ plan.blockReason || 'обнаружен неподдерживаемый случай' }}. Частичное применение недоступно.
    </p>
    <p v-if="plan.truncated" class="message error" role="alert">
      План усечён действующими лимитами. Подтвердить такой план нельзя.
    </p>
    <ul v-if="files.length" class="merge-files" aria-label="Затронутые файлы">
      <li v-for="file in files" :key="file.id">
        <button
          type="button" class="merge-file-button" :class="{ selected: file.id === selectedFile?.id }"
          :aria-pressed="file.id === selectedFile?.id" :disabled="pending"
          @click="selectedId = file.id"
        >
          <span class="merge-file-path">{{ file.path }}</span>
          <span class="merge-file-state">
            {{ mergeStatusLabel(file.status) }}
            <template v-if="file.unresolved"> · не решено: {{ file.unresolved }}</template>
            <template v-else-if="file.blocks.length"> · решено</template>
          </span>
        </button>
      </li>
    </ul>
    <div v-if="selectedFile" class="merge-detail">
      <div class="merge-detail-head">
        <h4>{{ selectedFile.path }}</h4>
        <button v-if="conflictCount" type="button" class="ghost" :disabled="pending" @click="nextConflict">Следующий конфликт</button>
      </div>
      <div class="row-actions merge-view-switch" role="group" aria-label="Представление версий">
        <button type="button" class="ghost" :aria-pressed="columnView === 'all'" @click="columnView = 'all'">Все колонки</button>
        <button type="button" class="ghost" :aria-pressed="columnView === 'local'" @click="columnView = 'local'">Локально</button>
        <button type="button" class="ghost" :aria-pressed="columnView === 'remote'" @click="columnView = 'remote'">Удалённо</button>
        <button type="button" class="ghost" :aria-pressed="columnView === 'result'" @click="columnView = 'result'">Результат</button>
      </div>
      <div class="merge-columns" :class="'view-' + columnView">
        <div v-if="columnView === 'all' || columnView === 'local'" class="merge-column" data-column="local">
          <h5>Локально</h5>
          <pre>{{ sideDisplay(selectedFile, 'local') }}</pre>
        </div>
        <div v-if="columnView === 'all' || columnView === 'remote'" class="merge-column" data-column="remote">
          <h5>Удалённо</h5>
          <pre>{{ sideDisplay(selectedFile, 'remote') }}</pre>
        </div>
        <div v-if="columnView === 'all' || columnView === 'result'" class="merge-column" data-column="result">
          <h5>Результат</h5>
          <pre>{{ resultDisplay(selectedFile) }}</pre>
        </div>
      </div>
      <div v-if="selectedFile.blocks.length" class="merge-blocks">
        <fieldset
          v-for="block in selectedFile.blocks" :key="block.id"
          class="merge-block" :class="{ unresolved: !block.choice }"
        >
          <legend>
            {{ block.kind === 'whole' ? 'Выберите целую версию' : `Конфликтный блок${block.startLine ? ' · строка ' + block.startLine : ''}` }}
            <template v-if="!block.choice"> · не решено</template>
          </legend>
          <p v-if="block.kind === 'lines' && block.base" class="merge-base">Исходно: {{ block.base }}</p>
          <div class="merge-choices">
            <label>
              <input
                type="radio" :name="`merge-${selectedFile.id}-${block.id}`" value="local"
                :checked="block.choice === 'local'" :disabled="pending"
                @change="choose(block, 'local')"
              > Локально
            </label>
            <label>
              <input
                type="radio" :name="`merge-${selectedFile.id}-${block.id}`" value="remote"
                :checked="block.choice === 'remote'" :disabled="pending"
                @change="choose(block, 'remote')"
              > Удалённо
            </label>
          </div>
          <div v-if="block.kind === 'lines'" class="merge-block-sides">
            <div><h6>Локально</h6><pre>{{ block.local }}</pre></div>
            <div><h6>Удалённо</h6><pre>{{ block.remote }}</pre></div>
          </div>
          <p v-else class="git-help">
            Локально: {{ selectedFile.local.exists ? (selectedFile.local.binary ? `двоичный файл · ${formatBytes(selectedFile.local.size)}` : 'файл') : 'файл удалён' }} ·
            Удалённо: {{ selectedFile.remote.exists ? (selectedFile.remote.binary ? `двоичный файл · ${formatBytes(selectedFile.remote.size)}` : 'файл') : 'файл удалён' }}
          </p>
        </fieldset>
      </div>
    </div>
    <div class="row-actions merge-actions">
      <template v-if="!plan.blocked && !plan.truncated">
        <button
          v-if="!confirmOpen" type="button" class="button primary" :disabled="confirmDisabled"
          @click="confirmOpen = true"
        >Проверить и подтвердить слияние</button>
        <template v-else>
          <button type="button" class="button primary" :disabled="pending" @click="emit('confirm')">Подтвердить локальное слияние</button>
          <button type="button" class="ghost" :disabled="pending" @click="confirmOpen = false">Вернуться к выбору</button>
        </template>
      </template>
      <button type="button" class="ghost" :disabled="pending" @click="emit('cancel')">Закрыть просмотр</button>
    </div>
    <p v-if="confirmOpen" class="git-help" role="status">
      Изменение решения по любому блоку отменит подтверждение и потребует проверить итог заново.
    </p>
  </section>
</template>
