import { Button } from '../../components/ui/Button'
import { Actions, quietLink, SoloHeading } from './SoloLayout'

export function WelcomeStep({ onStart, onSkip }: { onStart: () => void; onSkip: () => void }) {
  return (
    <section>
      <SoloHeading title="Downstream needs a news server to download from, and an indexer to search.">
        Both take a minute. You can add more of each later in Settings.
      </SoloHeading>
      <Actions>
        <Button variant="primary" onClick={onStart} autoFocus>
          Set up
        </Button>
        <button type="button" className={quietLink} onClick={onSkip}>
          Skip for now
        </button>
      </Actions>
    </section>
  )
}
