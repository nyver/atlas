import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { bindings } from '../src/bridge'
import { useAssistant } from '../src/features/assistant/store'

vi.mock('../src/bridge', () => ({
  BridgeError: class BridgeError extends Error {},
  explanation: () => 'Операцию не удалось завершить.',
  call: async (request: () => Promise<{ value?: unknown }>) => (await request()).value,
  bindings: {
    ModelSettings: vi.fn().mockRejectedValue(new Error('no bridge')),
    PrepareQuestion: vi.fn().mockResolvedValue({
      value: {
        planId: 'plan-1', digest: 'd'.repeat(64), model: 'atlas-local', total: 1, partial: false,
        expiresAt: Date.now() + 60000,
        sources: [{ id: 'S1', path: 'Заметки/А.md', text: 'отрывок', revision: 'r1', firstLine: 1, lastLine: 2 }],
      },
    }),
    Send: vi.fn().mockResolvedValue({ value: { requestId: 'req-1' } }),
    ConfirmQuestion: vi.fn().mockResolvedValue({ value: { requestId: 'req-2' } }),
    AnswerSnapshot: vi.fn().mockResolvedValue({
      value: {
        requestId: 'req-1', seq: 1, status: 'complete', text: '- Раздел', code: '', finishReason: 'stop',
        retryAfter: '', citedIds: [], unknownIds: [],
      },
    }),
    CancelQuestion: vi.fn().mockResolvedValue({ value: {} }),
    Stop: vi.fn().mockResolvedValue({ value: {} }),
  },
}))

describe('Метки содержания страницы в store ассистента', () => {
  beforeEach(() => setActivePinia(createPinia()))

  it('маркирует ответ команды содержания и очищает метки при смене сессии', async () => {
    const store = useAssistant()
    store.bind('s1')
    store.question = 'Построй иерархическое оглавление документа.'
    await store.ask({ scope: 'document', scopeId: 'file-1', overview: true }, () => true,
      { path: 'Заметки/А.md', fileId: 'file-1' })
    expect(store.tocDocs['req-1']).toEqual({ path: 'Заметки/А.md', fileId: 'file-1' })
    store.bind('s2')
    expect(store.tocDocs).toEqual({})
  })

  it('не маркирует обычный вопрос', async () => {
    const store = useAssistant()
    store.bind('s1')
    store.question = 'Объясни содержание документа.'
    await store.ask({ scope: 'document', scopeId: 'file-1', overview: true }, () => true)
    expect(store.tocDocs).toEqual({})
  })

  it('сохраняет метку через внешний просмотр и подтверждение', async () => {
    const mocked = bindings as unknown as { PrepareQuestion: ReturnType<typeof vi.fn> }
    mocked.PrepareQuestion.mockResolvedValueOnce({
      value: {
        planId: 'plan-2', digest: 'e'.repeat(64), model: 'training/router', total: 1, partial: false,
        expiresAt: Date.now() + 60000,
        sources: [{ id: 'S1', path: 'Заметки/А.md', text: 'отрывок', revision: 'r1', firstLine: 1, lastLine: 2 }],
        preview: { provider: 'OpenRouter', system: 'Инструкция.', question: 'Вопрос.', json: '{}', bytes: 2, masked: false },
      },
    })
    const store = useAssistant()
    store.bind('s1')
    store.question = 'Построй иерархическое оглавление документа.'
    await store.ask({ scope: 'document', scopeId: 'file-1', overview: true }, () => true,
      { path: 'Заметки/А.md', fileId: 'file-1' })
    expect(store.review?.planId).toBe('plan-2')
    expect(store.tocDocs).toEqual({})
    await store.confirmReview()
    expect(store.tocDocs['req-2']).toEqual({ path: 'Заметки/А.md', fileId: 'file-1' })
  })
})
