<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { useWorkspace } from '../workspace/store'
import { historyWarningMessage } from './warning'
import { useHistory } from './store'
import CommitDiff from '../git/CommitDiff.vue'

const emit = defineEmits<{
  close: []
}>()

const workspace = useWorkspace()
const history = useHistory()
const dialog = useTemplateRef<HTMLDialogElement>('dialog')
const notice = ref('')
let returnFocus: HTMLElement | null = null

const currentTab = computed(() => workspace.current)
const currentPath = computed(() => currentTab.value?.path ?? '')
const events = computed(() => history.view?.events ?? [])

const sourceLabels: Record<string, string> = {
  initial: 'Исходная версия',
  manual: 'Сохранение',
  auto: 'Автосохранение',
  restore: 'Восстановление',
  property: 'Изменение свойства',
  refactor: 'Рефакторинг',
  retry: 'Повтор записи версии',
}

function formatTime(value: string) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return new Intl.DateTimeFormat('ru-RU', { dateStyle: 'short', timeStyle: 'medium' }).format(date)
}

function formatBytes(value: number) {
  if (!Number.isFinite(value) || value <= 0) return '0 Б'
  if (value < 1024) return `${value} Б`
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} КБ`
  return `${(value / (1024 * 1024)).toFixed(1)} МБ`
}

function bindCurrent() {
  const active = workspace.active
  const tab = currentTab.value
  if (!active || !tab) {
    history.reset()
    return
  }
  history.bind(active.sessionId, tab.fileId, tab.path)
}

async function selectEvent(eventId: string) {
  notice.value = ''
  const ok = await history.compare(eventId)
  if (!ok && history.compareError) return
}

async function retry() {
  notice.value = ''
  if (await history.retry()) {
    notice.value = 'Запись версии в локальную историю повторена.'
    if (workspace.historyWarning && workspace.historyWarning.path.toLowerCase() === currentPath.value.toLowerCase()) {
      workspace.historyWarning = undefined
    }
    if (history.selectedEventId) await history.compare(history.selectedEventId)
  }
}

async function retryCompare() {
  if (!history.selectedEventId) return
  notice.value = ''
  await history.compare(history.selectedEventId)
}

async function restore() {
  notice.value = ''
  const tab = currentTab.value
  const version = history.compared
  if (!tab || !version || history.restoring) return
  if (tab.dirty || tab.saving) {
    history.restoreError = 'В заметке есть несохранённые правки. Сохраните или отмените их и повторите восстановление.'
    return
  }
  const settled = await workspace.settleInput(workspace.tabs, 'history')
  if (!settled.ok) {
    history.restoreError = settled.reason === 'conflict'
      ? 'В отдельном окне есть неразрешённый конфликт. Согласуйте версии и повторите.'
      : 'Окно редактора не подтвердило ввод. Повторите восстановление.'
    return
  }
  const receipt = await history.restore(version.event.id, version.currentRevision, workspace.buffers())
  if (!receipt) {
    if (history.selectedEventId) await history.compare(history.selectedEventId)
    return
  }
  const message = historyWarningMessage(receipt.historyWarning)
  if (message) {
    workspace.historyWarning = { fileId: receipt.fileId, path: tab.path, message }
  } else if (workspace.historyWarning && workspace.historyWarning.path.toLowerCase() === tab.path.toLowerCase()) {
    workspace.historyWarning = undefined
  }
  await workspace.refreshAfterRefactor([tab.path])
  workspace.notice = 'Версия восстановлена и сохранена.'
  history.resetCompare()
  emit('close')
}

async function clearHistory() {
  notice.value = ''
  if (await history.clear()) {
    notice.value = 'Локальная история профиля очищена. Заметки и Git не изменены.'
  }
}

watch([() => workspace.active?.sessionId, () => currentTab.value?.fileId, () => currentTab.value?.path], bindCurrent)

onMounted(async () => {
  returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
  bindCurrent()
  const element = dialog.value
  if (element && !element.open) {
    if (typeof element.showModal === 'function') element.showModal()
    else element.setAttribute('open', '')
  }
  await nextTick()
  dialog.value?.querySelector<HTMLButtonElement>('button')?.focus()
})

onBeforeUnmount(() => {
  dialog.value?.close()
  history.reset()
  returnFocus?.focus()
  returnFocus = null
})
</script>

<template>
  <dialog ref="dialog" class="dialog history-dialog" aria-labelledby="history-title" @cancel.prevent="emit('close')">
    <div class="section-title">
      <h2 id="history-title">Локальная история</h2>
      <button type="button" class="ghost" aria-label="Закрыть локальную историю" @click="emit('close')">×</button>
    </div>
    <p v-if="currentPath" class="hint">{{ currentPath }}</p>
    <p v-if="notice" role="status">{{ notice }}</p>
    <p v-if="history.loading && !events.length" role="status">Загрузка истории…</p>
    <p v-else-if="history.error" class="message error" role="alert">
      {{ history.error }}
      <button type="button" class="link-button" @click="history.load()">Повторить загрузку</button>
    </p>
    <template v-else>
      <div v-if="history.view?.incomplete" class="history-warning" role="alert">
        <p>{{ history.view.warning || 'История неполная: одна из версий не записана.' }}</p>
        <button type="button" class="button" :disabled="history.retrying" @click="retry">
          {{ history.retrying ? 'Повтор…' : 'Повторить запись версии' }}
        </button>
      </div>
      <p class="history-limits">
        Версий: {{ events.length }} / {{ history.view?.limits.maxEvents ?? 100 }} ·
        Объём истории профиля: {{ formatBytes(history.view?.usageBytes ?? 0) }} / {{ formatBytes(history.view?.limits.maxBytes ?? 256 * 1024 * 1024) }}
      </p>
      <p v-if="!events.length" class="history-empty">
        Сохранённых версий пока нет. История появится после первого изменения и сохранения заметки.
      </p>
      <div v-else class="history-layout">
        <ul class="history-events" aria-label="Сохранённые версии">
          <li v-for="event in events" :key="event.id">
            <button
              type="button" class="history-event" :class="{ selected: history.selectedEventId === event.id }"
              :aria-pressed="history.selectedEventId === event.id" @click="selectEvent(event.id)"
            >
              <span>{{ formatTime(event.at) }}</span>
              <span>{{ sourceLabels[event.source] ?? event.source }} · {{ formatBytes(event.size) }}</span>
              <span class="history-revision">{{ event.revision.slice(0, 19) }}…</span>
            </button>
          </li>
        </ul>
        <section class="history-compare" aria-label="Сравнение версии с текущим текстом">
          <p v-if="!history.selectedEventId" class="hint">Выберите версию для сравнения с текущим текстом.</p>
          <template v-else>
            <p v-if="history.compareLoading" role="status">Сравнение…</p>
            <p v-else-if="history.compareError" class="message error" role="alert">
              {{ history.compareError }}
              <button type="button" class="link-button" @click="retryCompare">Повторить сравнение</button>
            </p>
            <template v-else-if="history.compared">
              <CommitDiff v-if="history.compared.diff" :diff="history.compared.diff" :paths="[currentPath]" />
              <p v-else class="hint">Текст выбранной версии совпадает с текущим текстом.</p>
              <p v-if="history.restoreError" class="message error" role="alert">{{ history.restoreError }}</p>
              <div class="history-restore">
                <p v-if="!history.restoreConfirm" class="hint">
                  Восстановление создаст новое сохранение. Текущая версия останется в истории.
                </p>
                <button
                  v-if="!history.restoreConfirm" type="button" class="button primary"
                  :disabled="history.restoring" @click="history.restoreConfirm = true"
                >Восстановить эту версию</button>
                <template v-else>
                  <p class="message warning" role="alert">
                    Заменить текущий текст выбранной версией? Несохранённые правки должны быть сохранены или отменены.
                  </p>
                  <div class="row-actions">
                    <button type="button" class="button primary" :disabled="history.restoring" @click="restore">
                      {{ history.restoring ? 'Восстановление…' : 'Подтвердить восстановление' }}
                    </button>
                    <button type="button" class="button" :disabled="history.restoring" @click="history.restoreConfirm = false">Отмена</button>
                  </div>
                </template>
              </div>
            </template>
          </template>
        </section>
      </div>
    </template>

    <section class="history-clear" aria-label="Очистка истории">
      <template v-if="!history.clearConfirm">
        <button type="button" class="ghost" :disabled="history.clearing || !events.length" @click="history.clearConfirm = true">
          Очистить историю
        </button>
      </template>
      <template v-else>
        <p class="message warning" role="alert">
          Будут удалены все локальные снимки профиля. Заметки, Git и другие профили останутся без изменений.
        </p>
        <div class="row-actions">
          <button type="button" class="button danger" :disabled="history.clearing" @click="clearHistory">
            {{ history.clearing ? 'Очистка…' : 'Подтвердить очистку' }}
          </button>
          <button type="button" class="button" :disabled="history.clearing" @click="history.clearConfirm = false">Отмена</button>
        </div>
      </template>
    </section>
  </dialog>
</template>
