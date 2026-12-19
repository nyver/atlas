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
    PrepareQuestion: vi.fn(),
    Send: vi.fn(),
    ConfirmQuestion: vi.fn().mockResolvedValue({ value: { requestId: 'req-confirm' } }),
    AnswerSnapshot: vi.fn(),
    CancelQuestion: vi.fn().mockResolvedValue({ value: {} }),
    Stop: vi.fn().mockResolvedValue({ value: {} }),
    ListCommands: vi.fn().mockResolvedValue({ value: [] }),
  },
}))

const mocked = bindings as unknown as {
  PrepareQuestion: ReturnType<typeof vi.fn>
  Send: ReturnType<typeof vi.fn>
  AnswerSnapshot: ReturnType<typeof vi.fn>
  ListCommands: ReturnType<typeof vi.fn>
}

const plan = (planId = 'plan-1') => ({
  planId, digest: 'd'.repeat(64), model: 'atlas-local', total: 1, partial: false,
  expiresAt: Date.now() + 60000,
  sources: [{ id: 'S1', path: 'Заметки/А.md', text: 'отрывок', revision: 'r1', firstLine: 1, lastLine: 2 }],
})

const answer = (requestId: string, status: string, text: string, seq = 1) => ({
  requestId, seq, status, text, code: '', finishReason: status === 'complete' ? 'stop' : '',
  retryAfter: '', citedIds: [], unknownIds: [],
})

let requestNumber = 0

describe('Чаты ассистента', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    requestNumber = 0
    mocked.PrepareQuestion.mockImplementation(async () => ({ value: plan() }))
    mocked.Send.mockImplementation(async () => ({ value: { requestId: 'req-' + ++requestNumber } }))
    mocked.AnswerSnapshot.mockImplementation(async (ref: { requestId: string }) =>
      ({ value: answer(ref.requestId, 'complete', 'Ответ модели.') }))
  })

  it('bind создаёт один пустой чат', () => {
    const store = useAssistant()
    store.bind('s1')
    expect(store.chats).toHaveLength(1)
    expect(store.chats[0].title).toBe('Новый чат')
    expect(store.chats[0].exchanges).toEqual([])
    expect(store.activeChatId).toBe(store.chats[0].id)
  })

  it('вопрос попадает в активный чат и завершается в нём', async () => {
    const store = useAssistant()
    store.bind('s1')
    store.question = 'Объясни содержание документа.'
    await store.ask({ scope: 'vault', scopeId: '', overview: false }, () => true)
    const chat = store.activeChat
    expect(chat?.exchanges).toHaveLength(1)
    expect(chat?.exchanges[0].question).toBe('Объясни содержание документа.')
    expect(chat?.exchanges[0].answer.status).toBe('complete')
    expect(chat?.title).toBe('Объясни содержание документа.')
    expect(store.running).toBeUndefined()
  })

  it('генерация продолжается в исходном чате после переключения', async () => {
    mocked.AnswerSnapshot.mockResolvedValueOnce({ value: answer('req-1', 'running', '', 0) })
    const store = useAssistant()
    store.bind('s1')
    const originId = store.activeChatId
    store.question = 'Первый вопрос'
    await store.ask({ scope: 'vault', scopeId: '', overview: false }, () => true)
    expect(store.running).toEqual({ chatId: originId, requestId: 'req-1' })
    store.newChat()
    expect(store.activeChatId).not.toBe(originId)
    store.receive({ sessionId: 's1', requestId: 'req-1', seq: 1, topic: 'answer.delta', text: 'Часть ответа' })
    store.receive({ sessionId: 's2', requestId: 'req-1', seq: 2, topic: 'answer.delta', text: 'Чужая сессия' })
    const origin = store.chats.find(chat => chat.id === originId)
    expect(origin?.exchanges[0].answer.text).toBe('Часть ответа')
    await store.snapshot('req-1')
    expect(origin?.exchanges[0].answer.status).toBe('complete')
    expect(origin?.exchanges[0].answer.text).toBe('Ответ модели.')
    expect(store.activeChat?.exchanges).toEqual([])
    expect(store.running).toBeUndefined()
  })

  it('новый чат и переключение сохраняют историю каждого чата', async () => {
    const store = useAssistant()
    store.bind('s1')
    store.question = 'Вопрос первого чата'
    await store.ask({ scope: 'vault', scopeId: '', overview: false }, () => true)
    const firstId = store.activeChatId
    store.newChat()
    expect(store.chats).toHaveLength(2)
    expect(store.activeChat?.exchanges).toEqual([])
    store.question = 'Вопрос второго чата'
    await store.ask({ scope: 'vault', scopeId: '', overview: false }, () => true)
    store.selectChat(firstId)
    expect(store.activeChat?.exchanges[0].question).toBe('Вопрос первого чата')
    expect(store.chats[1].exchanges[0].question).toBe('Вопрос второго чата')
    store.selectChat('missing')
    expect(store.activeChatId).toBe(firstId)
  })

  it('история чата ограничена двенадцатью обменами', async () => {
    const store = useAssistant()
    store.bind('s1')
    for (let index = 1; index <= 13; index++) {
      store.question = 'Вопрос ' + index
      await store.ask({ scope: 'vault', scopeId: '', overview: false }, () => true)
    }
    const exchanges = store.activeChat?.exchanges ?? []
    expect(exchanges).toHaveLength(12)
    expect(exchanges[0].question).toBe('Вопрос 2')
    expect(exchanges.at(-1)?.question).toBe('Вопрос 13')
  })

  it('просмотр внешней отправки фиксирует ответ в чате вопроса', async () => {
    mocked.PrepareQuestion.mockResolvedValueOnce({
      value: { ...plan('plan-2'), preview: { provider: 'OpenRouter', system: 'Инструкция.', question: 'Вопрос.', json: '{}', bytes: 2, masked: false } },
    })
    const store = useAssistant()
    store.bind('s1')
    const originId = store.activeChatId
    store.question = 'Внешний вопрос'
    await store.ask({ scope: 'vault', scopeId: '', overview: false }, () => true)
    expect(store.review?.planId).toBe('plan-2')
    store.newChat()
    await store.confirmReview()
    const origin = store.chats.find(chat => chat.id === originId)
    expect(origin?.exchanges[0].question).toBe('Внешний вопрос')
    expect(origin?.exchanges[0].answer.requestId).toBe('req-confirm')
    expect(origin?.exchanges[0].answer.status).toBe('complete')
    expect(store.activeChat?.exchanges).toEqual([])
  })

  it('смена сессии очищает список чатов', async () => {
    const store = useAssistant()
    store.bind('s1')
    store.question = 'Вопрос прежней сессии'
    await store.ask({ scope: 'vault', scopeId: '', overview: false }, () => true)
    store.newChat()
    store.bind('s2')
    expect(store.chats).toHaveLength(1)
    expect(store.chats[0].exchanges).toEqual([])
    expect(store.running).toBeUndefined()
  })

  it('режим и параметры задачи попадают в запрос', async () => {
    const store = useAssistant()
    store.bind('s1')
    store.question = 'Замени строку'
    await store.ask({ scope: 'document', scopeId: 'note', overview: false, mode: 'edit' }, () => true)
    expect(mocked.PrepareQuestion.mock.calls.at(-1)?.[0]).toMatchObject({ mode: 'edit', question: 'Замени строку' })
    store.question = 'Нарисуй схему'
    await store.ask({ scope: 'vault', scopeId: '', overview: false, mode: 'diagram', engine: 'plantuml' }, () => true)
    expect(mocked.PrepareQuestion.mock.calls.at(-1)?.[0]).toMatchObject({ mode: 'diagram', engine: 'plantuml' })
    store.question = 'Создай ADR'
    await store.ask({ scope: 'vault', scopeId: '', overview: false, mode: 'generate', docType: 'adr' }, () => true)
    expect(mocked.PrepareQuestion.mock.calls.at(-1)?.[0]).toMatchObject({ mode: 'generate', docType: 'adr' })
    store.question = 'Объясни изменения'
    await store.ask({ scope: 'vault', scopeId: '', overview: false, mode: 'change-review',
      fromCommit: 'a'.repeat(40), toCommit: 'b'.repeat(40) }, () => true)
    expect(mocked.PrepareQuestion.mock.calls.at(-1)?.[0]).toMatchObject({
      mode: 'change-review', fromCommit: 'a'.repeat(40), toCommit: 'b'.repeat(40),
    })
  })

  it('библиотека команд загружается и сбрасывает недоступный выбор', async () => {
    mocked.ListCommands.mockResolvedValue({ value: [
      { path: 'Команды/Обзор.md', name: 'Architecture Review', scope: 'current-folder', provider: 'local', mode: 'review', available: true, reason: '' },
      { path: 'Команды/Внешняя.md', name: 'External', scope: 'vault', provider: 'router', mode: 'question', available: false, reason: 'Политика базы разрешает только локальную модель.' },
    ] })
    const store = useAssistant()
    store.bind('s1')
    await vi.waitFor(() => expect(store.commands).toHaveLength(2))
    store.commandId = 'Команды/Обзор.md'
    mocked.ListCommands.mockResolvedValue({ value: [
      { path: 'Команды/Внешняя.md', name: 'External', scope: 'vault', provider: 'router', mode: 'question', available: false, reason: 'Политика базы разрешает только локальную модель.' },
    ] })
    await store.loadCommands()
    expect(store.commandId).toBe('')
    expect(store.commands).toHaveLength(1)
  })

  it('восстанавливает черновик вопроса и режим и очищает его после отправки', async () => {
    const store = useAssistant()
    store.bind('s1', { question: 'Неотправленный вопрос', mode: 'review' })
    expect(store.question).toBe('Неотправленный вопрос')
    expect(store.mode).toBe('review')
    expect(store.persistedQuestion).toBe('Неотправленный вопрос')
    await store.ask({ scope: 'vault', scopeId: '', overview: false }, () => true)
    expect(store.question).toBe('Неотправленный вопрос')
    expect(store.persistedQuestion).toBe('')
    store.question = 'Новый вопрос'
    expect(store.persistedQuestion).toBe('Новый вопрос')
    store.question = ''
    expect(store.persistedQuestion).toBe('')
    store.bind('s2', { question: 'Чужой черновик', mode: 'edit' })
    expect(store.persistedQuestion).toBe('Чужой черновик')
    store.bind('s3')
    expect(store.question).toBe('')
    expect(store.persistedQuestion).toBe('')
    expect(store.mode).toBe('question')
  })
})
