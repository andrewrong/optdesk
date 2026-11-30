// The option candidates page payload: the generated v2 type of contracts/schemas/page.option_candidates_page.v2.json
// (R-optdesk-23: the rows of the tier views point into badge_defs and field_defs; v1 is no longer served). The
// structural check of a payload (an object with a supported `schema_version`) is the shared placeholder until the generated
// validators land.
import type { OptionCandidatesPage } from '@/generated/option_candidates_page.v2'
import { placeholderValidate, type Gap, type Result as Checked } from './placeholder.ts'

export type { Gap }
export const SUPPORTED_VERSIONS = [2] as const
export type Payload = OptionCandidatesPage
export type Result = Checked<Payload>

export const validate = placeholderValidate<Payload>(SUPPORTED_VERSIONS)

// One entry of `name_outcomes`: a Japanese name with no candidate row, its outcome, its text and its counts.
export type NameOutcome = NonNullable<Payload['groups'][number]['name_outcomes']>[number]
