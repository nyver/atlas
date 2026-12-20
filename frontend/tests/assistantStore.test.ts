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
    HistoryStatus: vi.fn().mockResolvedValue({ value: { available: true, noticeRequired: false, chats: 0 } }),
    AcknowledgeHistoryNotice: vi.fn().mockResolvedValue({ value: {} }),
    ListChats: vi.fn().mockResolvedValue({ value: { chats: [], nextCursor: '' } }),
    NewChat: vi.fn(),
    ListChatExchanges: vi.fn().mockResolvedValue({ value: { exchanges: [], nextCursor: '' } }),
    RenameChat: vi.fn(),
    PinChat: vi.fn(),
    DeleteChat: vi.fn().mockResolvedValue({ value: {} }),
    SearchChats: vi.fn().mockResolvedValue({ value: { hits: [], nextCursor: '' } }),
    PrepareQuestion: vi.fn(),
    Send: vi.fn(),
    SendWithContinuity: vi.fn(),
    ConfirmQuestion: vi.fn(),
    ConfirmQuestionWithContinuity: vi.fn(),
    AnswerSnapshot: vi.fn(),
    CancelQuestion: vi.fn().mockResolvedValue({ value: {} }),
    Stop: vi.fn().mockResolvedValue({ value: {} }),
    ListCommands: vi.fn().mockResolvedValue({ value: [] }),
    EditOperations: vi.fn().mockResolvedValue({ value: [] }),
    RetrySaveAnswer: vi.fn().mockResolvedValue({ value: {} }),
    SetAnswerFeedback: vi.fn().mockResolvedValue({ value: {} }),
    SetSourceFeedback: vi.fn().mockResolvedValue({ value: {} }),
  },
}))

const mocked = bindings as unknown as Record<string, ReturnType<typeof vi.fn>>

const plan = (planId = 'plan-1', extra: Record<string, unknown> = {}) => ({
  planId, digest: 'd'.repeat(64), model: 'atlas-local', mode: 'question', total: 1, partial: false,
  expiresAt: Date.now() + 60000,
  sources: [{ id: 'S1', path: 'Заметки/А.md', text: 'отрывок', revision: 'r1', firstLine: 1, lastLine: 2 }],
  ...extra,
})

const answer = (requestId: string, status: string, text: string, seq = 1) => ({
  requestId, seq, status, text, code: '', finishReason: status === 'complete' ? 'stop' : '',
  retryAfter: '', citedIds: [], unknownIds: [],
})

const historyExchange = (chatId: string, ordinal: number) => ({
  question: `Вопрос ${ordinal}`,
  plan: { planId: '', digest: '', model: 'atlas-local', mode: 'question', sources: [], total: 0, partial: false, expiresAt: 0, chatId },
  answer: { ...answer(`${chatId}-old-${ordinal}`, 'complete', `Ответ ${ordinal}`), chatId, ordinal },
  chatId, ordinal, contextRequestIds: [], feedback: { answer: false, sources: [] }, operations: [],
})

let requestNumber = 0
let chatNumber = 0
let lastPlanChat = 'chat-1'

async function ready(store: ReturnType<typeof useAssistant>, count = 1) {
  await vi.waitFor(() => {
    expect(store.chats).toHaveLength(count)
    expect(store.activeChat?.loaded).toBe(true)
  })
}

describe('Чаты ассистента', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    requestNumber = 0
    chatNumber = 0
    lastPlanChat = 'chat-1'
    for (const key of Object.keys(mocked)) {
      if (key === 'CancelQuestion' || key === 'Stop' || key === 'DeleteChat' || key === 'AcknowledgeHistoryNotice' ||
        key === 'SetAnswerFeedback' || key === 'SetSourceFeedback' || key === 'RetrySaveAnswer') {
        mocked[key].mockClear()
        continue
      }
      if (key === 'ModelSettings') {
        mocked[key].mockReset().mockRejectedValue(new Error('no bridge'))
        continue
      }
      mocked[key].mockReset()
    }
    mocked.HistoryStatus.mockResolvedValue({ value: { available: true, noticeRequired: false, chats: 0 } })
    mocked.AcknowledgeHistoryNotice.mockResolvedValue({ value: {} })
    mocked.ListChats.mockResolvedValue({ value: { chats: [], nextCursor: '' } })
    mocked.NewChat.mockImplementation(async () => ({
      value: { id: 'chat-new-' + ++chatNumber, title: 'Новый чат', pinned: false, version: 1, createdAt: 1, updatedAt: 1, lastOrdinal: 0 },
    }))
    mocked.ListChatExchanges.mockResolvedValue({ value: { exchanges: [], nextCursor: '' } })
    mocked.DeleteChat.mockResolvedValue({ value: {} })
    mocked.SearchChats.mockResolvedValue({ value: { hits: [], nextCursor: '' } })
    mocked.CancelQuestion.mockResolvedValue({ value: {} })
    mocked.Stop.mockResolvedValue({ value: {} })
    mocked.SetAnswerFeedback.mockResolvedValue({ value: {} })
    mocked.SetSourceFeedback.mockResolvedValue({ value: {} })
    mocked.EditOperations.mockResolvedValue({ value: [] })
    mocked.RetrySaveAnswer.mockResolvedValue({ value: {} })
    mocked.ListCommands.mockResolvedValue({ value: [] })
    mocked.PrepareQuestion.mockImplementation(async (request?: { chatId?: string }) => {
      lastPlanChat = request?.chatId || 'chat-1'
      return { value: plan('plan-1', { chatId: lastPlanChat }) }
    })
    mocked.Send.mockImplementation(async () => {
      const requestId = 'req-' + ++requestNumber
      return { value: { requestId, chatId: lastPlanChat, title: 'Новый чат', ordinal: 1 } }
    })
    mocked.ConfirmQuestion.mockImplementation(async () => {
      const requestId = 'req-confirm' + ++requestNumber
      return { value: { requestId, chatId: lastPlanChat, title: 'Внешний вопрос', ordinal: 1 } }
    })
    mocked.AnswerSnapshot.mockImplementation(async (ref: { requestId: string }) =>
      ({ value: answer(ref.requestId, 'complete', 'Ответ модели.') }))
  })

  it('bind загружает пустой чат из профиля', async () => {
    const store = useAssistant()
    store.bind('s1')
    expect(store.chats).toHaveLength(0)
    await ready(store)
    expect(store.chats).toHaveLength(1)
    expect(store.chats[0].title).toBe('Новый чат')
    expect(store.chats[0].exchanges).toEqual([])
    expect(store.activeChatId).toBe(store.chats[0].id)
    expect(mocked.NewChat).toHaveBeenCalledWith({ sessionId: 's1' })
  })

  it('вопрос попадает в активный чат и завершается в нём', async () => {
    const store = useAssistant()
    store.bind('s1')
    await ready(store)
    store.question = 'Объясни содержание документа.'
    await store.ask({ scope: 'vault', scopeId: '', overview: false }, () => true)
    const chat = store.activeChat
    expect(chat?.exchanges).toHaveLength(1)
    expect(chat?.exchanges[0].question).toBe('Объясни содержание документа.')
    expect(chat?.exchanges[0].answer.status).toBe('complete')
    expect(chat?.title).toBe('Объясни содержание документа.')
    expect(store.running).toBeUndefined()
    expect(mocked.PrepareQuestion.mock.calls.at(-1)?.[0]).toMatchObject({ chatId: chat?.id, contextRequestIds: [] })
  })

  it('генерация продолжается в исходном чате после переключения', async () => {
    mocked.AnswerSnapshot.mockResolvedValueOnce({ value: answer('req-1', 'running', '', 0) })
    const store = useAssistant()
    store.bind('s1')
    await ready(store)
    const originId = store.activeChatId
    store.question = 'Первый вопрос'
    await store.ask({ scope: 'vault', scopeId: '', overview: false }, () => true)
    expect(store.running).toEqual({ chatId: originId, requestId: 'req-1' })
    await store.newChat()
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
    await ready(store)
    store.question = 'Вопрос первого чата'
    await store.ask({ scope: 'vault', scopeId: '', overview: false }, () => true)
    const firstId = store.activeChatId
    await store.newChat()
    expect(store.chats).toHaveLength(2)
    expect(store.activeChat?.exchanges).toEqual([])
    store.question = 'Вопрос второго чата'
    await store.ask({ scope: 'vault', scopeId: '', overview: false }, () => true)
    store.selectChat(firstId)
    expect(store.activeChat?.exchanges[0].question).toBe('Вопрос первого чата')
    expect(store.chats.find(chat => chat.id !== firstId)?.exchanges[0].question).toBe('Вопрос второго чата')
    store.selectChat('missing')
    expect(store.activeChatId).toBe(firstId)
  })

  it('загружает старые страницы истории без обрезки и сохраняет их при новом вопросе', async () => {
    const chatId = 'chat-old'
    const all = Array.from({ length: 13 }, (_, index) => historyExchange(chatId, index + 1))
    mocked.ListChats.mockResolvedValueOnce({ value: { chats: [{
      id: chatId, title: 'Длинный чат', pinned: false, version: 1, createdAt: 1, updatedAt: 1, lastOrdinal: 13,
    }], nextCursor: '' } })
    mocked.ListChatExchanges.mockImplementation(async (request: { cursor: string }) => {
      if (!request.cursor) return { value: { exchanges: all.slice(8, 13), nextCursor: 'older-1' } }
      return { value: { exchanges: all.slice(0, 8), nextCursor: '' } }
    })
    mocked.PrepareQuestion.mockImplementation(async (request?: { chatId?: string }) => {
      lastPlanChat = request?.chatId || chatId
      return { value: plan('plan-old', { chatId }) }
    })
    const store = useAssistant()
    store.bind('s1')
    await ready(store)
    expect(store.activeChat?.exchanges.map(item => item.ordinal)).toEqual([9, 10, 11, 12, 13])
    expect(store.activeChat?.nextCursor).toBe('older-1')
    await store.loadOlderExchanges()
    expect(store.activeChat?.exchanges).toHaveLength(13)
    expect(store.activeChat?.exchanges[0].ordinal).toBe(1)
    expect(store.activeChat?.exchanges[0].question).toBe('Вопрос 1')
    expect(store.activeChat?.exchanges[0].answer.draft).toBeUndefined()
    expect(store.activeChat?.nextCursor).toBe('')
    store.question = 'Новый вопрос после истории'
    await store.ask({ scope: 'vault', scopeId: '', overview: false }, () => true)
    expect(store.activeChat?.exchanges).toHaveLength(14)
    expect(store.activeChat?.exchanges[0].question).toBe('Вопрос 1')
    expect(store.activeChat?.exchanges.at(-1)?.question).toBe('Новый вопрос после истории')
  })

  it('устаревший ответ старой страницы отбрасывается после смены сессии', async () => {
    const chatId = 'chat-stale'
    mocked.ListChats.mockResolvedValueOnce({ value: { chats: [{
      id: chatId, title: 'Старый', pinned: false, version: 1, createdAt: 1, updatedAt: 1, lastOrdinal: 2,
    }], nextCursor: '' } })
    let resolveOlder: ((value: unknown) => void) | undefined
    mocked.ListChatExchanges.mockImplementation((request: { cursor: string }) => {
      if (!request.cursor) return Promise.resolve({ value: { exchanges: [historyExchange(chatId, 2)], nextCursor: 'older' } })
      return new Promise(resolve => { resolveOlder = resolve })
    })
    const store = useAssistant()
    store.bind('s1')
    await ready(store)
    const older = store.loadOlderExchanges()
    store.bind('s2')
    resolveOlder?.({ value: { exchanges: [historyExchange(chatId, 1)], nextCursor: '' } })
    await older
    await ready(store)
    expect(store.activeChat?.exchanges).toEqual([])
  })

  it('просмотр внешней отправки фиксирует ответ в чате вопроса', async () => {
    mocked.PrepareQuestion.mockImplementationOnce(async (request?: { chatId?: string }) => {
      lastPlanChat = request?.chatId || 'chat-1'
      return {
        value: { ...plan('plan-2', { chatId: lastPlanChat }), preview: { provider: 'OpenRouter', system: 'Инструкция.', question: 'Вопрос.', json: '{}', bytes: 2, masked: false } },
      }
    })
    const store = useAssistant()
    store.bind('s1')
    await ready(store)
    const originId = store.activeChatId
    store.question = 'Внешний вопрос'
    await store.ask({ scope: 'vault', scopeId: '', overview: false }, () => true)
    expect(store.review?.planId).toBe('plan-2')
    await store.newChat()
    await store.confirmReview()
    const origin = store.chats.find(chat => chat.id === originId)
    expect(origin?.exchanges[0].question).toBe('Внешний вопрос')
    expect(origin?.exchanges[0].answer.requestId).toBe('req-confirm1')
    expect(origin?.exchanges[0].answer.status).toBe('complete')
    expect(store.activeChat?.exchanges).toEqual([])
    expect(mocked.ConfirmQuestion).toHaveBeenCalledWith({ sessionId: 's1', planId: 'plan-2', digest: 'd'.repeat(64) })
  })

  it('смена сессии очищает список чатов', async () => {
    const store = useAssistant()
    store.bind('s1')
    await ready(store)
    store.question = 'Вопрос прежней сессии'
    await store.ask({ scope: 'vault', scopeId: '', overview: false }, () => true)
    await store.newChat()
    store.bind('s2')
    expect(store.chats).toEqual([])
    expect(store.running).toBeUndefined()
    await ready(store)
    expect(store.chats).toHaveLength(1)
    expect(store.chats[0].exchanges).toEqual([])
  })

  it('режим и параметры задачи попадают в запрос', async () => {
    const store = useAssistant()
    store.bind('s1')
    await ready(store)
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
    await ready(store)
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

  it('предупреждение об источниках требует явного ознакомления перед отправкой', async () => {
    mocked.PrepareQuestion.mockResolvedValueOnce({ value: plan('plan-cont', {
      chatId: 'chat-1', continuity: { digest: 'f'.repeat(64), issues: [{ requestId: 'old', ordinal: 1, state: 'changed', reason: 'Источник изменился после ответа.' }] },
    }) })
    mocked.SendWithContinuity.mockResolvedValue({ value: { requestId: 'req-cont', chatId: 'chat-1', ordinal: 2 } })
    const store = useAssistant()
    store.bind('s1')
    await ready(store)
    store.question = 'Продолжить вопрос'
    await store.ask({ scope: 'vault', scopeId: '', overview: false }, () => true)
    expect(store.continuity?.planId).toBe('plan-cont')
    expect(mocked.Send).not.toHaveBeenCalled()
    await store.confirmContinuity()
    expect(mocked.SendWithContinuity).toHaveBeenCalledWith({ sessionId: 's1', planId: 'plan-cont', digest: 'd'.repeat(64), continuityDigest: 'f'.repeat(64) })
    expect(store.continuity).toBeUndefined()
  })

  it('уведомление о составе профиля показывается до первой записи и подтверждается', async () => {
    mocked.HistoryStatus.mockResolvedValueOnce({ value: { available: true, noticeRequired: true, chats: 8 } })
    const store = useAssistant()
    store.bind('s1')
    await vi.waitFor(() => expect(store.historyNoticeRequired).toBe(true))
    await store.acknowledgeHistoryNotice()
    expect(mocked.AcknowledgeHistoryNotice).toHaveBeenCalledWith({ sessionId: 's1' })
    expect(store.historyNoticeRequired).toBe(false)
  })

  it('выбор реплик передаётся в запрос контекста и сбрасывается после отправки', async () => {
    mocked.ListChats.mockResolvedValueOnce({ value: { chats: [{
      id: 'chat-sel', title: 'С контекстом', pinned: false, version: 1, createdAt: 1, updatedAt: 1, lastOrdinal: 1,
    }], nextCursor: '' } })
    mocked.ListChatExchanges.mockResolvedValueOnce({ value: { exchanges: [historyExchange('chat-sel', 1)], nextCursor: '' } })
    mocked.PrepareQuestion.mockImplementationOnce(async (request?: { chatId?: string }) => {
      lastPlanChat = request?.chatId || 'chat-sel'
      return { value: plan('plan-sel', { chatId: 'chat-sel' }) }
    })
    const store = useAssistant()
    store.bind('s1')
    await ready(store)
    expect(store.isContextSelected('chat-sel-old-1')).toBe(false)
    store.toggleContext('chat-sel-old-1')
    expect(store.isContextSelected('chat-sel-old-1')).toBe(true)
    store.question = 'Продолжи с выбранной репликой'
    await store.ask({ scope: 'vault', scopeId: '', overview: false }, () => true)
    expect(mocked.PrepareQuestion.mock.calls.at(-1)?.[0]).toMatchObject({ contextRequestIds: ['chat-sel-old-1'] })
    expect(store.selectedContextIds).toEqual([])
  })

  it('удаление блокируется во время незавершённой записи и неопределённой правки', async () => {
    mocked.ListChats.mockResolvedValueOnce({ value: { chats: [{
      id: 'chat-del', title: 'С правкой', pinned: false, version: 1, createdAt: 1, updatedAt: 1, lastOrdinal: 1,
    }], nextCursor: '' } })
    mocked.ListChatExchanges.mockResolvedValueOnce({ value: { exchanges: [historyExchange('chat-del', 1)], nextCursor: '' } })
    const store = useAssistant()
    store.bind('s1')
    await ready(store)
    expect(store.chatDeleteBlocked).toBe(false)
    store.setAnswerWriting('chat-del-old-1', true)
    expect(store.chatDeleteBlocked).toBe(true)
    expect(await store.deleteChat('chat-del')).toBe(false)
    expect(mocked.DeleteChat).not.toHaveBeenCalled()
    store.setAnswerWriting('chat-del-old-1', false)
    expect(store.chatDeleteBlocked).toBe(false)
    store.activeChat!.exchanges[0].operations = [{
      id: 'op-1', requestId: 'chat-del-old-1', status: 'uncertain', createdAt: 1, updatedAt: 1, undoneAt: 0, files: [],
    }] as never
    expect(store.chatDeleteBlocked).toBe(true)
    store.activeChat!.exchanges[0].operations = []
    expect(store.chatDeleteBlocked).toBe(false)
  })

  it('переименование, закрепление, поиск, отметки и удаление обновляют локальное состояние', async () => {
    mocked.RenameChat.mockImplementation(async (request: { title: string }) => ({
      value: { id: 'chat-1', title: request.title, pinned: true, version: 3, createdAt: 1, updatedAt: 5, lastOrdinal: 0 },
    }))
    mocked.PinChat.mockResolvedValue({ value: { id: 'chat-1', title: 'Архив', pinned: true, version: 4, createdAt: 1, updatedAt: 6, lastOrdinal: 0 } })
    mocked.ListChats.mockResolvedValueOnce({ value: { chats: [{
      id: 'chat-1', title: 'Старый', pinned: false, version: 1, createdAt: 1, updatedAt: 1, lastOrdinal: 1,
    }], nextCursor: '' } })
    mocked.ListChatExchanges.mockResolvedValueOnce({ value: { exchanges: [historyExchange('chat-1', 1)], nextCursor: '' } })
    mocked.SearchChats.mockResolvedValueOnce({ value: { hits: [{
      chatId: 'chat-1', chatTitle: 'Архив', requestId: 'chat-1-old-1', ordinal: 1, kind: 'answer', snippet: 'Ответ «1»',
    }], nextCursor: '' } })
    const store = useAssistant()
    store.bind('s1')
    await ready(store)
    expect(await store.renameChat('chat-1', 'Архив')).toBe(true)
    expect(store.activeChat?.title).toBe('Архив')
    expect(await store.pinChat('chat-1', true)).toBe(true)
    expect(store.activeChat?.pinned).toBe(true)
    store.searchQuery = 'Ответ'
    await store.search()
    expect(store.searchHits).toHaveLength(1)
    await store.setAnswerFeedback('chat-1-old-1', true)
    expect(store.activeChat?.exchanges[0].feedback?.answer).toBe(true)
    await store.setSourceFeedback('chat-1-old-1', 'S1', true)
    expect(store.activeChat?.exchanges[0].feedback?.sources).toEqual(['S1'])
    expect(await store.deleteChat('chat-1')).toBe(true)
    expect(mocked.DeleteChat).toHaveBeenCalledWith({ sessionId: 's1', chatId: 'chat-1' })
    expect(store.chats).toHaveLength(1)
    expect(store.chats[0].id).not.toBe('chat-1')
  })
})
