import { expect, mock, test } from 'bun:test'
import { fakeBody } from '../session/fakeDom'

let workspace = 'first'
mock.module('@/lib/cloudSession', () => ({
  useCloudSession: () => ({ active: true, url: 'https://cloud.example' }),
  useCloudCatalogScope: () => ({ account: workspace, workspaceID: workspace }),
  useIsCloudOnly: () => false,
}))
mock.module('@/lib/clientRuntime', () => ({ clientRuntime: { capabilities: { localBackend: true } } }))
mock.module('@/lib/hooks/useCloudCatalogQueries', () => ({ useCloudMachinesQuery: () => ({ queryKey: ['machines'], queryFn: () => [] }) }))
mock.module('@/lib/api/machineBridge', () => ({
  machineBridgeQuery: (scope) => ({
    queryKey: ['bridge', scope.account],
    queryFn: () => ({ device_id: 'mac', connected: false, config: { enabled: true, display_name: `Mac in ${scope.account}`, grants: [], allow_exec: false } }),
  }),
  machineBridgeMutation: () => ({ mutationFn: async () => {} }),
  isMachineBridgeUnavailable: () => false,
}))

test('switching workspace shows only that workspace’s sharing switches', async () => {
  const { act, createElement: h } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
  const { ToastProvider } = await import('@/components/ui/toast')
  const { ConnectedMachinesSettings } = await import('./ConnectedMachinesSettings')

  const host = document.createElement('div')
  fakeBody.appendChild(host)
  const root = createRoot(host)
  const client = new QueryClient()
  const show = async () => {
    await act(async () => root.render(h(QueryClientProvider, { client }, h(ToastProvider, null, h(ConnectedMachinesSettings)))))
    await act(async () => new Promise((resolve) => setTimeout(resolve, 20)))
  }
  const switches = () => host.all().filter((el) => el.getAttribute('aria-label') === 'Share this machine')

  await show()
  expect(switches()).toHaveLength(1)
  workspace = 'second'
  await show()
  expect(switches()).toHaveLength(1)
  await act(async () => root.unmount())
  host.parentNode.removeChild(host)
})
