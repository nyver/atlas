import { ref } from 'vue'
import { defineStore } from 'pinia'
import {
  bindings, BridgeError, call, explanation, type app, type document as documentModels, type spell as spellModels, type vault,
} from '../../bridge'

export interface FormatPreview {
  key: string
  version: number
  baseText: string
  text: string
  edits: documentModels.TextEdit[]
  summary: string
}

export const useWriting = defineStore('writing', () => {
  const sessionId = ref('')
  const profileKey = ref('')
  const lintFindings = ref<documentModels.MarkdownFinding[]>([])
  const spellFindings = ref<spellModels.Finding[]>([])
  const spellError = ref('')
  const dictionary = ref<vault.DictionaryCatalog>({ revision: '', words: [] } as unknown as vault.DictionaryCatalog)
  const dictionaryError = ref('')
  const dictionaryLoading = ref(false)
  const spellEnabled = ref(true)
  const checking = ref(false)
  const formatPreview = ref<FormatPreview>()
  const formatError = ref('')
  const formatSummary = ref('')
  const lintKey = ref('')
  const lintVersion = ref(0)
  const spellKey = ref('')
  const spellVersion = ref(0)
  const spellText = ref('')
  let sequence = 0
  let timer: ReturnType<typeof setTimeout> | undefined
  let latest: { key: string; version: number; text: string } | undefined

  function storageKey() {
    return 'atlas-spell-enabled:' + profileKey.value
  }

  function reset() {
    if (timer !== undefined) clearTimeout(timer)
    timer = undefined
    sequence++
    latest = undefined
    lintFindings.value = []
    spellFindings.value = []
    spellError.value = ''
    dictionary.value = { revision: '', words: [] } as unknown as vault.DictionaryCatalog
    dictionaryError.value = ''
    formatPreview.value = undefined
    formatError.value = ''
    formatSummary.value = ''
    checking.value = false
    lintKey.value = ''
    spellKey.value = ''
    spellText.value = ''
  }

  async function bind(id: string, profile: string) {
    reset()
    sessionId.value = id
    profileKey.value = profile
    if (!id) return
    try {
      const stored = localStorage.getItem(storageKey())
      spellEnabled.value = stored !== '0'
    } catch {
      spellEnabled.value = true
    }
    await loadDictionary()
  }

  function setSpellEnabled(enabled: boolean) {
    spellEnabled.value = enabled
    try { localStorage.setItem(storageKey(), enabled ? '1' : '0') } catch { /* storage unavailable */ }
    if (!enabled) {
      spellFindings.value = []
      spellError.value = ''
    }
  }

  async function loadDictionary() {
    const id = sessionId.value
    if (!id) return
    dictionaryLoading.value = true
    dictionaryError.value = ''
    try {
      const result = await call(() => bindings.Dictionary({ sessionId: id }))
      if (sessionId.value !== id) return
      dictionary.value = result ?? ({ revision: '', words: [] } as unknown as vault.DictionaryCatalog)
    } catch (reason) {
      if (sessionId.value === id) dictionaryError.value = explanation(reason)
    } finally {
      if (sessionId.value === id) dictionaryLoading.value = false
    }
  }

  async function addWord(word: string): Promise<boolean> {
    const id = sessionId.value
    if (!id) return false
    dictionaryError.value = ''
    try {
      const result = await call(() => bindings.AddDictionaryWord({
        sessionId: id, word, expectedRevision: dictionary.value.revision,
      } as unknown as app.DictionaryWordRequest))
      if (sessionId.value !== id) return false
      dictionary.value = result
      return true
    } catch (reason) {
      if (sessionId.value === id) dictionaryError.value = explanation(reason)
      return false
    }
  }

  async function removeWord(word: string): Promise<boolean> {
    const id = sessionId.value
    if (!id) return false
    dictionaryError.value = ''
    try {
      const result = await call(() => bindings.RemoveDictionaryWord({
        sessionId: id, word, expectedRevision: dictionary.value.revision,
      } as unknown as app.DictionaryWordRequest))
      if (sessionId.value !== id) return false
      dictionary.value = result
      return true
    } catch (reason) {
      if (sessionId.value === id) dictionaryError.value = explanation(reason)
      return false
    }
  }

  function currentRequest(key: string, version: number, text: string) {
    const id = sessionId.value
    return () => sessionId.value === id && latest?.key === key && latest.version === version && latest.text === text
  }

  async function runChecks(key: string, version: number, text: string) {
    const id = sessionId.value
    if (!id) return
    if (timer !== undefined) clearTimeout(timer)
    timer = undefined
    latest = { key, version, text }
    const current = ++sequence
    const stillCurrent = currentRequest(key, version, text)
    checking.value = true
    const lintRequest = call(() => bindings.LintMarkdown({ sessionId: id, text } as unknown as app.MarkdownCheckRequest))
    const spellRequest = spellEnabled.value
      ? call(() => bindings.CheckSpelling({
        sessionId: id, key: 'writing:' + key, version, text, language: 'auto',
      } as unknown as app.SpellCheckRequest)).catch((reason: unknown) => ({ error: reason }))
      : Promise.resolve(undefined)
    try {
      const lint = await lintRequest
      if (current !== sequence || !stillCurrent()) return
      if (lint) {
        lintFindings.value = lint.findings ?? []
        lintKey.value = key
        lintVersion.value = version
      }
    } catch {
      if (current === sequence && stillCurrent()) lintFindings.value = []
    }
    if (!spellEnabled.value) {
      spellFindings.value = []
      spellError.value = ''
      if (current === sequence) checking.value = false
      return
    }
    try {
      const response = await spellRequest
      if (current !== sequence || !stillCurrent() || !response) return
      if (response && typeof response === 'object' && 'error' in response) {
        const reason = response.error
        if (reason instanceof BridgeError && reason.code === 'SPELL_CANCELLED') return
        spellFindings.value = []
        spellError.value = explanation(reason)
      } else {
        const checked = response as app.SpellCheckResponse
        if (checked.key !== 'writing:' + key || checked.version !== version) return
        spellFindings.value = checked.findings ?? []
        spellError.value = ''
        spellKey.value = key
        spellVersion.value = version
        spellText.value = text
      }
    } finally {
      if (current === sequence) checking.value = false
    }
  }

  function scheduleCheck(key: string, version: number, text: string) {
    if (timer !== undefined) clearTimeout(timer)
    timer = setTimeout(() => {
      timer = undefined
      void runChecks(key, version, text)
    }, 500)
  }

  async function checkNow(key: string, version: number, text: string) {
    await runChecks(key, version, text)
  }

  async function prepareFormat(key: string, version: number, text: string): Promise<boolean> {
    formatError.value = ''
    formatSummary.value = ''
    formatPreview.value = undefined
    const id = sessionId.value
    if (!id) return false
    try {
      const view = await call(() => bindings.FormatMarkdownView({ sessionId: id, text } as unknown as app.MarkdownCheckRequest))
      if (sessionId.value !== id) return false
      if (!view.changed || !view.edits || view.edits.length === 0) {
        formatSummary.value = 'Форматировать нечего: лишних пустых строк нет.'
        return false
      }
      formatPreview.value = {
        key, version, baseText: text, text: view.text, edits: view.edits,
        summary: view.summary || 'Будут удалены лишние пустые строки.',
      }
      formatSummary.value = ''
      return true
    } catch (reason) {
      if (sessionId.value === id) formatError.value = explanation(reason)
      return false
    }
  }

  function cancelFormat() {
    formatPreview.value = undefined
    formatError.value = ''
  }

  return {
    sessionId, profileKey, lintFindings, spellFindings, spellError, dictionary, dictionaryError,
    dictionaryLoading, spellEnabled, checking, formatPreview, formatError, formatSummary,
    lintKey, lintVersion, spellKey, spellVersion, spellText,
    reset, bind, setSpellEnabled, loadDictionary, addWord, removeWord,
    runChecks, scheduleCheck, checkNow, prepareFormat, cancelFormat,
  }
})
