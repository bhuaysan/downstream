import type { IndexerTestResult, ServerTestResult } from '../../api/types'
import { CapsPreview } from './CapsPreview'
import { isPartial } from './serverForm'
import { TestResult } from './TestResult'

// What a connection test or an indexer test says, shared by the settings
// editors and the first-run steps. The daemon's message is shown as it is:
// it already says what failed and what to check.

export function ServerTestOutcome({
  result,
  configured,
}: {
  result: ServerTestResult
  /** The connection count the test asked for. */
  configured: number
}) {
  const partial = isPartial(result, configured)
  return (
    <TestResult tone={result.ok ? (partial ? 'warn' : 'ok') : 'failed'}>
      <span>{result.message}</span>
      {partial && (
        <span className="text-mute">
          Downloads still work. Lower Connections to what your provider&apos;s plan allows.
        </span>
      )}
    </TestResult>
  )
}

export function IndexerTestOutcome({ result }: { result: IndexerTestResult }) {
  return (
    <TestResult tone={result.ok ? 'ok' : 'failed'}>
      <span>{result.message}</span>
      {result.ok && result.caps && <CapsPreview caps={result.caps} />}
    </TestResult>
  )
}

/** A test that could not run, for example because the daemon rejected the input. */
export function TestRunError({ message }: { message: string }) {
  return (
    <TestResult tone="failed">
      <span>The test could not run: {message}</span>
    </TestResult>
  )
}
