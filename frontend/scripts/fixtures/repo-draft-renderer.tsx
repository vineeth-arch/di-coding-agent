import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { useState } from 'react'
import { createRoot } from 'react-dom/client'
import { RepoDraft, type RepoText } from '@/components/session/RepoDraft'
import { useRepoActions } from '@/components/session/useRepoActions'
import type { Session } from '@/lib/api/types'
import { answer, calls } from './repo-draft-api'

function Panel() {
  const repo = useRepoActions({ id: 's1', runtime_ref: { cwd: '/repo' } } as Session)
  const [commit, setCommit] = useState<RepoText | null>(null)
  const [pr, setPr] = useState<RepoText | null>(null)
  return (
    <>
      <RepoDraft sessionId="s1" kind="commit" value={commit} onChange={setCommit} />
      <RepoDraft sessionId="s1" kind="pr" value={pr} onChange={setPr} />
      <button id="commit" disabled={!repo.info} onClick={() => void repo.commit(commit?.body)}>Commit</button>
      <button id="pr" disabled={!repo.info} onClick={() => void repo.createPR({ message: commit?.body, ...pr })}>PR</button>
    </>
  )
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 100))
const button = (name: string) => [...document.querySelectorAll('button')].find((item) => item.textContent === name)!
const press = async (name: string) => {
  button(name).click()
  await settle()
}
const field = (name: string) => document.querySelector<HTMLTextAreaElement>(`[aria-label="${name}"]`)
async function type(name: string, value: string) {
  const element = field(name)!
  Object.getOwnPropertyDescriptor(Object.getPrototypeOf(element), 'value')!.set!.call(element, value)
  element.dispatchEvent(new Event('input', { bubbles: true }))
  await settle()
}

Object.assign(window, {
  scenario: async () => {
    const opened: string[] = []
    window.open = (url) => (opened.push(String(url)), null)
    createRoot(document.body.appendChild(document.createElement('div'))).render(
      <QueryClientProvider client={new QueryClient()}><Panel /></QueryClientProvider>,
    )
    await settle()
    const closed = field('Commit message') === null

    await press('Draft commit message')
    answer.resolve({ title: 'Add greeting', body: 'Says hello.' })
    await settle()
    const filled = field('Commit message')!.value

    await press('Draft commit message')
    await type('Commit message', 'my own words')
    answer.resolve({ title: 'Other', body: '', note: 'Left out 1 files that may hold secrets.' })
    await settle()
    const kept = field('Commit message')!.value
    const offered = document.body.textContent!.includes('Other') && document.body.textContent!.includes('Left out 1')
    await press('Keep mine')
    const afterKeep = [field('Commit message')!.value, document.body.textContent!.includes('Other')]

    await press('Draft commit message')
    await press('Cancel draft')
    const cancelled = [field('Commit message')!.value, document.querySelector('[role="alert"]') === null]

    await press('Draft commit message')
    answer.reject(new Error('paid API is off for fake'))
    await settle()
    const refused = [document.querySelector('[role="alert"]')!.textContent, field('Commit message')!.value, field('Commit message')!.disabled]

    await press('Draft commit message')
    answer.resolve({ title: 'Replacement', body: '' })
    await settle()
    await press('Use draft')
    const replaced = field('Commit message')!.value

    await press('Draft title and description')
    answer.resolve({ title: 'Greet & wave', body: 'Line one\nLine two' })
    await settle()
    const nothingDoneYet = calls.every(([name]) => name === 'post' || name === 'aborted') && opened.length === 0
    await press('PR')
    await settle()
    return { closed, filled, kept, offered, afterKeep, cancelled, refused, replaced, nothingDoneYet, opened, calls: calls.filter(([name]) => name !== 'post'), first: calls[0] }
  },
})
