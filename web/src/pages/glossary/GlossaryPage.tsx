// The glossary page: the wording rules, then one table per category with the spelling, Chinese name, full name,
// meaning and how optdesk uses the term. Every text is the payload's; nothing is computed here.
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { page } from '@/shell/page'
import { validate, type Payload } from '@/types/glossary_page'

type Group = Payload['groups'][number]

function GroupTable({ group }: { group: Group }) {
  return (
    <section aria-label={group.category} data-glossary-group={group.category}>
      <h2 className="text-lg font-semibold">{group.category}</h2>
      <Table className="mt-2">
        <TableHeader>
          <TableRow>
            <TableHead>写法</TableHead>
            <TableHead>中文</TableHead>
            <TableHead>全称</TableHead>
            <TableHead>含义</TableHead>
            <TableHead>我们怎么用</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {group.terms.map((t) => (
            <TableRow key={t.term}>
              <TableCell className="font-medium">{t.term}</TableCell>
              <TableCell>{t.zh}</TableCell>
              <TableCell>{t.full}</TableCell>
              <TableCell className="whitespace-normal">{t.meaning}</TableCell>
              <TableCell className="whitespace-normal">{t.usage}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </section>
  )
}

export function GlossaryPage({ payload }: { payload: Payload }) {
  return (
    <div className="min-w-0 space-y-6" data-page="glossary">
      <header>
        <h1 className="text-2xl font-semibold">{payload.title}</h1>
        <ul className="mt-2 list-disc pl-5 text-sm text-muted-foreground">
          {payload.rules.map((rule) => (
            <li key={rule} data-glossary-rule>
              {rule}
            </li>
          ))}
        </ul>
      </header>
      {payload.groups.map((group) => (
        <GroupTable key={group.category} group={group} />
      ))}
    </div>
  )
}

export const registration = {
  schema: 'glossary_page',
  page: page<Payload>(validate, GlossaryPage),
}
