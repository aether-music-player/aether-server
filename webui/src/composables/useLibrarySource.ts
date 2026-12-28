import { computed, toValue } from 'vue'
import type { Ref, ComputedRef, MaybeRefOrGetter } from 'vue'
import { useAlbumIndex } from '@/composables/useAlbumIndex'
import { useAlbumTable } from '@/composables/useAlbumTable'
import { useArtistTable } from '@/composables/useArtistTable'
import { useGroupingTable } from '@/composables/useGroupingTable'
import { useStarredAlbums, useStarredArtists } from '@/composables/useStarred'
import { useListFilter } from '@/composables/useListFilter'
import type { MatchFields } from '@/composables/useListFilter'
import { foldText } from '@/lib/textFilter'
import type { Album, AlbumLetter, Artist, Grouping } from '@/types/subsonic'

/**
 * What each library item is matched on by the header filter bar: what its card
 * shows — the name, plus the album artist on an album. A grouping card shows no
 * artist, so a grouping matches on its name only.
 */
export const ALBUM_MATCH_FIELDS: MatchFields<Album> = (a) => [a.name, a.artist]
export const ARTIST_MATCH_FIELDS: MatchFields<Artist> = (a) => [a.name]
export const GROUPING_MATCH_FIELDS: MatchFields<Grouping> = (g) => [g.name]

/**
 * The options every library source takes:
 * - `q`: the header filter text, live (every keystroke); narrows the list in
 *   the browser.
 * - `appliedQ`: the same text as applied to `?q=` (once typing pauses). Only the
 *   paged album list reads it: the server narrows that list (albumTextFilter),
 *   and a request per pause rather than per keystroke is enough. Pass it only
 *   when the server advertises the extension.
 * - `enabled`: whether to fetch at all (default: yes). The header reads the same
 *   source as the body for its "N of M" summary, gated on its view being shown.
 */
export interface LibrarySourceOptions {
    q?: MaybeRefOrGetter<string | undefined>
    appliedQ?: MaybeRefOrGetter<string | undefined>
    enabled?: MaybeRefOrGetter<boolean>
}

/**
 * The filter text as sent to the server: runs of whitespace collapsed and the
 * ends trimmed, as the browser's fold does (`lib/textFilter`), so the two modes
 * read a text alike; undefined when nothing is left, which is no filter. A text
 * with no letter, no digit and no printable ASCII character is no filter either
 * (`★`): the server's fold (unidecode) keeps ASCII punctuation (`?`, `!!!`) but
 * drops such symbols, leaving nothing to filter by, and the summary must not
 * read "N of N". A symbol unidecode transliterates (`→` to "-") is dropped here.
 */
function serverQueryText(text: string | undefined): string | undefined {
    const collapsed = (text ?? '').replace(/\s+/g, ' ').trim()
    const kept = /[\x21-\x7e]/.test(collapsed) || /[\p{L}\p{N}]/u.test(foldText(collapsed))
    return kept ? collapsed : undefined
}

/**
 * Picks the album/artist data source for the library views: the full library
 * (`useAlbumTable` / `useArtistTable`) or just the favorites (`getStarred2`).
 *
 * Both sources are instantiated, each gated on `enabled` so only the active one
 * issues requests — composables cannot be called conditionally, and swapping the
 * source must not cost a request for the one nobody is looking at. Flipping the
 * toggle back finds the previous source's data still in the query cache.
 *
 * The returned shape is the union both sources already share, so the grid/list
 * components render either without a branch. `ensureRange` is the one asymmetry:
 * favorites arrive whole (getStarred2 is unpaginated), so it becomes a no-op and
 * the hosts' lazy-load hooks harmlessly call it.
 *
 * The favorites, which arrive whole, are narrowed in the browser by the live
 * `q`. The full album list is paged, so the server narrows it, by `appliedQ`;
 * its unfiltered size comes from a second index without the text — the entry
 * the unfiltered view reads too. `total` is the count shown (after the filter),
 * `unfilteredTotal` the count before it, and `filtering` whether the filter
 * narrows anything.
 */
export function useAlbumSource(
    folderId: Ref<number | undefined> | ComputedRef<number | undefined>,
    favoritesOnly: Ref<boolean> | ComputedRef<boolean>,
    releaseType?: MaybeRefOrGetter<string | undefined>,
    options?: LibrarySourceOptions
) {
    const enabled = computed(() => toValue(options?.enabled) ?? true)
    const tableEnabled = computed(() => enabled.value && !favoritesOnly.value)
    const serverQ = computed(() => serverQueryText(toValue(options?.appliedQ)))
    const serverFiltering = computed(() => !favoritesOnly.value && serverQ.value !== undefined)
    const table = useAlbumTable(
        folderId,
        { enabled: tableEnabled },
        releaseType,
        () => (favoritesOnly.value ? undefined : serverQ.value)
    )
    const unfiltered = useAlbumIndex(
        folderId,
        { enabled: computed(() => tableEnabled.value && serverFiltering.value) },
        releaseType
    )
    const starred = useStarredAlbums(folderId, {
        enabled: computed(() => enabled.value && favoritesOnly.value)
    })
    const filtered = useListFilter(
        starred.items,
        () => (favoritesOnly.value ? toValue(options?.q) : ''),
        ALBUM_MATCH_FIELDS,
        starred.letters
    )

    return {
        total: computed(() => {
            if (!favoritesOnly.value) return table.total.value
            return filtered.active.value ? filtered.total.value : starred.total.value
        }),
        unfilteredTotal: computed(() => {
            if (favoritesOnly.value) return starred.total.value
            return serverFiltering.value ? unfiltered.total.value : table.total.value
        }),
        filtering: computed(() =>
            favoritesOnly.value ? filtered.active.value : serverFiltering.value
        ),
        letters: computed<AlbumLetter[]>(() =>
            favoritesOnly.value ? filtered.letters.value : table.letters.value
        ),
        items: computed<(Album | undefined)[]>(() =>
            favoritesOnly.value ? filtered.items.value : table.items.value
        ),
        // Filtering, the body tells "no albums" from "no matches" by the
        // unfiltered count, so it waits for that index too.
        isLoading: computed(() => {
            if (favoritesOnly.value) return starred.isLoading.value
            return (
                table.isLoading.value || (serverFiltering.value && unfiltered.isLoading.value)
            )
        }),
        error: computed(() => {
            if (favoritesOnly.value) return starred.error.value
            return table.error.value ?? (serverFiltering.value ? unfiltered.error.value : null)
        }),
        ensureRange: async (first: number, last: number): Promise<void> => {
            if (favoritesOnly.value) return
            await table.ensureRange(first, last)
        }
    }
}

export function useArtistSource(
    folderId: Ref<number | undefined> | ComputedRef<number | undefined>,
    favoritesOnly: Ref<boolean> | ComputedRef<boolean>,
    options?: LibrarySourceOptions
) {
    const enabled = computed(() => toValue(options?.enabled) ?? true)
    const table = useArtistTable(folderId, {
        enabled: computed(() => enabled.value && !favoritesOnly.value)
    })
    const starred = useStarredArtists(folderId, {
        enabled: computed(() => enabled.value && favoritesOnly.value)
    })

    const active = computed(() => (favoritesOnly.value ? starred : table))
    const filtered = useListFilter(
        () => active.value.items.value,
        () => toValue(options?.q),
        ARTIST_MATCH_FIELDS,
        () => active.value.letters.value
    )

    return {
        // The index's own total until a filter narrows the list.
        total: computed(() =>
            filtered.active.value ? filtered.total.value : active.value.total.value
        ),
        unfilteredTotal: computed(() => active.value.total.value),
        filtering: filtered.active,
        letters: filtered.letters,
        items: filtered.items,
        isLoading: computed(() => active.value.isLoading.value),
        error: computed(() => active.value.error.value)
    }
}

/** The groupings index (`useGroupingTable`), narrowed by the filter text. */
export function useGroupingSource(
    folderId: Ref<number | undefined> | ComputedRef<number | undefined>,
    options?: LibrarySourceOptions
) {
    const table = useGroupingTable(folderId, { enabled: () => toValue(options?.enabled) ?? true })
    const filtered = useListFilter(
        table.items,
        () => toValue(options?.q),
        GROUPING_MATCH_FIELDS,
        table.letters
    )

    return {
        total: computed(() => (filtered.active.value ? filtered.total.value : table.total.value)),
        unfilteredTotal: table.total,
        filtering: filtered.active,
        letters: filtered.letters,
        items: filtered.items,
        isLoading: table.isLoading,
        error: table.error
    }
}
