import { useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { SettingsHeader } from '@/components/settings/SettingsCard'
import { Button } from '@/components/ui/Button'
import { Checkbox } from '@/components/ui/Checkbox'
import { SearchField } from '@/components/ui/SearchField'
import { SkeletonRows } from '@/components/ui/Skeleton'
import { get, post } from '@/lib/api/client'
import { relativeTime } from '@/lib/format/time'
import { useDebouncedValue } from '@/lib/hooks/useDebouncedValue'
import { keys } from '@/lib/query/keys'

type Chat = {
  id: string
  agent: 'claude' | 'codex'
  title: string
  folder: string
  date: string
  messages: number
  more?: boolean
  thread_id?: string
}

type Result = { id: string; title: string; thread_id?: string; already?: boolean; skipped_lines?: number; error?: string }

const QUERY_KEY = ['chat-import']
const count = (n: number, noun: string) => `${n} ${noun}${n === 1 ? '' : 's'}`

export function ChatImportSettings({ onOpenThread }: { onOpenThread: () => void }) {
  const [query, setQuery] = useState('')
  const [selected, setSelected] = useState(new Map<string, Chat>())
  const [progress, setProgress] = useState('')
  const search = useDebouncedValue(query.trim(), 200)
  const queryClient = useQueryClient()

  const list = useInfiniteQuery({
    queryKey: [...QUERY_KEY, search],
    initialPageParam: '',
    queryFn: ({ pageParam, signal }) =>
      get<{ chats: Chat[]; next_cursor: string }>(
        `/v1/di/chat-import?${new URLSearchParams({ q: search, cursor: pageParam })}`,
        { signal },
      ),
    getNextPageParam: (page) => page.next_cursor || undefined,
  })

  // One request per chat, so progress shows and one failure stops nothing else.
  const importing = useMutation({
    mutationFn: async (chats: Chat[]) => {
      const results: Result[] = []
      for (const [index, chat] of chats.entries()) {
        setProgress(`Importing ${index + 1} of ${chats.length}…`)
        try {
          const response = await post<{ results: Result[] }>('/v1/di/chat-import', { ids: [chat.id] })
          results.push(...response.results.map((result) => ({ ...result, title: chat.title })))
        } catch (error) {
          results.push({ id: chat.id, title: chat.title, error: (error as Error).message })
        }
      }
      return results
    },
    onSuccess: () => setSelected(new Map()),
    onSettled: () => {
      queryClient.invalidateQueries({ queryKey: QUERY_KEY })
      queryClient.invalidateQueries({ queryKey: keys.sidebarSessions })
    },
  })

  const toggle = (chat: Chat, checked: boolean) => setSelected((current) => {
    const next = new Map(current)
    if (checked) next.set(chat.id, chat)
    else next.delete(chat.id)
    return next
  })
  const chats = list.data?.pages.flatMap((page) => page.chats) ?? []
  const results = importing.data ?? []
  const failed = results.filter((result) => result.error).length
  const skipped = results.reduce((total, result) => total + (result.skipped_lines ?? 0), 0)

  const threadLink = (threadID: string, label: string) => (
    <Link
      to="/sessions/$sessionId"
      params={{ sessionId: threadID }}
      onClick={onOpenThread}
      className="min-w-0 truncate text-ink-2 underline hover:text-ink"
    >
      {label}
    </Link>
  )

  return (
    <section className="pb-4">
      <div className="sticky top-0 z-10 bg-bg pb-4">
        <SettingsHeader title="Import chats" description="Copy old Claude Code and Codex chats into threads. The originals are not changed.">
          <Button
            variant="primary"
            disabled={!selected.size || importing.isPending}
            onClick={() => importing.mutate([...selected.values()])}
          >
            {`Import ${count(selected.size, 'chat')}`}
          </Button>
        </SettingsHeader>
        <div className="mt-4">
          <SearchField value={query} onChange={setQuery} placeholder="Search title or folder…" className="h-10" />
        </div>
      </div>

      <div role="status" className="text-[13px] text-ink-2">
        {importing.isPending ? <p className="pb-2">{progress}</p> : null}
        {!importing.isPending && results.length ? (
          <div className="pb-3">
            <p>
              {`Imported ${count(results.length - failed, 'chat')}.`}
              {skipped ? ` Skipped ${count(skipped, 'broken line')}.` : ''}
              {failed ? ` ${failed} failed.` : ''}
            </p>
            <ul className="mt-1">
              {results.map((result) => (
                <li key={result.id} className="flex min-w-0 gap-2">
                  {result.thread_id ? threadLink(result.thread_id, result.title) : (
                    <span className="min-w-0 break-words text-danger">{`${result.title}: ${result.error}`}</span>
                  )}
                </li>
              ))}
            </ul>
          </div>
        ) : null}
      </div>

      {list.isPending ? <SkeletonRows count={5} /> : null}
      <ul className="flex flex-col gap-px">
        {chats.map((chat) => (
          <li key={chat.id} className="flex items-center gap-3 px-3 py-2 text-[13px]">
            {chat.thread_id ? <span className="size-4 shrink-0" /> : (
              <Checkbox
                aria-label={`Select ${chat.title}`}
                checked={selected.has(chat.id)}
                disabled={importing.isPending}
                onChange={(checked) => toggle(chat, checked)}
              />
            )}
            <div className="min-w-0 flex-1">
              <p className="truncate text-ink" title={chat.title}>{chat.title || 'Untitled'}</p>
              <p className="truncate text-[12px] text-ink-3" title={chat.folder}>
                {[
                  chat.agent === 'codex' ? 'Codex' : 'Claude',
                  chat.folder,
                  relativeTime(chat.date),
                  chat.more ? `${chat.messages}+ messages` : count(chat.messages, 'message'),
                ].filter(Boolean).join(' · ')}
              </p>
            </div>
            {chat.thread_id ? <span className="shrink-0 text-[12px]">{threadLink(chat.thread_id, 'Imported')}</span> : null}
          </li>
        ))}
      </ul>
      {!list.isPending && !list.isError && !chats.length ? (
        <p className="py-2 text-[13px] text-ink-3" role="status">{search ? 'No matching chats.' : 'No chats found.'}</p>
      ) : null}
      {list.isError ? (
        <div className="flex items-center justify-between gap-3 py-2">
          <p className="text-[13px] text-danger" role="alert">{list.error.message}</p>
          <Button variant="ghost" className="min-h-10" onClick={() => void list.refetch()}>Retry</Button>
        </div>
      ) : null}
      {list.hasNextPage ? (
        <Button variant="ghost" className="min-h-10 w-full" disabled={list.isFetching} onClick={() => void list.fetchNextPage()}>
          {list.isFetchingNextPage ? 'Loading more…' : 'Load more'}
        </Button>
      ) : null}
    </section>
  )
}
