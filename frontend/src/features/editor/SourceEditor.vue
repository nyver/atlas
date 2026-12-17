<script setup lang="ts">
import { onMounted, onBeforeUnmount, useTemplateRef, watch } from 'vue'
import type { EditorState } from '@codemirror/state'
import { EditorView } from '@codemirror/view'
import { ensureSyntaxTree } from '@codemirror/language'
import { isolateHistory } from '@codemirror/commands'
import { slug } from '../preview/markdown'
import { livePreviewMode, sourcePresentation } from './editorState'
import { livePreview } from './livePreview'

const props = defineProps<{ state: EditorState; scroll: number; tabKey: string; live?: boolean }>()
const emit = defineEmits<{
  update: [state: EditorState, changed: boolean]
  position: [key: string, scroll: number]
  pasteImage: [file: File]
  link: [target: string, wiki: boolean]
}>()
const root = useTemplateRef('root')
let view: EditorView | undefined

function configurePreview(editor: EditorView, preservePosition: boolean) {
  const extension = props.live && !editor.state.readOnly ? livePreview : sourcePresentation
  if (livePreviewMode.get(editor.state) === extension) return
  const effects = [livePreviewMode.reconfigure(extension)]
  if (preservePosition) effects.push(editor.scrollSnapshot())
  editor.dispatch({ effects })
}

onMounted(() => {
  if (!root.value) return
  view = new EditorView({
    state: props.state,
    parent: root.value,
    dispatchTransactions(transactions, editor) {
      editor.update(transactions)
      emit('update', editor.state, transactions.some(transaction => transaction.docChanged))
    },
  })
  const editor = view
  editor.dom.addEventListener('atlas-live-link', followLink)
  configurePreview(editor, false)
  editor.requestMeasure({
    read: () => props.scroll,
    write: position => { editor.scrollDOM.scrollTop = position },
  })
})

watch([() => props.state, () => props.live], ([next]) => {
  if (!view) return
  if (view.state !== next) {
    const scroll = view.scrollDOM.scrollTop
    view.setState(next)
    view.scrollDOM.scrollTop = scroll
  }
  configurePreview(view, true)
})

onBeforeUnmount(() => {
  if (!view) return
  emit('position', props.tabKey, view.scrollDOM.scrollTop)
  view.dom.removeEventListener('atlas-live-link', followLink)
  view.destroy()
  view = undefined
})

function followLink(event: Event) {
  if (!props.live || !(event instanceof CustomEvent)) return
  const detail: unknown = event.detail
  if (typeof detail !== 'object' || detail === null || !('target' in detail) || !('wiki' in detail)) return
  if (typeof detail.target === 'string' && typeof detail.wiki === 'boolean') emit('link', detail.target, detail.wiki)
}

function paste(event: ClipboardEvent) {
  if (props.state.readOnly) return
  const image = Array.from(event.clipboardData?.files ?? []).find(file => file.type.startsWith('image/'))
  if (!image) return
  event.preventDefault()
  emit('pasteImage', image)
}

function insert(link: string) {
  if (!view || view.state.readOnly) return
  view.dispatch(view.state.replaceSelection(link), { annotations: isolateHistory.of('full') })
  view.focus()
}

function reveal(line: number) {
  if (!view) return
  const target = view.state.doc.line(Math.min(view.state.doc.lines, Math.max(1, line)))
  view.dispatch({ selection: { anchor: target.from }, effects: EditorView.scrollIntoView(target.from, { y: 'center' }) })
  view.focus()
}

function revealRange(line: number, column: number, text: string) {
  if (!view || line < 1 || line > view.state.doc.lines) return false
  const target = view.state.doc.line(line)
  const start = target.from + Array.from(target.text).slice(0, column - 1).join('').length
  if (view.state.doc.sliceString(start, start + text.length) !== text) return false
  view.dispatch({ selection: { anchor: start, head: start + text.length }, effects: EditorView.scrollIntoView(start, { y: 'center' }) })
  view.focus()
  return true
}

function heading(fragment: string) {
  const state = view?.state
  if (!state || !props.live) return
  const title = slug(fragment)
  const tree = ensureSyntaxTree(state, state.doc.length, 30)
  if (!title || !tree) return
  let found = 0
  tree.iterate({
    enter(ref) {
      if (found) return false
      if (!/^(?:ATX|Setext)Heading[1-6]$/u.test(ref.name)) return
      const line = state.doc.lineAt(ref.from)
      const label = state.sliceDoc(ref.from, line.to).replace(/^#{1,6}\s+|\s+#+$/g, '')
      if (slug(label) === title) found = line.number
      return false
    },
  })
  if (found) reveal(found)
}

defineExpose({ insert, reveal, revealRange, heading, focus: () => view?.focus() })
</script>

<template>
  <div ref="root" class="source-editor" @paste="paste" @scroll.capture.passive="emit('position', tabKey, view?.scrollDOM.scrollTop ?? 0)" />
</template>
