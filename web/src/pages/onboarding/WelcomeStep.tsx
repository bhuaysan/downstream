import { Button } from '../../components/ui/Button'
import { Actions, quietLink, SoloHeading } from './SoloLayout'

interface Props {
  onStart: () => void
  /** Missing on a fresh install: nothing can be used before the Login step. */
  onSkip?: () => void
}

export function WelcomeStep({ onStart, onSkip }: Props) {
  return (
    <section>
      <SoloHeading title="Downstream needs a news server to download from, and an indexer to search.">
        Both take a minute. You can add more of each later in Settings.
      </SoloHeading>
      <Actions>
        <Button variant="primary" onClick={onStart} autoFocus>
          Set up
        </Button>
        {onSkip && (
          <button type="button" className={quietLink} onClick={onSkip}>
            Skip for now
          </button>
        )}
      </Actions>
    </section>
  )
}
