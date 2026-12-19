<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { parseUnifiedDiff, type DiffFile } from './diff'

const props = defineProps<{ diff: string; paths?: string[] }>()
const parsed = computed(() => parseUnifiedDiff(props.diff))
const collapsed = ref(new Set<string>())

const statusLabels: Record<DiffFile['status'], string> = {
  added: 'Новый',
  modified: 'Изменён',
  deleted: 'Удалён',
  renamed: 'Переименован',
  copied: 'Скопирован',
}

const totals = computed(() => {
  let additions = 0
  let deletions = 0
  for (const file of parsed.value.files) {
    additions += file.additions
    deletions += file.deletions
  }
  return { additions, deletions }
})

watch(() => props.diff, () => {
  collapsed.value = new Set()
}, { flush: 'sync' })

function toggle(key: string) {
  const next = new Set(collapsed.value)
  if (next.has(key)) next.delete(key)
  else next.add(key)
  collapsed.value = next
}

function expandAll() {
  collapsed.value = new Set()
}

function collapseAll() {
  collapsed.value = new Set(parsed.value.files.map(file => file.key))
}

function fileNote(file: DiffFile): string {
  if (file.binary) return 'Двоичный файл изменён.'
  if (file.hunks.length) return ''
  if (file.status === 'renamed') {
    return file.similarity !== null
      ? `Файл переименован без изменения содержимого (сходство ${file.similarity}%).`
      : 'Файл переименован без изменения содержимого.'
  }
  if (file.status === 'copied') return 'Файл скопирован без изменения содержимого.'
  if (file.status === 'added') return 'Файл создан пустым.'
  if (file.status === 'deleted') return 'Файл удалён.'
  return 'Содержимое файла не изменено.'
}

function fileLabel(file: DiffFile): string {
  return file.status === 'renamed' || file.status === 'copied'
    ? `${file.oldPath} → ${file.path}`
    : file.path
}

function lineSign(line: { kind: string }): string {
  return line.kind === 'add' ? '+' : line.kind === 'del' ? '−' : line.kind === 'context' ? ' ' : ''
}
</script>

<template>
  <div class="commit-diff">
    <template v-if="parsed.raw">
      <ul v-if="paths?.length" class="git-list"><li v-for="path in paths" :key="path">{{ path }}</li></ul>
      <pre class="git-code">{{ diff }}</pre>
    </template>
    <template v-else>
      <div class="diff-summary" role="status">
        <span>Файлов: {{ parsed.files.length }}</span>
        <span class="diff-stat add" :aria-label="'Добавлено строк: ' + totals.additions">+{{ totals.additions }}</span>
        <span class="diff-stat del" :aria-label="'Удалено строк: ' + totals.deletions">−{{ totals.deletions }}</span>
        <div class="row-actions diff-summary-actions">
          <button type="button" class="ghost" :disabled="!parsed.files.length" @click="expandAll">Развернуть всё</button>
          <button type="button" class="ghost" :disabled="!parsed.files.length" @click="collapseAll">Свернуть всё</button>
        </div>
      </div>
      <ul class="diff-file-list">
        <li v-for="file in parsed.files" :key="file.key" class="diff-file">
          <button
            type="button" class="diff-file-toggle" :aria-expanded="!collapsed.has(file.key)"
            @click="toggle(file.key)"
          >
            <span class="diff-chevron" aria-hidden="true">{{ collapsed.has(file.key) ? '›' : '⌄' }}</span>
            <span class="diff-status" :class="'status-' + file.status">{{ statusLabels[file.status] }}</span>
            <span class="diff-paths">{{ fileLabel(file) }}</span>
            <span v-if="file.binary" class="diff-badge">Двоичный</span>
            <span v-if="file.status === 'renamed' && file.similarity !== null" class="diff-similarity">{{ file.similarity }}%</span>
            <span class="diff-count add" :aria-label="'Добавлено: ' + file.additions">+{{ file.additions }}</span>
            <span class="diff-count del" :aria-label="'Удалено: ' + file.deletions">−{{ file.deletions }}</span>
          </button>
          <div v-show="!collapsed.has(file.key)" class="diff-file-body">
            <p v-if="fileNote(file)" class="git-help diff-note">{{ fileNote(file) }}</p>
            <div v-if="file.hunks.length" class="diff-hunks">
              <section v-for="(hunk, hunkIndex) in file.hunks" :key="hunkIndex" class="diff-hunk">
                <div class="diff-hunk-header">{{ hunk.header }}</div>
                <div class="diff-lines" role="group" :aria-label="'Изменения в файле ' + file.path">
                  <div v-for="(line, lineIndex) in hunk.lines" :key="lineIndex" class="diff-line" :class="'diff-' + line.kind">
                    <span class="diff-num" aria-hidden="true">{{ line.oldLine ?? '' }}</span>
                    <span class="diff-num" aria-hidden="true">{{ line.newLine ?? '' }}</span>
                    <span class="diff-sign">{{ lineSign(line) }}</span>
                    <span class="diff-text">{{ line.text }}</span>
                  </div>
                </div>
              </section>
            </div>
          </div>
        </li>
      </ul>
    </template>
  </div>
</template>
