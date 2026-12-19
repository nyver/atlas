<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { bindings, call, explanation, type assistant, type vault } from '../../bridge'
import { useWorkspace } from '../workspace/store'

const props = defineProps<{ sessionId: string; requestId: string; document: assistant.GeneratedDocument }>()
const emit = defineEmits<{ generated: [node: vault.Node] }>()
const workspace = useWorkspace()

const typeNames: Record<string, string> = {
  hld: 'HLD', lld: 'LLD', adr: 'ADR', rfc: 'RFC', api: 'Спецификация API', spec: 'Функциональная спецификация',
  requirements: 'Технические требования', 'data-model': 'Модель данных', glossary: 'Глоссарий терминов', faq: 'FAQ',
}
const name = ref(typeNames[props.document.type] ?? 'Новый документ')
const folderId = ref('')
const folders = ref<{ id: string; path: string }[]>([])
const busy = ref(false)
const error = ref('')
const created = ref<vault.Node>()

async function loadFolders() {
  const root = workspace.active?.rootId
  if (!root) return
  folderId.value = root
  const collected: { id: string; path: string }[] = [{ id: root, path: '' }]
  const queue = [root]
  const ref = { sessionId: props.sessionId }
  try {
    while (queue.length && collected.length < 200) {
      const dirId = queue.shift()!
      let cursor = ''
      for (let page = 0; page < 4; page++) {
        const result = await call(() => bindings.ListDir({ ...ref, dirId, cursor, limit: 100 }))
        if (ref.sessionId !== props.sessionId) return
        for (const node of result.items) {
          if (node.kind !== 'directory') continue
          collected.push({ id: node.id, path: node.path })
          queue.push(node.id)
        }
        if (!result.nextCursor) break
        cursor = result.nextCursor
      }
    }
    if (ref.sessionId === props.sessionId) folders.value = collected
  } catch (reason) {
    if (ref.sessionId === props.sessionId) error.value = explanation(reason)
  }
}

async function confirm() {
  if (busy.value || created.value || !name.value.trim() || !folderId.value) return
  busy.value = true
  error.value = ''
  const ref = { sessionId: props.sessionId, requestId: props.requestId, parentId: folderId.value, name: name.value.trim() }
  try {
    const result = await call(() => bindings.ConfirmGenerate(ref))
    if (ref.sessionId !== props.sessionId) return
    created.value = result.node
    emit('generated', result.node)
  } catch (reason) {
    if (ref.sessionId === props.sessionId) error.value = explanation(reason)
  } finally {
    busy.value = false
  }
}

onMounted(loadFolders)
</script>

<template>
  <section class="assistant-draft" aria-label="Предпросмотр документа">
    <h3>{{ typeNames[document.type] ?? 'Документ' }}</h3>
    <pre class="assistant-generated">{{ document.text }}</pre>
    <template v-if="!created">
      <label>Имя файла<input v-model="name" type="text" maxlength="200" :disabled="busy"></label>
      <label>Папка
        <select v-model="folderId" :disabled="busy || !folders.length">
          <option v-for="folder in folders" :key="folder.id" :value="folder.id">{{ folder.path || 'Корень базы' }}</option>
        </select>
      </label>
      <p v-if="error" class="message error" role="alert">{{ error }}</p>
      <div class="row-actions">
        <button type="button" class="button primary" :disabled="busy || !name.trim() || !folderId" @click="confirm()">
          {{ busy ? 'Создание…' : 'Создать документ' }}
        </button>
      </div>
    </template>
    <p v-else role="status">Документ создан: {{ created.path }}</p>
  </section>
</template>
