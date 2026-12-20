;(() => {
  const { App: bridge, NativeKnowledgeAudit: audit } = window.go.app
  let session
  let stage = 'startup'
  let phase = 'training'
  let external = 0
  const observer = new PerformanceObserver(entries => {
    for (const entry of entries.getEntries()) {
      if (/^https?:/.test(entry.name) && new URL(entry.name).origin !== location.origin) external++
    }
  })
  observer.observe({ type: 'resource', buffered: true })

  const choose = bridge.ChooseVault
  bridge.ChooseVault = async req => {
    const result = await choose(req)
    if (result.ok && result.value.session) session = result.value.session
    return result
  }
  for (const method of ['KnowledgeGraph', 'TagCloud']) {
    const original = bridge[method]
    bridge[method] = async req => {
      const start = performance.now()
      const result = await original(req)
      if (result.ok) {
        await audit.Record(phase + ' ' + method + (req.scopeId ? ' folder' : ' root'),
          performance.now() - start, new TextEncoder().encode(JSON.stringify(result.value)).length)
      }
      return result
    }
  }

  const pause = millis => new Promise(resolve => setTimeout(resolve, millis))
  const until = async (probe, label, timeout = 10000) => {
    const deadline = performance.now() + timeout
    do {
      const value = await probe()
      if (value) return value
      await pause(30)
    } while (performance.now() < deadline)
    throw new Error('Timeout: ' + label)
  }
  const visible = node => node && node.getClientRects().length > 0
  const text = node => node.textContent.trim().replace(/\s+/g, ' ')
  const button = (label, scope = document) => until(() => [...scope.querySelectorAll('button')]
    .find(node => visible(node) && !node.disabled && (node.getAttribute('aria-label') || text(node)) === label), 'button ' + label)
  const click = async (label, scope) => (await button(label, scope)).click()
  const path = () => document.querySelector('.document-path')?.textContent.trim()
  const panel = () => document.querySelector('.note-links')
  const call = async (method, argument) => {
    const result = await bridge[method](argument)
    if (!result.ok) throw new Error(method + ': ' + result.error.code)
    return result.value
  }
  const ready = async (previous = 0, timeout = 180000) => until(async () => {
    if (!session) return false
    const status = await call('JobStatus', { sessionId: session.sessionId, jobId: '' })
    if (status.running || status.generation <= previous) return false
    if (!status.available || status.code) throw new Error('Index ' + status.code)
    return status
  }, 'ready index', timeout)

  async function graphNode(relative) {
    const row = await until(() => [...document.querySelectorAll('.graph-documents li button')]
      .find(node => node.querySelector('span')?.textContent === relative), relative + ' in graph')
    return row
  }
  async function navigate(pathname) {
    ;(await graphNode(pathname)).click()
    await until(() => path() === pathname, pathname + ' opened')
  }
  const setInput = (input, value) => {
    input.value = value
    input.dispatchEvent(new Event('input', { bubbles: true }))
  }
  const setSelect = (select, value) => {
    select.value = value
    select.dispatchEvent(new Event('change', { bubbles: true }))
  }
  async function savedSearchDialog() {
    await click('Поиск')
    const dialog = await until(() => document.querySelector('.search-dialog[open]'), 'search dialog')
    await until(() => [...dialog.querySelectorAll('.saved-search-run')].length || dialog.textContent.includes('Сохранённых поисков нет'), 'navigation loaded')
    return dialog
  }
  async function searchResult(relative) {
    const item = await until(() => [...document.querySelectorAll('.search-result')]
      .find(node => node.querySelector('.result-path')?.textContent.startsWith(relative + ' ·')), relative + ' search result')
    item.click()
    await until(() => path() === relative && !document.querySelector('.search-dialog[open]'), relative + ' search navigation')
  }
  async function zoomSample(name) {
    const before = performance.now()
    await click('Увеличить')
    await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))
    await audit.Record(name, performance.now() - before, 0)
    await click('Вписать')
  }

  async function run() {
    await click('Выбрать папку')
    await ready()
    stage = 'training graph'
    await click('Граф связей')
    const first = await graphNode('A/Entry.md')
    const second = await graphNode('B/Entry.md')
    if (!text(first).includes('1 вход.') || !text(second).includes('1 исход.')) throw new Error('Incorrect directions')
    await navigate('A/Entry.md')
    stage = 'document navigation'
    await click('Сведения')
    await until(() => panel()?.textContent.includes('Внешний адрес'), 'inert external link')
    const mention = await until(() => [...panel().querySelectorAll('.mention-list button')]
      .find(node => text(node) === 'C/Mention.md · 3'), 'mention result')
    mention.click()
    await until(() => path() === 'C/Mention.md', 'mention jump')
    document.querySelector('.tabs button[title="A/Entry.md"]').click()
    await until(() => path() === 'A/Entry.md' && panel()?.querySelector('.outline-tree'), 'return to entry')
    const heading = await until(() => panel()?.querySelector('.outline-tree button[title="Строка 6"]'), 'nested outline')
    heading.click()
    await until(() => document.querySelector('.cm-activeLine')?.textContent.trim() === '## Section', 'source line')
    await click('B/Entry.md · 6', panel())
    await until(() => path() === 'B/Entry.md', 'backlink author')
    await click('A/Entry', panel())
    await until(() => path() === 'A/Entry.md', 'outgoing target')
    stage = 'tag search'
    await click('overview', panel())
    await searchResult('B/Entry.md')
    await click('Облако тегов')
    await click('#overview 2')
    await searchResult('A/Entry.md')
    await audit.VerifyFiles()

    stage = 'saved search and favorites'
    const saveDialog = await savedSearchDialog()
    const saveQuery = saveDialog.querySelector('input[aria-label="Запрос поиска"]')
    setInput(saveQuery, 'tag:overview')
    await click('Сохранить поиск', saveDialog)
    const saveName = await until(() => saveDialog.querySelector('input[aria-label="Имя сохранённого поиска"]'), 'saved search form')
    setInput(saveName, 'Обзор')
    await click('Сохранить', saveDialog)
    await until(() => !saveDialog.querySelector('.saved-search-form') &&
      [...saveDialog.querySelectorAll('.saved-search-run')].some(node => text(node) === 'Обзор'), 'saved search listed')
    await click('Закрыть поиск', saveDialog)
    await click('☆ В избранное')
    await until(() => document.querySelector('.favorite-toggle')?.textContent.includes('В избранном'), 'favorite toggle')
    await click('Подборки')
    const collections = await until(() => document.querySelector('.collections-view'), 'collections view')
    await until(() => [...collections.querySelectorAll('.collection-list li')]
      .some(node => node.textContent.includes('A/Entry.md')), 'favorite listed')
    await click('Закрыть подборки', collections)

    stage = 'save and refresh'
    await click('Правка')
    const source = await until(() => document.querySelector('.cm-content[contenteditable=true]'), 'source editor')
    source.focus()
    if (!document.execCommand('insertText', false, '\n[[A/Isolated]]\n')) throw new Error('editor input refused')
    await click('Сохранить')
    await until(() => panel()?.textContent.includes('A/Isolated'), 'new outgoing link')
    stage = 'local graph'
    await click('Граф заметки')
    const localGraph = await until(() => document.querySelector('.graph-view'), 'local graph')
    await until(() => text(localGraph).includes('Окрестность:') &&
      [...localGraph.querySelectorAll('.graph-documents li button')]
        .some(node => text(node).includes('A/Entry.md') && text(node).includes('центр')), 'local center')
    const depth = await until(() => localGraph.querySelector('select[aria-label="Глубина графа"]'), 'depth picker')
    setSelect(depth, '2')
    await until(() => [...localGraph.querySelectorAll('.graph-documents li span')]
      .some(node => text(node) === 'B/Entry.md'), 'local depth 2')
    await click('Сбросить фильтры', localGraph)
    await click('Вся база', localGraph)
    await graphNode('A/Isolated.md')
    await click('Закрыть граф')
    stage = 'external deletion and rebuild'
    const initial = await ready()
    await audit.RemoveTarget()
    await ready(initial.generation)
    await until(() => panel()?.textContent.includes('Цель отсутствует'), 'missing target state')
    await click('Граф связей')
    await until(() => visible(document.querySelector('.graph-documents')) &&
      ![...document.querySelectorAll('.graph-documents li span')].some(node => node.textContent === 'B/Entry.md'), 'deleted graph node')
    const generation = (await ready()).generation
    await click('Перестроить индекс')
    await ready(generation)
    await graphNode('A/Entry.md')
    stage = 'problems and saved search after rebuild'
    await click('Проблемы ссылок')
    const problems = await until(() => document.querySelector('.problems-view'), 'problems view')
    await until(() => [...problems.querySelectorAll('.problem-list li')]
      .some(node => node.textContent.includes('B/Entry')), 'missing target problem')
    await click('Закрыть проблемы', problems)
    const rebuiltDialog = await savedSearchDialog()
    await until(() => [...rebuiltDialog.querySelectorAll('.saved-search-run')]
      .some(node => text(node) === 'Обзор'), 'saved search persisted after rebuild')
    await click('Обзор', rebuiltDialog)
    await until(() => document.querySelectorAll('.search-result').length > 0, 'saved search results')
    await click('Закрыть поиск', rebuiltDialog)

    stage = 'switch to load corpus'
    phase = 'load'
    const old = session.sessionId
    await click('Открыть папку')
    await until(() => session?.sessionId !== old, 'new session')
    await ready()
    await click('Граф связей')
    await until(() => document.querySelector('.graph-view')?.textContent.includes('Показана часть графа.'), 'limited root graph')
    await zoomSample('load root zoom + paint')
    const folder = await until(() => [...document.querySelectorAll('.tree-row')].find(node => node.title === 'Заметки'), 'notes directory')
    if (folder.getAttribute('aria-expanded') === 'false') folder.click()
    const selector = await until(() => {
      const select = document.querySelector('.graph-view select')
      return select && [...select.options].some(option => option.textContent === 'Заметки/000') ? select : undefined
    }, 'scope picker')
    selector.value = [...selector.options].find(option => option.textContent === 'Заметки/000').value
    selector.dispatchEvent(new Event('change', { bubbles: true }))
    await until(() => document.querySelectorAll('.graph-documents li').length === 100, 'complete folder graph')
    await zoomSample('load folder zoom + paint')
    const begin = performance.now()
    await navigate('Заметки/000/00000.md')
    await audit.Record('load graph open', performance.now() - begin, 0)
    await click('Облако тегов')
    await click('#benchmark 500')
    await until(() => document.querySelectorAll('.search-result').length > 0, 'load exact tag search')
    await click('Закрыть поиск')
    await click('Показать ещё теги')
    await until(() => document.querySelectorAll('.tag-cloud li').length === 88, 'tag cloud next page')
    observer.disconnect()
    if (external !== 0) throw new Error('unexpected network resources: ' + external)
  }
  run().then(() => audit.Finish(''), error => audit.Finish(stage + ': ' + String(error)))
})()
