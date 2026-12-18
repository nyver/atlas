import { describe, expect, it } from 'vitest'
import { stripSourceRefs, tocInsert } from '../src/features/assistant/tocInsert'

const doc = { path: 'Заметки/А.md', fileId: 'file-1' }
const docs = { 'req-1': doc }
const tab = { path: 'Заметки/А.md', readOnly: false }

describe('Очистка оглавления для вставки', () => {
  it('удаляет служебные ссылки и хвостовые пробелы', () => {
    const answer = ['- Описание [S1]  ', '  - Детали [S2]', '', '', '', '- Итоги[S1]', '']
    expect(stripSourceRefs(answer.join('\n'))).toBe('- Описание\n  - Детали\n\n- Итоги')
  })

  it('сохраняет обычные скобки и отступы списка', () => {
    expect(stripSourceRefs('- [Черновик] Раздел\n  - Подраздел')).toBe('- [Черновик] Раздел\n  - Подраздел')
  })
})

describe('Условия вставки оглавления', () => {
  it('предлагает вставку завершённого ответа для активной вкладки документа', () => {
    const answer = { requestId: 'req-1', status: 'complete', text: '- Раздел [S1]' }
    expect(tocInsert(answer, docs, tab)).toEqual({ text: '- Раздел', path: doc.path })
  })

  it('не предлагает вставку для незавершённого или непомеченного ответа', () => {
    expect(tocInsert({ requestId: 'req-1', status: 'running', text: '- Раздел' }, docs, tab)).toBeUndefined()
    expect(tocInsert({ requestId: 'req-1', status: 'partial', text: '- Раздел' }, docs, tab)).toBeUndefined()
    expect(tocInsert({ requestId: 'req-2', status: 'complete', text: '- Раздел' }, docs, tab)).toBeUndefined()
    expect(tocInsert(undefined, docs, tab)).toBeUndefined()
  })

  it('не предлагает вставку для другой вкладки или документа только для чтения', () => {
    const answer = { requestId: 'req-1', status: 'complete', text: '- Раздел' }
    expect(tocInsert(answer, docs, { path: 'Заметки/Б.md', readOnly: false })).toBeUndefined()
    expect(tocInsert(answer, docs, { path: doc.path, readOnly: true })).toBeUndefined()
    expect(tocInsert(answer, docs, undefined)).toBeUndefined()
  })

  it('не предлагает вставку пустого после очистки текста', () => {
    expect(tocInsert({ requestId: 'req-1', status: 'complete', text: '[S1]\n ' }, docs, tab)).toBeUndefined()
  })
})
