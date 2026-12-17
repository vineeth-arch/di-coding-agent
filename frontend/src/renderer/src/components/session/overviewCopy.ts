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
    .replace(/[\/\\:*?"<>|\u0000-\u001f\u007f]/g, '')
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
