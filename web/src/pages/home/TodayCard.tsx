// The "today" card of the home page: what to handle now. Every string and link comes from the payload; act items first.
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import type { Today } from '@/generated/home_page.v3'

export function TodayCard({ today }: { today: Today }) {
  const items = [...today.items.filter((i) => i.severity === 'act'), ...today.items.filter((i) => i.severity !== 'act')]
  return (
    <Card data-home-today>
      <CardHeader>
        <CardTitle>{today.title}</CardTitle>
        {today.text ? <p className="text-sm text-muted-foreground">{today.text}</p> : null}
      </CardHeader>
      <CardContent className="space-y-3">
        {items.map((item, index) => (
          <div key={`${index}-${item.href}`} data-today-item data-severity={item.severity}>
            <Alert variant={item.severity === 'act' ? 'destructive' : 'warn'}>
              <AlertTitle>
                <a href={item.href} className="underline underline-offset-4">
                  {item.title}
                </a>
              </AlertTitle>
              <AlertDescription>{item.text}</AlertDescription>
            </Alert>
          </div>
        ))}
        <div data-today-decide className="space-y-1 text-sm">
          <div className="font-medium">{today.decide.title}</div>
          <ul className="space-y-1">
            {today.decide.rows.map((row, index) => (
              <li key={`${index}-${row.href}`}>
                <a href={row.href} className="underline underline-offset-4">
                  {row.text}
                </a>
              </li>
            ))}
          </ul>
          {today.decide.more_text ? <div className="text-muted-foreground">{today.decide.more_text}</div> : null}
        </div>
        {today.data_line ? (
          <div data-today-data className="text-sm">
            <a href={today.data_line.href} className="underline underline-offset-4">
              {today.data_line.text}
            </a>
          </div>
        ) : null}
      </CardContent>
    </Card>
  )
}
