import { ChevronDown } from 'lucide-react'
import { Fragment, memo, useMemo } from 'react'
import {
  HighlightedCodeLine,
  useSyntaxHighlightedLines,
  type HighlightedCodeLines,
  type HighlightedCodeTokens,
} from '@/components/session/HighlightedCode'
import { useLineComments, type DiffReview, type RowActions } from '@/components/session/DiffComments'
import type { RepoFileChange } from '@/lib/api/types'
import { diffSides, diffTokens } from '@/lib/diff/diffSides'
import { parseUnifiedDiff, type DiffHunk, type DiffLine } from '@/lib/diff/parseUnifiedDiff'

// A file's +/− counts, shared by changed-file rows and diff section headers.
export function FileCounts({ file }: { file: Pick<RepoFileChange, 'binary' | 'added' | 'deleted'> }) {
  if (file.binary) return <span className="shrink-0 text-[11px] text-ink-3">binary</span>
  return (
    <span className="shrink-0 font-mono text-[11px] tabular-nums">
      {file.added ? <span className="text-ok">+{file.added}</span> : null}
      {file.added && file.deleted ? ' ' : null}
      {file.deleted ? <span className="text-danger">−{file.deleted}</span> : null}
      {!file.added && !file.deleted ? <span className="text-ink-3">±0</span> : null}
    </span>
  )
}

// Renders one file's unified diff: dual line-number gutters, green/red rows,
// and an ellipsis row where unmodified lines are collapsed (git's own hunk
// boundaries — no client-side folding needed).
export const DiffView = memo(function DiffView({
  patch,
  path,
  binary,
  truncated,
  review,
}: {
  patch: string
  path?: string
  binary?: boolean
  truncated?: boolean
  review?: DiffReview
}) {
  const hunks = useMemo(() => parseUnifiedDiff(patch), [patch])
  return <DiffHunkTable hunks={hunks} path={path} binary={binary} truncated={truncated} review={binary ? undefined : review} />
})

export const DiffHunkTable = memo(function DiffHunkTable({
  hunks,
  path,
  binary,
  truncated,
  flattenTokens = false,
  review,
}: {
  hunks: DiffHunk[]
  path?: string
  binary?: boolean
  truncated?: boolean
  flattenTokens?: boolean
  review?: DiffReview
}) {
  const comments = useLineComments(review, hunks, truncated)
  const sides = useMemo(() => diffSides(hunks), [hunks])
  const language = binary ? '' : (path ?? '')
  const oldTokens = useSyntaxHighlightedLines(language, sides.old)
  const newTokens = useSyntaxHighlightedLines(language, sides.new)
  const highlighted = useMemo(
    () => diffTokens(sides, oldTokens, newTokens),
    [sides, oldTokens, newTokens],
  )
  if (binary) {
    return <Notice>Binary file — no text diff.</Notice>
  }
  const lost = comments.outdated.length ? <div className="sticky left-0 w-[100cqw] bg-bg/45">{comments.outdated}</div> : null
  if (!hunks.length) {
    return <div className="[container-type:inline-size]">{lost}<Notice>No changes to show.</Notice></div>
  }
  let offset = 0
  return (
    <div className={`overflow-x-auto bg-bg/45 font-mono text-[12px] leading-[1.55] select-text ${review ? '[container-type:inline-size]' : ''}`}>
      {lost}
      <table ref={comments.table} className="w-full min-w-max border-separate border-spacing-0">
        <tbody>
          {hunks.map((hunk, index) => {
            const start = offset
            offset += hunk.lines.length
            return (
              <Hunk
                key={index}
                hunk={hunk}
                previous={hunks[index - 1]}
                highlighted={highlighted?.slice(start, offset)}
                flattenTokens={flattenTokens}
                start={start}
                comments={comments}
              />
            )
          })}
        </tbody>
      </table>
      {truncated ? <Notice>Diff truncated — the full change is larger than this preview.</Notice> : null}
    </div>
  )
})

function Hunk({
  hunk,
  previous,
  highlighted,
  flattenTokens,
  start,
  comments,
}: {
  hunk: DiffHunk
  previous?: DiffHunk
  highlighted?: HighlightedCodeLines | null
  flattenTokens?: boolean
  start: number
  comments: ReturnType<typeof useLineComments>
}) {
  const collapsed = collapsedLineCount(previous, hunk)
  return (
    <>
      {previous ? (
        <tr>
          <td
            colSpan={4}
            className="border-y border-border/50 bg-bg/65 px-3 py-3 text-[12px] text-ink-3 select-none"
          >
            <span className="inline-flex items-center gap-3">
              <ChevronDown size={13} className="text-ink-3/70" aria-hidden />
              <span>
                {collapsed > 0 ? `${collapsed} unmodified ${collapsed === 1 ? 'line' : 'lines'}` : 'Unmodified lines'}
                {hunk.context ? <span className="pl-3 opacity-75">{hunk.context}</span> : null}
              </span>
            </span>
          </td>
        </tr>
      ) : null}
      {hunk.lines.map((line, index) => {
        const at = start + index
        const notes = comments.after.get(at)
        return (
          <Fragment key={index}>
            <DiffRow
              line={line}
              tokens={highlighted?.[index]}
              flatten={flattenTokens}
              row={at}
              selected={comments.selected(at)}
              actions={comments.actions}
            />
            {notes ? (
              <tr>
                <td colSpan={4} className="p-0 whitespace-normal">
                  <div className="sticky left-0 w-[100cqw]">{notes}</div>
                </td>
              </tr>
            ) : null}
          </Fragment>
        )
      })}
    </>
  )
}

// Memoized so writing a comment draws only the lines it changes.
const DiffRow = memo(function DiffRow({
  line,
  tokens,
  flatten,
  row,
  selected,
  actions,
}: {
  line: DiffLine
  tokens?: HighlightedCodeTokens
  flatten?: boolean
  row: number
  selected: boolean
  actions?: RowActions
}) {
  const background =
    line.kind === 'add'
      ? 'bg-ok/18'
      : line.kind === 'del'
        ? 'bg-danger/18'
        : 'bg-transparent'
  const gutter =
    line.kind === 'add'
      ? 'bg-ok/10 text-ok'
      : line.kind === 'del'
        ? 'bg-danger/10 text-danger'
        : 'text-ink-3'
  const marker = line.kind === 'add' ? '+' : line.kind === 'del' ? '−' : ' '
  const markerColor =
    line.kind === 'add' ? 'text-ok' : line.kind === 'del' ? 'text-danger' : 'text-transparent'
  return (
    <tr
      className={actions ? `group ${background}` : background}
      onPointerEnter={actions ? () => actions.enter(row) : undefined}
      onPointerUp={actions ? () => actions.up(row) : undefined}
    >
      <td className={`w-11 min-w-11 pr-2 text-right align-top text-[11px] tabular-nums select-none ${actions ? 'relative' : ''} ${gutter}`}>
        {line.oldNo ?? ''}
        {actions ? (
          <button
            type="button"
            data-line=""
            tabIndex={-1}
            aria-label={`Comment on ${line.kind === 'del' ? 'old' : 'new'} line ${line.kind === 'del' ? line.oldNo : line.newNo}`}
            onPointerDown={(event) => actions.down(row, event)}
            onClick={(event) => actions.click(row, event)}
            onKeyDown={(event) => actions.key(row, event)}
            onFocus={actions.focus}
            className="absolute inset-0 cursor-pointer touch-none pl-0.5 text-left text-[13px] text-primary opacity-0 group-hover:opacity-100 focus-visible:opacity-100 [@media(hover:none)]:opacity-60"
          >
            +
          </button>
        ) : null}
      </td>
      <td className={`w-11 min-w-11 pr-2 text-right align-top text-[11px] tabular-nums select-none ${gutter}`}>
        {line.newNo ?? ''}
      </td>
      <td className={`w-5 min-w-5 text-center align-top select-none ${markerColor}`}>{marker}</td>
      <td className={`whitespace-pre pr-5 align-top text-ink-2 select-text ${selected ? 'bg-primary-soft' : ''}`}>
        <HighlightedCodeLine text={line.text} tokens={tokens} flatten={flatten} />
      </td>
    </tr>
  )
})

function collapsedLineCount(previous: DiffHunk | undefined, hunk: DiffHunk): number {
  if (!previous) return 0
  const oldGap = hunk.oldStart - (previous.oldStart + previous.oldLines)
  const newGap = hunk.newStart - (previous.newStart + previous.newLines)
  return Math.max(0, oldGap, newGap)
}

function Notice({ children }: { children: string }) {
  return <p className="px-3 py-3 text-[12px] italic text-ink-3">{children}</p>
}
