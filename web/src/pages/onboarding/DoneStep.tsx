import { Link, useNavigate } from '@tanstack/react-router'

import { useIndexers, usePaths } from '../../api/queries'
import { Button } from '../../components/ui/Button'
import { StepHeading } from './parts'

const link = 'text-fg underline decoration-line-strong underline-offset-2 hover:decoration-fg'

export function DoneStep() {
  const navigate = useNavigate()
  const { data: indexers } = useIndexers()
  const { data: paths } = usePaths()
  const hasIndexer = (indexers?.length ?? 0) > 0

  return (
    <div className="flex flex-col gap-6">
      <StepHeading title="You're set up">
        {hasIndexer
          ? 'Search for a release and grab it to start your first download.'
          : 'Without an indexer there is no search. Add an NZB file in the queue, and add an indexer later in Settings.'}
      </StepHeading>
      <div className="flex flex-col gap-2 text-sm text-muted">
        <p>
          {paths ? (
            <>
              Finished downloads go to{' '}
              <span className="font-mono break-all text-fg">{paths.completed.path}</span>.
            </>
          ) : (
            'Finished downloads go to the completed folder.'
          )}{' '}
          <Link to="/settings/$section" params={{ section: 'paths' }} className={link}>
            Change this in Settings › Paths
          </Link>
          .
        </p>
        <p>
          Downloads are sorted by category.{' '}
          <Link to="/settings/$section" params={{ section: 'categories' }} className={link}>
            Review categories in Settings › Categories
          </Link>
          .
        </p>
      </div>
      <div>
        <Button
          variant="primary"
          autoFocus
          onClick={() => void navigate({ to: hasIndexer ? '/' : '/queue' })}
        >
          {hasIndexer ? 'Start searching' : 'Go to the queue'}
        </Button>
      </div>
    </div>
  )
}
