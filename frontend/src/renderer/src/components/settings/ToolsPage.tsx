import { DiscoverPanel } from '@/components/studio/DiscoverPanel'
import { Button } from '@/components/ui/Button'
import { MCPSettings } from './MCPSettings'
import { PluginsSettings } from './PluginsSettings'
import { RegistryPanel } from './RegistryPanel'
import { SETTINGS_SECTIONS, type SettingsSection } from './sections'

const TABS = SETTINGS_SECTIONS.filter((item) => item.parent === 'tools')

// Each tab is its own Settings section, so links, search and history reach it.
export function ToolsPage({ section, onNavigate, selectedPlugin, onSelectPlugin }: {
  section: SettingsSection
  onNavigate: (section: SettingsSection) => void
  selectedPlugin?: string
  onSelectPlugin?: (pluginID: string | null) => void
}) {
  const tab = section === 'tools' ? 'plugins' : section
  return (
    <div className="flex flex-col gap-4">
      <nav aria-label="Tools" className="flex flex-wrap gap-1">
        {TABS.map(({ id, label, icon: Icon }) => (
          <Button key={id} size="sm" variant="secondary" active={tab === id} aria-current={tab === id ? 'page' : undefined} onClick={() => onNavigate(id)}>
            <Icon size={14} />
            {label}
          </Button>
        ))}
      </nav>
      {tab === 'plugins' && <PluginsSettings selectedPlugin={selectedPlugin} onSelectPlugin={onSelectPlugin} />}
      {tab === 'mcp' && <MCPSettings />}
      {tab === 'registry' && <RegistryPanel />}
      {tab === 'discover' && <DiscoverPanel />}
    </div>
  )
}
