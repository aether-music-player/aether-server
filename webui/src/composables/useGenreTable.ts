import { computed, toValue } from 'vue'
import type { MaybeRefOrGetter } from 'vue'
import { useGenres } from '@/composables/useSubsonicQueries'
import { useListFilter } from '@/composables/useListFilter'
import type { MatchFields } from '@/composables/useListFilter'
import type { Genre } from '@/types/subsonic'

/** What a genre is matched on by the header filter bar: its name, as its card shows. */
export const GENRE_MATCH_FIELDS: MatchFields<Genre> = (g) => [g.value]

/**
 * The genres for the Genres view's grid and list, narrowed by `q` (the header
 * filter text). Each carries an `id` — its name — as `VirtualCardGrid` keys
 * items by id. `total` is the count shown, `unfilteredTotal` the count before
 * the filter, `filtering` whether it narrows anything; `GenresView` reads the
 * same function for its "N of M" summary.
 */
export function useGenreTable(q?: MaybeRefOrGetter<string | undefined>) {
    const query = useGenres()

    // Filters the genres as fetched (the fold cache keys on them), then keys
    // the kept ones for the grid.
    const filtered = useListFilter(
        () => query.data.value ?? [],
        () => toValue(q),
        GENRE_MATCH_FIELDS
    )

    return {
        total: filtered.total,
        unfilteredTotal: filtered.unfilteredTotal,
        filtering: filtered.active,
        items: computed(() => filtered.items.value.map((g) => ({ ...g, id: g.value }))),
        isLoading: query.isLoading,
        error: query.error
    }
}
