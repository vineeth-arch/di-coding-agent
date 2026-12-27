import { useSyncExternalStore } from 'react'
import type { ConfigFileBridge } from './configFiles'

export const CLAUDE_CONFIG_PANELS = ['hooks', 'permissions', 'agents', 'memory', 'context', 'cost', 'mcp'] as const
export type ClaudeConfigPanelName = (typeof CLAUDE_CONFIG_PANELS)[number]

export function isClaudeConfigPanel(name: string): name is ClaudeConfigPanelName {
  return (CLAUDE_CONFIG_PANELS as readonly string[]).includes(name)
}

let current: ClaudeConfigPanelName | null = null
let bridge: ConfigFileBridge | null = null
const listeners = new Set<() => void>()
const emit = () => listeners.forEach((l) => l())

/** Opens the panel for a slash command name (without the slash). Returns false for unknown names. */
export function openClaudeConfigPanel(name: string): boolean {
  const clean = name.replace(/^\//, '').trim().toLowerCase()
  if (!isClaudeConfigPanel(clean)) return false
  current = clean
  emit()
  return true
}

export function closeClaudeConfigPanel(): void {
  current = null
  emit()
}

/** Opus calls this once at startup with a real file bridge. */
export function setClaudeConfigBridge(next: ConfigFileBridge | null): void {
  bridge = next
  emit()
}

const subscribe = (l: () => void) => {
  listeners.add(l)
  return () => void listeners.delete(l)
}

export function useOpenClaudeConfigPanel(): ClaudeConfigPanelName | null {
  return useSyncExternalStore(subscribe, () => current)
}

export function useClaudeConfigBridge(): ConfigFileBridge | null {
  return useSyncExternalStore(subscribe, () => bridge)
}
