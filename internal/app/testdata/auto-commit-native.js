;(() => {
  const { NativeAutoCommitAudit: audit } = window.go.app
  const { App: bridge } = window.go.app
  let settings
  let saved
  let history
  let session
  const chooseVault = bridge.ChooseVault
  bridge.ChooseVault = async request => {
    const response = await chooseVault(request)
    if (response.ok && response.value.session) session = response.value.session
    return response
  }
  const configure = bridge.SetGitAutoCommit
  bridge.SetGitAutoCommit = async request => {
    settings = await configure(request)
    return settings
  }
  const saveFile = bridge.SaveFile
  bridge.SaveFile = async request => {
    saved = await saveFile(request)
    return saved
  }
  const gitHistory = bridge.GitHistory
  bridge.GitHistory = async request => {
    history = await gitHistory(request)
    return history
  }

  async function until(predicate, message) {
    const deadline = Date.now() + 8000
    while (Date.now() < deadline) {
      const value = predicate()
      if (value) return value
      await new Promise(resolve => setTimeout(resolve, 30))
    }
    throw new Error(message)
  }

  function button(label) {
    return until(() => [...document.querySelectorAll('button')].find(node =>
      !node.disabled && !node.closest('[inert]') && node.getClientRects().length > 0 && (node.getAttribute('aria-label') || node.textContent.trim()) === label),
    'Недоступна кнопка ' + label)
  }

  async function click(label) {
    (await button(label)).click()
  }

  async function save(text) {
    saved = undefined
    const editor = await until(() => document.querySelector('.cm-content[contenteditable="true"]'), 'Редактор не открыт')
    editor.focus()
    if (!document.execCommand('insertText', false, text)) throw new Error('Ввод текста в редактор отклонён')
    await button('Сохранить')
    editor.dispatchEvent(new KeyboardEvent('keydown', { bubbles: true, cancelable: true, ctrlKey: true, code: 'KeyS', key: 's' }))
    const result = await until(() => saved, 'Ctrl+S не вызвал SaveFile')
    if (!result.ok || !result.value.autoCommit) throw new Error('Сохранение не запустило автокоммит: ' + (result.error?.code || 'нет статуса Git'))
  }

  async function run() {
    await click('Выбрать папку')
    await click('Git')
    await click('Подключить репозиторий')
    await click('Доверять репозиторию')
    const template = await until(() => document.querySelector('#git-auto-template:enabled'), 'Настройки автокоммита недоступны')
    template.value = 'Авто {file}'
    template.dispatchEvent(new Event('input', { bubbles: true }))
    const toggle = [...document.querySelectorAll('label')].find(node => node.textContent.includes('Коммитить при сохранении'))
    toggle.querySelector('input').click()
    await click('Сохранить настройки автокоммита')
    const config = await until(() => settings, 'Настройки автокоммита не сохранены')
    if (!config.ok || !config.value.autoCommit) throw new Error('Автокоммит не включён')
    if (config.value.autoCommitTemplate !== 'Авто {file}') throw new Error('Настроенный шаблон не сохранён: ' + config.value.autoCommitTemplate)
    await click('Закрыть Git')
    await click('Правка')
    await save('Первая правка\n')
    await until(() => /Автокоммит 00 Проект\.md · [0-9a-f]{8}/.test(document.body.textContent), 'Ctrl+S не создал автокоммит')
    await click('Открыть Git')
    await click('История файла')
    const listing = await until(() => history, 'GitHistory не вызван')
    if (!listing.ok) throw new Error('GitHistory: ' + listing.error.code)
    if (listing.value.items?.[0]?.subject !== 'Авто 00 Проект.md') throw new Error('Последний коммит: ' + listing.value.items?.[0]?.subject)
    await until(() => document.querySelector('.git-dialog[open]')?.textContent.includes('Авто 00 Проект.md'), 'Автокоммит отсутствует в истории файла')
    await click('Закрыть Git')
    await audit.StageOther()
    await save('Вторая правка\n')
    await until(() => document.body.textContent.includes('Автокоммит пропущен'), 'Подготовленные изменения не заблокировали автокоммит')
    await click('Открыть Git')
    await until(() => document.querySelector('.git-dialog[open]')?.textContent.includes('A · Другая.md'), 'Подготовленный файл отсутствует в Git-панели')
    await click('Закрыть Git')
    const draft = await bridge.PutDraft({
      sessionId: session.sessionId, fileId: saved.value.fileId, baseRevision: saved.value.revision,
      editSeq: 100, text: '# Восстановленный черновик\n',
    })
    if (!draft.ok) throw new Error('Создание черновика: ' + draft.error.code)
    await click('Закрыть базу')
    await click('Выбрать папку')
    await click('Восстановить в редакторе')
    await until(() => document.querySelector('.cm-content')?.textContent.includes('Восстановленный черновик'),
      'Черновик предыдущей сессии не восстановлен через Wails')
    await click('Закрыть 00 Проект.md')
    await click('Отбросить выбранные')
    await until(() => !document.querySelector('.cm-content'), 'Восстановленная вкладка не закрыта')
  }

  run().then(() => audit.Finish(''), error => audit.Finish(String(error)))
})()
