import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { ComparisonView } from '@/components/compare/ComparisonView'

export const Route = createFileRoute('/compare/$compareId')({
  component: ComparePage,
})

function ComparePage() {
  const { compareId } = Route.useParams()
  const navigate = useNavigate()
  return (
    <ComparisonView
      key={compareId}
      compareId={compareId}
      onOpen={(sessionId) => void navigate({ to: '/sessions/$sessionId', params: { sessionId } })}
    />
  )
}
