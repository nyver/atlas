<script setup lang="ts">
import { computed, nextTick, shallowRef, useTemplateRef, watch } from 'vue'
import { renderAnswer, type AnswerCopyBlock } from './answerMarkdown'
import AnswerDiagram from './AnswerDiagram.vue'
import AssistantEditPreview from './AssistantEditPreview.vue'
import AssistantGeneratePreview from './AssistantGeneratePreview.vue'
import AssistantDiagramPreview from './AssistantDiagramPreview.vue'
import AssistantFindings from './AssistantFindings.vue'
import AssistantOperations from './AssistantOperations.vue'
import { useAssistant, type Exchange } from './store'
import type { app, vault } from '../../bridge'

const props = defineProps<{ exchange: Exchange; sessionId: string }>()
const emit = defineEmits<{
  cite: [sourceId: string]
  repeat: []
  copy: [text: string, kind?: AnswerCopyBlock['kind']]
  applied: [results: app.EditApplyResult[]]
  generated: [node: vault.Node]
}>()
const store = useAssistant()
const sourceFeedback = computed(() => new Set(props.exchange.feedback?.sources ?? []))
const canSelectContext = computed(() => props.exchange.answer.status === 'complete')

const modeLabels: Record<string, string> = {
  question: 'Вопрос', edit: 'Правка', review: 'Ревизия', generate: 'Генерация', diagram: 'Диаграмма', 'change-review': 'Анализ изменений',
}
const modeLabel = computed(() => modeLabels[props.exchange.answer.mode || props.exchange.plan.mode] ?? 'Вопрос')
const draft = computed(() => props.exchange.answer.status === 'complete' ? props.exchange.answer.draft : undefined)
const canStageDiagram = computed(() => props.exchange.plan.sources.length === 1)

const rendered = computed(() => {
  const answer = props.exchange.answer
  return answer.status !== 'running' ? renderAnswer(answer.text, answer.citedIds) : { html: '', diagrams: [], copyBlocks: [] }
})
type DiagramBlock = { element: HTMLElement; key: number; source: string }
const answerBody = useTemplateRef('answerBody')
const answerDiagrams = shallowRef<DiagramBlock[]>([])
let diagramGeneration = 0
watch(rendered, async () => {
  const stamp = ++diagramGeneration
  await nextTick()
  if (stamp !== diagramGeneration) return
  if (!answerBody.value) {
    answerDiagrams.value = []
    return
  }
  const points = Array.from(answerBody.value.querySelectorAll<HTMLElement>('[data-diagram]'))
  answerDiagrams.value = points.flatMap((element, index) => {
    const descriptor = rendered.value.diagrams[Number(element.dataset.diagram)]
    return descriptor ? [{ element, key: index, source: descriptor.source }] : []
  })
}, { immediate: true, flush: 'post' })

function answerAction(event: MouseEvent) {
  const button = event.target
  if (!(button instanceof HTMLButtonElement) || !answerBody.value?.contains(button)) return
  const blockIndex = button.dataset.copyBlock
  if (blockIndex !== undefined && /^(?:0|[1-9]\d*)$/u.test(blockIndex)) {
    const index = Number(blockIndex)
    const block = Number.isSafeInteger(index) ? rendered.value.copyBlocks[index] : undefined
    if (block) emit('copy', block.markdown, block.kind)
  } else if (button.dataset.source) {
    emit('cite', button.dataset.source)
  }
}

const providerMessages: Record<string, string> = {
  PROVIDER_AUTH: 'Сервер отклонил авторизацию. Проверьте ключ.',
  PROVIDER_BALANCE: 'Сервер ограничил доступ для этого профиля.',
  PROVIDER_ACCESS: 'Сервер запретил доступ к модели.',
  PROVIDER_RATE_LIMIT: 'Сервер ограничил частоту запросов.',
  PROVIDER_REDIRECT: 'Сервер вернул перенаправление. Атлас его отклонил.',
  PROVIDER_SERVER: 'Ошибка на стороне провайдера модели.',
  PROVIDER_TIMEOUT: 'Модель не ответила за отведённое время.',
  PROVIDER_STREAM: 'Поток ответа прервался.',
  PROVIDER_UNAVAILABLE: 'Модель недоступна. Проверьте подключение и настройки.',
}
</script>

<template>
  <div class="assistant-exchange">
    <article class="assistant-message assistant-message-user" aria-label="Сообщение пользователя">
      <header class="assistant-message-head">
        <span class="assistant-author">Вы</span>
        <button class="ghost" type="button" aria-label="Копировать вопрос" @click="emit('copy', exchange.question)">Копировать</button>
      </header>
      <p class="assistant-question">{{ exchange.question }}</p>
    </article>
    <article class="assistant-message assistant-message-model assistant-answer" aria-label="Ответ модели">
      <header class="assistant-message-head">
        <span class="assistant-author">Ассистент</span>
        <span class="assistant-mode">{{ modeLabel }}</span>
        <button
          v-if="exchange.answer.status !== 'running' && exchange.answer.text" class="ghost" type="button"
          aria-label="Копировать ответ" @click="emit('copy', exchange.answer.text)"
        >Копировать</button>
      </header>
      <p class="assistant-muted">Фрагменты {{ exchange.plan.sources.length }} из {{ exchange.plan.total }}<span v-if="exchange.plan.partial"> · Индекс частичный</span></p>
      <details>
        <summary>Переданные источники</summary>
        <div v-for="source in exchange.plan.sources" :key="source.id" class="assistant-context">
          <p>{{ source.id }} · {{ source.path }} · строки {{ source.firstLine }}–{{ source.lastLine }}<span v-if="source.draft"> · Черновик</span></p>
          <pre>{{ source.text }}</pre>
          <button
            type="button" class="ghost" :aria-pressed="sourceFeedback.has(source.id)"
            :aria-label="'Источник не подходит: ' + source.id"
            :disabled="exchange.answer.status === 'running'"
            @click="store.setSourceFeedback(exchange.answer.requestId, source.id, !sourceFeedback.has(source.id))"
          >{{ sourceFeedback.has(source.id) ? 'Источник отмечен' : 'Источник не подходит' }}</button>
        </div>
      </details>
      <p v-if="exchange.answer.status === 'interrupted'" role="status">
        Генерация была прервана. Сохранённая часть ответа доступна для чтения; автоматическая отправка и применение правки отключены.
      </p>
      <p v-if="exchange.answer.status === 'cancelled'" role="status">
        Генерация остановлена.<span v-if="exchange.plan.preview"> Уже переданные сведения остаются у провайдера.</span>
      </p>
      <p v-if="exchange.answer.status === 'partial'" role="status">Ответ неполный.</p>
      <p v-if="exchange.answer.saveError" class="message error" role="alert">
        {{ exchange.answer.saveError }}
        <button type="button" class="button" :disabled="store.busy || exchange.answer.status === 'running'" @click="store.retrySave(exchange.answer.requestId)">
          Повторить сохранение
        </button>
      </p>
      <p v-if="exchange.answer.code" role="alert">
        {{ providerMessages[exchange.answer.code] }}
        <span v-if="exchange.answer.retryAfter"> Retry-After {{ exchange.answer.retryAfter }}.</span>
        <span v-if="exchange.plan.preview && ['PROVIDER_TIMEOUT', 'PROVIDER_STREAM', 'PROVIDER_UNAVAILABLE', 'PROVIDER_SERVER'].includes(exchange.answer.code)">
          Результат передачи может быть неизвестен. Повторный запрос может привести к повторному списанию.
        </span>
      </p>
      <p v-if="exchange.answer.finishReason === 'length' || exchange.answer.finishReason === 'limit'">Достигнут лимит ответа.</p>
      <pre v-if="exchange.answer.status === 'running'" class="assistant-stream">{{ exchange.answer.text }}</pre>
      <!-- eslint-disable-next-line vue/no-v-html -->
      <div v-else ref="answerBody" class="assistant-answer-body" @click="answerAction" v-html="rendered.html" />
      <Teleport v-for="block in answerDiagrams" :key="block.key" :to="block.element">
        <AnswerDiagram :session-id="sessionId" :source="block.source" :label="'Схема ' + (block.key + 1)" />
      </Teleport>
      <p v-if="exchange.answer.status !== 'running' && exchange.answer.text && !exchange.answer.citedIds.length" class="assistant-muted">Ответ без подтверждённых ссылок.</p>
      <p v-if="exchange.answer.unknownIds.length" class="assistant-muted">Неизвестные ссылки {{ exchange.answer.unknownIds.join(', ') }}.</p>
      <p v-if="exchange.answer.draftError" class="message error" role="alert">{{ exchange.answer.draftError }}</p>
      <AssistantFindings
        v-if="draft?.findings" :findings="draft.findings" :plan="exchange.plan"
        @cite="sourceId => emit('cite', sourceId)"
      />
      <AssistantEditPreview
        v-if="draft?.edits?.length" :session-id="sessionId" :request-id="exchange.answer.requestId" :edits="draft.edits"
        @applied="results => emit('applied', results)"
      />
      <AssistantGeneratePreview
        v-if="draft?.document" :session-id="sessionId" :request-id="exchange.answer.requestId" :document="draft.document"
        @generated="node => emit('generated', node)"
      />
      <AssistantDiagramPreview
        v-if="draft?.diagram" :session-id="sessionId" :request-id="exchange.answer.requestId" :diagram="draft.diagram"
        :can-stage="canStageDiagram"
        @applied="results => emit('applied', results)"
      />
      <section v-if="draft?.change?.files.length" class="assistant-draft" aria-label="Части diff">
        <h3>Части diff</h3>
        <details v-for="file in draft.change.files" :id="'diff-' + file.id" :key="file.id">
          <summary>{{ file.id }} · {{ file.path }}</summary>
          <pre>{{ file.diff }}</pre>
        </details>
      </section>
      <AssistantOperations :session-id="sessionId" :request-id="exchange.answer.requestId" :exchange="exchange" />
      <div v-if="exchange.answer.status !== 'running'" class="row-actions">
        <label v-if="canSelectContext" class="assistant-context-choice">
          <input
            type="checkbox" :checked="store.isContextSelected(exchange.answer.requestId)" :disabled="store.busy"
            @change="store.toggleContext(exchange.answer.requestId)"
          >
          Включить реплику в контекст
        </label>
        <button
          type="button" class="ghost" :aria-pressed="!!exchange.feedback?.answer"
          @click="store.setAnswerFeedback(exchange.answer.requestId, !exchange.feedback?.answer)"
        >{{ exchange.feedback?.answer ? 'Ответ отмечен' : 'Ответ не решил задачу' }}</button>
        <button type="button" class="ghost" @click="emit('repeat')">Повторить вопрос</button>
      </div>
    </article>
  </div>
</template>
