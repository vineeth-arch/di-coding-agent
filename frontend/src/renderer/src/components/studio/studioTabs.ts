export const STUDIO_TABS = [
  { id: 'privacy', label: 'Privacy' },
  { id: 'project', label: 'Project Tools' },
  { id: 'github', label: 'GitHub' },
  { id: 'devstudio', label: 'Developer Studio', advanced: true },
  { id: 'recovery', label: 'Recovery & History', advanced: true },
] as const

export type StudioTab = (typeof STUDIO_TABS)[number]['id']

export const studioSearch = (search: { tab?: unknown }): { tab?: StudioTab } => {
  const tab = STUDIO_TABS.find((t) => t.id === search.tab)?.id
  return tab ? { tab } : {}
}

export const listedStudioTabs = (open: StudioTab, advanced: boolean) =>
  STUDIO_TABS.filter((t) => !('advanced' in t) || advanced || t.id === open)
