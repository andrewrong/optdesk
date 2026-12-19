// The mini line of an evidence card: the vm's spark points, drawn at a fixed size with no axes.
import { Line, LineChart } from 'recharts'
import { pts } from './points'

export function Spark({ points }: { points: readonly unknown[] }) {
  const data = pts(points).map(([day, value]) => ({ day, value }))
  return (
    <LineChart width={160} height={36} data={data} data-spark>
      <Line dataKey="value" stroke="var(--foreground)" strokeWidth={1.5} dot={false} isAnimationActive={false} />
    </LineChart>
  )
}
