import { Compartment, EditorState, type Extension } from '@codemirror/state'
import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands'
import { defaultHighlightStyle, syntaxHighlighting } from '@codemirror/language'
import { classHighlighter } from '@lezer/highlight'
import { markdown } from '@codemirror/lang-markdown'
import { drawSelection, EditorView, highlightActiveLine, keymap, lineNumbers } from '@codemirror/view'
import { resolveCodeLanguage } from './codeLanguages'

export const livePreviewMode = new Compartment()
export const sourcePresentation = [markdown({ codeLanguages: resolveCodeLanguage }), keymap.of([indentWithTab])]

export function makeEditorState(
  text: string,
  readOnly: boolean,
  host: Extension = [],
  position = 0,
): EditorState {
  return EditorState.create({
    doc: text,
    selection: { anchor: Math.min(position, text.length) },
    extensions: [
      lineNumbers(), history(), drawSelection(), highlightActiveLine(),
      livePreviewMode.of(sourcePresentation), syntaxHighlighting(defaultHighlightStyle), syntaxHighlighting(classHighlighter),
      EditorView.lineWrapping,
      EditorView.contentAttributes.of({ 'aria-label': 'Исходник заметки' }),
      EditorState.readOnly.of(readOnly), EditorView.editable.of(!readOnly),
      keymap.of([...defaultKeymap, ...historyKeymap]),
      host,
    ],
  })
}
