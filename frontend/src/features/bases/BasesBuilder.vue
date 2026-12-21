<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, useTemplateRef, watch } from 'vue'
import { bindings, call, explanation, type app } from '../../bridge'
import type { BaseDefinition } from './format'

const props = defineProps<{
  sessionId: string
  definition: BaseDefinition
  firstLine?: number
  initialError?: string
}>()
const emit = defineEmits<{
  preview: [payload: { definition: BaseDefinition; text: string; valid: boolean; error: string }]
  apply: [payload: { definition: BaseDefinition; text: string }]
  cancel: []
}>()

interface BuilderColumn { mode: 'field' | 'formula'; field: string; formula: string; name: string; label: string }
interface BuilderCondition { field: string; op: string; kind: 'string' | 'number' | 'boolean' | 'date'; text: string }
interface BuilderOrder { key: string; desc: boolean }
interface BuilderTotal { func: 'SUM' | 'COUNT' | 'AVG'; key: string }
interface BuilderView { type: string; field: string }
interface BuilderState {
  from: string
  where: BuilderCondition[]
  select: BuilderColumn[]
  groupBy: string
  orderBy: BuilderOrder[]
  totals: BuilderTotal[]
  view: BuilderView
}

const form = reactive<BuilderState>(stateFromDefinition(props.definition))
const availableKeys = ref<string[]>([])
const keysLoading = ref(false)
const keysError = ref('')
const preview = ref<{ definition: BaseDefinition; text: string; valid: boolean; error: string }>({
  definition: props.definition, text: '', valid: false, error: props.initialError ?? '',
})
const validating = ref(false)
const applying = ref(false)
const folderInput = useTemplateRef<HTMLInputElement>('folderInput')
const keysListId = 'bases-keys-' + crypto.randomUUID()
let validationVersion = 0
let validationTimer: ReturnType<typeof setTimeout> | undefined
let keysVersion = 0
let keysTimer: ReturnType<typeof setTimeout> | undefined
let disposed = false

function clone<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T
}

function stateFromDefinition(definition: BaseDefinition): BuilderState {
  return {
    from: definition.from ?? '.',
    where: (definition.where ?? []).map(condition => ({
      field: condition.field ?? '', op: condition.op || '=', kind: (condition.value?.kind as BuilderCondition['kind']) || 'string',
      text: condition.value?.text ?? '',
    })),
    select: (definition.select ?? []).map(column => column.formula
      ? { mode: 'formula', field: '', formula: column.formula ?? '', name: column.name ?? '', label: column.label ?? '' }
      : { mode: 'field', field: column.field ?? '', formula: '', name: '', label: column.label ?? '' }),
    groupBy: definition.groupBy ?? '',
    orderBy: (definition.orderBy ?? []).map(order => ({ key: order.key ?? '', desc: order.desc ?? false })),
    totals: (definition.totals ?? []).map(total => ({ func: total.func as BuilderTotal['func'], key: total.star ? '*' : (total.key ?? '') })),
    view: { type: definition.view?.type || 'TABLE', field: definition.view?.field ?? '' },
  }
}

function definitionFromState(state: BuilderState): BaseDefinition {
  const definition: Record<string, unknown> = {
    from: state.from.trim(),
    select: state.select.map(column => {
      if (column.mode === 'formula') {
        return { formula: column.formula.trim(), name: column.name.trim() }
      }
      const result: Record<string, unknown> = { field: column.field.trim() }
      if (column.label.trim()) result.label = column.label.trim()
      return result
    }),
    view: {
      type: state.view.type || 'TABLE',
      ...((state.view.type === 'KANBAN' || state.view.type === 'CALENDAR') && state.view.field.trim() ? { field: state.view.field.trim() } : {}),
    },
  }
  if (state.where.length) {
    definition.where = state.where.map(condition => ({
      field: condition.field.trim(), op: condition.op, value: { kind: condition.kind, text: condition.text },
    }))
  }
  if (state.groupBy.trim()) definition.groupBy = state.groupBy.trim()
  if (state.orderBy.length) definition.orderBy = state.orderBy.map(order => ({ key: order.key.trim(), desc: order.desc }))
  if (state.totals.length) {
    definition.totals = state.totals.map(total => {
      const key = total.key.trim()
      if (total.func === 'COUNT' && key === '*') return { func: 'COUNT', star: true }
      return { func: total.func, key }
    })
  }
  return definition as unknown as BaseDefinition
}

function formatError(message: string) {
  if (!props.firstLine) return message
  const match = message.match(/^(.*) \((\d+):(\d+)\)$/s)
  if (!match) return message
  return `${match[1]} (строка ${props.firstLine + Number(match[2]) - 1}, столбец ${match[3]})`
}

async function validateNow(emitPreview: boolean) {
  const version = ++validationVersion
  const definition = clone(definitionFromState(form))
  validating.value = true
  try {
    const response = await call(() => bindings.ParseBases({ definition } as unknown as app.BasesParseRequest))
    if (disposed || version !== validationVersion) return false
    const clean = clone(response.definition)
    preview.value = { definition: clean, text: response.text, valid: true, error: '' }
    if (emitPreview) emit('preview', preview.value)
    return true
  } catch (reason) {
    if (disposed || version !== validationVersion) return false
    preview.value = { definition, text: '', valid: false, error: formatError(explanation(reason)) }
    if (emitPreview) emit('preview', preview.value)
    return false
  } finally {
    if (!disposed && version === validationVersion) validating.value = false
  }
}

function scheduleValidation() {
  if (disposed) return
  if (validationTimer !== undefined) clearTimeout(validationTimer)
  validationTimer = setTimeout(() => {
    validationTimer = undefined
    void validateNow(true)
  }, 120)
}

async function loadKeys() {
  if (!props.sessionId) return
  const version = ++keysVersion
  const folder = form.from.trim() || '.'
  keysLoading.value = true
  keysError.value = ''
  try {
    const keys = await call(() => bindings.BasesKeys({ sessionId: props.sessionId, folder } as unknown as app.BasesKeysRequest))
    if (disposed || version !== keysVersion || folder !== (form.from.trim() || '.')) return
    availableKeys.value = Array.isArray(keys) ? keys.filter((key): key is string => typeof key === 'string') : []
  } catch (reason) {
    if (disposed || version !== keysVersion) return
    availableKeys.value = []
    keysError.value = formatError(explanation(reason))
  } finally {
    if (!disposed && version === keysVersion) keysLoading.value = false
  }
}

function scheduleKeys() {
  if (keysTimer !== undefined) clearTimeout(keysTimer)
  keysTimer = setTimeout(() => {
    keysTimer = undefined
    void loadKeys()
  }, 300)
}

function addColumn() {
  form.select.push({ mode: 'field', field: '', formula: '', name: '', label: '' })
}

function moveColumn(index: number, delta: number) {
  const next = index + delta
  if (next < 0 || next >= form.select.length) return
  const [item] = form.select.splice(index, 1)
  form.select.splice(next, 0, item)
}

function removeColumn(index: number) {
  form.select.splice(index, 1)
}

function addCondition() {
  form.where.push({ field: '', op: '=', kind: 'string', text: '' })
}

function addOrder() {
  form.orderBy.push({ key: '', desc: false })
}

function addTotal() {
  form.totals.push({ func: 'COUNT', key: '*' })
}

function addKeyAsColumn(key: string) {
  form.select.push({ mode: 'field', field: key, formula: '', name: '', label: '' })
}

async function apply() {
  if (applying.value) return
  if (validationTimer !== undefined) {
    clearTimeout(validationTimer)
    validationTimer = undefined
  }
  applying.value = true
  try {
    const version = ++validationVersion
    const definition = clone(definitionFromState(form))
    validating.value = true
    try {
      const response = await call(() => bindings.ParseBases({ definition } as unknown as app.BasesParseRequest))
      if (disposed || version !== validationVersion) return
      const clean = clone(response.definition)
      preview.value = { definition: clean, text: response.text, valid: true, error: '' }
      emit('preview', preview.value)
      emit('apply', { definition: clean, text: response.text })
    } catch (reason) {
      if (disposed || version !== validationVersion) return
      preview.value = { definition, text: '', valid: false, error: formatError(explanation(reason)) }
      emit('preview', preview.value)
    }
  } finally {
    applying.value = false
    validating.value = false
  }
}

function cancel() {
  if (applying.value) return
  emit('cancel')
}

watch(() => form, () => {
  scheduleValidation()
  preview.value = { ...preview.value, valid: false }
}, { deep: true })

watch(() => form.from, () => { scheduleKeys() })

onMounted(() => {
  void validateNow(true)
  void loadKeys()
  void nextTick(() => folderInput.value?.focus())
})

onBeforeUnmount(() => {
  disposed = true
  validationVersion++
  keysVersion++
  if (validationTimer !== undefined) clearTimeout(validationTimer)
  if (keysTimer !== undefined) clearTimeout(keysTimer)
})

const showViewField = computed(() => form.view.type === 'KANBAN' || form.view.type === 'CALENDAR')

defineExpose({ apply, cancel, validateNow, loadKeys })
</script>

<template>
  <section class="bases-builder" aria-label="Настройка представления Atlas Bases" @keydown.esc.stop.prevent="cancel">
    <header class="bases-builder-header">
      <h3>Настройка представления</h3>
      <span v-if="validating" class="bases-builder-status" role="status">Проверка…</span>
    </header>
    <p v-if="initialError" class="bases-builder-error" role="alert">{{ initialError }}</p>
    <form class="bases-builder-form" @submit.prevent="apply">
      <label class="bases-builder-folder">
        <span>Папка FROM</span>
        <input ref="folderInput" v-model="form.from" type="text" placeholder="папка от корня базы, например ." autocomplete="off" spellcheck="false">
      </label>
      <div class="bases-builder-keys">
        <button type="button" class="ghost" :disabled="keysLoading" @click="loadKeys">{{ keysLoading ? 'Загрузка ключей…' : 'Загрузить ключи' }}</button>
        <span v-if="keysError" class="bases-builder-keys-error" role="status">{{ keysError }}</span>
        <details v-if="availableKeys.length">
          <summary>Доступные ключи ({{ availableKeys.length }})</summary>
          <div class="bases-key-chips">
            <button v-for="key in availableKeys" :key="key" type="button" class="ghost bases-key-chip" @click="addKeyAsColumn(key)">{{ key }}</button>
          </div>
        </details>
        <datalist :id="keysListId">
          <option v-for="key in availableKeys" :key="key" :value="key" />
        </datalist>
      </div>

      <fieldset class="bases-builder-section">
        <legend>Колонки</legend>
        <p v-if="form.select.length === 0" class="bases-builder-hint">Добавьте хотя бы одну колонку.</p>
        <div v-for="(column, index) in form.select" :key="index" class="bases-builder-row bases-builder-column-row">
          <span class="bases-builder-index">{{ index + 1 }}</span>
          <label>
            <span>Тип колонки {{ index + 1 }}</span>
            <select v-model="column.mode" :aria-label="`Тип колонки ${index + 1}`">
              <option value="field">Свойство</option>
              <option value="formula">Формула</option>
            </select>
          </label>
          <template v-if="column.mode === 'field'">
            <label>
              <span>Свойство (ключ)</span>
              <input v-model="column.field" type="text" :list="keysListId" autocomplete="off" spellcheck="false" :aria-label="`Ключ колонки ${index + 1}`">
            </label>
            <label>
              <span>Подпись</span>
              <input v-model="column.label" type="text" autocomplete="off" :aria-label="`Подпись колонки ${index + 1}`">
            </label>
          </template>
          <template v-else>
            <label>
              <span>Выражение</span>
              <input v-model="column.formula" type="text" autocomplete="off" spellcheck="false" placeholder="например rps * 60" :aria-label="`Формула колонки ${index + 1}`">
            </label>
            <label>
              <span>Имя результата</span>
              <input v-model="column.name" type="text" autocomplete="off" spellcheck="false" placeholder="например rpm" :aria-label="`Имя формулы колонки ${index + 1}`">
            </label>
          </template>
          <div class="bases-builder-row-actions">
            <button type="button" class="ghost" :disabled="index === 0" :aria-label="`Выше колонку ${index + 1}`" @click="moveColumn(index, -1)">↑</button>
            <button type="button" class="ghost" :disabled="index === form.select.length - 1" :aria-label="`Ниже колонку ${index + 1}`" @click="moveColumn(index, 1)">↓</button>
            <button type="button" class="ghost" :aria-label="`Скрыть колонку ${index + 1}`" @click="removeColumn(index)">Скрыть</button>
          </div>
        </div>
        <button type="button" class="ghost bases-builder-add" @click="addColumn">Добавить колонку</button>
      </fieldset>

      <fieldset class="bases-builder-section">
        <legend>Условия WHERE</legend>
        <p v-if="form.where.length === 0" class="bases-builder-hint">Условий нет — будут показаны все документы выбранной папки.</p>
        <div v-for="(condition, index) in form.where" :key="index" class="bases-builder-row">
          <label>
            <span>Свойство</span>
            <input v-model="condition.field" type="text" :list="keysListId" autocomplete="off" spellcheck="false" :aria-label="`Поле условия ${index + 1}`">
          </label>
          <label>
            <span>Оператор</span>
            <select v-model="condition.op" :aria-label="`Оператор условия ${index + 1}`">
              <option value="=">=</option>
              <option value="!=">!=</option>
              <option value="<">&lt;</option>
              <option value="<=">&lt;=</option>
              <option value=">">&gt;</option>
              <option value=">=">&gt;=</option>
            </select>
          </label>
          <label>
            <span>Тип</span>
            <select v-model="condition.kind" :aria-label="`Тип значения условия ${index + 1}`">
              <option value="string">Строка</option>
              <option value="number">Число</option>
              <option value="boolean">Логическое</option>
              <option value="date">Дата</option>
            </select>
          </label>
          <label>
            <span>Значение</span>
            <input v-model="condition.text" type="text" autocomplete="off" :aria-label="`Значение условия ${index + 1}`">
          </label>
          <button type="button" class="ghost" :aria-label="`Удалить условие ${index + 1}`" @click="form.where.splice(index, 1)">Удалить</button>
        </div>
        <button type="button" class="ghost bases-builder-add" @click="addCondition">Добавить условие</button>
      </fieldset>

      <div class="bases-builder-grid">
        <label>
          <span>Группировка GROUP BY</span>
          <input v-model="form.groupBy" type="text" :list="keysListId" autocomplete="off" spellcheck="false" placeholder="свойство или пусто" aria-label="Группировка GROUP BY">
        </label>
        <label>
          <span>Вид представления</span>
          <select v-model="form.view.type" aria-label="Вид представления">
            <option value="TABLE">Table (таблица)</option>
            <option value="KANBAN">Kanban (доска)</option>
            <option value="CALENDAR">Calendar (календарь)</option>
            <option value="GALLERY">Gallery (галерея)</option>
          </select>
        </label>
        <label v-if="showViewField">
          <span>Поле раскладки BY</span>
          <input v-model="form.view.field" type="text" :list="keysListId" autocomplete="off" spellcheck="false" aria-label="Поле раскладки BY">
        </label>
      </div>

      <fieldset class="bases-builder-section">
        <legend>Сортировка ORDER BY</legend>
        <p v-if="form.orderBy.length === 0" class="bases-builder-hint">Без сортировки строки идут по пути документа.</p>
        <div v-for="(order, index) in form.orderBy" :key="index" class="bases-builder-row">
          <label>
            <span>Ключ</span>
            <input v-model="order.key" type="text" :list="keysListId" autocomplete="off" spellcheck="false" :aria-label="`Ключ сортировки ${index + 1}`">
          </label>
          <label>
            <span>Направление</span>
            <select
              :value="order.desc ? 'DESC' : 'ASC'" :aria-label="`Направление сортировки ${index + 1}`"
              @change="order.desc = ($event.target as HTMLSelectElement).value === 'DESC'"
            >
              <option value="ASC">ASC (по возрастанию)</option>
              <option value="DESC">DESC (по убыванию)</option>
            </select>
          </label>
          <button type="button" class="ghost" :aria-label="`Удалить сортировку ${index + 1}`" @click="form.orderBy.splice(index, 1)">Удалить</button>
        </div>
        <button type="button" class="ghost bases-builder-add" @click="addOrder">Добавить сортировку</button>
      </fieldset>

      <fieldset class="bases-builder-section">
        <legend>Итоги TOTALS</legend>
        <p v-if="form.totals.length === 0" class="bases-builder-hint">Итоги не выбраны.</p>
        <div v-for="(total, index) in form.totals" :key="index" class="bases-builder-row">
          <label>
            <span>Функция</span>
            <select v-model="total.func" :aria-label="`Функция итога ${index + 1}`">
              <option value="COUNT">COUNT</option>
              <option value="SUM">SUM</option>
              <option value="AVG">AVG</option>
            </select>
          </label>
          <label>
            <span>Ключ или *</span>
            <input v-model="total.key" type="text" :list="keysListId" autocomplete="off" spellcheck="false" :placeholder="total.func === 'COUNT' ? '* или ключ' : 'ключ'" :aria-label="`Ключ итога ${index + 1}`">
          </label>
          <button type="button" class="ghost" :aria-label="`Удалить итог ${index + 1}`" @click="form.totals.splice(index, 1)">Удалить</button>
        </div>
        <button type="button" class="ghost bases-builder-add" @click="addTotal">Добавить итог</button>
      </fieldset>

      <p v-if="preview.error" class="bases-builder-error" role="alert">{{ preview.error }}</p>
      <div class="bases-builder-actions">
        <button type="submit" class="button primary" :disabled="applying">Применить</button>
        <button type="button" class="ghost" :disabled="applying" @click="cancel">Отмена</button>
      </div>
    </form>
    <div v-if="preview.valid" class="bases-builder-preview">
      <slot name="preview" :definition="preview.definition" :text="preview.text" :valid="preview.valid" />
    </div>
  </section>
</template>
