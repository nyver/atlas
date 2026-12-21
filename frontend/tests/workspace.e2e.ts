import { expect, test, type Page } from '@playwright/test'

type MockWindow = Window & {
  go: { app: { App: Record<string, (request?: Record<string, unknown>) => unknown> } }
  atlas: {
    saves: string[]
    drafts: string[]
    finished: boolean
    failSave: boolean
    cancelled: boolean
    external?: string
    queries: string[]
    opens: number[]
    links: string[]
    holdLink: boolean
    holdPreview: boolean
    previewRequests: number
    failSpell?: boolean
    spellChecks: number
    historyIncomplete?: boolean
    refactorRequests: Record<string, unknown>[]
    recoverDraft?: boolean
    holdLayout?: boolean
    layoutStarted?: boolean
  }
}

async function setup(
  page: Page,
  initialText = '# Учебная база\n\nЛокальная заметка.\n',
  autoSave = false,
  extras: { id: string; path: string; text: string; revision?: string }[] = [],
  fts5 = true,
) {
  await page.addInitScript(({ initial, autoSave, extras, fts5 }) => {
    const browser = window as unknown as MockWindow
    const ok = (value: unknown) => ({ ok: true, value })
    const session = {
      sessionId: 'session', rootId: 'root', name: 'Учебная база', vaultId: 'vault', initialFileId: 'note', fts5,
      layout: { tabs: [] as unknown[], missing: [], activeId: '', sidebarWidth: 280 },
    }
    let text = initial
    let revision = 'r1'
    let cleanup = 0
    browser.atlas = {
      saves: [], drafts: [], finished: false, failSave: false, cancelled: false, queries: [], opens: [],
      links: [], holdLink: false, holdPreview: false, previewRequests: 0, spellChecks: 0,
      refactorRequests: [],
    }
    let dictionaryWords: string[] = []
    let dictionaryRevision = ''
    const historyOrigin = '# Учебная база\n\nИсходная версия.\n'
    let historyEvents: {
      id: string; operationId: string; at: string; source: string; revision: string; blob: string; size: number
    }[] = [
      { id: 'hist-c', operationId: 'op-c', at: '2026-12-18T12:00:00Z', source: 'auto',
        revision: 'sha256:' + 'c'.repeat(64), blob: 'sha256:' + 'c'.repeat(64), size: 14 },
      { id: 'hist-b', operationId: 'op-b', at: '2026-12-17T12:00:00Z', source: 'manual',
        revision: 'sha256:' + 'b'.repeat(64), blob: 'sha256:' + 'b'.repeat(64), size: 11 },
      { id: 'hist-a', operationId: 'op-a-initial', at: '2026-12-16T12:00:00Z', source: 'initial',
        revision: 'sha256:' + 'a'.repeat(64), blob: 'sha256:' + 'a'.repeat(64), size: 12 },
    ]
    const historyView = () => ({
      documentId: 'doc', path: currentFile().path, events: historyEvents.map(event => ({ ...event })),
      incomplete: browser.atlas.historyIncomplete === true,
      warning: browser.atlas.historyIncomplete ? 'Документ сохранён, но версия не попала в локальную историю.' : '',
      limits: { maxEvents: 100, maxBytes: 256 * 1024 * 1024 },
      usageBytes: historyEvents.reduce((sum, event) => sum + event.size, 0),
    })
    let refactorSequence = 0
    const refactorPlans = new Map<string, {
      operation: string; path: string; content: string; files: { path: string }[]
    }>()
    const recordRefactor = (method: string, request?: Record<string, unknown>) => {
      browser.atlas.refactorRequests.push({ method, ...(request ?? {}) })
    }
    const readFile = (request?: Record<string, unknown>) => {
      const extra = extras.find(item => item.id === request?.fileId)
      if (extra) {
        return ok({
          fileId: extra.id, path: extra.path, text: extra.text, revision: extra.revision ?? 'r-' + extra.id,
          bom: false, eol: 'LF', readOnly: false, finalNewline: true,
        })
      }
      return request?.fileId === 'other'
        ? ok({ fileId: 'other', path: 'Другая.md', text: '# Другая\n', revision: 'r2', eol: 'LF', readOnly: true, finalNewline: true })
        : ok({
        fileId: 'note', path: '00 Главная.md', text: browser.atlas.external ?? text,
        revision: browser.atlas.external ? 'external' : revision, bom: false, eol: 'LF', readOnly: false, finalNewline: true,
      })
    }
    const currentFile = () => readFile().value as { fileId: string; path: string; revision: string; text: string }
    browser.go = { app: { App: {
      AutoSaveSettings: () => ok({ enabled: autoSave, delaySeconds: 2 }),
      ChooseVault: () => browser.atlas.cancelled ? ok({ cancelled: true }) : ok({ session, cancelled: false }),
      OpenRecent: () => ok({ cancelled: false, session }),
      RecentProfiles: () => ok(cleanup === 2 ? [] : [{
        vaultId: 'vault', name: 'Учебная база', lastOpened: '2026-12-16T00:00:00Z', forgetPending: cleanup === 1,
      }]),
      CloseVault: () => ok({}),
      SaveLayout: async request => {
        browser.atlas.layoutStarted = true
        while (browser.atlas.holdLayout) await new Promise(resolve => setTimeout(resolve, 20))
        Object.assign(session.layout, request?.layout)
        return ok({})
      },
      OperationsJournal: () => ok([]),
      DiscardBuffer: () => ok({}),
      PreviewForget: () => ok({
        vaultId: 'vault', name: 'Учебная база', confirmationId: 'confirm-' + cleanup, unreadable: 0,
        drafts: cleanup === 0 ? ['Оставшийся черновик.md'] : [], recovery: [],
        forgetPending: cleanup === 1, filesRemain: cleanup === 0, credentialsRemain: true,
      }),
      CancelForget: () => ok({}),
      ForgetVault: request => {
        if (request?.confirmationId !== 'confirm-' + cleanup) return { ok: false }
        cleanup++
        return ok({ complete: cleanup === 2, remaining: cleanup === 1 ? ['credentials'] : [] })
      },
      Diagnostics: () => ok({
        application: '0.2.0', engines: [{ name: 'Java', state: 'unavailable' }], cacheBytes: 0, renderPending: 0, warnings: [],
        index: { indexed: 1, stale: 0, skipped: 1, failed: 0, pending: 0, lastSuccess: '2026-12-17T12:00:00Z',
          bytes: 42000, issues: [{ path: 'Длинная заметка.md', reason: 'UNSUPPORTED' }], code: '' },
      }),
      PrepareDiagnosticReport: request => ok({
        id: 'report', text: JSON.stringify({ indexed: 1, ...(request?.includePaths ? { path: 'Длинная заметка.md' } : {}) }),
      }),
      SaveDiagnosticReport: () => ok({ cancelled: false }),
      ListDrafts: () => ok({
        drafts: browser.atlas.recoverDraft ? [{
          draft: { id: 'draft', path: '00 Главная.md', text: '# Учебная база\n\nТекст из черновика', editSeq: 2, baseRevision: revision },
          disk: readFile().value, status: 'ready',
        }] : [],
        uncertain: [], unreadable: 0,
      }),
      RestoreDraft: () => ok({
        draft: { id: 'draft', path: '00 Главная.md', text: '# Учебная база\n\nТекст из черновика', editSeq: 2, baseRevision: revision },
        disk: readFile().value, status: browser.atlas.external ? 'conflict' : 'restore',
      }),
      ListDir: () => ok({ items: [
        { id: 'note', path: '00 Главная.md', name: '00 Главная.md', kind: 'note', readOnly: false },
        { id: 'other', path: 'Другая.md', name: 'Другая.md', kind: 'note', readOnly: true },
        ...extras.map(item => ({ id: item.id, path: item.path, name: item.path.split('/').at(-1) ?? item.path, kind: 'note', readOnly: false })),
      ], nextCursor: '', skipped: 0 }),
      PutDraft: request => {
        browser.atlas.drafts.push(String(request?.text))
        return ok({})
      },
      ReadFile: readFile,
      RefreshFile: readFile,
      ImportImage: () => ok({ attachment: { link: '98%20Вложения/Контур.png' } }),
      JobStatus: () => ok({
        jobId: 'test-job', state: 'ready', available: true, partial: false, running: false,
        scanned: 1, indexed: 1, failed: 0, skipped: 0, generation: 1, seq: 1, code: '',
      }),
      Search: request => {
        browser.atlas.queries.push(String(request?.query))
        return ok({
          items: [{
            fileId: 'note', title: 'Учебная база', path: '00 Главная.md', line: 3, heading: '',
            revision, snippet: 'Локальная заметка.', totalMatchingSections: 1, highlights: [{ start: 10, end: 17 }],
          }],
          requestId: request?.requestId, nextCursor: '', generation: 1, partial: false,
        })
      },
      OpenIndexed: request => {
        browser.atlas.opens.push(Number(request?.line))
        const extra = extras.find(item => item.id === request?.fileId)
        if (extra) {
          return ok({ node: { id: extra.id, path: extra.path, kind: 'note' }, changed: false, line: request?.line })
        }
        return ok({ node: { id: 'note', path: '00 Главная.md', kind: 'note' }, changed: false, line: request?.line })
      },
      Dictionary: () => ok({ revision: dictionaryRevision, words: [...dictionaryWords] }),
      AddDictionaryWord: request => {
        const word = String(request?.word ?? '').trim().toLowerCase()
        if (!word || /\s/.test(word)) return { ok: false, error: { code: 'DICTIONARY_WORD', message: 'Укажите одно слово.', retryable: false } }
        if (request?.expectedRevision !== dictionaryRevision) {
          return { ok: false, error: { code: 'DICTIONARY_STALE', message: 'Словарь изменился.', retryable: true } }
        }
        if (!dictionaryWords.includes(word)) dictionaryWords = [...dictionaryWords, word].sort()
        dictionaryRevision = 'dict-' + Date.now() + Math.random()
        return ok({ revision: dictionaryRevision, words: [...dictionaryWords] })
      },
      RemoveDictionaryWord: request => {
        if (request?.expectedRevision !== dictionaryRevision) {
          return { ok: false, error: { code: 'DICTIONARY_STALE', message: 'Словарь изменился.', retryable: true } }
        }
        dictionaryWords = dictionaryWords.filter(item => item !== String(request?.word ?? ''))
        dictionaryRevision = 'dict-' + Date.now() + Math.random()
        return ok({ revision: dictionaryRevision, words: [...dictionaryWords] })
      },
      LintMarkdown: request => {
        const text = String(request?.text ?? '')
        const findings: { rule: string; message: string; line: number; column: number; severity: string }[] = []
        const lines = text.split('\n')
        let previous = 0
        for (let index = 0; index < lines.length; index++) {
          const heading = /^(#{1,6})\s+/.exec(lines[index]!)
          if (heading) {
            const level = heading[1]!.length
            if (previous && level > previous + 1) {
              findings.push({
                rule: 'heading-level', message: `Пропущен уровень заголовка после H${previous}.`,
                line: index + 1, column: 1, severity: 'warning',
              })
            }
            previous = level
          }
        }
        for (let index = 0; index + 2 < lines.length; index++) {
          if (lines[index] !== '' || lines[index + 1] !== '' || lines[index + 2] !== '') continue
          if (index === 0 || index + 3 >= lines.length || lines[index - 1] === '' || lines[index + 3] === '') continue
          findings.push({
            rule: 'blank-lines', message: 'Лишние пустые строки между абзацами.',
            line: index + 1, column: 1, severity: 'warning',
          })
          index += 2
        }
        return ok({ findings })
      },
      CheckSpelling: request => {
        browser.atlas.spellChecks++
        if (browser.atlas.failSpell) {
          return { ok: false, error: { code: 'SPELL_UNAVAILABLE', message: 'Локальный словарь недоступен.', retryable: false } }
        }
        const text = String(request?.text ?? '')
        const findings: { word: string; start: number; end: number; line: number; column: number; suggestions: string[] }[] = []
        const lower = text.toLowerCase()
        const index = lower.indexOf('превет')
        if (index >= 0) {
          const before = text.slice(0, index)
          const line = before.split('\n').length
          const column = before.length - before.lastIndexOf('\n')
          findings.push({ word: 'превет', start: index, end: index + 6, line, column, suggestions: ['привет'] })
        }
        return ok({ key: String(request?.key ?? ''), version: Number(request?.version ?? 0), findings })
      },
      FormatMarkdownView: request => {
        const text = String(request?.text ?? '')
        const edits: { start: number; end: number; newText: string }[] = []
        const matcher = /\n{3,}/g
        let match: RegExpExecArray | null
        while ((match = matcher.exec(text))) {
          edits.push({ start: match.index + 2, end: match.index + match[0].length, newText: '' })
        }
        if (!edits.length) return ok({ text, changed: false, edits: [], summary: '' })
        let formatted = text
        for (const edit of [...edits].reverse()) formatted = formatted.slice(0, edit.start) + edit.newText + formatted.slice(edit.end)
        return ok({ text: formatted, changed: true, edits, summary: 'Удалены лишние пустые строки между абзацами.' })
      },
      DocumentTOC: request => {
        const text = String(request?.text ?? '')
        const lines = text.split('\n')
        const headings: { level: number; title: string }[] = []
        let inYaml = lines[0]?.trim() === '---'
        let fence: string | undefined
        for (let index = 0; index < lines.length; index++) {
          const line = lines[index]!
          if (inYaml) {
            if (index > 0 && line.trim() === '---') inYaml = false
            continue
          }
          const marker = /^(`{3,}|~{3,})/.exec(line.trimStart())
          if (marker) {
            if (!fence) fence = marker[1]![0]
            else if (marker[1]![0] === fence) fence = undefined
            continue
          }
          if (fence) continue
          const heading = /^(#{1,6})\s+(.+?)\s*#*\s*$/.exec(line)
          if (heading) headings.push({ level: heading[1]!.length, title: heading[2]!.trim() })
        }
        const hash = (value: string) => {
          let h1 = 0xdeadbeef ^ value.length
          let h2 = 0x41c6ce57 ^ value.length
          for (let index = 0; index < value.length; index++) {
            const code = value.charCodeAt(index)
            h1 = Math.imul(h1 ^ code, 2654435761)
            h2 = Math.imul(h2 ^ code, 1597334677)
          }
          return ((h1 >>> 0).toString(16).padStart(8, '0') + (h2 >>> 0).toString(16).padStart(8, '0')).repeat(4)
        }
        const slug = (value: string) => value.toLocaleLowerCase('ru').replace(/[^\p{L}\p{N}\s_-]/gu, '').trim().replace(/\s+/g, '-')
        if (!headings.length) return ok({ state: 'no_headings', block: '', count: 0, start: 0, end: 0 })
        const min = Math.min(...headings.map(item => item.level))
        const inner = headings.map(item =>
          '  '.repeat(item.level - min) + `- [${item.title.replace(/[\\[\]]/g, char => '\\' + char)}](#${slug(item.title)})`,
        ).join('\n')
        const checksum = `sha256:${hash(inner)}`
        const block = `<!-- atlas:toc:start checksum=${checksum} -->\n${inner}\n<!-- atlas:toc:end -->`
        const startMatch = /<!-- atlas:toc:start checksum=(sha256:[0-9a-f]{64}) -->/.exec(text)
        if (!startMatch || startMatch.index === undefined) {
          return ok({ state: 'missing', block, checksum, start: 0, end: 0, count: headings.length })
        }
        const endIndex = text.indexOf('<!-- atlas:toc:end -->', startMatch.index)
        if (endIndex < 0) return ok({ state: 'damaged', block: '', count: headings.length, start: 0, end: 0 })
        const innerStart = startMatch.index + startMatch[0].length + 1
        const existing = text.slice(innerStart, endIndex - 1)
        const state = `sha256:${hash(existing)}` === startMatch[1] ? 'valid' : 'manual'
        return ok({
          state, block, checksum, start: startMatch.index, end: endIndex + '<!-- atlas:toc:end -->'.length,
          count: headings.length, message: state === 'manual' ? 'Содержимое оглавления изменено вручную.' : '',
        })
      },
      PreviewLink: async request => {
        browser.atlas.previewRequests++
        while (browser.atlas.holdPreview) await new Promise(resolve => setTimeout(resolve, 20))
        const target = String(request?.target ?? '')
        if (target === 'Выбор') {
          return ok({ state: 'ambiguous', candidates: [{ path: 'Цель.md', line: 1 }, { path: 'Другая.md', line: 3 }] })
        }
        if (/^[a-z][a-z0-9+.-]*:/i.test(target) || target.includes('..')) return ok({ state: 'blocked' })
        if (target.startsWith('Нет')) return ok({ state: 'missing' })
        return ok({
          state: 'resolved', path: 'Цель.md', heading: 'Раздел', headingLine: 2,
          text: 'Фрагмент цели из раздела.', revision: 'r-c', modified: false,
        })
      },
      ResolveDocumentLink: async request => {
        let target = String(request?.target)
        try { target = decodeURIComponent(target) } catch { /* keep raw */ }
        browser.atlas.links.push(target)
        while (browser.atlas.holdLink) await new Promise(resolve => setTimeout(resolve, 20))
        const byPath = extras.find(item => item.path === target)
        if (byPath) {
          return ok({
            state: 'resolved',
            candidates: [{ node: { id: byPath.id, kind: 'note', path: byPath.path }, line: 0, revision: byPath.revision ?? 'r-' + byPath.id }],
          })
        }
        const candidate = { node: { id: 'note', kind: 'note', path: '00 Главная.md' }, line: 3, revision }
        if (target === 'Цель#Раздел') return ok({ state: 'resolved', candidates: [candidate] })
        const extra = extras.find(item => item.path === 'Цель.md')
        if (target === 'Цель' && extra) {
          return ok({
            state: 'resolved',
            candidates: [{ node: { id: extra.id, kind: 'note', path: extra.path }, line: 2, revision: extra.revision ?? 'r-' + extra.id }],
          })
        }
        if (target === 'Выбор') return ok({ state: 'ambiguous', candidates: [
          candidate, { node: { id: 'other', kind: 'note', path: 'Другая.md' }, line: 0, revision: 'r2' },
        ] })
        return ok({ state: 'missing', candidates: [] })
      },
      Backlinks: () => ok({
        properties: { tags: ['calendar'], status: 'Принято' }, revision,
        headings: [{ title: 'Учебная база', line: 1, level: 1 }],
        backlinks: [{ fileId: 'note', path: '00 Главная.md', revision, line: 3, label: 'Обратная ссылка',
          target: 'Главная', relation: 'wiki', state: 'resolved', snippet: '', wiki: true }],
        problems: [{ path: '00 Главная.md', target: 'Пропущенная цель', line: 3, state: 'missing' }],
        outgoing: [{ path: '00 Главная.md', target: 'Пропущенная цель', line: 3, state: 'missing',
          label: '', revision, relation: 'wiki', snippet: '', wiki: true }],
        tags: ['calendar'], incomingCursor: '', outgoingCursor: '', generation: 1, partial: false,
      }),
      ListHistory: () => ok(historyView()),
      CompareHistory: request => {
        const event = historyEvents.find(item => item.id === request?.eventId)
        if (!event) return { ok: false, error: { code: 'HISTORY_SNAPSHOT', message: 'Снимок недоступен.', retryable: true } }
        const current = currentFile()
        const snapshot = event.id === 'hist-a' ? historyOrigin : event.id === 'hist-b' ? '# Учебная база\n\nВерсия B.\n' : current.text
        return ok({
          event: { ...event }, text: snapshot, currentRevision: current.revision,
          diff: current.text === snapshot ? '' :
            `diff --git a/${current.path} b/${current.path}\n--- a/${current.path}\n+++ b/${current.path}\n@@ -1,3 +1,3 @@\n-${current.text.split('\n')[2] ?? ''}\n+${snapshot.split('\n')[2] ?? ''}`,
        })
      },
      RestoreHistory: request => {
        const current = currentFile()
        if (request?.expectedRevision !== current.revision) {
          return { ok: false, error: { code: 'HISTORY_STALE', message: 'Текст изменился после сравнения.', retryable: true } }
        }
        const event = historyEvents.find(item => item.id === request?.eventId)
        if (!event) return { ok: false, error: { code: 'HISTORY_SNAPSHOT', message: 'Снимок недоступен.', retryable: true } }
        text = event.id === 'hist-a' ? historyOrigin : event.id === 'hist-b' ? '# Учебная база\n\nВерсия B.\n' : historyOrigin
        revision += '-restored'
        historyEvents = [{
          id: 'restore-' + historyEvents.length, operationId: String(request?.operationId ?? 'restore'),
          at: new Date().toISOString(), source: 'restore', revision: 'sha256:' + 'd'.repeat(64),
          blob: 'sha256:' + 'd'.repeat(64), size: 12,
        }, ...historyEvents]
        return ok({ fileId: 'note', revision, editSeq: 0, indexState: 'pendingRescan' })
      },
      RetryHistory: () => {
        browser.atlas.historyIncomplete = false
        historyEvents = [{
          id: 'retry-' + historyEvents.length, operationId: 'retry-op', at: new Date().toISOString(),
          source: 'retry', revision: 'sha256:' + 'e'.repeat(64), blob: 'sha256:' + 'e'.repeat(64), size: 12,
        }, ...historyEvents]
        return ok(historyView())
      },
      ClearHistory: () => {
        historyEvents = []
        return ok({})
      },
      RefactorPreview: request => {
        recordRefactor('RefactorPreview', request)
        const operation = String(request?.operation ?? 'replace')
        const planId = 'plan-' + ++refactorSequence
        if (operation === 'extract') {
          const createdPath = 'Out/Выдержка.md'
          const content = '# Выдержка\n\nИзвлечённый текст.\n'
          refactorPlans.set(planId, { operation, path: createdPath, content, files: [{ path: '00 Главная.md' }] })
          return ok({
            planId, operation, fileCount: 2, readyCount: 2, unavailableCount: 0, editCount: 2,
            files: [{ path: '00 Главная.md', revision, state: 'ready', editCount: 1 }],
            create: { path: createdPath, content, revision: 'new-rev', state: 'ready' }, issues: [],
          })
        }
        if (operation === 'merge') {
          const sources = Array.isArray(request?.sources) ? request.sources as Record<string, unknown>[] : []
          const ordered = sources.map(item => String(item.path ?? ''))
          const content = ordered.map(path => `## [${path}](${path})\n\nТекст ${path}`).join('\n\n') + '\n'
          const createdPath = 'Out/Сборник.md'
          refactorPlans.set(planId, { operation, path: createdPath, content, files: [] })
          return ok({
            planId, operation, fileCount: 1, readyCount: 1, unavailableCount: 0, editCount: 1,
            files: [], create: { path: createdPath, content, revision: 'new-rev', state: 'ready' }, issues: [],
          })
        }
        const createdPath = 'Out/Новая.md'
        const content = ''
        refactorPlans.set(planId, { operation, path: createdPath, content, files: [{ path: '00 Главная.md' }] })
        return ok({
          planId, operation, fileCount: 1, readyCount: 1, unavailableCount: 0, editCount: 1,
          files: [{ path: '00 Главная.md', revision: 'r1', state: 'ready', editCount: 1 }], issues: [],
        })
      },
      RefactorDiff: request => {
        recordRefactor('RefactorDiff', request)
        const plan = Array.from(refactorPlans.values()).find(item => item.path === request?.path)
        const diff = plan
          ? `diff --git a/${plan.path} b/${plan.path}\n--- a/${plan.path}\n+++ b/${plan.path}\n@@ -0,0 +1,3 @@\n${plan.content.split('\n').map(line => '+' + line).join('\n')}`
          : 'diff --git a/00 Главная.md b/00 Главная.md\n--- a/00 Главная.md\n+++ b/00 Главная.md\n@@ -1,1 +1,1 @@\n-old\n+new'
        return ok({
          path: String(request?.path ?? ''), diff, offset: Number(request?.offset ?? 0),
          limit: Number(request?.limit ?? 2000), totalLines: diff.split('\n').length, nextOffset: 99, more: false,
        })
      },
      RefactorApply: request => {
        recordRefactor('RefactorApply', request)
        const plan = refactorPlans.get(String(request?.planId))
        if (!plan) return { ok: false, error: { code: 'REFACTOR_PLAN_UNAVAILABLE', message: 'План недоступен.', retryable: true } }
        if (plan.operation === 'extract') {
          text = '# Учебная база\n\n[Выдержка](Out/Выдержка.md)\n'
          revision += '-extracted'
          extras.push({ id: 'created-extract', path: plan.path, text: plan.content })
        }
        if (plan.operation === 'merge') {
          extras.push({ id: 'created-merge', path: plan.path, text: plan.content })
        }
        return ok({
          planId: String(request?.planId), operation: plan.operation, state: 'applied',
          applied: [...plan.files.map(item => item.path), plan.path], created: plan.path, skipped: [], rolledBack: [],
        })
      },
      RefactorCancel: request => {
        recordRefactor('RefactorCancel', request)
        return ok({})
      },
      RefactorResume: request => {
        recordRefactor('RefactorResume', request)
        return ok({ planId: String(request?.planId), operation: 'replace', state: 'applied', applied: [], skipped: [], rolledBack: [] })
      },
      RefactorRollback: request => {
        recordRefactor('RefactorRollback', request)
        return ok({ planId: String(request?.planId), operation: 'replace', state: 'rolled_back', applied: [], skipped: [], rolledBack: [] })
      },
      SaveFile: async request => {
        browser.atlas.saves.push(String(request?.text))
        while (!browser.atlas.finished) await new Promise(resolve => setTimeout(resolve, 20))
        if (browser.atlas.failSave) return { ok: false, error: { code: 'READ_ONLY', message: 'Запись запрещена.', retryable: false } }
        revision += '-saved'
        text = String(request?.text)
        return ok({ fileId: 'note', revision, editSeq: request?.editSeq, indexState: 'pendingRescan' })
      },
    } } }
  }, { initial: initialText, autoSave, extras, fts5 })
  await page.goto('/')
  await expect(page.getByRole('button', { name: 'Учебная база', exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.getByRole('heading', { name: 'Учебная база' })).toBeVisible()
}

test('command palette opens by physical key on Russian layout without vault', async ({ page }) => {
  await page.addInitScript(() => {
    ;(window as unknown as { go: unknown }).go = {
      app: { App: { RecentProfiles: () => ({ ok: true, value: [] }) } },
    }
  })
  await page.goto('/')
  await expect(page.getByRole('button', { name: 'Выбрать папку' })).toBeVisible()
  await page.evaluate(() => {
    window.dispatchEvent(new KeyboardEvent('keydown', {
      key: 'з', code: 'KeyP', ctrlKey: true, shiftKey: true, bubbles: true, cancelable: true,
    }))
  })
  const palette = page.getByRole('dialog')
  await expect(palette).toBeVisible()
  const search = palette.getByRole('textbox', { name: 'Поиск команд' })
  await expect(search).toBeFocused()
  await expect(palette.getByRole('option', { name: /Открыть папку/ })).toBeVisible()
  const names = palette.getByRole('option', { name: /Переход по имени/ })
  await expect(names).toBeDisabled()
  await expect(names).toContainText('Откройте базу.')
  await search.fill('нет такой команды')
  await expect(palette.getByText('Команды не найдены.')).toBeVisible()
  await search.press('Escape')
  await expect(palette).toBeHidden()
})

test('command palette works without FTS5 and keeps Ctrl+P and Ctrl+K separate', async ({ page }) => {
  await setup(page, undefined, false, [], false)
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  const source = page.getByRole('textbox', { name: 'Исходник заметки' })
  await expect(source).toBeFocused()
  await page.keyboard.press('Control+Shift+P')
  const palette = page.getByRole('dialog')
  const search = palette.getByRole('textbox', { name: 'Поиск команд' })
  await expect(search).toBeFocused()
  const names = palette.getByRole('option', { name: /Переход по имени/ })
  await expect(names).toBeDisabled()
  await expect(names).toContainText('SQLite FTS5')
  await search.fill('СОХРАНИТЬ')
  await expect(palette.getByRole('option', { name: /Сохранить заметку/ })).toBeVisible()
  await search.fill('ничего')
  await search.press('Escape')
  await expect(palette).toBeHidden()
  await expect(source).toBeFocused()
  await source.press('Control+p')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(page.getByText('Поиск недоступен: SQLite FTS5 не поддерживается.')).toBeVisible()
})

test('command palette runs a command in the changed target and Ctrl+P/Ctrl+K open their searches', async ({ page }) => {
  await setup(page, '# Учебная база\n\nПервая заметка.', false, [
    { id: 'second', path: 'Вторая.md', text: '# Вторая\n\nВторая заметка.' },
  ])
  await page.getByRole('button', { name: 'Вторая.md', exact: true }).click()
  await expect(page.locator('.document-path')).toHaveText('Вторая.md')
  await page.keyboard.press('Control+Shift+P')
  const palette = page.getByRole('dialog')
  const search = palette.getByRole('textbox', { name: 'Поиск команд' })
  await search.fill('режим правки')
  await expect(palette.getByRole('option', { name: /Режим правки/ })).toBeVisible()
  await search.press('Enter')
  await expect(palette).toBeHidden()
  const source = page.getByRole('textbox', { name: 'Исходник заметки' })
  await expect(source).toBeFocused()
  await expect(source).toContainText('Вторая заметка.')
  await source.press('Control+p')
  await expect(page.getByRole('heading', { name: 'Переход по имени' })).toBeVisible()
  await page.keyboard.press('Escape')
  await source.press('Control+k')
  await expect(page.getByRole('heading', { name: 'Поиск по базе' })).toBeVisible()
})

test('Zen closes palette first and restores panels, focus, sizes and text on second Esc', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  const source = page.getByRole('textbox', { name: 'Исходник заметки' })
  await source.press('Control+End')
  await page.keyboard.insertText('До Zen')
  await page.getByRole('button', { name: 'Сведения', exact: true }).click()
  const noteLinks = page.getByRole('complementary', { name: 'Сведения о документе' })
  await expect(noteLinks).toBeVisible()
  const resizer = page.getByRole('separator', { name: 'Ширина дерева' })
  await resizer.focus()
  await resizer.press('ArrowRight')
  const widthBefore = await resizer.getAttribute('aria-valuenow')
  await page.getByRole('button', { name: 'Область рядом', exact: true }).click()
  const areas = page.locator('.editor-area')
  await expect(areas).toHaveCount(2)
  const focusedEditor = areas.nth(1).getByRole('textbox', { name: 'Исходник заметки' })
  await expect(focusedEditor).toBeFocused()
  await focusedEditor.press('F11')
  await expect(page.locator('.shell')).toHaveClass(/zen-mode/)
  await expect(page.locator('.topbar')).toBeHidden()
  await expect(page.locator('.statusbar')).toBeHidden()
  await expect(page.locator('.explorer')).toBeHidden()
  await expect(noteLinks).toBeHidden()
  await expect(areas.nth(0)).toBeHidden()
  await expect(areas.nth(1)).toBeVisible()
  await page.keyboard.insertText(' В Zen')
  await expect(focusedEditor).toContainText('В Zen')
  await page.keyboard.press('Control+Shift+P')
  const palette = page.getByRole('dialog')
  await expect(palette).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(palette).toBeHidden()
  await expect(focusedEditor).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(page.locator('.shell')).not.toHaveClass(/zen-mode/)
  await expect(page.locator('.topbar')).toBeVisible()
  await expect(page.locator('.statusbar')).toBeVisible()
  await expect(page.locator('.explorer')).toBeVisible()
  await expect(noteLinks).toBeVisible()
  await expect(areas).toHaveCount(2)
  await expect(areas.nth(0)).toBeVisible()
  await expect(focusedEditor).toBeFocused()
  await expect(focusedEditor).toContainText('В Zen')
  expect(await page.getByRole('separator', { name: 'Ширина дерева' }).getAttribute('aria-valuenow')).toBe(widthBefore)
})

test('tab groups move a dirty tab without losing edits, history or file path', async ({ page }) => {
  await setup(page, '# Учебная база\n\nТекст', false, [
    { id: 'second', path: 'Вторая.md', text: '# Вторая\n\nДругая' },
  ])
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  const source = page.getByRole('textbox', { name: 'Исходник заметки' })
  await source.press('Control+End')
  await page.keyboard.insertText(' правка')
  await expect(source).toContainText('правка')
  await page.getByRole('button', { name: 'Вторая.md', exact: true }).click()
  const tabs = page.locator('.area-tabs')
  await tabs.getByRole('button', { name: 'Создать группу вкладок' }).click()
  await page.getByRole('textbox', { name: 'Имя группы вкладок' }).fill('Клиент')
  await page.getByRole('button', { name: 'Создать', exact: true }).click()
  await tabs.getByRole('combobox', { name: 'Группа вкладки 00 Главная.md' }).selectOption({ label: 'Клиент' })
  await tabs.getByRole('combobox', { name: 'Группа вкладки Вторая.md' }).selectOption({ label: 'Клиент' })
  await tabs.getByRole('button', { name: 'Создать группу вкладок' }).click()
  await page.getByRole('textbox', { name: 'Имя группы вкладок' }).fill('Сервер')
  await page.getByRole('button', { name: 'Создать', exact: true }).click()
  await tabs.getByRole('combobox', { name: 'Группа вкладки 00 Главная.md' }).selectOption({ label: 'Сервер' })
  await tabs.getByRole('button', { name: 'Свернуть группу Клиент' }).click()
  await expect(tabs.getByRole('button', { name: /^Вторая\.md/ })).toHaveCount(0)
  await tabs.getByRole('button', { name: /^00 Главная\.md/ }).click()
  await expect(source).toContainText('правка')
  await expect(page.locator('.document-path')).toHaveText('00 Главная.md')
  await tabs.getByRole('button', { name: 'Развернуть группу Клиент' }).click()
  await expect(tabs.getByRole('button', { name: /^Вторая\.md/ })).toBeVisible()
  await tabs.getByRole('button', { name: 'Распустить группу Сервер' }).click()
  await expect(tabs.getByRole('combobox', { name: 'Группа вкладки 00 Главная.md' })).toHaveValue('')
  await source.press('Control+z')
  await expect(source).not.toContainText(' правка')
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.saves)).toEqual([])
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.drafts)).toEqual([])
})

test('link preview shows a fragment on hover and focus, closes on Esc and ignores late replies', async ({ page }) => {
  await setup(page, '# Учебная база\n\n[[Цель#Раздел]] и [[Цель]]', false, [
    { id: 'c', path: 'Цель.md', text: '# Цель\n\n## Раздел\nФрагмент цели из раздела.\n' },
  ])
  const link = page.getByRole('button', { name: 'Цель#Раздел', exact: true })
  await link.hover()
  const tooltip = page.getByRole('tooltip', { name: 'Предпросмотр ссылки' })
  await expect(tooltip).toBeVisible()
  await expect(tooltip).toContainText('Цель.md')
  await expect(tooltip).toContainText('Фрагмент цели из раздела.')
  await expect(page.locator('.document-path')).toHaveText('00 Главная.md')
  await expect(page.locator('.area-history-back')).toBeDisabled()
  await page.keyboard.press('Escape')
  await expect(tooltip).toBeHidden()
  await link.focus()
  await expect(tooltip).toBeVisible()
  await expect(tooltip).toContainText('Раздел')
  await page.locator('.document-path').hover()
  await expect(tooltip).toBeHidden()

  await page.evaluate(() => { (window as unknown as MockWindow).atlas.holdPreview = true })
  const second = page.getByRole('button', { name: 'Цель', exact: true })
  await second.hover()
  await expect(tooltip).toContainText('Загрузка фрагмента')
  await page.locator('.document-path').hover()
  await expect(tooltip).toBeHidden()
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.holdPreview = false })
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.previewRequests)).toBeGreaterThanOrEqual(3)
  await page.waitForTimeout(80)
  await expect(tooltip).toBeHidden()
  await expect(page.locator('.document-path')).toHaveText('00 Главная.md')
  await expect(page.locator('.area-history-back')).toBeDisabled()
})

test('slash menu inserts a table as one undoable edit and stays out of ordinary paths', async ({ page }) => {
  await setup(page, '# Учебная база\n\nТекст')
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  const source = page.getByRole('textbox', { name: 'Исходник заметки' })
  await source.press('Control+End')
  await source.press('Enter')
  await page.keyboard.insertText('/таб')
  const menu = page.getByRole('listbox', { name: 'Вставка Markdown' })
  await expect(menu).toBeVisible()
  await expect(menu.getByRole('option')).toHaveCount(1)
  await expect(menu.getByRole('option', { name: 'Таблица' })).toBeVisible()
  await page.keyboard.press('Enter')
  await expect(menu).toBeHidden()
  await expect(source).toContainText('| Заголовок 1 | Заголовок 2 |')
  await page.keyboard.insertText('Термин')
  await expect(source).toContainText('| Термин | Заголовок 2 |')
  await source.press('Control+z')
  await expect(source).toContainText('| Заголовок 1 | Заголовок 2 |')
  await source.press('Control+z')
  await expect(source).toContainText('/таб')
  await expect(menu).toBeVisible()
  await source.press('Escape')
  await expect(menu).toBeHidden()
  await source.press('Control+End')
  await page.keyboard.press('Enter')
  await page.keyboard.insertText('путь /таб')
  await expect(page.getByRole('listbox', { name: 'Вставка Markdown' })).toHaveCount(0)
  await expect(source).toContainText('путь /таб')
})

test('multiple carets replace Unicode occurrences in one undo step', async ({ page }) => {
  await setup(page, '# Учебная база\n\nслово 😀 и слово 😀')
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  const source = page.getByRole('textbox', { name: 'Исходник заметки' })
  await source.press('Control+Home')
  await source.press('ArrowDown')
  await source.press('ArrowDown')
  await source.press('Home')
  await source.press('Control+d')
  await page.keyboard.insertText('термин')
  await expect(source).toContainText('термин 😀 и термин 😀')
  await source.press('Control+z')
  await expect(source).toContainText('слово 😀 и слово 😀')
  await source.press('Control+y')
  await expect(source).toContainText('термин 😀 и термин 😀')
})

test('slash menu inserts and updates the table of contents without saving first', async ({ page }) => {
  await setup(page, '# Учебная база\n\n## Раздел один\n\nТекст')
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  const source = page.getByRole('textbox', { name: 'Исходник заметки' })
  await source.press('Control+End')
  await source.press('Enter')
  await page.keyboard.insertText('/оглав')
  await expect(page.getByRole('listbox', { name: 'Вставка Markdown' }).getByRole('option', { name: 'Оглавление' })).toBeVisible()
  await page.keyboard.press('Enter')
  await expect(source).toContainText('<!-- atlas:toc:start checksum=sha256:')
  await expect(source).toContainText('- [Учебная база](#учебная-база)')
  await expect(source).toContainText('- [Раздел один](#раздел-один)')
  await source.press('Control+End')
  await page.keyboard.insertText('\n\n## Новый раздел\n')
  await page.keyboard.press('Control+Shift+P')
  const palette = page.getByRole('dialog')
  await palette.getByRole('textbox', { name: 'Поиск команд' }).fill('оглавление')
  await palette.getByRole('textbox', { name: 'Поиск команд' }).press('Enter')
  await expect(source).toContainText('<!-- atlas:toc:start checksum=sha256:')
  expect((await source.textContent())?.match(/atlas:toc:start/g)).toHaveLength(1)
  await expect(source).toContainText('Новый раздел')
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.saves)).toEqual([])
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.finished = true })
  await source.press('Control+s')
  await expect(page.getByRole('button', { name: 'Закрыть базу' })).toBeEnabled()
  await page.waitForTimeout(50)
  await page.getByRole('button', { name: 'Закрыть базу' }).click()
  await expect(page.getByRole('button', { name: /^Учебная база/ })).toBeVisible()
  await page.getByRole('button', { name: /^Учебная база/ }).click()
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  await expect(page.getByRole('textbox', { name: 'Исходник заметки' })).toContainText('atlas:toc:start')
})

test('writing checks show findings, dictionary errors, suggestions and formatting preview', async ({ page }) => {
  await setup(page, '# Учебная база\n\n\n\nТекст с превет')
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  const source = page.getByRole('textbox', { name: 'Исходник заметки' })
  await page.getByRole('button', { name: /^Проверка/ }).click()
  const dialog = page.getByRole('dialog', { name: 'Проверка текста' })
  await expect(dialog).toBeVisible()
  await expect(dialog.getByText('Лишние пустые строки между абзацами.')).toBeVisible()
  await expect(dialog.getByText('превет')).toBeVisible()
  await expect(dialog.getByRole('button', { name: 'привет' })).toBeVisible()
  await dialog.getByRole('button', { name: /^Перейти к строке/ }).first().click()
  await expect(dialog).toBeHidden()
  await expect(source).toBeFocused()

  await page.getByRole('button', { name: /^Проверка/ }).click()
  const dialog2 = page.getByRole('dialog', { name: 'Проверка текста' })
  await expect(dialog2.getByRole('button', { name: 'привет' })).toBeVisible()
  await dialog2.getByRole('button', { name: 'привет' }).click()
  await expect(source).toContainText('Текст с привет')
  await dialog2.getByRole('button', { name: 'Закрыть проверку текста' }).click()
  await expect(dialog2).toBeHidden()
  await source.focus()
  await source.press('Control+z')
  await expect(source).toContainText('Текст с превет')

  // Dictionary failure does not block input or saving and can be retried.
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.failSpell = true })
  await page.getByRole('button', { name: /^Проверка/ }).click()
  let dialog3 = page.getByRole('dialog', { name: 'Проверка текста' })
  await expect(dialog3.getByText('Локальный словарь недоступен.')).toBeVisible()
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.failSpell = false })
  await dialog3.getByRole('button', { name: 'Повторить проверку' }).click()
  await expect(dialog3.getByText('Локальный словарь недоступен.')).toHaveCount(0)
  await expect(dialog3.getByRole('button', { name: 'привет' })).toBeVisible()
  await dialog3.getByRole('checkbox', { name: 'Проверка орфографии' }).uncheck()
  await expect(dialog3.getByText('Проверка орфографии отключена.')).toBeVisible()
  await dialog3.getByRole('checkbox', { name: 'Проверка орфографии' }).check()
  await dialog3.getByRole('textbox', { name: 'Новое слово словаря' }).fill('Атласиум')
  await dialog3.getByRole('button', { name: 'Добавить слово' }).click()
  await expect(dialog3.getByText('атласиум', { exact: true })).toBeVisible()
  await dialog3.getByRole('button', { name: 'Удалить слово атласиум' }).click()
  await expect(dialog3.getByText('атласиум', { exact: true })).toHaveCount(0)

  // Formatting preview can be rejected without changes, then accepted and undone.
  await dialog3.getByRole('button', { name: 'Просмотреть форматирование' }).click()
  const preview = dialog3.getByRole('region', { name: 'Предпросмотр форматирования' })
  await expect(preview).toBeVisible()
  await preview.getByRole('button', { name: 'Отменить форматирование' }).click()
  await expect(preview).toHaveCount(0)
  await expect(source).toContainText('# Учебная база')
  await dialog3.getByRole('button', { name: 'Просмотреть форматирование' }).click()
  await preview.getByRole('button', { name: 'Применить форматирование' }).click()
  await dialog3.getByRole('button', { name: 'Закрыть проверку текста' }).click()
  await expect(dialog3).toBeHidden()
  await source.focus()
  await expect(source.locator('.cm-line')).toHaveCount(3)
  await page.getByRole('button', { name: /^Проверка/ }).click()
  dialog3 = page.getByRole('dialog', { name: 'Проверка текста' })
  await dialog3.getByRole('button', { name: 'Просмотреть форматирование' }).click()
  await expect(dialog3.getByText('Форматировать нечего: лишних пустых строк нет.')).toBeVisible()
  await dialog3.getByRole('button', { name: 'Закрыть проверку текста' }).click()
  await source.focus()
  await source.press('Control+z')
  await expect(source.locator('.cm-line')).toHaveCount(5)
})

test('closing a vault pauses autosave until cancel or discard', async ({ page }) => {
  await page.clock.install()
  await setup(page, undefined, true)
  await page.evaluate(() => {
    const browser = window as unknown as MockWindow
    browser.atlas.finished = true
  })
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  const source = page.getByRole('textbox', { name: 'Исходник заметки' })
  const modal = page.getByRole('dialog')
  const saves = () => page.evaluate(() => (window as unknown as MockWindow).atlas.saves.length)
  for (const discard of [false, true]) {
    await source.press('End')
    await page.keyboard.insertText('Правки перед закрытием')
    await page.getByRole('button', { name: 'Закрыть базу' }).click()
    await expect(modal.getByRole('heading', { name: 'Несохранённые вкладки' })).toBeVisible()
    await page.clock.fastForward(3000)
    expect(await saves()).toBe(discard ? 1 : 0)
    await modal.getByRole('button', { name: discard ? 'Отбросить выбранные' : 'Отмена' }).click()
    await expect(modal).toBeHidden()
    await page.clock.fastForward(3000)
    await expect.poll(saves).toBe(1)
  }
})

test('T16 asks to close dirty buffers and previews, cancels and retries profile cleanup', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  await page.getByRole('textbox', { name: 'Исходник заметки' }).press('End')
  await page.keyboard.insertText('Правки перед закрытием')
  await page.getByRole('button', { name: 'Закрыть базу' }).click()
  const modal = page.getByRole('dialog')
  await expect(modal.getByRole('heading', { name: 'Несохранённые вкладки' })).toBeVisible()
  await modal.getByRole('button', { name: 'Отбросить выбранные' }).click()
  const forget = page.getByRole('button', { name: 'Забыть базу Учебная база' })
  await forget.click()
  await expect(modal.getByText('Оставшийся черновик.md')).toBeVisible()
  await expect(modal.getByRole('button', { name: 'Отмена' })).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(forget).toBeFocused()
  await forget.click()
  await modal.getByRole('button', { name: 'Удалить данные профиля' }).click()
  await expect(page.getByRole('alert')).toContainText('ключи моделей')
  await page.getByRole('button', { name: 'Повторить очистку Учебная база' }).click()
  await expect(modal.getByText(/Служебные файлы удалены/)).toBeVisible()
  await modal.getByRole('button', { name: 'Удалить данные профиля' }).click()
  await expect(page.getByRole('button', { name: 'Выбрать папку' })).toBeFocused()
  await expect(page.getByRole('heading', { name: 'Недавние базы' })).toHaveCount(0)
})

test('live preview preserves selection and undo while switching modes and tabs', async ({ page }) => {
  await setup(page)
  const live = page.getByRole('button', { name: 'Живой предпросмотр', exact: true })
  const source = page.getByRole('textbox', { name: 'Исходник заметки' })
  const editor = page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })
  await live.press('Enter')
  await expect(editor).toBeFocused()
  await editor.press('Control+End')
  await page.keyboard.insertText('Правки')
  await editor.press('Shift+Home')
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  await expect(source).toBeFocused()
  await page.getByRole('button', { name: 'Рядом', exact: true }).click()
  await page.getByRole('button', { name: 'Чтение', exact: true }).click()
  await page.getByRole('button', { name: 'Другая.md', exact: true }).click()
  await expect(live).toHaveCount(0)
  await page.locator('.tabs').getByRole('button', { name: /^00 Главная\.md/ }).click()
  await live.click()
  await expect(editor).toBeFocused()
  await page.keyboard.insertText('Замена')
  await expect(editor).toContainText('Замена')
  await expect(editor).not.toContainText('Правки')
  await editor.press('Control+z')
  await expect(editor).toContainText('Правки')
  await editor.press('Control+y')
  await expect(editor).toContainText('Замена')
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.saves)).toEqual([])
})

test('baseline: Ctrl+S, autosave, draft, pending cell and undo survive mode switches', async ({ page }) => {
  await page.clock.install()
  await setup(page, '# Учебная база\n\n| A | B |\n| --- | --- |\n| 1 | 2 |\n\nКонец', true)
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.finished = true })
  const source = page.getByRole('textbox', { name: 'Исходник заметки' })
  const saves = () => page.evaluate(() => (window as unknown as MockWindow).atlas.saves.length)
  const drafts = () => page.evaluate(() => (window as unknown as MockWindow).atlas.drafts)

  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  await source.press('Control+End')
  await page.keyboard.insertText(' Ручная правка')
  await page.clock.fastForward(2100)
  await expect.poll(drafts).toContain('# Учебная база\n\n| A | B |\n| --- | --- |\n| 1 | 2 |\n\nКонец Ручная правка')
  await page.clock.fastForward(3000)
  await expect.poll(saves).toBe(1)
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.saves[0])).toContain('Ручная правка')

  await page.clock.fastForward(3000)
  await source.press('End')
  await page.keyboard.insertText(' Ещё')
  await page.keyboard.press('Control+s')
  await expect.poll(saves).toBe(2)
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.saves[1])).toContain('Ещё')

  // Undo history belongs to the document and remains available after switching modes.
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  const live = page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })
  await live.press('Control+End')
  await page.keyboard.insertText('!')
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  await source.press('Control+z')
  await expect(source).not.toContainText('!')

  // An unfinished cell blocks leaving live preview until corrected or cancelled.
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await live.press('Control+End')
  await page.getByRole('button', { name: '1', exact: true }).click()
  const cell = page.getByRole('textbox', { name: 'Правка ячейки 2, 1' })
  await cell.fill('Первая\nВторая')
  await cell.press('Enter')
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  await expect(live).toBeVisible()
  await expect(cell).toHaveValue('Первая\nВторая')
  await cell.press('Escape')
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  await expect(source).toBeVisible()
})

test('opens A, B and C in three areas with split B, preserves positions and moves a dirty tab when an area closes', async ({ page }) => {
  await setup(page, '# Учебная база\n\nA', false, [
    { id: 'b', path: 'Вторая.md', text: '# Вторая\n\nB' },
    { id: 'c', path: 'Третья.md', text: '# Третья\n\nC' },
  ])
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.finished = true })
  const areas = page.locator('.editor-area')
  const toolbar = page.locator('.document-toolbar')

  await toolbar.getByRole('button', { name: 'Правка', exact: true }).click()
  await expect(areas).toHaveCount(1)
  await areas.nth(0).getByRole('textbox', { name: 'Исходник заметки' }).press('End')
  await page.keyboard.insertText(' A1')

  await page.getByRole('button', { name: 'Область рядом', exact: true }).click()
  await expect(areas).toHaveCount(2)
  await page.getByRole('button', { name: 'Вторая.md', exact: true }).click()
  await toolbar.getByRole('button', { name: 'Правка', exact: true }).click()
  await expect(areas.nth(1).getByRole('textbox', { name: 'Исходник заметки' })).toContainText('Вторая')

  await page.getByRole('button', { name: 'Область рядом', exact: true }).click()
  await expect(areas).toHaveCount(3)
  await page.getByRole('button', { name: 'Третья.md', exact: true }).click()
  await toolbar.getByRole('button', { name: 'Правка', exact: true }).click()

  // B is shown side by side (source and preview) inside its own area.
  await areas.nth(1).getByRole('button', { name: /^Вторая\.md/ }).click()
  await toolbar.getByRole('button', { name: 'Рядом', exact: true }).click()
  await expect(areas.nth(1).getByRole('textbox', { name: 'Исходник заметки' })).toBeVisible()
  await expect(areas.nth(1).locator('.document')).toContainText('Вторая')
  await expect(areas.nth(0).getByRole('textbox', { name: 'Исходник заметки' })).toContainText('A1')

  // Editing and undo in C do not touch B or A.
  const editorC = areas.nth(2).getByRole('textbox', { name: 'Исходник заметки' })
  await editorC.press('Control+End')
  await page.keyboard.insertText('!')
  await expect(editorC).toContainText('C!')
  await editorC.press('Control+z')
  await expect(editorC).not.toContainText('C!')
  await expect(areas.nth(1).getByRole('textbox', { name: 'Исходник заметки' })).not.toContainText('!')
  await expect(areas.nth(1).locator('.document')).not.toContainText('C!')

  // A separator resizes areas with the keyboard.
  const separator = page.getByRole('separator', { name: 'Ширина областей' }).first()
  const before = await areas.nth(0).evaluate(element => (element as HTMLElement).style.flexGrow)
  await separator.focus()
  await separator.press('ArrowRight')
  await expect.poll(() => areas.nth(0).evaluate(element => (element as HTMLElement).style.flexGrow)).not.toBe(before)

  // Closing an area moves its dirty tab with edits and undo history to the neighbour.
  await editorC.press('Control+End')
  await page.keyboard.insertText('?')
  await expect(editorC).toContainText('C?')
  await areas.nth(2).getByRole('button', { name: 'Закрыть область', exact: true }).click()
  await expect(areas).toHaveCount(2)
  await areas.nth(1).getByRole('button', { name: /^Третья\.md/ }).click()
  const moved = areas.nth(1).getByRole('textbox', { name: 'Исходник заметки' })
  await expect(moved).toContainText('C?')
  await moved.press('Control+z')
  await expect(moved).not.toContainText('C?')
})

test('link request keeps its target area when focus moves to another area', async ({ page }) => {
  await setup(page, '# Учебная база\n\nA', false, [
    { id: 'b', path: 'Вторая.md', text: '# Вторая\n\n[К цели](Цель)' },
    { id: 'c', path: 'Цель.md', text: '# Цель\n\nC' },
  ])
  const areas = page.locator('.editor-area')
  await page.getByRole('button', { name: 'Область рядом', exact: true }).click()
  await page.getByRole('button', { name: 'Вторая.md', exact: true }).click()
  await expect(areas).toHaveCount(2)
  await expect(areas.nth(1)).toHaveClass(/focused-area/)
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.holdLink = true })
  await areas.nth(1).getByRole('button', { name: 'К цели' }).click()
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.links)).toContain('Цель')
  await page.keyboard.press('Control+Alt+ArrowLeft')
  await expect(areas.nth(0)).toHaveClass(/focused-area/)
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.holdLink = false })
  await expect(areas.nth(1).getByRole('button', { name: /^Цель\.md/ })).toBeVisible()
  await expect(areas.nth(1).locator('.document')).toContainText('Цель')
  await expect(areas.nth(0)).toHaveClass(/focused-area/)
  await expect(areas.nth(0).locator('.document')).toContainText('Учебная база')
  await expect(page.locator('.document-path')).toHaveText('00 Главная.md')
})

test('reopening a workspace restores live preview', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await page.getByRole('button', { name: 'Закрыть базу' }).click()
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })).toBeVisible()
})

test('live preview reveals formatting, the table source and current YAML properties', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await setup(page, '---\nkind: pattern\naliases: [DLQ, Очередь]\n---\n# Учебная база\n\n> [!note] Задача\n> **Текст**\n\n| Ключ | Значение |\n| --- | --- |\n| a | b |\n\nВвод 🌿')
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  const editor = page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })
  await editor.press('Control+End')
  await expect(page.locator('.live-heading')).toHaveText('Учебная база')
  await expect(page.locator('.live-callout-title')).toHaveText('Задача')
  await expect(page.locator('.live-strong')).toHaveText('Текст')
  await page.getByRole('button', { name: 'Править Markdown' }).click()
  await expect(page.locator('.cm-activeLine')).toHaveText('| Ключ | Значение |')
  await expect(page.getByRole('table')).toHaveCount(0)
  await editor.press('Control+End')
  await expect(page.getByRole('table')).toBeVisible()
  await editor.press('Control+Shift+Home')
  await expect(page.getByRole('table')).toHaveCount(0)
  await editor.press('Control+c')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toContain('| --- | --- |')
  await editor.press('Control+End')

  await expect(page.getByText('DLQ, Очередь', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Править YAML' }).click()
  await expect(page.locator('.cm-activeLine')).toHaveText('---')
  await editor.press('ArrowDown')
  await editor.press('End')
  await page.keyboard.insertText('-draft')
  await editor.press('Control+End')
  await expect(page.getByText('pattern-draft', { exact: true })).toBeVisible()
  await editor.press('Backspace')
  await expect(page.locator('.cm-activeLine')).toHaveText('Ввод ')
  await editor.press('Control+z')
  await expect(page.locator('.cm-activeLine')).toHaveText('Ввод 🌿')
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.saves)).toEqual([])
})

test('highlights code fences and keeps the new app icon local in each document mode', async ({ page }) => {
  const outside: string[] = []
  page.on('request', request => { if (!request.url().startsWith('http://127.0.0.1:4173/')) outside.push(request.url()) })
  const text = '# Учебная база\n\n```java\npublic void main() {\n  int count = 3;\n}\n```\n\n```python\nreturn 3\n```\n\nКонец'
  await setup(page, text)
  const icon = page.locator('img.brand-mark')
  await expect(icon).toBeVisible()
  expect(await icon.evaluate((image: HTMLImageElement) => image.naturalWidth)).toBeGreaterThan(0)
  await expect(page.locator('.code-language')).toHaveText(['Java', 'Python'])
  await expect(page.locator('.code-fence .tok-keyword').first()).toHaveText('public')
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await expect(page.locator('.live-code-language')).toHaveText(['Java', 'Python'])
  await page.locator('.cm-content .tok-keyword').filter({ hasText: 'public' }).click()
  await expect(page.locator('.cm-content')).toContainText('```java')
  await page.getByRole('textbox', { name: 'Живой предпросмотр заметки' }).press('Control+End')
  await expect(page.locator('.live-code-language')).toHaveText(['Java', 'Python'])
  await page.locator('.live-code-language').first().click()
  const liveEditor = page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })
  await liveEditor.press('Home')
  await liveEditor.press('Shift+End')
  await page.keyboard.insertText('```js')
  await liveEditor.press('Control+End')
  await expect(page.locator('.live-code-language')).toHaveText(['JavaScript', 'Python'])
  await liveEditor.press('Control+z')
  await liveEditor.press('Control+End')
  await expect(page.locator('.live-code-language')).toHaveText(['Java', 'Python'])
  await liveEditor.press('Control+y')
  await liveEditor.press('Control+End')
  await expect(page.locator('.live-code-language')).toHaveText(['JavaScript', 'Python'])
  await liveEditor.press('Control+z')
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  await expect(page.locator('.cm-content .tok-keyword').filter({ hasText: 'public' })).toBeVisible()
  await page.getByRole('button', { name: 'Рядом', exact: true }).click()
  await expect(page.locator('.code-language')).toHaveText(['Java', 'Python'])
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.saves)).toEqual([])
  expect(outside).toEqual([])
})

test('edits cells and rows and columns, and saves the active cell with Ctrl+S', async ({ page }) => {
  await setup(page, '# Учебная база\n\n| Вход | Значение |\n| --- | :---: |\n| A · 3 | Принять 3 |\n| B · 5 | Принять 5 |\n\nКонец')
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await expect(page.getByRole('table')).toBeVisible()
  await page.getByRole('button', { name: 'A · 3', exact: true }).click()
  const edit = page.getByRole('textbox', { name: 'Правка ячейки 2, 1' })
  await expect(edit).toBeFocused()
  await edit.fill('A | 4')
  await edit.press('Tab')
  await expect(page.getByRole('textbox', { name: 'Правка ячейки 2, 2' })).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('button', { name: 'A | 4', exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Действия строки 1', exact: true }).click()
  await page.getByRole('menuitem', { name: 'Дублировать строку', exact: true }).click()
  await expect(page.getByRole('button', { name: 'A | 4', exact: true })).toHaveCount(2)
  await expect(page.getByRole('button', { name: 'A | 4', exact: true }).last()).toBeFocused()
  await page.keyboard.press('Control+z')
  await expect(page.getByRole('button', { name: 'A | 4', exact: true })).toHaveCount(1)
  await page.keyboard.press('Control+y')
  await expect(page.getByRole('button', { name: 'A | 4', exact: true })).toHaveCount(2)
  await page.getByRole('button', { name: 'Действия столбца 2', exact: true }).click()
  await page.getByRole('menuitem', { name: 'Добавить столбец справа', exact: true }).click()
  await expect(page.getByRole('columnheader')).toHaveCount(3)
  await page.getByRole('button', { name: 'Вход', exact: true }).click()
  const header = page.getByRole('textbox', { name: 'Правка ячейки 1, 1' })
  await header.fill('Источник')
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.finished = true })
  await header.dispatchEvent('keydown', { bubbles: true, cancelable: true, ctrlKey: true, code: 'Unidentified', key: 's' })
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.saves.length)).toBe(1)
  const saved = await page.evaluate(() => (window as unknown as MockWindow).atlas.saves[0])
  expect(saved).toContain('| Источник | Значение |  |')
  expect(saved.match(/A \\\| 4/g)).toHaveLength(2)
  expect(saved).toContain('\n\nКонец')
  await expect(page.getByRole('button', { name: 'Источник', exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Править Markdown' }).click()
  await expect(page.getByRole('table')).toHaveCount(0)
  await expect(page.locator('.cm-content')).toContainText('A \\| 4')
  await page.getByRole('button', { name: 'Закрыть 00 Главная.md' }).click()
  await page.getByRole('button', { name: '00 Главная.md', exact: true }).click()
  await expect(page.locator('.document table')).toContainText('Источник')
  await expect(page.locator('.document table')).toContainText('A | 4')
})

test('creates a table and retains rejected input until corrected or cancelled', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await page.getByRole('button', { name: 'Вставить таблицу', exact: true }).click()
  await expect(page.getByRole('table')).toBeVisible()
  await expect(page.getByRole('columnheader')).toHaveCount(2)
  await page.getByRole('button', { name: 'Пустая ячейка 2, 1', exact: true }).click()
  const input = page.getByRole('textbox', { name: 'Правка ячейки 2, 1' })
  await input.fill('Первая\nВторая')
  await input.press('Enter')
  await expect(page.getByRole('alert')).toContainText('Значение нельзя сохранить')
  await page.getByRole('button', { name: 'Чтение', exact: true }).click()
  await expect(input).toHaveValue('Первая\nВторая')
  await input.fill('Исправлено')
  await input.press('Enter')
  await expect(page.getByRole('button', { name: 'Исправлено', exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Чтение', exact: true }).click()
  await expect(page.locator('.document table')).toContainText('Исправлено')
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Исправлено', exact: true })).toBeVisible()
})

test('preserves pending table input across disk conflicts, drafts and failed saves', async ({ page }) => {
  const original = '# Учебная база\n\n| Вход | Значение |\n| --- | --- |\n| A | B |\n\nКонец'
  await setup(page, original)
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await page.getByRole('button', { name: 'A', exact: true }).click()
  const input = page.getByRole('textbox', { name: 'Правка ячейки 2, 1' })
  await input.fill('Новое значение')
  await expect(page.getByRole('button', { name: 'Сохранить', exact: true })).toBeEnabled()
  await page.evaluate(text => {
    (window as unknown as MockWindow).atlas.external = text
    window.dispatchEvent(new Event('focus'))
  }, original.replace('Конец', 'Новая версия на диске'))
  await expect(page.getByRole('region', { name: 'Конфликт версий' })).toBeVisible()
  await expect(input).toHaveValue('Новое значение')
  await page.getByRole('button', { name: 'Продолжить с моими правками' }).click()
  await expect(page.getByRole('button', { name: 'Новое значение' })).toBeVisible()
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.drafts)).toContain(original.replace('| A | B |', '| Новое значение | B |'))
  await page.evaluate(() => {
    const mock = (window as unknown as MockWindow).atlas
    mock.finished = true
    mock.failSave = true
  })
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click()
  await expect(page.getByText('Запись запрещена.')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Новое значение' })).toBeVisible()
  await page.getByRole('button', { name: 'Другая.md', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Вставить таблицу' })).toHaveCount(0)
  await page.locator('.tabs').getByRole('button', { name: /^00 Главная\.md/ }).click()
  await expect(page.getByRole('button', { name: 'Новое значение' })).toBeVisible()
})

test('supports row and column context menus and keeps the table usable at a narrow width', async ({ page }) => {
  await page.setViewportSize({ width: 900, height: 720 })
  await setup(page, '# Учебная база\n\n| A | B | C |\n| --- | --- | --- |\n| First | 1 | x |\n| Second | 2 | y |\n\nКонец')
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await page.getByRole('button', { name: 'First', exact: true }).click({ button: 'right' })
  await expect(page.getByRole('menuitem', { name: 'Переместить строку вверх' })).toBeDisabled()
  await page.getByRole('menuitem', { name: 'Переместить строку вниз' }).click()
  await expect(page.locator('.live-table tbody tr').first()).toContainText('Second')
  await page.getByRole('button', { name: 'First', exact: true }).press('Shift+F10')
  await page.getByRole('menuitem', { name: 'Добавить строку сверху' }).click()
  await expect(page.locator('.live-table tbody tr')).toHaveCount(3)
  await page.getByRole('button', { name: 'Действия строки 2' }).click()
  await page.getByRole('menuitem', { name: 'Удалить строку' }).click()
  await expect(page.locator('.live-table tbody tr')).toHaveCount(2)
  await page.getByRole('button', { name: 'Действия столбца 2' }).click()
  await page.getByRole('menuitem', { name: 'Выровнять по центру' }).click()
  await expect(page.getByRole('columnheader').nth(1)).toHaveCSS('text-align', 'center')
  await page.getByRole('button', { name: 'Действия столбца 2' }).click()
  await page.getByRole('menuitem', { name: 'Переместить столбец влево' }).click()
  await expect(page.getByRole('columnheader').first()).toContainText('B')
  await page.getByRole('button', { name: 'Действия столбца 1' }).click()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('button', { name: 'Действия столбца 1' })).toBeFocused()
  await expect(page.getByRole('button', { name: 'Вставить таблицу' })).toBeInViewport()
})

test('preserves composed input and confirms the current cell before a table command', async ({ page, context }) => {
  await setup(page, '# Учебная база\n\n| A | B |\n| --- | --- |\n| x | y |\n\nКонец')
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await page.getByRole('button', { name: 'x', exact: true }).click()
  const input = page.getByRole('textbox', { name: 'Правка ячейки 2, 1' })
  await input.press('Control+a')
  const cdp = await context.newCDPSession(page)
  await cdp.send('Input.imeSetComposition', { text: 'に', selectionStart: 1, selectionEnd: 1 })
  await cdp.send('Input.imeSetComposition', { text: '日本', selectionStart: 2, selectionEnd: 2 })
  await cdp.send('Input.insertText', { text: '日本🌿' })
  await expect(input).toHaveValue('日本🌿')
  await page.getByRole('button', { name: 'Действия строки 1' }).click()
  await page.getByRole('menuitem', { name: 'Дублировать строку' }).click()
  await expect(page.getByRole('button', { name: '日本🌿', exact: true })).toHaveCount(2)
  await page.getByRole('button', { name: '日本🌿', exact: true }).first().click()
  await page.getByRole('textbox', { name: 'Правка ячейки 2, 1' }).fill('Сохранить при смене вкладки')
  await page.getByRole('button', { name: 'Другая.md', exact: true }).click()
  await page.locator('.tabs').getByRole('button', { name: /^00 Главная\.md/ }).click()
  await expect(page.getByRole('button', { name: 'Сохранить при смене вкладки' })).toBeVisible()
})

test('all table menu commands work through pointer and keyboard and undo in one step', async ({ page }) => {
  await setup(page, '# Учебная база\n\n| A | B | C |\n| --- | :---: | --- |\n| Первый | 1 | x |\n| Второй | 2 | y |\n| Третий | 3 | z |\n\nКонец')
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  const grid = page.locator('.live-table table')
  const snapshot = () => grid.evaluate(table => Array.from(table.querySelectorAll('tr'), row =>
    Array.from(row.querySelectorAll('th,td'), cell => [cell.querySelector('.table-cell-value')?.textContent, (cell as HTMLElement).style.textAlign])))
  const original = await snapshot()
  const actions = [
    ['Действия строки 2', 'Добавить строку сверху'], ['Действия строки 2', 'Добавить строку снизу'],
    ['Действия строки 2', 'Переместить строку вверх'], ['Действия строки 2', 'Переместить строку вниз'],
    ['Действия строки 2', 'Дублировать строку'], ['Действия строки 2', 'Удалить строку'],
    ['Действия столбца 2', 'Добавить столбец слева'], ['Действия столбца 2', 'Добавить столбец справа'],
    ['Действия столбца 2', 'Переместить столбец влево'], ['Действия столбца 2', 'Переместить столбец вправо'],
    ['Действия столбца 2', 'Дублировать столбец'], ['Действия столбца 2', 'Удалить столбец'],
    ['Действия столбца 2', 'Выровнять по левому краю'], ['Действия столбца 1', 'Выровнять по центру'],
    ['Действия столбца 2', 'Выровнять по правому краю'], ['Действия столбца 2', 'Сбросить выравнивание'],
  ]
  for (const [trigger, action] of actions) {
    for (const keyboard of [false, true]) {
      const menu = page.getByRole('button', { name: trigger, exact: true })
      if (keyboard) await menu.press('Enter')
      else await menu.click()
      const item = page.getByRole('menuitem', { name: action, exact: true })
      if (keyboard) await item.press('Enter')
      else await item.click()
      await expect.poll(snapshot).not.toEqual(original)
      await expect(page.locator('.table-cell-value:focus')).toHaveCount(1)
      await page.keyboard.press('Control+z')
      await expect.poll(snapshot).toEqual(original)
    }
  }
})

test('discards an obsolete table menu after external refresh and keeps highlighted code inert', async ({ page }) => {
  const outside: string[] = []
  page.on('request', request => { if (!request.url().startsWith('http://127.0.0.1:4173/')) outside.push(request.url()) })
  const original = '# Учебная база\n\n| A | B |\n| --- | --- |\n| x | y |\n\n```html\n<img src="https://example.test/x">\n<script>window.atlasInjected = true</script>\n```\n\nКонец'
  await setup(page, original)
  await expect(page.locator('.document .code-fence')).toContainText('<img src="https://example.test/x">')
  await expect(page.locator('.document .code-fence img')).toHaveCount(0)
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await page.getByRole('button', { name: 'Действия строки 1' }).click()
  await expect(page.getByRole('menu')).toBeVisible()
  await page.evaluate(text => {
    (window as unknown as MockWindow).atlas.external = text
    window.dispatchEvent(new Event('focus'))
  }, original.replace('| x | y |', '| Новая | версия |'))
  await expect(page.getByRole('menu')).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Новая', exact: true })).toBeVisible()
  expect(await page.evaluate(() => 'atlasInjected' in window)).toBe(false)
  expect(outside).toEqual([])
})

test('live preview keeps invalid YAML and untrusted markup inert', async ({ page }) => {
  const requests: string[] = []
  await page.route('https://example.test/**', route => {
    requests.push(route.request().url())
    return route.abort()
  })
  await setup(page, '---\nkind: [unclosed\n---\n# Учебная база\n\n![Внешняя](https://example.test/file.png)\n\n<img src="https://example.test/inline.png">\n\nВвод')
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  const editor = page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })
  await expect(page.getByText('Ошибка или неподдерживаемая конструкция в заголовке YAML.')).toBeVisible()
  await expect(editor).toContainText('kind: [unclosed')
  await editor.press('Control+End')
  await page.keyboard.insertText(' готов')
  await expect(editor).toContainText('Ввод готов')
  await expect(editor.locator('img[src]')).toHaveCount(0)
  expect(requests).toEqual([])
})

test('live preview preserves composed text while formatting the surrounding lines', async ({ page, context }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  const editor = page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })
  await editor.press('Control+End')
  const cdp = await context.newCDPSession(page)
  await cdp.send('Input.imeSetComposition', { text: 'に', selectionStart: 1, selectionEnd: 1 })
  await cdp.send('Input.imeSetComposition', { text: '日本', selectionStart: 2, selectionEnd: 2 })
  await cdp.send('Input.insertText', { text: '日本' })
  await expect(page.locator('.cm-activeLine')).toHaveText('日本')
  await expect(page.locator('.live-heading')).toHaveText('Учебная база')
})

test('live preview distinguishes editing a link from following it', async ({ page }) => {
  await setup(page, '# Учебная база\n\n## Раздел\n\n[[Цель#Раздел|Перейти]] [[Выбор|Варианты]] [[Нет|Отсутствует]]\n\nИтог')
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  const editor = page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })
  const link = page.locator('.live-document-link').getByText('Перейти', { exact: true })
  await link.click()
  await expect(page.locator('.cm-activeLine')).toContainText('[[Цель#Раздел|Перейти]]')
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.links)).toEqual([])
  await editor.press('Control+Enter')
  await expect(page.locator('.cm-activeLine')).toHaveText('## Раздел')
  await page.locator('.live-document-link').getByText('Варианты', { exact: true }).click({ modifiers: ['Control'] })
  await expect(page.getByRole('region', { name: 'Цели ссылки' })).toContainText('Другая.md')
  await page.getByRole('button', { name: 'Отмена', exact: true }).click()
  await page.locator('.live-document-link').getByText('Отсутствует', { exact: true }).click({ modifiers: ['Control'] })
  await expect(page.getByText('Цель ссылки отсутствует.')).toBeVisible()
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.holdLink = true })
  await link.click({ modifiers: ['Control'] })
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.links.length)).toBe(4)
  await page.getByRole('navigation', { name: 'Файлы базы' }).getByRole('button', { name: 'Другая.md' }).click()
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.holdLink = false })
  await expect(page.locator('.active-tab')).toContainText('Другая.md')
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.opens)).toEqual([3])
})

test('live preview inserts an image link as one undoable edit', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  const editor = page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })
  await editor.press('Control+End')
  await page.keyboard.insertText('Подпись ')
  await page.getByRole('button', { name: 'Вставить изображение' }).click()
  await page.getByRole('button', { name: 'Выбрать файл' }).click()
  const image = '![Изображение](98%20Вложения/Контур.png)'
  await expect(editor).toContainText(image)
  await editor.press('Control+z')
  await expect(editor).not.toContainText(image)
  await expect(editor).toContainText('Подпись ')
  await editor.press('Control+y')
  await expect(editor).toContainText(image)
})

test('restoring a draft keeps the active live preview mode', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.recoverDraft = true })
  await page.getByRole('button', { name: 'Восстановление' }).click()
  await page.getByRole('button', { name: 'Восстановить в редакторе' }).click()
  await expect(page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })).toContainText('Текст из черновика')
  await expect(page.getByText('Есть изменения', { exact: true })).toBeVisible()
})

test('restoring a draft checks changes made after the recovery list was loaded', async ({ page }) => {
  await setup(page)
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.recoverDraft = true })
  await page.getByRole('button', { name: 'Восстановление' }).click()
  const restore = page.getByRole('button', { name: 'Восстановить в редакторе' })
  await expect(restore).toBeVisible()
  await page.evaluate(() => {
    (window as unknown as MockWindow).atlas.external = 'Внешняя версия'
    window.dispatchEvent(new Event('focus'))
  })
  await expect(page.getByText('Версия на диске изменилась. Заметка обновлена.')).toBeVisible()
  await restore.click()
  await expect(page.getByRole('region', { name: 'Конфликт версий' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Сохранить', exact: true })).toBeDisabled()
  await page.keyboard.press('Control+s')
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.saves)).toEqual([])
})

test('closing a workspace blocks edits after the confirmation check', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.holdLayout = true })
  await page.getByRole('button', { name: 'Закрыть базу' }).click()
  await page.waitForFunction(() => (window as unknown as MockWindow).atlas.layoutStarted)
  await expect(page.locator('.workspace')).toHaveAttribute('inert', '')
  await page.locator('.cm-content').evaluate(element => (element as HTMLElement).focus())
  await page.keyboard.insertText('Правки во время закрытия')
  await expect(page.locator('.cm-content')).not.toContainText('Правки во время закрытия')
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.holdLayout = false })
  await expect(page.getByRole('button', { name: 'Выбрать папку' })).toBeVisible()
})

test('diagnostic report hides paths by default and supports keyboard cancellation', async ({ page }) => {
  await setup(page)
  const trigger = page.getByRole('button', { name: 'Диагностика' })
  await trigger.click()
  const dialog = page.getByRole('dialog', { name: 'Диагностика' })
  await expect(dialog.getByText('Длинная заметка.md')).toBeVisible()
  const include = dialog.getByRole('checkbox', { name: 'Включить относительные пути в отчёт' })
  await expect(include).not.toBeChecked()
  await dialog.getByRole('button', { name: 'Просмотреть отчёт' }).click()
  const preview = dialog.getByLabel('Предварительный просмотр отчёта')
  await expect(preview).toHaveText('{"indexed":1}')
  await dialog.getByRole('button', { name: 'Отменить экспорт' }).click()
  await expect(preview).toHaveCount(0)
  await include.check()
  await dialog.getByRole('button', { name: 'Просмотреть отчёт' }).click()
  await expect(preview).toContainText('Длинная заметка.md')
  await page.keyboard.press('Escape')
  await expect(trigger).toBeFocused()
})

for (const viewport of [{ width: 1024, height: 720 }, { width: 1440, height: 940 }]) {
  for (const scale of [1, 1.25, 1.5]) {
    test(`workspace keyboard actions at ${viewport.width}×${viewport.height} and device scale ${scale}`, async ({ browser, baseURL }) => {
      const context = await browser.newContext({ baseURL, viewport, deviceScaleFactor: scale })
      try {
        const page = await context.newPage()
        await setup(page)
        const diagnostics = page.getByRole('button', { name: 'Диагностика' })
        await expect(diagnostics).toBeInViewport()
        await diagnostics.press('Enter')
        await expect(page.getByRole('dialog', { name: 'Диагностика' })).toBeVisible()
        await page.keyboard.press('Escape')
        await expect(diagnostics).toBeFocused()
        const search = page.getByRole('button', { name: 'Поиск', exact: true })
        await expect(search).toBeInViewport()
        await search.press('Enter')
        await expect(page.getByRole('textbox', { name: 'Запрос поиска' })).toBeFocused()
        await page.keyboard.press('Escape')
        await expect(search).toBeFocused()
      } finally {
        await context.close()
      }
    })
  }
}

test('T03 keeps newer input while the saved edit sequence is in flight', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  const source = page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })
  await source.press('Control+End')
  await page.keyboard.insertText('Правка №1 🌱')
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Сохранение…' })).toBeDisabled()
  await source.press('Control+End')
  await page.keyboard.insertText(' и №2')
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.finished = true })
  await expect(page.getByText('Есть изменения', { exact: true })).toBeVisible()
  await expect(source).toContainText('Правка №1 🌱 и №2')
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.drafts)).toContainEqual(
    '# Учебная база\n\nЛокальная заметка.\nПравка №1 🌱 и №2',
  )
  const [submitted] = await page.evaluate(() => (window as unknown as MockWindow).atlas.saves)
  expect(submitted).not.toContain('№2')
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click()
  await expect(page.getByText('Сохранено', { exact: true })).toBeVisible()
})

test('T03 shows a refused write and keeps the editor buffer', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  const source = page.getByRole('textbox', { name: 'Исходник заметки' })
  await source.press('Control+End')
  await page.keyboard.insertText('Черновик')
  await page.evaluate(() => {
    const state = (window as unknown as MockWindow).atlas
    state.finished = true
    state.failSave = true
  })
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click()
  await expect(page.getByText('Запись запрещена.')).toBeVisible()
  await expect(source).toContainText('Черновик')
})

test('T04 compares an external edit with the dirty buffer', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  const source = page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })
  await source.press('Control+End')
  await page.keyboard.insertText('Правки автора')
  await page.evaluate(() => {
    (window as unknown as MockWindow).atlas.external = 'Версия другого редактора'
    window.dispatchEvent(new Event('focus'))
  })
  await expect(page.getByText('Файл изменился на диске')).toBeVisible()
  await page.getByText('Сравнить версии').click()
  await expect(page.getByText('Версия другого редактора', { exact: true })).toBeVisible()
  await expect(source).toContainText('Правки автора')
  await expect(page.getByRole('button', { name: 'Сохранить', exact: true })).toBeDisabled()
  await page.getByRole('button', { name: 'Продолжить с моими правками' }).click()
  await expect(source).toContainText('Правки автора')
  await expect(page.getByRole('button', { name: 'Сохранить', exact: true })).toBeEnabled()
})

test('A3 searches and opens the indexed source line with the keyboard', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await page.getByRole('button', { name: 'Поиск', exact: true }).click()
  const search = page.getByRole('textbox', { name: 'Запрос поиска' })
  await expect(search).toBeFocused()
  await search.fill('tag:calendar заметка')
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.queries)).toContain('tag:calendar заметка')
  await expect(page.locator('.search-result mark')).toHaveText('заметка')
  await search.press('ArrowDown')
  await search.press('Enter')
  await expect(page.getByRole('dialog')).not.toBeVisible()
  await expect(page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })).toBeFocused()
  await expect(page.locator('.cm-activeLine')).toContainText('Локальная заметка.')
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.opens)).toEqual([3])
})

test('A3 shows properties, backlinks and unresolved targets', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Сведения', exact: true }).click()
  const panel = page.getByRole('complementary', { name: 'Сведения о документе' })
  await expect(panel.getByText('calendar', { exact: true })).toBeVisible()
  await expect(panel.getByText('Обратная ссылка', { exact: true })).toBeVisible()
  await expect(panel.getByText('Цель отсутствует', { exact: true })).toBeVisible()
  await panel.getByRole('button', { name: '00 Главная.md · 3' }).click()
  await expect(page.locator('.cm-activeLine')).toContainText('Локальная заметка.')
})

test('local history compares, restores, retries incomplete history and clears profile snapshots', async ({ page }) => {
  await setup(page, '# Учебная база\n\nТекущий текст.\n')
  await page.getByRole('button', { name: 'История', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: 'Локальная история' })
  await expect(dialog).toBeVisible()
  await expect(dialog).toContainText('Версий: 3 / 100')
  const events = dialog.locator('.history-event')
  await events.last().click()
  await expect(dialog).toContainText('Исходная версия.')
  await dialog.getByRole('button', { name: 'Восстановить эту версию' }).click()
  await expect(dialog).toContainText('Заменить текущий текст выбранной версией?')
  await dialog.getByRole('button', { name: 'Подтвердить восстановление' }).click()
  await expect(dialog).toBeHidden()
  await expect(page.getByText('Исходная версия.')).toBeVisible()
  await expect(page.getByRole('button', { name: /^История/ })).toBeFocused()

  await page.getByRole('button', { name: 'История', exact: true }).click()
  const second = page.getByRole('dialog', { name: 'Локальная история' })
  await expect(second.locator('.history-event').first()).toContainText('Восстановление')
  await second.getByRole('button', { name: 'Очистить историю' }).click()
  await expect(second).toContainText('Заметки, Git и другие профили останутся без изменений.')
  await second.getByRole('button', { name: 'Подтвердить очистку' }).click()
  await expect(second).toContainText('Сохранённых версий пока нет.')
  await second.getByRole('button', { name: 'Закрыть локальную историю' }).click()

  await page.evaluate(() => { (window as unknown as { atlas: { historyIncomplete?: boolean } }).atlas.historyIncomplete = true })
  await page.getByRole('button', { name: 'История', exact: true }).click()
  const third = page.getByRole('dialog', { name: 'Локальная история' })
  await expect(third).toContainText('Документ сохранён, но версия не попала в локальную историю.')
  await third.getByRole('button', { name: 'Повторить запись версии' }).click()
  await expect(third).not.toContainText('не попала в локальную историю')
  await page.keyboard.press('Escape')
  await expect(third).toBeHidden()
  await expect(page.getByRole('button', { name: 'История', exact: true })).toBeFocused()
})

test('extract selection previews the new note and replaces it with a link that opens the note', async ({ page }) => {
  await setup(page, '# Учебная база\n\nЛокальная заметка.\n')
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  const source = page.getByRole('textbox', { name: 'Исходник заметки' })
  await source.press('Control+a')
  await page.keyboard.press('Control+Shift+P')
  const palette = page.getByRole('dialog', { name: 'Команды' })
  await palette.getByRole('textbox', { name: 'Поиск команд' }).fill('извлечь')
  await palette.getByRole('option', { name: /Извлечь выделение/ }).click()
  const commands = page.getByRole('dialog', { name: 'Операции с базой' })
  await expect(commands).toBeVisible()
  await expect(commands).toContainText('Выделено символов:')
  await commands.getByRole('textbox', { name: 'Имя новой заметки' }).fill('Выдержка')
  await commands.getByRole('button', { name: 'Предпросмотр' }).click()
  const preview = page.getByRole('dialog', { name: 'Извлечение фрагмента' })
  await expect(preview).toBeVisible()
  await expect(preview).toContainText('Out/Выдержка.md')
  await expect(preview).toContainText('Новый файл')
  await expect(preview).toContainText('+Извлечённый текст.')
  await preview.getByRole('button', { name: 'Извлечь и заменить ссылкой' }).click()
  const result = page.getByRole('dialog', { name: 'Извлечение фрагмента' })
  await expect(result).toContainText('Операция применена.')
  await expect(result).toContainText('Out/Выдержка.md')
  await result.getByRole('button', { name: 'Закрыть', exact: true }).click()
  await expect(source).toContainText('[Выдержка](Out/Выдержка.md)')
  await page.getByRole('button', { name: 'Чтение', exact: true }).click()
  await page.locator('.document').getByText('Выдержка', { exact: true }).click()
  await expect(page.locator('.document-path')).toHaveText('Out/Выдержка.md')
  await expect(page.getByText('Извлечённый текст.')).toBeVisible()
})

test('merge notes in chosen order and shows the new note preview', async ({ page }) => {
  await setup(page, '# Учебная база\n\nТекущая.\n', false, [
    { id: 'b', path: 'B.md', text: '# B\n\nТекст B\n' },
    { id: 'c', path: 'C.md', text: '# C\n\nТекст C\n' },
  ])
  await page.keyboard.press('Control+Shift+P')
  const palette = page.getByRole('dialog', { name: 'Команды' })
  await palette.getByRole('textbox', { name: 'Поиск команд' }).fill('объединить')
  await palette.getByRole('option', { name: /Объединить заметки/ }).click()
  const commands = page.getByRole('dialog', { name: 'Операции с базой' })
  await commands.getByRole('textbox', { name: 'Заметки для объединения' }).fill('B.md\n00 Главная.md\nC.md')
  await commands.getByRole('textbox', { name: 'Имя новой заметки' }).fill('Сборник')
  await commands.getByRole('button', { name: 'Предпросмотр' }).click()
  const preview = page.getByRole('dialog', { name: 'Объединение заметок' })
  await expect(preview).toBeVisible()
  await expect(preview).toContainText('Out/Сборник.md')
  await expect(preview).toContainText('+## [B.md](B.md)')
  const requests = await page.evaluate(() => (window as unknown as { atlas: { refactorRequests: Record<string, unknown>[] } }).atlas.refactorRequests)
  const mergeRequest = requests.find(item => item.method === 'RefactorPreview' && item.operation === 'merge')
  expect(mergeRequest?.sources).toEqual([{ path: 'B.md' }, { path: '00 Главная.md' }, { path: 'C.md' }])
  await preview.getByRole('button', { name: 'Создать заметку' }).click()
  const result = page.getByRole('dialog', { name: 'Объединение заметок' })
  await expect(result).toContainText('Операция применена.')
  await result.getByRole('button', { name: 'Закрыть', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Сборник.md', exact: true })).toBeVisible()
})
