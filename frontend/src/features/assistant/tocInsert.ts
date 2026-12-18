export interface TocDoc {
  path: string
  fileId: string
}

export interface TocInsert {
  text: string
  path: string
}

interface AnswerLike {
  requestId: string
  status: string
  text: string
}

interface TabLike {
  path: string
  readOnly: boolean
}

export function stripSourceRefs(text: string): string {
  return text.replace(/\[S[0-9]+\]/g, '').replace(/[ \t]+$/gm, '').replace(/\n{3,}/g, '\n\n').trim()
}

export function tocInsert(answer: AnswerLike | undefined, docs: Record<string, TocDoc>, tab: TabLike | undefined): TocInsert | undefined {
  const doc = answer && docs[answer.requestId]
  if (!answer || !doc || !tab || tab.path !== doc.path || tab.readOnly || answer.status !== 'complete') return
  const text = stripSourceRefs(answer.text)
  return text ? { text, path: doc.path } : undefined
}
