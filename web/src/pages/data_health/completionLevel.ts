// The classes of a level of the completion block: the dot of a row, the square of a day and the words.
import type { Payload } from '@/types/data_health_page'

export type Level = NonNullable<Payload['completion']>['level']

export const DOT: Record<Level, string> = { ok: 'bg-success', warn: 'bg-warn-fill', down: 'bg-down' }
export const SQUARE: Record<Level, string> = { ok: 'bg-ok-fill', warn: 'bg-warn-fill', down: 'bg-down' }
export const WORDS: Record<Level, string> = { ok: 'text-muted-foreground', warn: 'text-warn', down: 'text-down' }
