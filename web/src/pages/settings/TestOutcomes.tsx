import type { IndexerTestResult, ServerTestResult } from '../../api/types'
import { CapsPreview } from './CapsPreview'
import { indexerTestText } from './indexerForm'
import { serverTestText, type ServerDraft } from './serverForm'
import { TestResult } from './TestResult'

// What a connection test or an indexer test says, shared by the settings
// drawers and the first-run steps.

export function ServerTestOutcome({
  result,
  draft,
}: {
  result: ServerTestResult
  draft: ServerDraft
}) {
  return (
    <TestResult ok={result.ok}>
      {result.ok ? (
        <>
          <p className="font-medium">
            Works. {result.connections ?? 0} connections could be opened.
          </p>
          {result.connections !== null && result.connections < Number(draft.connections) && (
            <p className="text-muted">
              You asked for {draft.connections}. Lower Connections to what the server allows.
            </p>
          )}
        </>
      ) : (
        <p>{serverTestText(result, draft)}</p>
      )}
    </TestResult>
  )
}

export function IndexerTestOutcome({ result, name }: { result: IndexerTestResult; name: string }) {
  return (
    <TestResult ok={result.ok}>
      {result.ok && result.caps ? (
        <>
          <p className="font-medium">Works.</p>
          <CapsPreview caps={result.caps} />
        </>
      ) : (
        <p>{indexerTestText(result, name)}</p>
      )}
    </TestResult>
  )
}
