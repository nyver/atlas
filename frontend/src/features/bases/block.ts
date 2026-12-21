export function formatQueryBlock(text: string): string {
  const normalized = text.replace(/\r\n/g, '\n').replace(/\r/g, '\n').replace(/^\n+|\n+$/g, '')
  return '```atlas-query\n' + normalized + '\n```'
}
