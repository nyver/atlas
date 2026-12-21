import { describe, expect, it } from 'vitest'
import { EditorSelection, EditorState } from '@codemirror/state'
import type { EditorView } from '@codemirror/view'
import { selectNextOccurrence, simplifySelections } from '../src/features/editor/editorState'

function fakeView(text: string, from: number, to: number) {
  let state = EditorState.create({
    doc: text,
    selection: EditorSelection.range(from, to),
    extensions: [EditorState.allowMultipleSelections.of(true)],
  })
  const view = {
    get state() { return state },
    dispatch(spec: { selection?: EditorSelection }) {
      state = state.update({ selection: spec.selection }).state
    },
  } as unknown as EditorView & { readonly state: EditorState }
  return {
    view,
    state: () => state,
  }
}

describe('Несколько выделений CodeMirror', () => {
  it('выбирает следующие вхождения Unicode за один проход и сворачивает по Esc', () => {
    const text = '😀 слово и слово — слово'
    const first = text.indexOf('слово')
    const { view, state } = fakeView(text, first, first + 'слово'.length)
    expect(selectNextOccurrence(view)).toBe(true)
    expect(state().selection.ranges).toHaveLength(2)
    expect(selectNextOccurrence(view)).toBe(true)
    expect(state().selection.ranges).toHaveLength(3)
    expect(selectNextOccurrence(view)).toBe(false)
    // No fourth occurrence: the selection and text stay untouched.
    expect(state().selection.ranges).toHaveLength(3)
    const ranges = state().selection.ranges.map(range => ({ from: range.from, to: range.to }))
    expect(ranges).toHaveLength(3)
    expect(ranges.every(range => text.slice(range.from, range.to) === 'слово')).toBe(true)
    expect(simplifySelections(view)).toBe(true)
    expect(state().selection.ranges).toHaveLength(1)
    expect(state().selection.main.empty).toBe(true)
  })

  it('выбирает слово под кареткой и не добавляет пересекающие хвосты за пределы текста', () => {
    const text = 'альфа бета альфа'
    const { view, state } = fakeView(text, 1, 1)
    expect(selectNextOccurrence(view)).toBe(true)
    expect(state().selection.ranges).toHaveLength(2)
    expect(state().sliceDoc(state().selection.ranges[0]!.from, state().selection.ranges[0]!.to)).toBe('альфа')
    expect(state().sliceDoc(state().selection.ranges[1]!.from, state().selection.ranges[1]!.to)).toBe('альфа')
    expect(state().selection.ranges.every(range => range.from >= 0 && range.to <= text.length)).toBe(true)
  })
})
