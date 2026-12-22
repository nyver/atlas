// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { EditorState } from '@codemirror/state'
import EditorWindow from '../src/features/editor/EditorWindow.vue'
import { editorwindow } from '../wailsjs/go/models'

const bridge = vi.hoisted(() => ({
  apply: vi.fn(),
  snapshot: vi.fn(),
  listen: vi.fn(),
}))
vi.mock('../src/bridge/editorWindow', () => ({
  editorWindowInfo: async () => ({ windowId: 'w', documentId: 'd', revision: 'r', editSeq: 7, text: 'a', dirty: true }),
  onEditorWindowState: bridge.listen,
  onEditorWindowClosed: vi.fn(),
  onEditorWindowInputRequest: vi.fn(),
  editorWindowApply: bridge.apply,
  editorWindowSnapshot: bridge.snapshot,
  editorWindowReportGeometry: vi.fn(),
}))
vi.mock('../src/features/editor/SourceEditor.vue', () => ({
  default: { name: 'SourceEditor', props: ['state'], emits: ['update'], template: '<div>{{ state.doc.toString() }}</div>' },
}))

afterEach(() => vi.resetAllMocks())

function push(text: string, editSeq: number, dirty: boolean) {
  bridge.listen.mock.calls[0][0](new editorwindow.Snapshot({ windowId: 'w', documentId: 'd', revision: 'r', editSeq, text, dirty }))
}

describe('Дочернее окно', () => {
  it('показывает исходную правку, подтверждённое сохранение и пропускает старые снимки', async () => {
    const view = mount(EditorWindow)
    try {
      await flushPromises()
      expect(view.get('.editor-window-status').text()).toBe('Есть изменения')
      push('a', 7, false)
      push('old', 6, true)
      await flushPromises()
      expect(view.get('.editor-window-status').text()).toBe('Сохранено')
      expect(view.get('.editor-window-body').text()).toBe('a')
    } finally { view.unmount() }
  })

  it('отправляет накопленный ввод с версией из подтверждения', async () => {
    const view = mount(EditorWindow)
    try {
      await flushPromises()
      bridge.apply.mockResolvedValueOnce({ accepted: true, editSeq: 10 }).mockResolvedValueOnce({ accepted: true, editSeq: 11 })
      const editor = view.getComponent({ name: 'SourceEditor' })
      for (const text of ['ab', 'abc', 'abcd']) editor.vm.$emit('update', 'editor-window', EditorState.create({ doc: text }), true)
      expect(bridge.apply).toHaveBeenCalledTimes(1)
      await flushPromises()
      expect(bridge.apply).toHaveBeenCalledTimes(2)
      expect(bridge.apply).toHaveBeenLastCalledWith(expect.objectContaining({
        editSeq: 10, changes: [{ from: 2, to: 2, text: 'cd' }],
      }))
      expect(view.get('.editor-window-body').text()).toBe('abcd')
    } finally { view.unmount() }
  })

  it('сохраняет обе версии при вводе до получения ответа и не повторяет устаревшие смещения', async () => {
    const view = mount(EditorWindow)
    try {
      await flushPromises()
      let respond!: (ack: { accepted: boolean; editSeq: number }) => void
      bridge.apply.mockReturnValueOnce(new Promise(resolve => { respond = resolve }))
      const editor = view.getComponent({ name: 'SourceEditor' })
      for (const text of ['ab', 'abc']) editor.vm.$emit('update', 'editor-window', EditorState.create({ doc: text }), true)
      expect(bridge.apply).toHaveBeenCalledWith(expect.objectContaining({ editSeq: 7 }))
      push('server', 9, true)
      respond({ accepted: true, editSeq: 8 })
      await flushPromises()
      expect(bridge.apply).toHaveBeenCalledTimes(1)
      expect(view.findAll('pre').map(item => item.text())).toEqual(['server', 'abc'])
      await view.get('.editor-window-conflict .ghost').trigger('click')
      expect(view.get('.editor-window-body').text()).toBe('server')
      expect(view.get('.editor-window-status').text()).toBe('Есть изменения')
    } finally { view.unmount() }
  })
})
