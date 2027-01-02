import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { comparisonsQuery } from './api'

/** For the page of a thread: the way back to the comparison it belongs to. */
export function ComparisonLink({ sessionId }: { sessionId: string }) {
  const id = useQuery(comparisonsQuery(sessionId)).data?.[0]?.id
  return id ? (
    <Link to="/compare/$compareId" params={{ compareId: id }} className="link-line shrink-0 text-[12px] text-ink-2">
      Part of a comparison
    </Link>
  ) : null
}
