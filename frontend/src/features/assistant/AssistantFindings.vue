<script setup lang="ts">
import { computed } from 'vue'
import type { assistant } from '../../bridge'

const props = defineProps<{ findings: assistant.Finding[]; plan: assistant.Plan }>()
const emit = defineEmits<{ cite: [sourceId: string] }>()

const categories = [
  { key: 'contradiction', title: 'Противоречия' },
  { key: 'risk', title: 'Архитектурные риски' },
  { key: 'gap', title: 'Отсутствующие требования' },
]
const confirmed = computed(() => props.findings.filter(finding => finding.confirmed))
const assumptions = computed(() => props.findings.filter(finding => !finding.confirmed))
const knownIds = computed(() => new Set(props.plan.sources.map(source => source.id)))

function group(key: string) {
  return confirmed.value.filter(finding => finding.category === key)
}
</script>

<template>
  <section class="assistant-draft" aria-label="Находки ревизии">
    <h3>Находки ревизии</h3>
    <p v-if="!findings.length" role="status">
      Находок нет. Проверено фрагментов {{ plan.sources.length }} из {{ plan.total }}<span v-if="plan.partial"> · индекс частичный</span>.
    </p>
    <template v-else>
      <div v-for="category in categories" :key="category.key">
        <template v-if="group(category.key).length">
          <h4>{{ category.title }}</h4>
          <ul class="assistant-findings">
            <li v-for="(finding, index) in group(category.key)" :key="index">
              <p>{{ finding.text }}</p>
              <button
                v-for="id in finding.sourceIds.filter(id => knownIds.has(id))" :key="id" type="button" class="link-button"
                @click="emit('cite', id)"
              >[{{ id }}]</button>
            </li>
          </ul>
        </template>
      </div>
      <template v-if="assumptions.length">
        <h4>Предположения без подтверждённых ссылок</h4>
        <ul class="assistant-findings assistant-findings-assumptions">
          <li v-for="(finding, index) in assumptions" :key="index">
            <p>{{ finding.text }}</p>
            <span v-if="finding.sourceIds.length" class="assistant-muted">Ссылки: {{ finding.sourceIds.join(', ') }} — не подтверждены.</span>
          </li>
        </ul>
      </template>
    </template>
  </section>
</template>
