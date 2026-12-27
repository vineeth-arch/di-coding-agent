// The client-side Settings switches, from the value a person picks to what changes.
import { afterAll, expect, test } from 'bun:test'
import * as React from 'react'
import { loadComponent, render } from './testRender.mjs'

const classes = new Set()
const styles = new Map()
const stored = new Map()
const saved = { window: globalThis.window, document: globalThis.document, localStorage: globalThis.localStorage, fetch: globalThis.fetch }
globalThis.localStorage = {
  getItem: (key) => stored.get(key) ?? null,
  setItem: (key, value) => void stored.set(key, String(value)),
  removeItem: (key) => void stored.delete(key),
}
globalThis.document = {
  documentElement: {
    classList: { toggle: (name, on) => void (on ? classes.add(name) : classes.delete(name)) },
    style: { setProperty: (key, value) => void styles.set(key, value), removeProperty: (key) => void styles.delete(key) },
  },
}
globalThis.window = Object.assign(new EventTarget(), {
  localStorage: globalThis.localStorage,
  matchMedia: () => Object.assign(new EventTarget(), { matches: false }),
})
afterAll(() => Object.assign(globalThis, saved))

const live = { ...React, useEffect: (effect) => void effect(), useSyncExternalStore: (_, read) => read() }
const none = () => null
const appearance = await loadComponent('../../lib/appearance.ts', { react: live })

test('effects, wide layout, size and font switches restyle the whole app and are remembered', () => {
  appearance.setAppearance({ effects: false, wideLayout: true, fontScale: 1.25, uiFont: 'Inter', monoFont: 'Menlo' })
  expect([...classes].sort()).toEqual(['jaz-no-effects', 'jaz-wide-layout'])
  expect(Object.fromEntries(styles)).toEqual({ zoom: '1.25', '--jaz-ui-font': '"Inter"', '--jaz-mono-font': '"Menlo"' })
  expect(stored.get('jaz.appearance.wideLayout')).toBe('true')

  appearance.setAppearance({ effects: true, wideLayout: false, fontScale: 1, uiFont: '', monoFont: '' })
  expect([classes.size, styles.size]).toEqual([0, 0])
})

// Inline diffs and inline shell commands are covered by session/ActivityBlock.test.mjs.
test('model icons switch hides the agent icon on search results', async () => {
  const { ThreadRow } = await loadComponent('../search/CommandPaletteRows.tsx', {
    react: live,
    '@/lib/appearance': appearance,
    '@/components/acp/AgentAvatar': { AgentAvatar: () => React.createElement('i', null, 'icon') },
    '@/components/ui/KeyboardShortcut': {},
    '@/lib/format/time': { relativeTime: () => 'now' },
    '@/lib/threadDisplay': { threadSearchTitle: () => 'Thread' },
  })
  const row = () => render(ThreadRow, { result: { thread_agent: 'codex' } }).html
  appearance.setAppearance({ showModelIcons: true })
  expect(row()).toContain('<i>icon</i>')
  appearance.setAppearance({ showModelIcons: false })
  expect(row()).not.toContain('<i>icon</i>')
})

test('invert logo switches invert a custom home image in that theme only', async () => {
  const { HomeStage } = await loadComponent('../home/HomeStage.tsx', {
    react: live,
    '@/lib/appearance': appearance,
    '@/lib/homeWordmark': { normalizeHomeWordmark: (v) => v, effectiveHomeWordmark: (v) => v, isHomeLogoUrl: () => true },
    '@/components/home/DesignInsaeitLogo': {},
    '@/components/home/PixelWordmark': {},
    '@/components/home/scenery/SceneryArt': { SceneryArt: none },
  })
  const image = (light, dark) => {
    appearance.setAppearance({ homeWordmark: 'https://images.example/logo.png', invertHomeLogoInLightMode: light, invertHomeLogoInDarkMode: dark })
    return render(HomeStage).html.match(/<img[^>]*class="([^"]*)"/)[1].split(' ')
  }
  expect(image(true, false)).toContain('invert')
  expect(image(true, false)).toContain('dark:invert-0')
  expect(image(false, true)).not.toContain('invert')
  expect(image(false, true)).toContain('dark:invert')
})

test('notification choice decides what the desktop is told to notify about', async () => {
  const sent = []
  const notifications = await loadComponent('../../lib/notificationSettings.ts', { react: live })
  const { DesktopNotifications } = await loadComponent('../notifications/DesktopNotifications.tsx', {
    react: live,
    '@/lib/api/client': { cachedApiAuthToken: () => 'token' },
    '@/lib/clientRuntime': { clientRuntime: { configureNotifications: (config) => void sent.push(config.mode) } },
    '@/lib/connection': { ownsConnection: true, useConnection: () => ({ status: 'connected', url: 'local' }) },
    '@/lib/notificationSettings': notifications,
  })
  for (const mode of ['off', 'center']) {
    notifications.setNotificationMode(mode)
    render(DesktopNotifications)
  }
  expect(sent).toEqual(['off', 'center'])
})

test('anonymous usage switch stops and resumes what is sent', async () => {
  const sent = []
  globalThis.fetch = async (url) => void sent.push(url)
  const { telemetry } = await loadComponent(
    '../../lib/telemetry/index.ts',
    { '../clientRuntime': { clientRuntime: { windowKind: 'main' } } },
    import.meta.url,
    { VITE_POSTHOG_TOKEN: 'test' },
  )
  telemetry.setEnabled(false)
  telemetry.appOpened()
  expect(sent.length).toBe(0)
  telemetry.setEnabled(true)
  telemetry.appOpened()
  expect(sent.length).toBe(1)
})
