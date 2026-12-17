import { writeClipboard } from '@/lib/clipboard'

// Copy that survives Safari/iPhone: with text in hand it runs synchronously in
// the click; without, ClipboardItem takes the pending promise so no await
// comes before the write.
export async function copyText(text: string | undefined, load: () => Promise<string>): Promise<boolean> {
  if (typeof text === 'string') return writeClipboard(text)
  if (navigator.clipboard?.write && typeof ClipboardItem !== 'undefined') {
    try {
      await navigator.clipboard.write([
        new ClipboardItem({ 'text/plain': load().then((t) => new Blob([t], { type: 'text/plain' })) }),
      ])
      return true
    } catch {
      return false
    }
  }
  try {
    return await writeClipboard(await load())
  } catch {
    return false
  }
}

export function markdownFileName(title: string): string {
  const base = title
    // eslint-disable-next-line no-control-regex
    .replace(/[/\\:*?"<>|\u0000-\u001f\u007f]/g, '')
    .trim()
    .replace(/\s+/g, '-')
    .replace(/^[.-]+|[.-]+$/g, '')
    .slice(0, 80)
    .replace(/^[.-]+|[.-]+$/g, '')
  return `${base || 'thread'}.md`
}

export function saveMarkdown(title: string, text: string): void {
  const url = URL.createObjectURL(new Blob([text], { type: 'text/markdown' }))
  const a = document.createElement('a')
  a.href = url
  a.download = markdownFileName(title)
  document.body.append(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export const overviewText = {
  none: 'None used yet',
  filesRead: 'Files read',
  auto: 'auto',
  loading: 'Loading…',
  activityError: 'Couldn’t load activity.',
  connectors: 'Connectors',
  contextFiles: 'Context files',
  skills: 'Skills',
}

// "2 of 5" for the to-do card; empty when the list has no checkable steps.
export function countOf(done: number, total: number): string {
  return `${done} of ${total}`
}

type Use = { name: string; kind: string; count: number }

// Backend already groups MCP calls by server; just split by kind.
export function splitPlugins<T extends Use>(plugins: T[] | undefined): { connectors: T[]; skills: T[] } {
  const list = plugins ?? []
  return { connectors: list.filter((u) => u.kind === 'mcp'), skills: list.filter((u) => u.kind === 'skill') }
}

export function splitPath(path: string): { base: string; dir: string } {
  const trimmed = path.replace(/[/\\]+$/, '')
  const i = Math.max(trimmed.lastIndexOf('/'), trimmed.lastIndexOf('\\'))
  return i < 0 ? { base: trimmed, dir: '' } : { base: trimmed.slice(i + 1), dir: trimmed.slice(0, i) }
}
