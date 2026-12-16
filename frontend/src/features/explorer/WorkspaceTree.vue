<script setup lang="ts">
import { computed } from 'vue'
import { storeToRefs } from 'pinia'
import { useWorkspace } from '../workspace/store'
import type { vault } from '../../bridge'

const store = useWorkspace()
const { active, folders, selectedFolder, current } = storeToRefs(store)
const emit = defineEmits<{ open: [node: vault.Node] }>()

type Row = { node: vault.Node; depth: number; parent: string }
type Marker = { marker: 'more' | 'failure' | 'empty' | 'loading'; id: string; depth: number }
const rows = computed(() => {
  const visible: (Row | Marker)[] = []
  function walk(id: string, depth: number) {
    const folder = folders.value[id]
    if (!folder?.expanded) return
    for (const node of folder.items) {
      visible.push({ node, depth, parent: id })
      if (node.kind === 'directory') walk(node.id, depth + 1)
    }
    if (folder.error) visible.push({ marker: 'failure', id, depth })
    else if (folder.loading) visible.push({ marker: 'loading', id, depth })
    else if (!folder.items.length) visible.push({ marker: 'empty', id, depth })
    if (folder.next && !folder.error) visible.push({ marker: 'more', id, depth })
  }
  if (active.value) walk(active.value.rootId, 0)
  return visible
})

function choose(row: Row) {
  if (row.node.kind === 'directory') {
    selectedFolder.value = row.node.id
    const folder = folders.value[row.node.id]
    if (folder?.loaded) folder.expanded = !folder.expanded
    else void store.loadFolder(row.node.id)
    return
  }
  selectedFolder.value = row.parent
  emit('open', row.node)
}
</script>

<template>
  <nav v-if="active" class="tree" aria-label="Файлы базы">
    <button class="tree-root" :class="{ 'folder-selected': selectedFolder === active.rootId }" @click="selectedFolder = active.rootId">
      {{ active.name }}
    </button>
    <ul class="tree-list">
      <li v-for="row in rows" :key="'node' in row ? row.node.id : row.id + row.marker" :style="{ '--depth': row.depth }">
        <button
          v-if="'node' in row"
          class="tree-row"
          :class="{ 'folder-selected': row.node.id === selectedFolder, 'file-selected': row.node.path === current?.path }"
          :title="row.node.path"
          :aria-expanded="row.node.kind === 'directory' ? !!folders[row.node.id]?.expanded : undefined"
          :aria-current="row.node.path === current?.path ? 'page' : undefined"
          @click="choose(row)"
        >
          <span v-if="row.node.kind === 'directory'" class="tree-icon" aria-hidden="true">{{ folders[row.node.id]?.expanded ? '⌄' : '›' }}</span>
          <span v-else class="file-icon" aria-hidden="true" />
          <span class="tree-name">{{ row.node.name }}</span>
        </button>
        <button v-else-if="row.marker === 'more'" class="tree-row secondary" @click="store.loadFolder(row.id, true)">Показать ещё</button>
        <div v-else-if="row.marker === 'failure'" class="tree-message">
          {{ folders[row.id]?.error }}
          <button class="link-button" @click="store.loadFolder(row.id)">Повторить</button>
        </div>
        <span v-else class="tree-message">{{ row.marker === 'loading' ? 'Загрузка…' : 'Папка пуста' }}</span>
      </li>
    </ul>
  </nav>
</template>
