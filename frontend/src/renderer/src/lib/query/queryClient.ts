import { onlineManager, QueryClient } from '@tanstack/react-query'

// "Online" means the backend can be asked, which only the connection knows: the
// local backend answers without a network, and not while it is restarting.
onlineManager.setEventListener(() => () => {})

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      networkMode: 'online',
      staleTime: 5_000,
      retry: 1,
      refetchOnWindowFocus: true,
      refetchOnReconnect: true,
    },
    mutations: { networkMode: 'always' },
  },
})

// Queries pause rather than fail while unavailable, and all refetch afterwards.
export function setBackendAvailable(available: boolean): void {
  if (available === onlineManager.isOnline()) return
  onlineManager.setOnline(available)
  if (available) void queryClient.invalidateQueries()
}
