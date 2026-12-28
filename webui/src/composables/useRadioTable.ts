import { computed, toValue } from 'vue'
import type { MaybeRefOrGetter } from 'vue'
import { useRadioStations } from '@/composables/useSubsonicQueries'
import { useListFilter } from '@/composables/useListFilter'
import type { MatchFields } from '@/composables/useListFilter'
import type { InternetRadioStation } from '@/types/subsonic'

/** What a station is matched on by the header filter bar: its name, as its card shows. */
export const RADIO_MATCH_FIELDS: MatchFields<InternetRadioStation> = (s) => [s.name]

/**
 * Presentation-side view of the internet radio stations, shaped like
 * `useArtistTable` (minus the alphabet `letters`) so the radio grid/list
 * components share the same interface. Stations are sorted by name.
 *
 * `q` (the header filter text) narrows them: `total` is the count shown,
 * `unfilteredTotal` the count before the filter, `filtering` whether it narrows
 * anything. `RadioView` reads the same function for its "N of M" summary.
 */
export function useRadioTable(q?: MaybeRefOrGetter<string | undefined>) {
    const query = useRadioStations()

    const sorted = computed<InternetRadioStation[]>(() =>
        [...(query.data.value ?? [])].sort((a, b) =>
            a.name.localeCompare(b.name, undefined, { sensitivity: 'base' })
        )
    )
    const filtered = useListFilter(sorted, () => toValue(q), RADIO_MATCH_FIELDS)

    return {
        total: filtered.total,
        unfilteredTotal: filtered.unfilteredTotal,
        filtering: filtered.active,
        items: filtered.items,
        isLoading: query.isLoading,
        error: query.error
    }
}
