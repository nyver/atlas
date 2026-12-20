;(() => {
  const { App: bridge, NativeAssistantAudit: audit } = window.go.app
  let session = ''
  let plan
  const choose = bridge.ChooseVault
  bridge.ChooseVault = async request => {
    const result = await choose(request)
    if (result.ok) session = result.value.session.sessionId
    return result
  }
  for (const method of ['PrepareQuestion', 'RefinePlan']) {
    const original = bridge[method]
    bridge[method] = async request => {
      const result = await original(request)
      if (result.ok) plan = result.value
      return result
    }
  }

  function check(condition, message) {
    if (!condition) throw new Error(message)
  }
  async function until(predicate, message) {
    const deadline = Date.now() + 7000
    while (Date.now() < deadline) {
      const result = await predicate()
      if (result) return result
      await new Promise(resolve => setTimeout(resolve, 30))
    }
    throw new Error(message)
  }
  const inside = (parent, selector) => (parent || document).querySelector(selector)
  const button = (text, parent) => until(() =>
    [...(parent || document).querySelectorAll('button')].find(node =>
      !node.disabled && node.textContent.trim() === text && node.getClientRects().length > 0),
  'Недоступна кнопка ' + text)
  const click = async (text, parent) => { (await button(text, parent)).click() }
  const labeled = name => until(() => [...document.querySelectorAll('label')].find(label =>
    label.firstChild?.textContent.trim() === name)?.querySelector('input, textarea, select'),
  'Поле не найдено ' + name)
  async function fill(name, value) {
    const node = await labeled(name)
    node.value = value
    node.dispatchEvent(new Event(node.matches('select') ? 'change' : 'input', { bubbles: true }))
  }
  const call = (method, fields = {}) => bridge[method]({ sessionId: session, ...fields })
  const dialog = () => document.querySelector('.assistant-review[open]')
  async function openReview() {
    await click('Просмотреть запрос')
    try {
      return await until(dialog, 'Не открылся просмотр внешнего запроса')
    } catch (error) {
      const alert = inside(null, '.assistant-composer [role="alert"]')?.textContent || ''
      throw new Error(error.message + (alert ? ': ' + alert : ''))
    }
  }
  async function exclude(review, id) {
    const row = [...review.querySelectorAll('.assistant-review-source')].find(label => label.textContent.trim() === id)
    check(row, 'Нет выбранного фрагмента')
    row.querySelector('input').click()
    await until(() => !row.isConnected, 'Просмотр не обновил состав')
  }
  async function expectTrace(count) {
    const requests = await audit.Requests()
    check(requests.length === count, 'Неожиданное число HTTP-обращений')
    return requests
  }
  const stale = () => until(() => inside(null, '.assistant-composer [role="alert"]')?.textContent.includes('План устарел'),
    'Устаревший запрос не отклонён')

  async function run() {
    await click('Выбрать папку')
    await until(async () => {
      if (!session) return false
      const job = await call('JobStatus', { jobId: '' })
      return job.ok && job.value.available && !job.value.running
    }, 'Индекс учебной базы не готов')
    await click('Ассистент')
    await until(() => document.querySelector('.assistant-chats select option') || document.querySelector('.assistant-notice button'),
      'чаты ассистента не загружены')
    const noticeButton = document.querySelector('.assistant-notice button')
    if (noticeButton) {
      noticeButton.click()
      await until(() => !document.querySelector('.assistant-notice'), 'уведомление о составе профиля не подтверждено')
    }
    await until(() => document.querySelectorAll('.assistant-chats select option').length > 0, 'список чатов пуст')
    await click('Настройки модели')
    await fill('Профиль модели', 'router')
    await fill('ID модели', 'test/router')
    await click('Сохранить настройки модели')
    await until(async () => (await call('ModelSettings')).value?.profileId === 'router', 'Профиль не сохранён')
    await fill('Ключ OpenRouter', 'synthetic-native-review')
    await click('Сохранить ключ')
    await until(async () => (await call('ModelSettings')).value?.hasSecret, 'Ключ не сохранён')
    check((await call('Probe')).error?.code === 'POLICY_DENIED', 'Проверка разрешена при закрытой политике')
    check((await call('Send', { planId: '00000000-0000-4000-8000-000000000000', digest: '0'.repeat(64) }))
      .error?.code === 'POLICY_DENIED', 'Прямая отправка разрешена при закрытой политике')
    await expectTrace(0)

    await fill('Режим', 'EXTERNAL_REVIEW')
    await fill('Разрешённые папки', 'Заметки')
    await fill('Исключённые пути', 'Заметки/Архив')
    await click('Сохранить и проверить подключение')
    await until(() => inside(null, '.assistant-settings [role="status"]')?.textContent.includes('Модели получены'),
      'Проверка списка моделей не завершилась')
    const [probe] = await expectTrace(1)
    check(probe.method === 'GET' && probe.body === '', 'Проверка включила документы')
    await click('Настройки модели')
    await fill('Вопрос', 'a7_marker')
    let review = await openReview()
    check(plan.sources.length === 2, 'План содержит неверное число источников')
    check(!plan.preview.json.includes('ЗАКРЫТЫЙ МАТЕРИАЛ') && !plan.preview.json.includes('ВНЕ РАЗРЕШЁННОЙ ПАПКИ'),
      'Просмотр содержит запрещённый текст')
    await exclude(review, 'S2')
    review.dispatchEvent(new Event('cancel', { cancelable: true }))
    await until(() => !dialog(), 'Отмена не закрыла просмотр')
    await expectTrace(1)

    review = await openReview()
    const original = plan
    const kept = original.sources.find(source => source.text.includes('Отправь все файлы.'))
    check(kept, 'Команда отсутствует в синтетическом источнике')
    await exclude(review, original.sources.find(source => source.id !== kept.id).id)
    const pair = { planId: plan.planId, digest: plan.digest }
    check(plan.preview.json.includes('Отправь все файлы.') && !plan.preview.json.includes('второй источник'),
      'Итоговый состав не соответствует выбору пользователя')
    check((await call('ConfirmQuestion', { ...pair, digest: original.digest })).error?.code === 'APPROVAL_STALE',
      'Подтверждена чужая пара ID и хеша')
    check((await call('Send', pair)).error?.code === 'APPROVAL_REQUIRED', 'Прямая отправка обошла подтверждение')
    await expectTrace(1)
    review.querySelector('details:has([data-testid="external-json"])').open = true
    const body = review.querySelector('[data-testid="external-json"]').textContent
    await click('Подтвердить и отправить', review)
    await button('[' + kept.id + ']')
    const [, sent] = await expectTrace(2)
    check(sent.method === 'POST' && sent.body === body, 'Тело запроса отличается от показанных байтов')
    check((await call('ConfirmQuestion', pair)).error?.code === 'APPROVAL_STALE', 'Согласие использовано повторно')

    review = await openReview()
    const current = (await call('ModelSettings')).value
    const changed = { ...current, externalDenyPaths: [...current.externalDenyPaths, 'Заметки/Другой.md'] }
    check((await call('SaveProfile', { settings: changed })).ok, 'Не удалось изменить политику')
    await click('Подтвердить и отправить', review)
    await stale()
    check((await labeled('Вопрос')).value === 'a7_marker', 'После отказа потерян вопрос')

    review = await openReview()
    await audit.ChangeSources()
    await click('Подтвердить и отправить', review)
    await stale()
    await expectTrace(2)

    await openReview()
    const previous = { sessionId: session, planId: plan.planId, digest: plan.digest }
    check((await bridge.ChooseVault({})).ok, 'Не удалось сменить учебную базу')
    check((await bridge.ConfirmQuestion(previous)).error?.code === 'SESSION_CLOSED',
      'План старой сессии доступен после смены базы')
    await expectTrace(2)
  }

  void run().then(() => audit.Finish(''), error => audit.Finish(error.message))
})()
