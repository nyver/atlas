<script setup lang="ts">
import type { vault } from '../../bridge'

const props = defineProps<{ node: vault.Node }>()
const emit = defineEmits<{ close: []; reveal: [path: string] }>()

function kindLabel() {
  if (props.node.kind === 'image') return 'Изображение'
  if (props.node.kind === 'note') return 'Заметка'
  if (props.node.kind === 'source') return 'Исходник схемы'
  return 'Вложение'
}
</script>

<template>
  <section class="attachment-card-page" role="region" aria-label="Карточка вложения">
    <div class="document-toolbar">
      <span class="document-path">{{ node.path }}</span>
      <div class="row-actions">
        <button type="button" class="ghost" @click="emit('reveal', node.path)">Показать в дереве</button>
        <button type="button" class="ghost" @click="emit('close')">Закрыть</button>
      </div>
    </div>
    <article class="attachment-card-details">
      <h2>{{ node.name }}</h2>
      <dl>
        <dt>Путь</dt><dd>{{ node.path }}</dd>
        <dt>Тип</dt><dd>{{ kindLabel() }}</dd>
      </dl>
      <p class="hint">Атлас не запускает внешние программы и не распаковывает содержимое вложения.</p>
    </article>
  </section>
</template>
