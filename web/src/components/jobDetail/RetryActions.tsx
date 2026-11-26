import type { RetryStage } from '../../api/types'
import { Button } from '../ui/Button'
import { primaryRetry, retryLabels } from './retryLabels'

interface Props {
  /** The retries the daemon offers, in order. */
  stages: RetryStage[]
  disabled: boolean
  onRetry: (stage: RetryStage) => void
}

/** One button per offered retry; the last one, which redoes the least, is primary. */
export function RetryActions({ stages, disabled, onRetry }: Props) {
  const primary = primaryRetry(stages)
  return stages.map((stage) => (
    <Button
      key={stage}
      size="sm"
      variant={stage === primary ? 'primary' : 'secondary'}
      icon="retry"
      disabled={disabled}
      onClick={() => {
        onRetry(stage)
      }}
    >
      {retryLabels[stage]}
    </Button>
  ))
}
