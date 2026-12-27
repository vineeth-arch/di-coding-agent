import remarkGfm from 'remark-gfm'
import remarkMath from 'remark-math'
import remarkParse from 'remark-parse'
import { unified } from 'unified'

export type MarkdownBlock = {
  start: number
  text: string
  // The headings of the blocks before this one, so anchors stay unique.
  priorHeadings: string
}

type Node = {
  type: string
  value?: string
  children?: Node[]
  position?: { start: { offset?: number } }
}

type Part = { start: number; headings: string; openMath: number }

const parser = unified().use(remarkParse).use(remarkGfm).use(remarkMath, { singleDollarTextMath: false })

const textOf = (node: Node): string => node.value ?? node.children?.map(textOf).join('') ?? ''

function headingsOf(node: Node): string {
  if (node.type === 'heading') return textOf(node) + '\n'
  return node.children?.map(headingsOf).join('') ?? ''
}

// Reference links and footnotes resolve across the whole text.
const definesReferences = (node: Node): boolean =>
  node.type === 'definition' || node.type === 'footnoteDefinition' || !!node.children?.some(definesReferences)

// How many \[ and \( a block leaves open: that math runs into the next block.
function openMath(block: string): number {
  const prose = block.replace(/^(`{3,}|~{3,})[\s\S]*?(^\1|(?![\s\S]))|`[^`\n]*`/gm, '')
  return (prose.match(/\\[[(]/g)?.length ?? 0) - (prose.match(/\\[\])]/g)?.length ?? 0)
}

// Splits Markdown into its top-level blocks, each of which renders alone as it
// would in place. Appended text only reparses the last two blocks, since only
// those can still change: the last is unfinished and may yet join the one before.
export function markdownSplitter() {
  let source = ''
  let parts: Part[] = []
  // Drawing the whole text is always right, so growing text stays that way.
  let whole = false
  return (text: string): MarkdownBlock[] => {
    whole &&= text.startsWith(source)
    if (whole) return [{ start: 0, text, priorHeadings: '' }]
    const keep = parts.length - 2
    const appended = keep > 0 && text.startsWith(source.slice(0, parts[keep + 1].start))
    const from = appended ? parts[keep].start : 0
    const tail = text.slice(from)
    const root = parser.parse(tail) as Node
    if (definesReferences(root)) {
      source = text
      parts = []
      whole = true
      return [{ start: 0, text, priorHeadings: '' }]
    }
    const nodes = root.children ?? []
    const starts = nodes.map((node, i) => (i ? tail.lastIndexOf('\n', node.position!.start.offset!) + 1 : 0))
    source = text
    parts = [
      ...(appended ? parts.slice(0, keep) : []),
      ...nodes.map((node, i) => ({
        start: from + starts[i],
        headings: headingsOf(node),
        openMath: openMath(tail.slice(starts[i], starts[i + 1])),
      })),
    ]
    const blocks: MarkdownBlock[] = []
    let headings = ''
    let open = 0
    parts.forEach((part, i) => {
      const slice = text.slice(part.start, parts[i + 1]?.start)
      if (open > 0) blocks[blocks.length - 1].text += slice
      else blocks.push({ start: part.start, text: slice, priorHeadings: headings })
      headings += part.headings
      open = Math.max(0, open + part.openMath)
    })
    // The blank lines after a block are not part of it, so what follows does not change it.
    for (const block of blocks.slice(0, -1)) block.text = block.text.trimEnd()
    return blocks.length ? blocks : [{ start: 0, text, priorHeadings: '' }]
  }
}
