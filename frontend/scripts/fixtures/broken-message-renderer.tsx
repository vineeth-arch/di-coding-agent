import { createRef } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Transcript } from '@/components/session/Transcript'
import type { ChatMessage } from '@/lib/api/types'

const message = (seq: number, content: unknown): ChatMessage =>
  ({ seq, role: 'assistant', content, blocks: [], created_at: '2026-01-01T00:00:00Z' }) as unknown as ChatMessage

createRoot(document.body).render(
  <QueryClientProvider client={new QueryClient()}>
    <Transcript
      messages={[message(1, 'first message'), message(2, { broken: true }), message(3, 'last message')]}
      events={[]}
      scrollRef={createRef()}
    />
  </QueryClientProvider>,
)

Object.assign(window, {
  scenario: async () => {
    await new Promise((resolve) => setTimeout(resolve, 500))
    const text = document.body.innerText
    return {
      first: text.includes('first message'),
      last: text.includes('last message'),
      errors: document.querySelectorAll('[role=alert]').length,
    }
  },
})
