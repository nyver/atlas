<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import { useWorkspace } from '../workspace/store'
import { useWriting, type FormatPreview } from './store'
import type { spell } from '../../bridge'

const emit = defineEmits<{
  close: []
  jump: [line: number]
  applySuggestion: [finding: spell.Finding, suggestion: string]
  applyFormat: [preview: FormatPreview]
}>()

const workspace = useWorkspace()
const writing = useWriting()
const dialog = useTemplateRef<HTMLDialogElement>('dialog')
const wordInput = useTemplateRef<HTMLInputElement>('wordInput')
const word = ref('')
const notice = ref('')
let returnFocus: HTMLElement | null = null

const currentTab = computed(() => workspace.current)
const totalFindings = computed(() => writing.lintFindings.length +
  (writing.spellEnabled ? writing.spellFindings.length : 0))

function checkNow() {
  const tab = currentTab.value
  if (!tab) return
  void writing.checkNow(tab.key, tab.editSeq, workspace.text(tab))
}

async function addWord() {
  notice.value = ''
  const value = word.value
  if (await writing.addWord(value)) {
    word.value = ''
    notice.value = 'Слово добавлено в словарь.'
    checkNow()
  }
}

async function removeWord(value: string) {
  notice.value = ''
  if (await writing.removeWord(value)) {
    notice.value = 'Слово удалено из словаря.'
    checkNow()
  }
}

async function previewFormat() {
  notice.value = ''
  const tab = currentTab.value
  if (!tab) return
  await writing.prepareFormat(tab.key, tab.editSeq, workspace.text(tab))
}

function applyFormat() {
  const preview = writing.formatPreview
  if (preview) emit('applyFormat', preview)
}

function applySuggestion(finding: spell.Finding, suggestion: string) {
  emit('applySuggestion', finding, suggestion)
}

onMounted(async () => {
  returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
  const element = dialog.value
  if (element && !element.open) {
    if (typeof element.showModal === 'function') element.showModal()
    else element.setAttribute('open', '')
  }
  if (!writing.sessionId && workspace.active?.sessionId) {
    await writing.bind(workspace.active.sessionId, workspace.active.vaultId ?? workspace.active.sessionId)
  } else if (!writing.dictionary.revision && !writing.dictionary.words.length) {
    await writing.loadDictionary()
  }
  checkNow()
  await nextTick()
  dialog.value?.querySelector<HTMLButtonElement>('button')?.focus()
})

onBeforeUnmount(() => {
  dialog.value?.close()
  returnFocus?.focus()
  returnFocus = null
})
</script>

<template>
  <dialog ref="dialog" class="dialog writing-dialog" aria-labelledby="writing-title" @cancel.prevent="emit('close')">
    <div class="section-title">
      <h2 id="writing-title">Проверка текста</h2>
      <button type="button" class="ghost" aria-label="Закрыть проверку текста" @click="emit('close')">×</button>
    </div>
    <p v-if="writing.checking" role="status">Проверка текста…</p>
    <p v-if="notice" role="status">{{ notice }}</p>

    <section class="writing-section" aria-label="Разметка Markdown">
      <h3>Разметка</h3>
      <p v-if="!writing.lintFindings.length">Замечаний разметки нет.</p>
      <ul v-else class="writing-findings">
        <li v-for="(finding, index) in writing.lintFindings" :key="'lint-' + index">
          <span>{{ finding.message }} Строка {{ finding.line }}.</span>
          <button type="button" class="ghost" @click="emit('jump', finding.line)">Перейти к строке {{ finding.line }}</button>
        </li>
      </ul>
    </section>

    <section class="writing-section" aria-label="Орфография">
      <div class="section-title">
        <h3>Орфография</h3>
        <label class="writing-toggle">
          <input
            type="checkbox" :checked="writing.spellEnabled"
            @change="writing.setSpellEnabled(($event.target as HTMLInputElement).checked)"
          > Проверка орфографии
        </label>
      </div>
      <template v-if="writing.spellEnabled">
        <p v-if="writing.spellError" class="message error" role="alert">
          {{ writing.spellError }}
          <button type="button" class="link-button" @click="checkNow">Повторить проверку</button>
        </p>
        <p v-else-if="!writing.spellFindings.length">Орфографических замечаний нет.</p>
        <ul v-else class="writing-findings">
          <li v-for="(finding, index) in writing.spellFindings" :key="'spell-' + index">
            <span><strong>{{ finding.word }}</strong> · строка {{ finding.line }}</span>
            <button type="button" class="ghost" @click="emit('jump', finding.line)">Перейти к строке {{ finding.line }}</button>
            <span v-if="finding.suggestions?.length" class="writing-suggestions">
              <button
                v-for="suggestion in finding.suggestions" :key="suggestion" type="button" class="link-button"
                @click="applySuggestion(finding, suggestion)"
              >{{ suggestion }}</button>
            </span>
          </li>
        </ul>
      </template>
      <p v-else>Проверка орфографии отключена.</p>
    </section>

    <section class="writing-section" aria-label="Словарь профиля">
      <h3>Словарь профиля</h3>
      <form class="dictionary-add" @submit.prevent="addWord">
        <input ref="wordInput" v-model="word" aria-label="Новое слово словаря" maxlength="100" autocomplete="off">
        <button type="submit" class="ghost" :disabled="writing.dictionaryLoading">Добавить слово</button>
      </form>
      <p v-if="writing.dictionaryError" class="message error" role="alert">
        {{ writing.dictionaryError }}
        <button type="button" class="link-button" @click="writing.loadDictionary()">Повторить список слов</button>
      </p>
      <p v-if="writing.dictionaryLoading" role="status">Загрузка словаря…</p>
      <p v-else-if="!writing.dictionary.words.length">Пользовательских слов нет.</p>
      <ul v-else class="dictionary-words">
        <li v-for="item in writing.dictionary.words" :key="item">
          <span>{{ item }}</span>
          <button type="button" class="ghost" @click="removeWord(item)">Удалить слово {{ item }}</button>
        </li>
      </ul>
    </section>

    <section class="writing-section" aria-label="Форматирование Markdown">
      <h3>Форматирование</h3>
      <button type="button" class="ghost format-preview-button" @click="previewFormat">Просмотреть форматирование</button>
      <p v-if="writing.formatError" class="message error" role="alert">{{ writing.formatError }}</p>
      <p v-if="writing.formatSummary" role="status">{{ writing.formatSummary }}</p>
      <div v-if="writing.formatPreview" class="format-preview" role="region" aria-label="Предпросмотр форматирования">
        <p>{{ writing.formatPreview.summary }}</p>
        <div class="format-diff">
          <div><h4>Сейчас</h4><pre>{{ writing.formatPreview.baseText }}</pre></div>
          <div><h4>После форматирования</h4><pre>{{ writing.formatPreview.text }}</pre></div>
        </div>
        <div class="row-actions">
          <button type="button" class="button primary" @click="applyFormat">Применить форматирование</button>
          <button type="button" class="button" @click="writing.cancelFormat()">Отменить форматирование</button>
        </div>
      </div>
    </section>
    <p v-if="totalFindings === 0 && !writing.checking" class="hint">Замечаний нет.</p>
  </dialog>
</template>
