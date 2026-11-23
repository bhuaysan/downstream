import { Button } from '../../components/ui/Button'
import { StepHeading } from './parts'

export function WelcomeStep({ onStart, onSkip }: { onStart: () => void; onSkip: () => void }) {
  return (
    <div className="flex flex-col gap-6">
      <StepHeading title="Welcome to Downstream">
        Downstream needs a news server to download from, and an indexer to search. Setting both up
        takes a few minutes. You can add NZB files by hand without an indexer.
      </StepHeading>
      <div className="flex items-center gap-3">
        <Button variant="primary" shortcut="⏎" onClick={onStart} autoFocus>
          Set up
        </Button>
        <Button variant="ghost" onClick={onSkip}>
          Skip for now
        </Button>
      </div>
    </div>
  )
}
