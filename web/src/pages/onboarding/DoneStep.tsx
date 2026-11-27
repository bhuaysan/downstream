import { Link } from '@tanstack/react-router'

import { useIndexers, usePaths } from '../../api/queries'
import { buttonClasses } from '../../components/ui/buttonClasses'
import { Actions, SoloHeading } from './SoloLayout'

const inline = 'rounded-part text-ink underline decoration-hair underline-offset-[3px] hover:decoration-current'

export function DoneStep() {
  const { data: indexers } = useIndexers()
  const { data: paths } = usePaths()
  const hasIndexer = (indexers?.length ?? 0) > 0

  return (
    <section>
      <SoloHeading title="Downstream is ready">
        {paths ? (
          <>
            Finished downloads go to <span className="break-all text-ink">{paths.completed.path}</span>
            , in one folder per category.
          </>
        ) : (
          'Finished downloads go to the completed folder, in one folder per category.'
        )}{' '}
        You can change that in{' '}
        <Link
          to="/settings/$section"
          params={{ section: 'paths' }}
          className={inline}
        >
          Settings, under Paths
        </Link>
        .
      </SoloHeading>
      {!hasIndexer && (
        <p className="max-w-[60ch] text-small text-mute">
          Without an indexer there is no search. Add NZB files in the queue for now, and an indexer
          later in Settings.
        </p>
      )}
      <Actions>
        {hasIndexer ? (
          <>
            <Link to="/" className={buttonClasses('primary')}>
              Go to Search
            </Link>
            <Link to="/queue" className={buttonClasses('outline')}>
              Open the queue
            </Link>
          </>
        ) : (
          <Link to="/queue" className={buttonClasses('primary')}>
            Open the queue
          </Link>
        )}
      </Actions>
    </section>
  )
}
