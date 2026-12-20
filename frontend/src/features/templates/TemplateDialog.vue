<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, useTemplateRef, watch } from 'vue'
import { BridgeError, explanation, type vault } from '../../bridge'
import { copyTemplate, createFromTemplate, listTemplates, prepareTemplate, type PreparedTemplate } from '../notes/api'

const props = defineProps<{
  sessionId: string
  sourceText: string
  selection: string
  parentPath: string
}>()
const emit = defineEmits<{
  close: []
  created: [result: vault.NoteResult]
  copied: [result: vault.NoteResult]
}>()

const dialog = useTemplateRef<HTMLDialogElement>('dialog')
const templateSelect = useTemplateRef<HTMLSelectElement>('templateSelect')
const nameInput = useTemplateRef<HTMLInputElement>('nameInput')
const templates = ref<vault.TemplateInfo[]>([])
const selectedId = ref('')
const name = ref('')
const folder = ref(props.parentPath)
const prepared = ref<PreparedTemplate>()
const fields = ref<vault.TemplateField[]>([])
const values = reactive<Record<string, string>>({})
const loading = ref(true)
const prepLoading = ref(false)
const pending = ref(false)
const copyPending = ref(false)
const problem = ref('')
const prepareProblem = ref('')
const listProblem = ref('')
const notice = ref('')
let alive = true
let prepRequest = 0
let operationId = ''
let succeeded = false
let previous: HTMLElement | null = null

const selectedTemplate = computed(() => templates.value.find(item => item.id === selectedId.value))
const selectedSource = computed(() => {
  const template = selectedTemplate.value
  if (!template) return ''
  return template.source === 'builtin' ? 'Встроенный образец' : 'Файл: ' + (template.path || template.name)
})
const busy = computed(() => pending.value || copyPending.value)

watch([name, folder, selectedId, () => JSON.stringify(values)], () => {
  operationId = ''
})

function templateLabel(item: vault.TemplateInfo): string {
  return item.source === 'builtin' ? item.title + ' — встроенный' : item.title + ' — ' + (item.path || item.name)
}

function fieldHint(field: vault.TemplateField): string {
  if (field.available) return 'Значение взято из активного буфера.'
  switch (field.reason) {
    case 'missing':
      return 'Ключ отсутствует в активной заметке. Введите значение вручную или оставьте поле пустым.'
    case 'complex':
      return 'Значение в активной заметке сложное. Введите строку вручную или оставьте поле пустым.'
    case 'invalid':
      return 'YAML активной заметки не читается. Введите значение вручную или оставьте поле пустым.'
    case 'empty':
      return 'Значение в активной заметке пустое. Введите его вручную или оставьте поле пустым.'
    default:
      return 'Проверьте значение перед созданием.'
  }
}

function clearFields() {
  for (const key of Object.keys(values)) delete values[key]
  fields.value = []
}

async function loadTemplates(selectId = ''): Promise<void> {
  loading.value = true
  listProblem.value = ''
  prepareProblem.value = ''
  problem.value = ''
  prepared.value = undefined
  clearFields()
  try {
    const list = await listTemplates(props.sessionId)
    if (!alive) return
    templates.value = list
    if (!list.length) {
      selectedId.value = ''
      listProblem.value = 'Шаблоны не найдены.'
      return
    }
    if (selectId && list.some(item => item.id === selectId)) selectedId.value = selectId
    else if (!list.some(item => item.id === selectedId.value)) selectedId.value = list[0].id
    await nextTick()
    await prepare()
  } catch (reason) {
    if (!alive) return
    templates.value = []
    selectedId.value = ''
    listProblem.value = explanation(reason)
  } finally {
    if (alive) loading.value = false
  }
}

async function prepare(): Promise<void> {
  const request = ++prepRequest
  prepareProblem.value = ''
  problem.value = ''
  prepared.value = undefined
  clearFields()
  const template = selectedTemplate.value
  if (!template) return
  prepLoading.value = true
  try {
    const result = await prepareTemplate(props.sessionId, template.id, props.sourceText)
    if (!alive || request !== prepRequest) return
    prepared.value = result
    fields.value = result.fields
    for (const field of result.fields) values[field.key] = field.value
  } catch (reason) {
    if (!alive || request !== prepRequest) return
    prepareProblem.value = explanation(reason)
  } finally {
    if (alive && request === prepRequest) prepLoading.value = false
  }
}

function selectTemplate(event: Event) {
  selectedId.value = (event.target as HTMLSelectElement).value
  notice.value = ''
  void prepare()
}

async function saveCopy() {
  if (busy.value || !selectedTemplate.value) return
  copyPending.value = true
  problem.value = ''
  notice.value = ''
  try {
    const result = await copyTemplate(props.sessionId, selectedId.value, crypto.randomUUID())
    if (!alive) return
    notice.value = 'Копия шаблона сохранена: ' + result.node.path
    emit('copied', result)
    await loadTemplates(result.node.id)
  } catch (reason) {
    if (alive) problem.value = explanation(reason)
  } finally {
    if (alive) copyPending.value = false
  }
}

async function submit() {
  if (busy.value || loading.value || prepLoading.value) return
  problem.value = ''
  notice.value = ''
  if (!prepared.value) {
    problem.value = prepareProblem.value || 'Выберите доступный шаблон.'
    return
  }
  if (!name.value.trim()) {
    problem.value = 'Укажите имя заметки.'
    await nextTick()
    nameInput.value?.focus()
    return
  }
  pending.value = true
  if (!operationId) operationId = crypto.randomUUID()
  const template = prepared.value.template
  const yamlValues: Record<string, string> = {}
  for (const field of fields.value) yamlValues[field.key] = values[field.key] ?? ''
  const request = {
    sessionId: props.sessionId, operationId, templateId: template.id,
    expectedRevision: template.revision || undefined, parentPath: folder.value.trim(),
    name: name.value, selection: props.selection, yamlValues,
  }
  try {
    const result = await createFromTemplate(request)
    if (!alive) return
    succeeded = true
    emit('created', result)
    emit('close')
  } catch (reason) {
    if (!alive) return
    problem.value = explanation(reason)
    if (!(reason instanceof BridgeError && reason.code === 'BRIDGE_UNAVAILABLE')) operationId = ''
  } finally {
    if (alive) pending.value = false
  }
}

function close() {
  if (busy.value) return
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
  await loadTemplates()
  if (alive) {
    await nextTick()
    templateSelect.value?.focus()
  }
})

onBeforeUnmount(() => {
  alive = false
  prepRequest++
  const element = dialog.value
  if (element && element.open) {
    if (typeof element.close === 'function') element.close()
    else element.removeAttribute('open')
  }
  if (!succeeded) previous?.focus()
})
</script>

<template>
  <dialog ref="dialog" class="dialog template-dialog" aria-labelledby="template-dialog-title" @cancel.prevent="close">
    <form @submit.prevent="submit">
      <h2 id="template-dialog-title">Создать по шаблону</h2>
      <p v-if="loading" role="status">Загрузка шаблонов…</p>
      <template v-else>
        <p v-if="listProblem" class="message error" role="alert">
          <span>{{ listProblem }}</span>
          <button type="button" class="ghost" @click="loadTemplates()">Повторить</button>
        </p>
        <template v-if="templates.length">
          <label class="dialog-field">
            Шаблон
            <select ref="templateSelect" :value="selectedId" aria-label="Шаблон" :disabled="busy || prepLoading" @change="selectTemplate">
              <option v-for="item in templates" :key="item.id" :value="item.id">{{ templateLabel(item) }}</option>
            </select>
          </label>
          <p v-if="selectedTemplate" class="hint template-source">Источник: {{ selectedSource }}</p>
          <p v-if="prepLoading" role="status">Подготовка шаблона…</p>
          <p v-if="prepareProblem" class="message error" role="alert">
            <span>{{ prepareProblem }}</span>
            <button type="button" class="ghost" @click="prepare">Повторить подготовку</button>
          </p>
          <template v-if="prepared">
            <label class="dialog-field">
              Имя
              <input ref="nameInput" v-model="name" aria-label="Имя" maxlength="255" :disabled="busy" placeholder="Имя новой заметки">
            </label>
            <label class="dialog-field">
              Папка
              <input v-model="folder" aria-label="Папка" placeholder="Корень базы" :disabled="busy">
            </label>
            <p class="hint">Относительный путь существующей папки; пусто — корень базы.</p>
            <label class="dialog-field">
              Выделение из активной заметки
              <textarea :value="selection" aria-label="Выделение из активной заметки" rows="2" readonly />
            </label>
            <p v-if="!selection" class="hint">Выделение не выбрано — переменная <code v-pre>{{selection}}</code> будет пустой.</p>
            <fieldset v-if="fields.length" class="template-fields">
              <legend>Свойства YAML</legend>
              <label v-for="field in fields" :key="field.key" class="dialog-field">
                Свойство {{ field.key }}
                <input v-model="values[field.key]" :aria-label="'Свойство ' + field.key" :disabled="busy">
                <span class="hint">{{ fieldHint(field) }}</span>
              </label>
            </fieldset>
          </template>
          <p v-if="problem" class="message error" role="alert">{{ problem }}</p>
          <p v-if="notice" role="status">{{ notice }}</p>
          <div class="dialog-actions">
            <button type="button" class="ghost" :disabled="busy || prepLoading || !selectedTemplate" @click="saveCopy">
              {{ copyPending ? 'Сохранение копии…' : 'Сохранить копию' }}
            </button>
            <button type="button" class="button" :disabled="busy" @click="close">Отмена</button>
            <button type="submit" class="button primary" :disabled="busy || loading || prepLoading || !prepared || !!prepareProblem">
              {{ pending ? 'Создание…' : 'Создать' }}
            </button>
          </div>
        </template>
        <div v-else class="dialog-actions">
          <button type="button" class="button" :disabled="busy" @click="close">Отмена</button>
        </div>
      </template>
    </form>
  </dialog>
</template>
