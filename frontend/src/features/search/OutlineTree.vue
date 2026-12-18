<script setup lang="ts">
type Heading = { title: string; line: number; level: number }
type Outline = Heading & { children: Outline[] }
defineProps<{ items: Outline[]; disabled: boolean }>()
const emit = defineEmits<{ jump: [line: number] }>()
</script>

<template>
  <ul class="outline-tree">
    <li v-for="item in items" :key="item.line">
      <button type="button" class="link-button" :title="'Строка ' + item.line" :disabled="disabled" @click="emit('jump', item.line)">
        {{ item.title || 'Строка ' + item.line }}
      </button>
      <OutlineTree v-if="item.children.length" :items="item.children" :disabled="disabled" @jump="emit('jump', $event)" />
    </li>
  </ul>
</template>
