;(async () => {
  const pause = millis => new Promise(resolve => setTimeout(resolve, millis))
  const until = async (probe, label, timeout = 10000, interval = 15) => {
    const deadline = performance.now() + timeout
    do {
      const value = await probe()
      if (value) return value
      await pause(interval)
    } while (performance.now() < deadline)
    throw new Error('Timeout: ' + label)
  }
  const buttons = label => Array.from(document.querySelectorAll('button')).find(button => button.textContent.trim() === label && !button.disabled)
  const bridge = await until(() => window.go?.app?.App, 'Wails bridge')
  const audit = await until(() => window.go?.app?.PerformanceAudit, 'performance reporter')
  const call = async (method, argument) => {
    const result = await bridge[method](argument)
    if (!result.ok) throw new Error(method + ': ' + result.error.code)
    return result.value
  }
  const record = async (operation, warmup, action) => {
    const start = performance.now()
    try {
      await action()
      await audit.Record({ operation, ms: performance.now() - start, warmup })
    } catch (reason) {
      await audit.Record({ operation, ms: performance.now() - start, error: String(reason), warmup })
    }
  }
  let external = 0
  const observed = new PerformanceObserver(entries => {
    for (const entry of entries.getEntries()) {
      if (/^https?:/.test(entry.name) && new URL(entry.name).origin !== location.origin) external++
    }
  })
  observed.observe({type: 'resource', buffered: true})
  try {
    let ref
    const choose = bridge.ChooseVault
    bridge.ChooseVault = async (...args) => {
      const result = await choose(...args)
      if (result.ok && result.value.session) ref = { sessionId: result.value.session.sessionId }
      return result
    }
    const open = await until(() => buttons('Выбрать папку'), 'folder picker button')
    const initial = performance.now()
    open.click()
    await until(() => ref && document.querySelectorAll('.tree-row').length >= 3, 'interactive directory')
    await audit.Record({ operation: 'tree', ms: await audit.StartupMillis(), warmup: false })
    await until(async () => {
      const status = await call('JobStatus', { ...ref, jobId: '' })
      if (status.running) return false
      if (!status.available || status.code || status.indexed !== 12000) {
        throw new Error('Unexpected index status: ' + JSON.stringify(status))
      }
      return true
    }, 'initial index', 540000, 150)
    await audit.Record({ operation: 'index', ms: performance.now() - initial, warmup: false })
    if (!(await audit.ColdOnly())) {
      const status = await call('ModelSettings', ref)
      await call('SaveProfile', { ...ref, settings: { ...status, mode: 'LOCAL_ONLY', model: 'benchmark' } })
      const search = (query, limit = 30) => call('Search', { ...ref, query, limit, requestId: crypto.randomUUID(), scopeId: '', cursor: '' })
      const note = (await search('path:Заметки/000 "synthetic evidence 00000"', 1)).items[0]
      if (!note) throw new Error('Missing fixture note')
      let documentText = (await call('ReadFile', { ...ref, fileId: note.fileId })).text
      let revision = note.revision
      const openTree = async path => {
        const row = () => Array.from(document.querySelectorAll('.tree-row')).find(button => button.title === path)
        const button = await until(row, path)
        if (button.getAttribute('aria-expanded') === 'false') button.click()
        return button
      }
      await openTree('Заметки')
      await openTree('Заметки/000')
      for (let i = 0; i < 110; i++) {
        const warmup = i < 10
        const seq = String(i % 100).padStart(5, '0')
        const path = 'Заметки/000/' + seq + '.md'
        const close = document.querySelector('.active-tab .close-tab')
        if (close) close.click()
        const row = await openTree(path)
        await record('open', warmup, async () => {
          row.click()
          await until(() => Array.from(document.querySelectorAll('.preview-scroll h1')).some(h => h.textContent === 'Запись ' + seq), 'first document text')
        })
        await record('search', warmup, async () => {
          const page = await search(i % 2 ? 'path:Заметки/000 synthetic' : 'path:Заметки/001 calendar')
          if (page.items.length !== 30) throw new Error('Expected 30 search results')
        })
        await record('context', warmup, async () => {
          const plan = await call('PrepareQuestion', { ...ref, question: 'synthetic evidence планирование проекта',
            scope: 'document', scopeId: note.fileId, overview: false })
          if (!plan.sources.length) throw new Error('No planned sources')
        })
        const keyword = 'a8savedvalue' + i
        try {
          const receipt = await call('SaveFile', { ...ref, fileId: note.fileId, expectedRevision: revision,
            text: documentText + '\n' + keyword + '\n', editSeq: i + 1, operationId: crypto.randomUUID(), normalizeEol: '' })
          revision = receipt.revision
          await record('save', warmup, () => until(async () => (await search(keyword, 1)).items.some(item => item.revision === revision), 'saved term', 15000, 25))
        } catch (reason) {
          await audit.Record({ operation: 'save', ms: 0, error: String(reason), warmup })
          const current = await call('ReadFile', { ...ref, fileId: note.fileId })
          revision = current.revision
          documentText = current.text
        }
      }
    }
    await call('CloseVault', ref)
    await audit.Finish(external, '')
  } catch (reason) {
    await audit.Finish(external, String(reason))
  } finally {
    observed.disconnect()
  }
})()
