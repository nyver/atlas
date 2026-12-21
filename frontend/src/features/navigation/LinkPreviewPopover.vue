<script setup lang="ts">
import { computed } from 'vue'
import { useLinkPreview } from './linkPreview'

const preview = useLinkPreview()
const item = computed(() => preview.current)
const style = computed(() => {
  const x = Math.max(8, Math.min((item.value?.x ?? 60) + 12, (typeof window !== 'undefined' ? window.innerWidth : 1024) - 380))
  const y = Math.max(8, Math.min((item.value?.y ?? 60) + 12, (typeof window !== 'undefined' ? window.innerHeight : 720) - 220))
  return { left: x + 'px', top: y + 'px' }
})

function statusText(state: string | undefined) {
  switch (state) {
    case 'missing': return 'Цель ссылки отсутствует.'
    case 'missing_anchor': return 'Раздел не найден в целевой заметке.'
    case 'blocked': return 'Внешняя ссылка или путь вне базы не открываются в предпросмотре.'
    case 'unsupported': return 'Формат цели не поддерживает текстовый предпросмотр.'
    default: return 'Цель недоступна.'
  }
}
</script>

<template>
  <aside v-if="preview.visible && item" class="link-preview-popover" role="tooltip" aria-label="Предпросмотр ссылки" :style="style">
    <header class="link-preview-header">
      <strong>{{ item.result?.path || item.path || item.target }}</strong>
      <span v-if="item.result?.modified" class="link-preview-buffer">Текущий буфер</span>
    </header>
    <p v-if="item.loading" role="status">Загрузка фрагмента…</p>
    <p v-else-if="item.error" role="alert">{{ item.error }}</p>
    <template v-else-if="item.result">
      <p v-if="item.result.heading" class="link-preview-section">Раздел: {{ item.result.heading }}</p>
      <p v-if="item.result.state === 'resolved'" class="link-preview-text">{{ item.result.text }}</p>
      <template v-else-if="item.result.state === 'ambiguous'">
        <p>Ссылка указывает на несколько целей:</p>
        <ul class="link-preview-candidates">
          <li v-for="(candidate, index) in item.result.candidates ?? []" :key="index">
            {{ candidate.path }}<span v-if="candidate.line"> · строка {{ candidate.line }}</span>
          </li>
        </ul>
      </template>
      <p v-else>{{ statusText(item.result.state) }}</p>
      <p v-if="item.result.truncated" class="link-preview-note">Показаны первые 1 000 символов.</p>
    </template>
  </aside>
</template>
