// The syntax list under the query field: the operators people use most, as
// in the prototype. The full grammar is in docs/search-syntax.md. Picking an
// example adds it to the query.
const examples: [string, string][] = [
  ['res:1080p', 'Resolution: 480p, 576p, 720p, 1080p, 2160p'],
  ['-hevc', 'Leave out releases with this word'],
  ['size:<8gb', 'Smaller (or > larger) than a size, or 1gb-4gb'],
  ['source:bluray', 'Source: remux, bluray, web-dl, webrip, hdtv'],
  ['codec:h265', 'Codec: h264, h265, av1, xvid, mpeg2, vc1'],
  ['s02e03', 'Season and episode, or s02 for a season'],
  ['cat:tv', 'Category, by its name in Settings'],
  ['"exact words"', 'Words in this order'],
  ['hdr:dv', 'HDR: dv, hdr10+, hdr10, hdr, hlg'],
  ['audio:atmos', 'Audio: aac, ac3, eac3, dts, truehd, atmos'],
  ['age:<7d', 'Posted within (or > before) h, d, w, m or y'],
]

export const syntaxListId = 'search-syntax'

interface Props {
  onInsert: (text: string) => void
  /** An indexer's operator value for the indexer: example (opnorm of its name). */
  indexer: string
}

export function SyntaxList({ onInsert, indexer }: Props) {
  const rows: [string, string][] = [...examples]
  rows.splice(6, 0, [`indexer:${indexer}`, 'Ask only these indexers'])
  return (
    <dl
      id={syntaxListId}
      aria-label="Search syntax"
      className="grid grid-cols-3 gap-x-8 gap-y-1.5 rounded-surface bg-deep px-5 py-4 text-small max-[1099px]:grid-cols-2 max-[759px]:grid-cols-1"
    >
      {rows.map(([example, text]) => (
        <div key={example}>
          <dt>
            <button
              type="button"
              onClick={() => {
                onInsert(example)
              }}
              aria-label={`Add ${example} to the query`}
              className="rounded-part text-ink underline decoration-transparent underline-offset-3 hover:decoration-current"
            >
              {example}
            </button>
          </dt>
          <dd className="mb-1.5 text-mute">{text}</dd>
        </div>
      ))}
    </dl>
  )
}
