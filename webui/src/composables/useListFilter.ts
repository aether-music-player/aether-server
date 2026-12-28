import { computed, getCurrentScope, onScopeDispose, ref, toValue, watch } from 'vue'
import type { ComputedRef, MaybeRefOrGetter, WritableComputedRef } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { foldFields, foldText, matchesFolded } from '@/lib/textFilter'
import type { AlbumLetter } from '@/types/subsonic'

/**
 * The text an item is matched on: what its card shows (a name, plus the album
 * artist on an album). Define it once, as a module constant next to the source
 * that lists the items, so the header's count and the body's list fold the same
 * fields through the same cache entry.
 */
export type MatchFields<T> = (item: T) => (string | null | undefined)[]

// Each item's folded fields, per field definition: folded once per list load
// (a refetch brings new item objects), not on every keystroke, and shared by
// every consumer of the same items — the header's count and the body's list.
const foldCache = new WeakMap<MatchFields<never>, WeakMap<object, string>>()

function foldedFieldsOf<T extends object>(item: T, fields: MatchFields<T>): string {
    let perItem = foldCache.get(fields as MatchFields<never>)
    if (!perItem) {
        perItem = new WeakMap()
        foldCache.set(fields as MatchFields<never>, perItem)
    }
    let folded = perItem.get(item)
    if (folded === undefined) {
        folded = foldFields(...fields(item))
        perItem.set(item, folded)
    }
    return folded
}

/**
 * Recounts the alphabet rail over the kept items. Each item keeps the bucket the
 * server put it in (the ranges in `letters`): the server keeps letters such as É
 * or Б as buckets of their own, which a client-side fold would rename. A bucket
 * that reappears later merges into its first range, as `deriveLetterIndex` does.
 */
function recountLetters(letters: readonly AlbumLetter[], keptIndexes: number[]): AlbumLetter[] {
    if (letters.length === 0) return []
    const bucketAt = new Map<number, string>()
    for (const l of letters) {
        for (let i = l.offset; i < l.offset + l.count; i++) bucketAt.set(i, l.name)
    }
    const out: AlbumLetter[] = []
    const indexByName = new Map<string, number>()
    keptIndexes.forEach((original, offset) => {
        const name = bucketAt.get(original)
        if (name === undefined) return
        const at = indexByName.get(name)
        if (at !== undefined) {
            out[at].count += 1
            return
        }
        indexByName.set(name, out.length)
        out.push({ name, offset, count: 1 })
    })
    return out
}

/**
 * Narrows a list that arrives whole to the items matching the filter text `q`
 * (`lib/textFilter`: folded, substring, any field). Used by every list the header
 * filter bar narrows, by the view (for the "N of M" summary) and by the body
 * alike, so the two cannot drift.
 *
 * - `items`: the filtered list; the input itself while `q` is blank.
 * - `total` / `unfilteredTotal`: the counts after and before the filter.
 * - `letters`: the alphabet rail recounted over the kept items (see
 *   `recountLetters`); the input `letters` while `q` is blank.
 * - `active`: whether `q` narrows anything (non-blank once folded).
 */
export function useListFilter<T extends object>(
    items: MaybeRefOrGetter<readonly T[]>,
    q: MaybeRefOrGetter<string | undefined>,
    fields: MatchFields<T>,
    letters?: MaybeRefOrGetter<readonly AlbumLetter[] | undefined>
) {
    const foldedQuery = computed(() => foldText(toValue(q)))
    const active = computed(() => foldedQuery.value !== '')

    // The indexes of the kept items in the input list, for the rail's recount.
    const kept = computed<number[] | null>(() => {
        if (!active.value) return null
        const query = foldedQuery.value
        const out: number[] = []
        toValue(items).forEach((item, i) => {
            if (matchesFolded(foldedFieldsOf(item, fields), query)) out.push(i)
        })
        return out
    })

    const filtered = computed<T[]>(() => {
        const all = toValue(items)
        const idx = kept.value
        return idx === null ? [...all] : idx.map((i) => all[i])
    })

    return {
        items: filtered,
        total: computed(() => filtered.value.length),
        unfilteredTotal: computed(() => toValue(items).length),
        letters: computed<AlbumLetter[]>(() => {
            const given = toValue(letters) ?? []
            const idx = kept.value
            return idx === null ? [...given] : recountLetters(given, idx)
        }),
        active
    }
}

/**
 * A list view's count summary: "12 artists", or "3 of 12 artists" while a filter
 * narrows the list — shown even at "0 of 12", so a filter that matches nothing
 * still says what it narrowed. The unit is pluralised by the whole list's size.
 * Empty when there is nothing to count, so the scaffold omits it.
 */
export function countSummary(
    shown: number,
    of: number,
    filtering: boolean,
    one: string,
    many: string
): string {
    if (of === 0) return ''
    const unit = of === 1 ? one : many
    return filtering ? `${shown} of ${of} ${unit}` : `${of} ${unit}`
}

/** How long typing must pause before the filter text is written to `?q=`. */
export const QUERY_TEXT_DEBOUNCE_MS = 150

/**
 * The header filter text, kept in `?q=` like every other list filter, so a
 * reload or a shared link keeps it.
 *
 * - `text`: the field's model. It follows every keystroke (the list filters on
 *   it), while the `router.replace` of `?q=` waits for typing to pause, so URL
 *   writes never fight the caret or an IME composition.
 * - `applied`: the text as it stands in the URL — the debounced value, for
 *   whatever should change once per typing pause rather than per keystroke.
 * - `clear()`: empties the text and drops `?q=` at once.
 * - `discard()`: empties the text and drops a pending write, leaving the URL
 *   alone — for a host that drops `?q=` in a navigation of its own, which a
 *   late write would otherwise undo.
 *
 * A view reused across routes (Library switching views) gets its text back from
 * the new route, and a write still pending for the old one is dropped.
 */
export function useQueryText(): {
    text: WritableComputedRef<string>
    applied: ComputedRef<string>
    clear: () => void
    discard: () => void
} {
    const route = useRoute()
    const router = useRouter()

    const applied = computed(() => (typeof route.query.q === 'string' ? route.query.q : ''))
    const local = ref(applied.value)

    let timer: ReturnType<typeof setTimeout> | undefined
    // The value of our own latest write until the URL shows it: the URL catching
    // up with it must not undo what was typed since.
    let written: string | null = null

    function cancel(): void {
        if (timer !== undefined) clearTimeout(timer)
        timer = undefined
    }

    function write(value: string): void {
        // The URL already reads `value`, and no write of ours is in flight to
        // change it after us. One that is would land later and win, so it is
        // overridden even when the URL looks right.
        if (value === applied.value && written === null) return
        written = value
        const query = { ...route.query }
        if (value) query.q = value
        else delete query.q
        void router.replace({ query })
    }

    // Another route: whatever was pending belonged to the old one.
    watch(
        () => route.path,
        () => {
            cancel()
            written = null
            local.value = applied.value
        }
    )
    watch(applied, (value) => {
        if (written !== null && value === written) {
            written = null
            return
        }
        cancel()
        written = null
        local.value = value
    })

    if (getCurrentScope()) onScopeDispose(cancel)

    const text = computed<string>({
        get: () => local.value,
        set: (value) => {
            local.value = value
            cancel()
            timer = setTimeout(() => {
                timer = undefined
                write(value)
            }, QUERY_TEXT_DEBOUNCE_MS)
        }
    })

    function clear(): void {
        cancel()
        local.value = ''
        write('')
    }

    function discard(): void {
        cancel()
        local.value = ''
    }

    return { text, applied, clear, discard }
}
