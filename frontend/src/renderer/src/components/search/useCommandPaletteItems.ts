import { useQuery } from '@tanstack/react-query'
import { useNavigate, useRouterState } from '@tanstack/react-router'
import {
  Activity,
  Circle,
  CircleCheck,
  CircleDotDashed,
  CirclePause,
  CircleX,
  Cpu,
  Eye,
  FolderGit2,
  type LucideIcon,
  Puzzle,
  Repeat,
  Server,
  Settings,
  SquarePen,
  Wrench,
} from 'lucide-react'
import { useMemo } from 'react'
import { useDebouncedValue } from '@/lib/hooks/useDebouncedValue'
import {
  type SettingsSection,
  useExperimentalFeaturesEnabled,
  visibleSettingsSections,
} from '@/components/settings/sections'
import { SESSION_MARKS, type SessionMark, threadIdFromPath, useMarkOpenThread } from '@/components/sidebar/sessionMarks'
import { searchConnections, searchThreads } from '@/lib/api/search'
import { clientRuntime } from '@/lib/clientRuntime'
import { useHasCloud, useIsCloudAdmin, useIsCloudOnly } from '@/lib/cloudSession'
import { keys } from '@/lib/query/keys'
import type { PaletteCommand, PaletteSection, PaletteThread } from './commandPaletteTypes'

const MARK_ICONS: Record<SessionMark, LucideIcon> = {
  done: CircleCheck,
  in_progress: CircleDotDashed,
  review: Eye,
  on_hold: CirclePause,
  blocked: CircleX,
}

function commandMatches(item: PaletteCommand, query: string): boolean {
  const needle = query.trim().toLocaleLowerCase()
  if (!needle) return true
  return item.title.toLocaleLowerCase().includes(needle)
}

export function useCommandPaletteItems({
  open,
  query,
  onOpenChange,
  onOpenSettings,
  onOpenConnect,
}: {
  open: boolean
  query: string
  onOpenChange: (open: boolean) => void
  onOpenSettings: (section?: SettingsSection) => void
  onOpenConnect: () => void
}) {
  const navigate = useNavigate()
  const [experimentalEnabled] = useExperimentalFeaturesEnabled()
  const hasCloud = useHasCloud()
  const cloudOnly = useIsCloudOnly()
  const cloudAdmin = useIsCloudAdmin()
  const debouncedQuery = useDebouncedValue(query.trim(), 140)
  const searchEnabled = open && debouncedQuery.length >= 2

  const commands = useMemo<PaletteCommand[]>(
    () => [
      {
        id: 'new-thread',
        kind: 'command',
        title: 'New task',
        icon: SquarePen,
        shortcut: 'N',
        run: () => {
          onOpenChange(false)
          navigate({ to: '/new' })
        },
      },
      {
        id: 'connect-machine',
        kind: 'command',
        title: clientRuntime.capabilities.localBackend ? 'Connect to a machine' : 'Connect to Jaz Cloud',
        icon: Server,
        run: () => {
          onOpenChange(false)
          onOpenConnect()
        },
      },
      {
        id: 'studio',
        kind: 'command',
        title: 'Developer Studio (Improve Design Insaeit Agent)',
        icon: Wrench,
        run: () => {
          onOpenChange(false)
          navigate({ to: '/studio' })
        },
      },
      {
        id: 'providers-quota',
        kind: 'command',
        title: 'Providers, Models & Live Quotas',
        icon: Activity,
        run: () => {
          onOpenChange(false)
          navigate({ to: '/studio' })
        },
      },
      {
        id: 'projects',
        kind: 'command',
        title: 'Projects & Code Workspaces',
        icon: FolderGit2,
        run: () => {
          onOpenChange(false)
          navigate({ to: '/projects' })
        },
      },
      {
        id: 'workflows',
        kind: 'command',
        title: 'Workflows & Routines',
        icon: Repeat,
        run: () => {
          onOpenChange(false)
          navigate({ to: '/loops' })
        },
      },
      {
        id: 'registry-skills',
        kind: 'command',
        title: 'Skills & Plugins Registry',
        icon: Puzzle,
        run: () => {
          onOpenChange(false)
          onOpenSettings('plugins')
        },
      },
      {
        id: 'local-models',
        kind: 'command',
        title: 'Model Providers & Local AI',
        icon: Cpu,
        run: () => {
          onOpenChange(false)
          onOpenSettings('providers')
        },
      },
      {
        id: 'settings',
        kind: 'command',
        title: 'Settings',
        icon: Settings,
        shortcut: ',',
        run: () => {
          onOpenChange(false)
          onOpenSettings()
        },
      },
    ],
    [navigate, onOpenChange, onOpenSettings, onOpenConnect],
  )

  // Each settings section is its own action so the palette can jump straight to
  // Appearance, Memory, etc. They surface only once the user types (matched by
  // section name), keeping the resting palette uncluttered.
  const settingsCommands = useMemo<PaletteCommand[]>(
    () =>
      visibleSettingsSections(experimentalEnabled, hasCloud, !cloudOnly, cloudAdmin).map((sectionItem) => ({
        id: `settings-${sectionItem.id}`,
        kind: 'command',
        title: sectionItem.label,
        icon: sectionItem.icon,
        run: () => {
          onOpenChange(false)
          onOpenSettings(sectionItem.id)
        },
      })),
    [cloudAdmin, cloudOnly, experimentalEnabled, hasCloud, onOpenChange, onOpenSettings],
  )

  // Marking the open thread: surfaces once the user types ("mark", "done"…),
  // like the settings sections.
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const markOpenThread = useMarkOpenThread()
  const openThread = threadIdFromPath(pathname)
  const markCommands = useMemo<PaletteCommand[]>(() => {
    if (!openThread) return []
    const choices: { id: SessionMark | null; label: string; icon: LucideIcon }[] = [
      ...SESSION_MARKS.map((m) => ({ id: m.id, label: m.label, icon: MARK_ICONS[m.id] })),
      { id: null, label: 'Clear mark', icon: Circle },
    ]
    return choices.map((choice) => ({
      id: `mark-${choice.id ?? 'clear'}`,
      kind: 'command',
      title: choice.id ? `Mark thread: ${choice.label}` : 'Clear thread mark',
      icon: choice.icon,
      shortcut: choice.id === 'done' ? '⇧D' : undefined,
      run: () => {
        onOpenChange(false)
        markOpenThread(pathname, choice.id)
      },
    }))
  }, [markOpenThread, onOpenChange, openThread, pathname])

  // Archived chats stay searchable and get their own section after the active
  // ones. The key must carry the same flag so it never collides with a
  // non-archived search.
  const threadSearch = useQuery({
    queryKey: keys.threadSearch(debouncedQuery, true),
    queryFn: ({ signal }) =>
      searchThreads({
        query: debouncedQuery,
        includeArchived: true,
        limit: 16,
        signal,
      }),
    enabled: searchEnabled,
    staleTime: 15_000,
  })

  // Connected servers' search tools answer in sections of their own.
  const connectionSearch = useQuery({
    queryKey: keys.connectionSearch(debouncedQuery),
    queryFn: ({ signal }) => searchConnections(debouncedQuery, signal),
    enabled: searchEnabled,
    staleTime: 15_000,
  })

  // Rendering consumes the commands and the result sections directly; the
  // flat `items` in the same order is the index space for keyboard navigation.
  const { commandItems, sections, items } = useMemo(() => {
    const baseItems = commands.filter((item) => commandMatches(item, query))
    const sectionItems = query.trim()
      ? [...markCommands, ...settingsCommands].filter((item) => commandMatches(item, query))
      : []
    const commandItems = [...baseItems, ...sectionItems]
    const threads: PaletteThread[] =
      searchEnabled && threadSearch.data
        ? threadSearch.data.map((result) => ({
            id: `thread-${result.thread_id}-${result.message_seq ?? 0}`,
            kind: 'thread',
            result,
          }))
        : []
    const connections: PaletteSection[] =
      searchEnabled && connectionSearch.data
        ? connectionSearch.data.map((section) => ({
            id: `connection-${section.server_id}`,
            label: section.name,
            app: { title: section.name, icon: section.icon },
            items: section.results.map((result) => ({
              id: `connection-${section.server_id}-${result.id}`,
              kind: 'connection',
              serverId: section.server_id,
              result,
            })),
          }))
        : []
    const sections: PaletteSection[] = [
      { id: 'threads', label: 'Threads', items: threads.filter((item) => !item.result.archived) },
      ...connections,
      { id: 'archived', label: 'Archived', items: threads.filter((item) => item.result.archived) },
    ].filter((section) => section.items.length > 0)
    return {
      commandItems,
      sections,
      items: [...commandItems, ...sections.flatMap((section) => section.items)],
    }
  }, [commands, markCommands, settingsCommands, query, searchEnabled, threadSearch.data, connectionSearch.data])

  return {
    debouncedQuery,
    items,
    commandItems,
    sections,
    searchEnabled,
    searching: threadSearch.isFetching || connectionSearch.isFetching,
  }
}
