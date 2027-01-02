import {
  ArchiveRestore,
  AudioLines,
  Bell,
  Bot,
  Boxes,
  Brain,
  ChartNoAxesColumn,
  Compass,
  FolderInput,
  Globe,
  Keyboard,
  Laptop,
  Layers,
  Library,
  Lock,
  type LucideIcon,
  MonitorSmartphone,
  Palette,
  Plug,
  Puzzle,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  Wrench,
} from 'lucide-react'
import { useSyncExternalStore } from 'react'

export type SettingsSection =
  | 'general'
  | 'notifications'
  | 'appearance'
  | 'personalization'
  | 'memory'
  | 'vault'
  | 'browser'
  | 'computer'
  | 'machines'
  | 'cloud'
  | 'admin'
  | 'usage'
  | 'keyboard'
  | 'tools'
  | 'mcp'
  | 'plugins'
  | 'registry'
  | 'discover'
  | 'providers'
  | 'agents'
  | 'voice'
  | 'archived'
  | 'import'

export type SettingsGroup = 'workspace' | 'app'

export type SettingsNavItem = {
  id: SettingsSection
  label: string
  icon: LucideIcon
  group: SettingsGroup
  fullHeight?: boolean
  wide?: boolean
  // A tab of another page: reachable by link and search, but not listed in the menu.
  parent?: SettingsSection
  requiresCloud?: boolean
  requiresCloudAdmin?: boolean
  requiresLocal?: boolean
  requiresLocalOrCloud?: boolean
}

export const SETTINGS_SECTIONS: SettingsNavItem[] = [
  { id: 'cloud', label: 'Workspace', icon: Layers, group: 'workspace' },
  { id: 'admin', label: 'Admin', icon: ShieldCheck, group: 'workspace', wide: true, requiresCloudAdmin: true },
  { id: 'personalization', label: 'Personalization', icon: Sparkles, group: 'workspace', fullHeight: true },
  { id: 'memory', label: 'Memory', icon: Brain, group: 'workspace', requiresLocalOrCloud: true },
  { id: 'vault', label: 'Vault', icon: Lock, group: 'workspace', requiresLocalOrCloud: true },
  { id: 'agents', label: 'Agents (ACP)', icon: Bot, group: 'workspace', requiresLocalOrCloud: true },
  { id: 'tools', label: 'Tools', icon: Wrench, group: 'workspace', wide: true },
  { id: 'plugins', label: 'Plugins', icon: Puzzle, group: 'workspace', wide: true, parent: 'tools' },
  { id: 'mcp', label: 'MCP servers', icon: Plug, group: 'workspace', wide: true, parent: 'tools' },
  { id: 'registry', label: 'Skills registry', icon: Library, group: 'workspace', wide: true, parent: 'tools' },
  { id: 'discover', label: 'Discover MCP servers', icon: Compass, group: 'workspace', wide: true, parent: 'tools' },
  { id: 'machines', label: 'Connected Machines', icon: Laptop, group: 'workspace', requiresCloud: true },
  { id: 'usage', label: 'Usage', icon: ChartNoAxesColumn, group: 'workspace' },
  { id: 'archived', label: 'Archived threads', icon: ArchiveRestore, group: 'workspace' },
  { id: 'import', label: 'Import chats', icon: FolderInput, group: 'workspace', requiresLocal: true },
  { id: 'general', label: 'General', icon: SlidersHorizontal, group: 'app' },
  { id: 'appearance', label: 'Appearance', icon: Palette, group: 'app' },
  { id: 'notifications', label: 'Notifications', icon: Bell, group: 'app' },
  { id: 'keyboard', label: 'Keyboard shortcuts', icon: Keyboard, group: 'app' },
  { id: 'voice', label: 'Voice', icon: AudioLines, group: 'app', requiresLocalOrCloud: true },
  { id: 'providers', label: 'Model Providers', icon: Boxes, group: 'app' },
  { id: 'browser', label: 'Browser', icon: Globe, group: 'app', requiresLocal: true },
  { id: 'computer', label: 'Computer Use', icon: MonitorSmartphone, group: 'app', requiresLocal: true },
]

export const isSettingsSection = (value: unknown): value is SettingsSection =>
  SETTINGS_SECTIONS.some((item) => item.id === value)

// The Settings page a line of text names, as in "Settings > Appearance".
export function settingsReference(text: string) {
  for (const { id, label } of SETTINGS_SECTIONS) {
    const name = `Settings > ${label}`
    const at = text.indexOf(name)
    if (at >= 0) return { section: id, name, before: text.slice(0, at), after: text.slice(at + name.length) }
  }
}

// The stored key predates the name: the earlier switch defaulted on and only
// stored "false", so anything but "true" means off.
const ADVANCED_PAGES_KEY = 'jaz.experimentalFeatures.enabled'
const ADVANCED_PAGES_EVENT = 'jaz:advanced-pages'

export function useShowAdvancedPages(): [boolean, (show: boolean) => void] {
  return [useSyncExternalStore(subscribe, showAdvancedPages, () => false), setShowAdvancedPages]
}

export function visibleSettingsSections(
  hasCloud = false,
  localBackend = true,
  cloudAdmin = false,
): SettingsNavItem[] {
  return SETTINGS_SECTIONS.filter((item) => {
    if (item.requiresCloud && !hasCloud) return false
    if (item.requiresCloudAdmin && !cloudAdmin) return false
    if (item.requiresLocal && !localBackend) return false
    if (item.requiresLocalOrCloud && !localBackend && !hasCloud) return false
    return true
  })
}

export function showAdvancedPages(): boolean {
  try {
    return window.localStorage.getItem(ADVANCED_PAGES_KEY) === 'true'
  } catch {
    return false
  }
}

export function setShowAdvancedPages(show: boolean) {
  try {
    window.localStorage.setItem(ADVANCED_PAGES_KEY, String(show))
  } catch {
    return
  }
  window.dispatchEvent(new Event(ADVANCED_PAGES_EVENT))
}

function subscribe(callback: () => void): () => void {
  const listener = () => callback()
  window.addEventListener(ADVANCED_PAGES_EVENT, listener)
  window.addEventListener('storage', listener)
  return () => {
    window.removeEventListener(ADVANCED_PAGES_EVENT, listener)
    window.removeEventListener('storage', listener)
  }
}
