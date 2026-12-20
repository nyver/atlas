<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { storeToRefs } from 'pinia'
import { useWorkspace } from '../workspace/store'
import { useExport } from './store'

const props = defineProps<{ selectedFolderId?: string }>()

const store = useExport()
const workspace = useWorkspace()
const { privacy, privacyLoading, privacyBusy, privacyError, privacyErrorCode, privacyNotice } = storeToRefs(store)
const chosenFolderId = ref('')
const resetConfirm = ref(false)

interface FolderOption {
  id: string
  name: string
  path: string
}

const folderOptions = computed<FolderOption[]>(() => {
  const seen = new Map<string, FolderOption>()
  for (const folder of Object.values(workspace.folders)) {
    for (const item of folder.items) {
      if (item.kind !== 'directory' || seen.has(item.id)) continue
      seen.set(item.id, { id: item.id, name: item.name, path: item.path })
    }
  }
  return [...seen.values()].sort((left, right) => left.path.localeCompare(right.path, 'ru'))
})

watch(folderOptions, options => {
  if (chosenFolderId.value && options.some(option => option.id === chosenFolderId.value)) return
  chosenFolderId.value = options.find(option => option.id === props.selectedFolderId)?.id ?? ''
}, { immediate: true })

watch(() => props.selectedFolderId, id => {
  if (id && folderOptions.value.some(option => option.id === id) && !chosenFolderId.value) chosenFolderId.value = id
})

const folderCount = computed(() => privacy.value?.folders.length ?? 0)

async function add() {
  if (!chosenFolderId.value || privacyBusy.value || !privacy.value) return
  await store.addPrivateFolder(chosenFolderId.value)
}

async function remove(path: string) {
  if (privacyBusy.value) return
  await store.removePrivateFolder(path)
}

async function rebind(path: string) {
  if (privacyBusy.value) return
  await store.rebindPrivateFolder(path)
}

async function resetNow() {
  resetConfirm.value = false
  if (privacyBusy.value) return
  await store.resetPrivacySettings()
}
</script>

<template>
  <section class="privacy-editor" aria-label="Приватные папки профиля">
    <p v-if="privacyLoading" role="status">Чтение списка приватных папок…</p>
    <p v-if="privacyError" class="message error" role="alert">
      <span>{{ privacyError }}</span>
    </p>
    <template v-if="!privacyLoading">
      <p v-if="privacy && !privacy.folders.length" class="privacy-empty">
        Приватные папки не настроены — список пуст. Исключения применяются ко всему поддереву и имеют приоритет над явным выбором.
      </p>
      <p v-if="privacy?.needsReview" class="message error" role="alert">
        <span>Сохранённое исключение требует пересмотра: папка не найдена или заменена. Выдача экспорта приостановлена до явного решения.</span>
      </p>
      <ul v-if="privacy?.folders.length" class="privacy-list">
        <li v-for="entry in privacy.folders" :key="entry.path" class="privacy-row">
          <div class="privacy-main">
            <span class="privacy-path">{{ entry.path }}</span>
            <span v-if="entry.available" class="privacy-status">Исключена</span>
            <span v-else-if="entry.problem === 'missing'" class="privacy-status problem">Папка не найдена</span>
            <span v-else class="privacy-status problem">Папка заменена или недоступна</span>
          </div>
          <div class="privacy-actions">
            <button
              v-if="!entry.available && entry.problem === 'changed'" type="button" class="ghost"
              :disabled="privacyBusy" @click="rebind(entry.path)"
            >Привязать заново</button>
            <button type="button" class="ghost" :disabled="privacyBusy" @click="remove(entry.path)">Убрать из приватных</button>
          </div>
        </li>
      </ul>
      <div v-if="privacy && privacyErrorCode !== 'PRIVACY_DAMAGED'" class="privacy-add">
        <label class="privacy-folder-label">
          Папка для исключения
          <select v-model="chosenFolderId" :disabled="privacyBusy || !privacy">
            <option value="">Выберите папку…</option>
            <option v-for="option in folderOptions" :key="option.id" :value="option.id">{{ option.path }}</option>
          </select>
        </label>
        <button type="button" class="button" :disabled="!chosenFolderId || privacyBusy || !privacy" @click="add">
          Добавить в приватные
        </button>
        <p v-if="!folderOptions.length" class="hint">Загруженных вложенных папок нет. Раскройте нужную папку в дереве или выберите её перед настройкой.</p>
      </div>
    </template>
    <div class="privacy-reset">
      <template v-if="!resetConfirm">
        <button type="button" class="ghost" :disabled="privacyBusy || privacyLoading" @click="resetConfirm = true">
          {{ privacyErrorCode === 'PRIVACY_DAMAGED' ? 'Сбросить повреждённый список…' : 'Очистить список приватных папок…' }}
        </button>
      </template>
      <template v-else>
        <span>Список правил будет очищен, повреждённый файл сохранится как резервная копия. Файлы базы не изменятся.</span>
        <button type="button" class="button danger" :disabled="privacyBusy" @click="resetNow">Подтвердить очистку</button>
        <button type="button" class="ghost" :disabled="privacyBusy" @click="resetConfirm = false">Отмена</button>
      </template>
    </div>
    <p v-if="privacyNotice" class="hint" role="status">{{ privacyNotice }}</p>
    <p v-if="privacy && folderCount === 0 && privacy.configured" class="hint">В профиле сохранён пустой список исключений.</p>
  </section>
</template>

<style scoped>
.privacy-editor { display: grid; gap: 10px; }
.privacy-list { list-style: none; margin: 0; padding: 0; display: grid; gap: 6px; }
.privacy-row { display: grid; gap: 6px; padding: 8px 10px; border: 1px solid var(--line, #d7dbe5); border-radius: 6px; }
.privacy-main { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.privacy-path { font-weight: 600; overflow-wrap: anywhere; }
.privacy-status { font-size: 0.85em; color: #4c566b; }
.privacy-status.problem { color: #9b2c2c; font-weight: 600; }
.privacy-actions { display: flex; flex-wrap: wrap; gap: 6px; }
.privacy-add { display: flex; flex-wrap: wrap; gap: 8px; align-items: end; }
.privacy-folder-label { display: grid; gap: 4px; min-width: 220px; }
.privacy-empty { margin: 0; color: #4c566b; }
.privacy-reset { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; font-size: 0.92em; }
.hint { margin: 0; color: #4c566b; font-size: 0.9em; }
</style>
