import { Compartment, EditorSelection, EditorState, type Extension } from '@codemirror/state'
import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands'
import { defaultHighlightStyle, syntaxHighlighting } from '@codemirror/language'
import { classHighlighter } from '@lezer/highlight'
import { markdown } from '@codemirror/lang-markdown'
import { drawSelection, EditorView, highlightActiveLine, keymap, lineNumbers } from '@codemirror/view'
import { resolveCodeLanguage } from './codeLanguages'

export const livePreviewMode = new Compartment()
export const sourcePresentation = [markdown({ codeLanguages: resolveCodeLanguage }), keymap.of([indentWithTab])]

function wordAt(state: EditorState, position: number): { from: number; to: number } | undefined {
  const line = state.doc.lineAt(position)
  const text = state.sliceDoc(line.from, line.to)
  const isWord = (value: string) => /[\p{L}\p{N}_]/u.test(value)
  let offset = position - line.from
  if (offset > 0 && offset === text.length) offset--
  if (offset < 0 || offset >= text.length || !isWord(text[offset]!)) return undefined
  let start = offset
  let end = offset + 1
  while (start > 0 && isWord(text[start - 1]!)) start--
  while (end < text.length && isWord(text[end]!)) end++
  return { from: line.from + start, to: line.from + end }
}

// Select the next exact occurrence of the main selection (or the word under
// the cursor). Occurrences are matched in UTF-16 document coordinates so
// surrogate pairs and combining sequences stay intact.
export function selectNextOccurrence(view: EditorView): boolean {
  if (view.state.readOnly) return false
  const state = view.state
  const main = state.selection.main
  let query = state.sliceDoc(main.from, main.to)
  let ranges = [...state.selection.ranges]
  let searchFrom = main.to
  if (!query) {
    const word = wordAt(state, main.head)
    if (!word) return false
    query = state.sliceDoc(word.from, word.to)
    const replacement = EditorSelection.range(word.from, word.to)
    ranges = ranges.map(range => range === main ? replacement : range)
    searchFrom = word.to
  }
  const key = (from: number, to: number) => from + ':' + to
  const existing = new Set(ranges.map(range => key(range.from, range.to)))
  const doc = state.doc.toString()
  let index = doc.indexOf(query, searchFrom)
  let wrapped = false
  if (index < 0) {
    index = doc.indexOf(query)
    wrapped = true
  }
  while (index >= 0 && existing.has(key(index, index + query.length))) {
    const next = doc.indexOf(query, index + 1)
    if (next >= 0) {
      index = next
    } else if (!wrapped) {
      wrapped = true
      index = doc.indexOf(query)
    } else {
      index = -1
    }
  }
  if (index < 0) return false
  const added = EditorSelection.range(index, index + query.length)
  const combined = [...ranges, added].sort((left, right) => left.from - right.from || left.to - right.to)
  const mainIndex = combined.indexOf(added)
  view.dispatch({
    selection: EditorSelection.create(combined, mainIndex < 0 ? combined.length - 1 : mainIndex),
    scrollIntoView: true,
    userEvent: 'select.nextOccurrence',
  })
  return true
}

export function simplifySelections(view: EditorView): boolean {
  const selection = view.state.selection
  if (selection.ranges.length <= 1) return false
  view.dispatch({
    selection: EditorSelection.cursor(selection.main.head),
    scrollIntoView: true,
    userEvent: 'select.simplify',
  })
  return true
}

export function makeEditorState(
  text: string,
  readOnly: boolean,
  host: Extension = [],
  position = 0,
  anchor = position,
): EditorState {
  const clamp = (value: number) => Math.max(0, Math.min(Number.isFinite(value) ? Math.trunc(value) : 0, text.length))
  return EditorState.create({
    doc: text,
    selection: { anchor: clamp(anchor), head: clamp(position) },
    extensions: [
      lineNumbers(), history(), drawSelection(), highlightActiveLine(),
      EditorState.allowMultipleSelections.of(true),
      EditorView.clickAddsSelectionRange.of(event => event.ctrlKey || event.metaKey),
      livePreviewMode.of(sourcePresentation), syntaxHighlighting(defaultHighlightStyle), syntaxHighlighting(classHighlighter),
      EditorView.lineWrapping,
      EditorView.contentAttributes.of({ 'aria-label': 'Исходник заметки' }),
      EditorState.readOnly.of(readOnly), EditorView.editable.of(!readOnly),
      keymap.of([
        { key: 'Mod-d', run: selectNextOccurrence },
        { key: 'Escape', run: simplifySelections },
        ...defaultKeymap, ...historyKeymap,
      ]),
      host,
    ],
  })
}
