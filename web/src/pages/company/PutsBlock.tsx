// Which put to sell: at most three contracts, the one that takes the stock inside the buy zone first.
import type { Puts } from '@/generated/company_page.v1'
import { BlockLink, Section } from './Section'

const cell = 'border-t border-border px-1.5 py-2.5 whitespace-nowrap first:text-left'

export function PutsBlock({ puts }: { puts: Puts }) {
  return (
    <Section name="puts" title={puts.title} sentence={puts.sentence} reason={puts.reason}>
      {puts.rows.length === 0 ? null : (
        <div className="overflow-x-auto">
          <table className="w-full border-collapse text-right text-sm">
            <thead>
              <tr>
                {puts.columns.map((c, i) => (
                  <th
                    key={c}
                    className={`px-1.5 py-2.5 text-xs font-medium whitespace-nowrap text-muted-foreground ${
                      i === 0 || i === puts.columns.length - 1 ? 'text-left' : ''
                    }`}
                  >
                    {c}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {puts.rows.map((r) => (
                <tr key={r.contract} data-put={r.contract}>
                  <td className={cell}>
                    {r.contract}
                    {r.mark ? <span className="ml-1.5 rounded bg-warn/10 px-1.5 text-xs text-warn">{r.mark}</span> : null}
                  </td>
                  <td className={cell}>{r.premium}</td>
                  <td className={cell}>{r.yield}</td>
                  <td className={cell}>{r.below}</td>
                  <td className={`${cell} text-left ${r.tone === 'good' ? 'font-semibold text-success' : ''}`}>{r.zone}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {puts.footnote ? <div className="text-sm text-muted-foreground">{puts.footnote}</div> : null}
      <BlockLink link={puts.link} />
    </Section>
  )
}
