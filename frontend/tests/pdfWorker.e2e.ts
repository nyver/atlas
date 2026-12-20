import { readFileSync } from 'node:fs'
import { expect, test, type Page } from '@playwright/test'

type WorkerMessage = { ready?: boolean; id?: string; code?: string; png?: string; pages?: number }
type WorkerWindow = Window & {
  __worker: { messages: WorkerMessage[]; listener?: (event: { data: string }) => void }
  __atlasPdfRan?: boolean
}

function buildPDF(options: {
  pages?: number
  encrypt?: boolean
  active?: boolean
} = {}) {
  const pages = options.pages ?? 1
  const objects: string[] = []
  const add = (value: string) => {
    objects.push(value)
    return objects.length
  }
  const catalog = add('')
  const tree = add('')
  const font = add('<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>')
  const pageIDs: number[] = []
  for (let index = 1; index <= pages; index++) pageIDs.push(add(''))
  let annotation = 0
  if (options.active) {
    annotation = add('<< /Type /Annot /Subtype /Link /Rect [0 0 200 200] /A << /S /URI /URI (https://example.test/link) >> >>')
  }
  for (const id of pageIDs) {
    const index = pageIDs.indexOf(id) + 1
    const content = `BT /F1 24 Tf 20 100 Td (Page ${index}) Tj ET`
    const stream = add(`<< /Length ${content.length} >>\nstream\n${content}\nendstream`)
    const suffix = annotation ? ` /Annots [${annotation} 0 R]` : ''
    const actions = options.active ? ` /AA << /O << /S /JavaScript /JS (window.top.__atlasPdfRan = 1) >> >>` : ''
    objects[id - 1] = `<< /Type /Page /Parent ${tree} 0 R /MediaBox [0 0 200 200] ` +
      `/Resources << /Font << /F1 ${font} 0 R >> >> /Contents ${stream} 0 R${suffix}${actions} >>`
  }
  const openAction = options.active
    ? ` /OpenAction << /S /JavaScript /JS (window.top.__atlasPdfRan = 1; fetch('https://example.test/steal')) >>`
    : ''
  objects[catalog - 1] = `<< /Type /Catalog /Pages ${tree} 0 R${openAction} >>`
  objects[tree - 1] = `<< /Type /Pages /Kids [${pageIDs.map(id => `${id} 0 R`).join(' ')}] /Count ${pages} >>`
  let output = '%PDF-1.4\n'
  const offsets = [0]
  for (let index = 0; index < objects.length; index++) {
    offsets.push(Buffer.byteLength(output, 'latin1'))
    output += `${index + 1} 0 obj\n${objects[index]}\nendobj\n`
  }
  const xref = Buffer.byteLength(output, 'latin1')
  output += `xref\n0 ${objects.length + 1}\n0000000000 65535 f \n`
  for (let index = 1; index <= objects.length; index++) output += `${String(offsets[index]).padStart(10, '0')} 00000 n \n`
  const encrypt = options.encrypt
    ? ` /Encrypt << /Filter /Standard /V 1 /R 2 /O <${'11'.repeat(32)}> /U <${'22'.repeat(32)}> /P -1 >> /ID [<${'33'.repeat(16)}><${'44'.repeat(16)}>]`
    : ''
  output += `trailer\n<< /Size ${objects.length + 1} /Root ${catalog} 0 R${encrypt} >>\nstartxref\n${xref}\n%%EOF\n`
  return Buffer.from(output, 'latin1')
}

async function openWorker(page: Page, external: string[]) {
  page.on('request', request => {
    if (!request.url().startsWith('http://127.0.0.1:4173/')) external.push(request.url())
  })
  await page.route('https://example.test/**', route => route.abort())
  const csp = "default-src 'none'; script-src 'self'; worker-src 'self'; style-src 'unsafe-inline'; img-src blob:; " +
    "connect-src 'none'; object-src 'none'; frame-src 'none'; base-uri 'none'; form-action 'none'"
  await page.route('http://127.0.0.1:4173/render/**', async route => {
    const response = await route.fetch()
    await route.fulfill({
      response,
      headers: { ...response.headers(), 'content-security-policy': csp },
    })
  })
  await page.addInitScript(() => {
    const w = window as unknown as WorkerWindow
    w.__worker = { messages: [] }
    const host = {
      postMessage(value: string) {
        w.__worker.messages.push(value === 'ready' ? { ready: true } : JSON.parse(value) as WorkerMessage)
      },
      addEventListener(type: string, listener: (event: { data: string }) => void) {
        if (type === 'message') w.__worker.listener = listener
      },
    }
    ;(window as unknown as { chrome: { webview: typeof host } }).chrome = { webview: host }
  })
  await page.goto('/render/index.html')
  await expect.poll(() => page.evaluate(() => (window as unknown as WorkerWindow).__worker.messages
    .some(message => message.ready === true))).toBe(true)
}

async function ask(page: Page, id: string, data: Buffer, pageNumber: number): Promise<WorkerMessage> {
  await page.evaluate(({ id, data, pageNumber }) => {
    const w = window as unknown as WorkerWindow
    w.__worker.listener?.({
      data: JSON.stringify({
        id, engine: 'pdf', theme: 'default', scale: 1,
        source: JSON.stringify({ data, page: pageNumber }),
      }),
    })
  }, { id, data: data.toString('base64'), pageNumber })
  await expect.poll(() => page.evaluate(id => (window as unknown as WorkerWindow).__worker.messages
    .filter(message => message.id === id).length, id)).toBeGreaterThan(0)
  return page.evaluate(id => (window as unknown as WorkerWindow).__worker.messages
    .find(message => message.id === id)!, id)
}

test('render worker bundles pdf.js locally, renders pages offline and blocks active content', async ({ page }) => {
  const pkg = JSON.parse(readFileSync(new URL('../package.json', import.meta.url), 'utf8')) as {
    dependencies: Record<string, string>
  }
  expect(pkg.dependencies['pdfjs-dist']).toBe('6.5.438')
  expect(readFileSync(new URL('../node_modules/pdfjs-dist/LICENSE', import.meta.url), 'utf8'))
    .toContain('Apache License')
  const mainHTML = readFileSync(new URL('../dist/index.html', import.meta.url), 'utf8')
  const mainScript = /src="([^"]+\.js)"/u.exec(mainHTML)?.[1]
  expect(mainScript).toBeTruthy()
  const mainBundle = readFileSync(new URL(`../dist/${mainScript!.replace(/^\//u, '')}`, import.meta.url), 'utf8')
  expect(mainBundle).not.toContain('pdf.worker.min')
  expect(mainBundle).not.toContain('PasswordException')
  expect(mainBundle).not.toContain('InvalidPDFException')

  const external: string[] = []
  await openWorker(page, external)
  const pdf = buildPDF({ pages: 2 })
  const first = await ask(page, 'page-1', pdf, 1)
  expect(first.code).toBeUndefined()
  expect(first.pages).toBe(2)
  expect(first.png?.startsWith('iVBORw0KGgo')).toBe(true)
  const second = await ask(page, 'page-2', pdf, 2)
  expect(second.pages).toBe(2)
  expect(second.png?.startsWith('iVBORw0KGgo')).toBe(true)
  const outOfRange = await ask(page, 'page-99', pdf, 99)
  expect(outOfRange).toMatchObject({ code: 'page', pages: 2 })

  const corrupt = await ask(page, 'corrupt', Buffer.from('not a pdf', 'latin1'), 1)
  expect(corrupt.code).toBe('format')
  const password = await ask(page, 'password', buildPDF({ pages: 1, encrypt: true }), 1)
  expect(password.code).toBe('password')

  const active = await ask(page, 'active', buildPDF({ pages: 1, active: true }), 1)
  expect(active.code).toBeUndefined()
  expect(active.png?.startsWith('iVBORw0KGgo')).toBe(true)
  expect(await page.evaluate(() => (window as unknown as WorkerWindow).__atlasPdfRan)).toBeUndefined()
  expect(page.url()).toBe('http://127.0.0.1:4173/render/index.html')
  expect(external).toEqual([])
})
