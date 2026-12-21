<script setup lang="ts">
import { computed, nextTick, onMounted, ref, useTemplateRef, watch } from 'vue'
import { bindings, call, explanation } from '../../bridge'
import { useWorkspace } from '../workspace/store'
import { useRefactor, type BrokenLinkView, type RefactorFixInput, type RefactorPreviewInput } from './store'

const props = defineProps<{
  initialOperation?: string
}>()

const emit = defineEmits<{
  (event: 'close'): void
  (event: 'previewed', payload: { title: string; confirmLabel: string; operation: string }): void
}>()

const workspace = useWorkspace()
const refactor = useRefactor()
const dialog = useTemplateRef<HTMLDialogElement>('dialog')
const operation = ref(props.initialOperation || 'replace')
const pattern = ref('')
const replacement = ref('')
const oldTag = ref('')
const newTag = ref('')
const path = ref('')
const oldHeading = ref('')
const newHeading = ref('')
const property = ref('')
const value = ref('')
const pathsText = ref('')
const newTarget = ref('')
const targetDirId = ref('')
const newName = ref('')
const mergePaths = ref('')
const loading = ref(false)
const error = ref('')
const brokenLinks = ref<BrokenLinkView[]>([])
const selectedBroken = ref(new Set<number>())
const brokenLoading = ref(false)
const brokenError = ref('')
const returnFocus = ref<HTMLElement>()

const operations = [
  { value: 'replace', label: 'Глобальная замена текста' },
  { value: 'rename_tag', label: 'Переименование тега' },
  { value: 'rename_heading', label: 'Переименование заголовка' },
  { value: 'set_property', label: 'Установить YAML-свойство' },
  { value: 'remove_property', label: 'Удалить YAML-свойство' },
  { value: 'fix_links', label: 'Исправить битые ссылки' },
  { value: 'extract', label: 'Извлечь выделение в заметку' },
  { value: 'merge', label: 'Объединить заметки' },
]

const titles: Record<string, { title: string; confirmLabel: string }> = {
  replace: { title: 'Глобальная замена текста', confirmLabel: 'Заменить' },
  rename_tag: { title: 'Переименование тега', confirmLabel: 'Переименовать тег' },
  rename_heading: { title: 'Переименование заголовка', confirmLabel: 'Переименовать заголовок' },
  set_property: { title: 'Установка YAML-свойства', confirmLabel: 'Установить свойство' },
  remove_property: { title: 'Удаление YAML-свойства', confirmLabel: 'Удалить свойство' },
  fix_links: { title: 'Исправление битых ссылок', confirmLabel: 'Исправить ссылки' },
  extract: { title: 'Извлечение фрагмента', confirmLabel: 'Извлечь и заменить ссылкой' },
  merge: { title: 'Объединение заметок', confirmLabel: 'Создать заметку' },
  rename: { title: 'Предпросмотр переименования', confirmLabel: 'Переименовать' },
  move: { title: 'Предпросмотр перемещения', confirmLabel: 'Переместить' },
}

const folderOptions = computed(() => {
  const result: { id: string; label: string }[] = []
  const seen = new Set<string>()
  const add = (id: string, path: string) => {
    if (!id || seen.has(id)) return
    seen.add(id)
    result.push({ id, label: path === '.' ? 'Корень базы' : path })
  }
  if (workspace.active?.rootId) add(workspace.active.rootId, '.')
  for (const folder of Object.values(workspace.folders)) {
    for (const item of folder.items) {
      if (item.kind === 'directory') add(item.id, item.path)
    }
  }
  for (const id of Object.keys(workspace.folders)) {
    const folder = workspace.folders[id]
    if (!folder) continue
    // Loaded folders themselves are not kept in Folder; children cover the tree.
  }
  return result.sort((a, b) => a.label.localeCompare(b.label, 'ru'))
})

const activeTab = computed(() => workspace.current)
const selectionInfo = computed(() => {
  const tab = activeTab.value
  if (!tab) return { count: 0, multiple: false, start: 0, end: 0, dirty: false, markdown: false }
  const state = workspace.state(tab)
  const selection = state?.selection
  const markdown = /\.(md|markdown)$/i.test(tab.path)
  if (!selection) return { count: 0, multiple: false, start: 0, end: 0, dirty: tab.dirty, markdown }
  const from = Math.min(selection.main.from, selection.main.to)
  const to = Math.max(selection.main.from, selection.main.to)
  const document = workspace.documentOf(tab)
  return {
    count: to - from, multiple: selection.ranges.length > 1, start: from, end: to,
    dirty: !!(document?.dirty ?? tab.dirty), markdown,
  }
})

function tabDirtyByPath(path: string): boolean {
  const key = path.toLowerCase()
  for (const tab of workspace.tabs) {
    if (tab.path.toLowerCase() !== key) continue
    const document = workspace.documentOf(tab)
    if (document?.dirty ?? tab.dirty) return true
  }
  return false
}

const sessionId = computed(() => workspace.sessionRef().sessionId)
const busy = computed(() => loading.value || refactor.status === 'loading')
const selectedCount = computed(() => selectedBroken.value.size)
const brokenStateLabels: Record<string, string> = {
  missing: 'цель отсутствует', missing_anchor: 'якорь отсутствует', ambiguous: 'неоднозначная цель', blocked: 'путь недоступен',
}

function parsePaths(): string[] {
  return pathsText.value.split(/\r?\n/).map(line => line.trim()).filter(Boolean)
}

function toggleBroken(index: number) {
  const next = new Set(selectedBroken.value)
  if (next.has(index)) next.delete(index)
  else next.add(index)
  selectedBroken.value = next
}

function validate(valueText: string, message: string): boolean {
  if (valueText.trim()) return true
  error.value = message
  return false
}

async function loadBroken() {
  if (!sessionId.value) return
  brokenLoading.value = true
  brokenError.value = ''
  selectedBroken.value = new Set()
  try {
    const value: unknown = await call(() => bindings.ListBrokenLinks({ sessionId: sessionId.value }))
    if (!Array.isArray(value)) throw new Error('invalid broken links')
    brokenLinks.value = value.filter((item): item is BrokenLinkView => {
      if (typeof item !== 'object' || item === null) return false
      const entry = item as Record<string, unknown>
      return typeof entry.sourcePath === 'string' && typeof entry.line === 'number' &&
        typeof entry.raw === 'string' && typeof entry.state === 'string' && typeof entry.wiki === 'boolean'
    })
  } catch (reason) {
    brokenError.value = explanation(reason)
    brokenLinks.value = []
  } finally {
    brokenLoading.value = false
  }
}

function buildRequest(): RefactorPreviewInput | undefined {
  error.value = ''
  switch (operation.value) {
    case 'replace':
      if (!validate(pattern.value, 'Введите регулярное выражение.')) return
      return { operation: 'replace', pattern: pattern.value, replacement: replacement.value }
    case 'rename_tag':
      if (!validate(oldTag.value, 'Введите старый тег.') || !validate(newTag.value, 'Введите новый тег.')) return
      return { operation: 'rename_tag', oldTag: oldTag.value, newTag: newTag.value }
    case 'rename_heading':
      if (!validate(path.value, 'Укажите файл заметки.') || !validate(oldHeading.value, 'Введите старый заголовок.') ||
        !validate(newHeading.value, 'Введите новый заголовок.')) return
      return { operation: 'rename_heading', path: path.value, oldHeading: oldHeading.value, newHeading: newHeading.value }
    case 'set_property':
    case 'remove_property': {
      const paths = parsePaths()
      if (!paths.length) {
        error.value = 'Укажите хотя бы одну заметку.'
        return
      }
      if (!validate(property.value, 'Введите имя свойства.')) return
      return {
        operation: operation.value, paths, property: property.value,
        value: operation.value === 'set_property' ? value.value : '', remove: operation.value === 'remove_property',
      }
    }
    case 'fix_links': {
      if (!selectedBroken.value.size) {
        error.value = 'Выберите ссылки для исправления.'
        return
      }
      if (!validate(newTarget.value, 'Введите новую цель ссылки.')) return
      const fixes: RefactorFixInput[] = []
      for (const index of selectedBroken.value) {
        const item = brokenLinks.value[index]
        if (!item) continue
        fixes.push({
          sourcePath: item.sourcePath, line: item.line, raw: item.raw, wiki: item.wiki,
          relation: item.relation, newTarget: newTarget.value.trim(),
        })
      }
      return { operation: 'fix_links', fixes }
    }
    case 'extract': {
      const tab = activeTab.value
      if (!tab) {
        error.value = 'Откройте заметку с выделением.'
        return
      }
      if (!selectionInfo.value.markdown) {
        error.value = 'Извлечь фрагмент можно только из заметки Markdown.'
        return
      }
      if (selectionInfo.value.multiple) {
        error.value = 'Извлечение поддерживает только один диапазон выделения.'
        return
      }
      if (selectionInfo.value.start >= selectionInfo.value.end) {
        error.value = 'Выделите непустой фрагмент заметки.'
        return
      }
      if (selectionInfo.value.dirty) {
        error.value = 'В заметке есть несохранённые изменения. Сохраните её и повторите извлечение, чтобы проверить выделение заново.'
        return
      }
      if (!targetDirId.value) {
        error.value = 'Выберите папку назначения.'
        return
      }
      if (!validate(newName.value, 'Введите имя новой заметки.')) return
      return {
        operation: 'extract', nodeId: tab.fileId, start: selectionInfo.value.start, end: selectionInfo.value.end,
        targetDirId: targetDirId.value, name: newName.value.trim(),
      }
    }
    case 'merge': {
      const sources = mergePaths.value.split(/\r?\n/).map(line => line.trim()).filter(Boolean)
      if (sources.length < 2) {
        error.value = 'Укажите не менее двух заметок для объединения.'
        return
      }
      if (sources.some(tabDirtyByPath)) {
        error.value = 'Среди исходных заметок есть несохранённые изменения. Сохраните их и повторите объединение.'
        return
      }
      if (!targetDirId.value) {
        error.value = 'Выберите папку назначения.'
        return
      }
      if (!validate(newName.value, 'Введите имя новой заметки.')) return
      return {
        operation: 'merge', sources: sources.map(path => ({ path })),
        targetDirId: targetDirId.value, name: newName.value.trim(),
      }
    }
    default:
      return
  }
}

async function submit() {
  if (busy.value) return
  const request = buildRequest()
  if (!request) return
  loading.value = true
  error.value = ''
  try {
    const settled = await workspace.settleInput(workspace.tabs, 'refactor')
    if (!settled.ok) {
      error.value = settled.reason === 'conflict'
        ? 'В отдельном окне есть неразрешённый конфликт. Согласуйте версии и повторите.'
        : 'Окно редактора не подтвердило ввод. Повторите предпросмотр или скопируйте текст из окна редактора.'
      return
    }
    const ok = await refactor.preview(sessionId.value, request)
    if (ok) {
      const labels = titles[request.operation] ?? { title: 'Предпросмотр изменений', confirmLabel: 'Применить' }
      emit('previewed', { ...labels, operation: request.operation })
    } else {
      error.value = refactor.error || 'Не удалось построить план изменений.'
    }
  } finally {
    loading.value = false
  }
}

function close() {
  if (busy.value) return
  emit('close')
}

watch(operation, value => {
  error.value = ''
  if (value === 'fix_links') void loadBroken()
  if ((value === 'extract' || value === 'merge') && !targetDirId.value) {
    targetDirId.value = workspace.active?.rootId ?? ''
  }
  if (value === 'merge' && !mergePaths.value.trim() && activeTab.value) {
    mergePaths.value = activeTab.value.path
  }
})

onMounted(async () => {
  returnFocus.value = document.activeElement instanceof HTMLElement ? document.activeElement : undefined
  if (!targetDirId.value) targetDirId.value = workspace.active?.rootId ?? ''
  if (operation.value === 'merge' && !mergePaths.value.trim() && activeTab.value) {
    mergePaths.value = activeTab.value.path
  }
  await nextTick()
  const element = dialog.value
  if (element && !element.open) {
    if (typeof element.showModal === 'function') element.showModal()
    else element.setAttribute('open', '')
  }
  element?.querySelector<HTMLSelectElement>('select')?.focus()
})
</script>

<template>
  <dialog ref="dialog" class="dialog refactor-commands" aria-labelledby="refactor-commands-title" @cancel.prevent="close">
    <form @submit.prevent="submit">
      <h2 id="refactor-commands-title">Операции с базой</h2>
      <label class="dialog-field">
        Операция
        <select v-model="operation" aria-label="Операция" :disabled="busy">
          <option v-for="item in operations" :key="item.value" :value="item.value">{{ item.label }}</option>
        </select>
      </label>

      <template v-if="operation === 'replace'">
        <label class="dialog-field">
          Регулярное выражение
          <input v-model="pattern" aria-label="Регулярное выражение" :disabled="busy" required>
        </label>
        <label class="dialog-field">
          Замена
          <input v-model="replacement" aria-label="Замена" :disabled="busy">
        </label>
        <p class="hint">Синтаксис RE2; группы захвата доступны как $1, ${name}. Число совпадений показывается в предпросмотре.</p>
      </template>

      <template v-else-if="operation === 'rename_tag'">
        <label class="dialog-field">
          Старый тег
          <input v-model="oldTag" aria-label="Старый тег" :disabled="busy" required>
        </label>
        <label class="dialog-field">
          Новый тег
          <input v-model="newTag" aria-label="Новый тег" :disabled="busy" required>
        </label>
      </template>

      <template v-else-if="operation === 'rename_heading'">
        <label class="dialog-field">
          Файл
          <input v-model="path" aria-label="Файл" :disabled="busy" required placeholder="Заметки/Пример.md">
        </label>
        <label class="dialog-field">
          Старый заголовок
          <input v-model="oldHeading" aria-label="Старый заголовок" :disabled="busy" required>
        </label>
        <label class="dialog-field">
          Новый заголовок
          <input v-model="newHeading" aria-label="Новый заголовок" :disabled="busy" required>
        </label>
      </template>

      <template v-else-if="operation === 'set_property' || operation === 'remove_property'">
        <label class="dialog-field">
          Файлы (по одному в строке)
          <textarea v-model="pathsText" aria-label="Файлы" rows="4" :disabled="busy" required />
        </label>
        <label class="dialog-field">
          Свойство
          <input v-model="property" aria-label="Свойство" :disabled="busy" required>
        </label>
        <label v-if="operation === 'set_property'" class="dialog-field">
          Значение
          <input v-model="value" aria-label="Значение" :disabled="busy">
        </label>
      </template>

      <template v-else-if="operation === 'fix_links'">
        <p v-if="brokenLoading" role="status">Поиск битых ссылок…</p>
        <p v-else-if="brokenError" role="alert" class="message error">
          {{ brokenError }}
          <button type="button" class="link-button" @click="loadBroken">Повторить</button>
        </p>
        <p v-else-if="!brokenLinks.length" class="refactor-empty">Битых ссылок нет.</p>
        <template v-else>
          <fieldset class="broken-list" :disabled="busy">
            <legend>Найденные битые ссылки: {{ brokenLinks.length }}</legend>
            <label v-for="(item, index) in brokenLinks" :key="item.sourcePath + ':' + item.line + ':' + item.raw" class="broken-item">
              <input type="checkbox" :checked="selectedBroken.has(index)" @change="toggleBroken(index)">
              <span>{{ item.sourcePath }}:{{ item.line }} — {{ item.raw }} ({{ brokenStateLabels[item.state] ?? item.state }})</span>
            </label>
          </fieldset>
          <label class="dialog-field">
            Новая цель
            <input v-model="newTarget" aria-label="Новая цель" :disabled="busy" placeholder="Цель.md" required>
          </label>
          <p class="hint">Выбрано ссылок: {{ selectedCount }}</p>
        </template>
      </template>

      <template v-else-if="operation === 'extract'">
        <p class="hint">Источник: {{ activeTab?.path || 'заметка не открыта' }}</p>
        <p v-if="selectionInfo.multiple" class="message error" role="alert">
          Выделено несколько диапазонов. Оставьте один диапазон для извлечения.
        </p>
        <p v-else class="hint">
          Выделено символов: {{ selectionInfo.count }} (UTF-16: {{ selectionInfo.start }}–{{ selectionInfo.end }}).
          Выделение YAML, пустой текст или разрыв ссылки блокируются.
        </p>
        <p v-if="selectionInfo.dirty" class="message warning" role="status">
          Есть несохранённые изменения: сохраните заметку и повторите извлечение.
        </p>
        <label class="dialog-field">
          Папка назначения
          <select v-model="targetDirId" aria-label="Папка назначения" :disabled="busy" required>
            <option v-for="item in folderOptions" :key="item.id" :value="item.id">{{ item.label }}</option>
          </select>
        </label>
        <label class="dialog-field">
          Имя новой заметки
          <input v-model="newName" aria-label="Имя новой заметки" :disabled="busy" required placeholder="Выдержка">
        </label>
      </template>

      <template v-else-if="operation === 'merge'">
        <label class="dialog-field">
          Заметки в порядке объединения (по одному пути в строке)
          <textarea v-model="mergePaths" aria-label="Заметки для объединения" rows="5" :disabled="busy" required />
        </label>
        <p class="hint">Первая строка станет первым разделом новой заметки; исходные файлы и ссылки не изменяются. YAML исходников не переносится.</p>
        <label class="dialog-field">
          Папка назначения
          <select v-model="targetDirId" aria-label="Папка назначения" :disabled="busy" required>
            <option v-for="item in folderOptions" :key="item.id" :value="item.id">{{ item.label }}</option>
          </select>
        </label>
        <label class="dialog-field">
          Имя новой заметки
          <input v-model="newName" aria-label="Имя новой заметки" :disabled="busy" required placeholder="Сборник">
        </label>
      </template>

      <p v-if="loading" role="status">Построение плана…</p>
      <p v-if="error" role="alert" class="message error">{{ error }}</p>
      <div class="dialog-actions">
        <button type="button" class="button" :disabled="busy" @click="close">Отмена</button>
        <button type="submit" class="button primary" :disabled="busy">
          {{ loading ? 'Построение плана…' : 'Предпросмотр' }}
        </button>
      </div>
    </form>
  </dialog>
</template>
