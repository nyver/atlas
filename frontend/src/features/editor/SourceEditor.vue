<script setup lang="ts">
import { onMounted, onBeforeUnmount, useTemplateRef, watch } from 'vue'
import type { EditorState } from '@codemirror/state'
import { EditorView } from '@codemirror/view'

const props = defineProps<{ state: EditorState; scroll: number; tabKey: string }>()
const emit = defineEmits<{
  update: [state: EditorState, changed: boolean]
  position: [key: string, scroll: number]
  pasteImage: [file: File]
}>()
const root = useTemplateRef('root')
let view: EditorView | undefined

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
  editor.requestMeasure({
    read: () => props.scroll,
    write: position => { editor.scrollDOM.scrollTop = position },
  })
})

watch(() => props.state, next => {
  if (view && view.state !== next) {
    const scroll = view.scrollDOM.scrollTop
    view.setState(next)
    view.scrollDOM.scrollTop = scroll
  }
})

onBeforeUnmount(() => {
  if (!view) return
  emit('position', props.tabKey, view.scrollDOM.scrollTop)
  view.destroy()
  view = undefined
})

function paste(event: ClipboardEvent) {
  if (props.state.readOnly) return
  const image = Array.from(event.clipboardData?.files ?? []).find(file => file.type.startsWith('image/'))
  if (!image) return
  event.preventDefault()
  emit('pasteImage', image)
}

function insert(link: string) {
  if (!view || view.state.readOnly) return
  view.dispatch(view.state.replaceSelection(link))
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

defineExpose({ insert, reveal, revealRange, focus: () => view?.focus() })
</script>

<template>
  <div ref="root" class="source-editor" @paste="paste" @scroll.capture.passive="emit('position', tabKey, view?.scrollDOM.scrollTop ?? 0)" />
</template>
