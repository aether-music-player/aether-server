import { describe, it, expect, vi, beforeEach } from 'vitest'
import { defineComponent, h, ref } from 'vue'
import type { Ref } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { VueQueryPlugin, QueryClient } from '@tanstack/vue-query'

const getAlbumIndex = vi.fn()
const getAlbumList = vi.fn()
const getArtistIndex = vi.fn()
const getStarred = vi.fn()
const getGroupingIndex = vi.fn()
vi.mock('@/lib/api/subsonic', () => ({
    subsonicClient: {
        getAlbumIndex: (...a: unknown[]) => getAlbumIndex(...a),
        getAlbumList: (...a: unknown[]) => getAlbumList(...a),
        getArtistIndex: (...a: unknown[]) => getArtistIndex(...a),
        getStarred: (...a: unknown[]) => getStarred(...a),
        getGroupingIndex: (...a: unknown[]) => getGroupingIndex(...a)
    }
}))

import { useAlbumSource, useArtistSource, useGroupingSource } from '@/composables/useLibrarySource'

function withSources(
    favoritesOnly = ref(false),
    folderId = ref<number | undefined>(1),
    options: { q?: Ref<string>; appliedQ?: Ref<string>; enabled?: Ref<boolean> } = {}
) {
    const captured: {
        albums?: ReturnType<typeof useAlbumSource>
        artists?: ReturnType<typeof useArtistSource>
        groupings?: ReturnType<typeof useGroupingSource>
    } = {}
    const Host = defineComponent({
        setup() {
            captured.albums = useAlbumSource(folderId, favoritesOnly, undefined, options)
            captured.artists = useArtistSource(folderId, favoritesOnly, options)
            captured.groupings = useGroupingSource(folderId, options)
            return () => h('div')
        }
    })
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    mount(Host, { global: { plugins: [[VueQueryPlugin, { queryClient }]] } })
    return captured
}

beforeEach(() => {
    getAlbumIndex.mockReset()
    getAlbumList.mockReset()
    getArtistIndex.mockReset()
    getStarred.mockReset()
    getGroupingIndex.mockReset()

    getGroupingIndex.mockResolvedValue({
        total: 3,
        letters: [
            { name: 'S', offset: 0, count: 2 },
            { name: 'Z', offset: 2, count: 1 }
        ],
        items: [
            { id: 'g1', name: 'Star Wars' },
            { id: 'g2', name: 'Studio Ghibli' },
            { id: 'g3', name: 'Zelda' }
        ]
    })
    getAlbumIndex.mockResolvedValue({ total: 2, index: [{ name: 'A', offset: 0, count: 2 }] })
    getAlbumList.mockResolvedValue([
        { id: 'al1', name: 'All 1' },
        { id: 'al2', name: 'All 2' }
    ])
    getArtistIndex.mockResolvedValue({
        total: 2,
        letters: [{ name: 'A', offset: 0, count: 2 }],
        items: [
            { id: 'ar1', name: 'All Artist 1' },
            { id: 'ar2', name: 'All Artist 2' }
        ]
    })
    getStarred.mockResolvedValue({
        album: [{ id: 'al2', name: 'Fav Album' }],
        artist: [{ id: 'ar2', name: 'Fav Artist' }],
        song: [],
        playlist: []
    })
})

describe('useAlbumSource', () => {
    it('serves the full library and never calls getStarred while the filter is off', async () => {
        const c = withSources(ref(false))
        await vi.waitFor(() => expect(c.albums!.total.value).toBe(2))
        expect(getStarred).not.toHaveBeenCalled()
    })

    it('serves favorites and never calls the library index while the filter is on', async () => {
        const c = withSources(ref(true))
        await vi.waitFor(() => expect(c.albums!.total.value).toBe(1))
        expect(c.albums!.items.value[0]!.name).toBe('Fav Album')
        expect(c.albums!.letters.value).toEqual([{ name: 'F', offset: 0, count: 1 }])
        expect(getAlbumIndex).not.toHaveBeenCalled()
    })

    it('swaps sources when the flag flips, fetching each only on first use', async () => {
        const favoritesOnly = ref(false)
        const c = withSources(favoritesOnly)
        await vi.waitFor(() => expect(c.albums!.total.value).toBe(2))

        favoritesOnly.value = true
        await vi.waitFor(() => expect(c.albums!.total.value).toBe(1))
        expect(getStarred).toHaveBeenCalledTimes(1)

        // Flipping back reads the cached library index rather than refetching.
        favoritesOnly.value = false
        await vi.waitFor(() => expect(c.albums!.total.value).toBe(2))
        expect(getAlbumIndex).toHaveBeenCalledTimes(1)
    })

    it('ensureRange pages the library but is a no-op on favorites (getStarred2 is unpaginated)', async () => {
        const favoritesOnly = ref(false)
        const c = withSources(favoritesOnly)
        await vi.waitFor(() => expect(c.albums!.total.value).toBe(2))

        await c.albums!.ensureRange(0, 1)
        expect(getAlbumList).toHaveBeenCalledTimes(1)

        favoritesOnly.value = true
        await vi.waitFor(() => expect(c.albums!.total.value).toBe(1))
        await c.albums!.ensureRange(0, 1)
        expect(getAlbumList).toHaveBeenCalledTimes(1)
    })
})

describe('useArtistSource', () => {
    it('serves the full artist index while the filter is off', async () => {
        const c = withSources(ref(false))
        await vi.waitFor(() => expect(c.artists!.total.value).toBe(2))
        expect(getStarred).not.toHaveBeenCalled()
    })

    it('serves starred artists with derived letters while the filter is on', async () => {
        const c = withSources(ref(true))
        await vi.waitFor(() => expect(c.artists!.total.value).toBe(1))
        expect(c.artists!.items.value[0].name).toBe('Fav Artist')
        expect(c.artists!.letters.value).toEqual([{ name: 'F', offset: 0, count: 1 }])
        expect(getArtistIndex).not.toHaveBeenCalled()
    })

    it('narrows the artists to the filter text, counting before and after', async () => {
        const q = ref('')
        const c = withSources(ref(false), ref(1), { q })
        await vi.waitFor(() => expect(c.artists!.total.value).toBe(2))
        expect(c.artists!.filtering.value).toBe(false)
        expect(c.artists!.unfilteredTotal.value).toBe(2)

        q.value = 'ARTIST 2'
        expect(c.artists!.filtering.value).toBe(true)
        expect(c.artists!.items.value.map((a) => a.id)).toEqual(['ar2'])
        expect(c.artists!.total.value).toBe(1)
        expect(c.artists!.unfilteredTotal.value).toBe(2)
        expect(c.artists!.letters.value).toEqual([{ name: 'A', offset: 0, count: 1 }])

        q.value = 'nothing'
        expect(c.artists!.total.value).toBe(0)
        expect(c.artists!.letters.value).toEqual([])
    })

    it('narrows the favorites too', async () => {
        const c = withSources(ref(true), ref(1), { q: ref('fav') })
        await vi.waitFor(() => expect(c.artists!.unfilteredTotal.value).toBe(1))
        expect(c.artists!.total.value).toBe(1)
        expect(c.artists!.filtering.value).toBe(true)
    })

    it('fetches nothing while disabled', async () => {
        withSources(ref(false), ref(1), { enabled: ref(false) })
        withSources(ref(true), ref(1), { enabled: ref(false) })
        await flushPromises()
        expect(getArtistIndex).not.toHaveBeenCalled()
        expect(getStarred).not.toHaveBeenCalled()
        expect(getAlbumIndex).not.toHaveBeenCalled()
        expect(getGroupingIndex).not.toHaveBeenCalled()
    })
})

// The browser filters only the favorites: they arrive whole, while the full
// album list is paged and needs the server to filter it.
describe('useAlbumSource filter text', () => {
    beforeEach(() => {
        getStarred.mockResolvedValue({
            album: [
                { id: 'a1', name: 'Homogenic', artist: 'Björk' },
                { id: 'a2', name: 'Kid A', artist: 'Radiohead' }
            ],
            artist: [],
            song: [],
            playlist: []
        })
    })

    it('narrows the favorites by name or album artist', async () => {
        const q = ref('bjork')
        const c = withSources(ref(true), ref(1), { q })
        await vi.waitFor(() => expect(c.albums!.unfilteredTotal.value).toBe(2))
        expect(c.albums!.filtering.value).toBe(true)
        expect(c.albums!.items.value.map((a) => a!.id)).toEqual(['a1'])
        expect(c.albums!.total.value).toBe(1)
        expect(c.albums!.letters.value).toEqual([{ name: 'H', offset: 0, count: 1 }])

        q.value = 'kid'
        expect(c.albums!.items.value.map((a) => a!.id)).toEqual(['a2'])
    })

    it('leaves the paged full list alone in the browser', async () => {
        const c = withSources(ref(false), ref(1), { q: ref('zzz') })
        await vi.waitFor(() => expect(c.albums!.total.value).toBe(2))
        expect(c.albums!.filtering.value).toBe(false)
        expect(c.albums!.unfilteredTotal.value).toBe(2)
    })

    it('narrows the favorites by the live text, not the applied one', async () => {
        const c = withSources(ref(true), ref(1), { q: ref('kid'), appliedQ: ref('') })
        await vi.waitFor(() => expect(c.albums!.unfilteredTotal.value).toBe(2))
        expect(c.albums!.items.value.map((a) => a!.id)).toEqual(['a2'])
        expect(getAlbumIndex).not.toHaveBeenCalled()
    })
})

// albumTextFilter: the paged list is narrowed by the server, following the
// applied (debounced) text; M comes from the index without the text.
describe('useAlbumSource server filter text', () => {
    beforeEach(() => {
        getAlbumIndex.mockImplementation((_f: number, _rt: string, q?: string) =>
            Promise.resolve(
                q
                    ? { total: 1, index: [{ name: 'H', offset: 0, count: 1 }] }
                    : { total: 40, index: [{ name: 'A', offset: 0, count: 40 }] }
            )
        )
    })

    it('sends the applied text and counts N of M', async () => {
        const appliedQ = ref('bjo')
        const c = withSources(ref(false), ref(1), { q: ref('bjor'), appliedQ })
        await vi.waitFor(() => expect(c.albums!.unfilteredTotal.value).toBe(40))
        expect(c.albums!.total.value).toBe(1)
        expect(c.albums!.filtering.value).toBe(true)
        expect(c.albums!.letters.value).toEqual([{ name: 'H', offset: 0, count: 1 }])
        // The applied text, never the live one.
        expect(getAlbumIndex).toHaveBeenCalledWith(1, undefined, 'bjo')
        expect(getAlbumIndex).toHaveBeenCalledWith(1, undefined, undefined)
        expect(getAlbumIndex).not.toHaveBeenCalledWith(1, undefined, 'bjor')

        await c.albums!.ensureRange(0, 0)
        expect(getAlbumList).toHaveBeenLastCalledWith('alphabeticalByName', 100, 0, 1, undefined, 'bjo')
    })

    it('sends no text, and asks for no second index, when it folds to nothing', async () => {
        const c = withSources(ref(false), ref(1), { appliedQ: ref('   ') })
        await vi.waitFor(() => expect(c.albums!.total.value).toBe(40))
        expect(c.albums!.filtering.value).toBe(false)
        expect(getAlbumIndex).toHaveBeenCalledTimes(1)
        expect(getAlbumIndex).toHaveBeenCalledWith(1, undefined, undefined)
    })

    // The server's fold (unidecode) leaves nothing of these symbols, so it
    // filters nothing: the browser must not claim it does ("40 of 40").
    it('sends no text, and is not filtering, for a symbol-only text', async () => {
        const c = withSources(ref(false), ref(1), { appliedQ: ref(' ★ ♥ ♪ ') })
        await vi.waitFor(() => expect(c.albums!.total.value).toBe(40))
        expect(c.albums!.filtering.value).toBe(false)
        expect(getAlbumIndex).toHaveBeenCalledTimes(1)
        expect(getAlbumIndex).toHaveBeenCalledWith(1, undefined, undefined)

        await c.albums!.ensureRange(0, 0)
        expect(getAlbumList).toHaveBeenLastCalledWith('alphabeticalByName', 100, 0, 1, undefined, undefined)
    })

    it.each(['?', '!!!', ' !?~ ★ '])('sends a punctuation text the server keeps: %j', async (text) => {
        const c = withSources(ref(false), ref(1), { appliedQ: ref(text) })
        await vi.waitFor(() => expect(c.albums!.filtering.value).toBe(true))
        await vi.waitFor(() => expect(getAlbumIndex).toHaveBeenCalledWith(1, undefined, text.trim()))
    })

    it('collapses runs of whitespace as the browser filter does', async () => {
        const c = withSources(ref(false), ref(1), { appliedQ: ref('  sigur   ros ') })
        await vi.waitFor(() => expect(c.albums!.filtering.value).toBe(true))
        await vi.waitFor(() => expect(getAlbumIndex).toHaveBeenCalledWith(1, undefined, 'sigur ros'))
    })

    it('ignores the applied text in favorites mode', async () => {
        const c = withSources(ref(true), ref(1), { appliedQ: ref('zzz') })
        await vi.waitFor(() => expect(c.albums!.total.value).toBe(1))
        expect(c.albums!.filtering.value).toBe(false)
        expect(getAlbumIndex).not.toHaveBeenCalled()
    })
})

describe('useGroupingSource', () => {
    it('serves the groupings index, narrowed to the filter text by name', async () => {
        const q = ref('')
        const c = withSources(ref(false), ref(1), { q })
        await vi.waitFor(() => expect(c.groupings!.total.value).toBe(3))
        expect(c.groupings!.filtering.value).toBe(false)
        expect(getGroupingIndex).toHaveBeenCalledWith(1)

        q.value = 'st'
        expect(c.groupings!.items.value.map((g) => g.id)).toEqual(['g1', 'g2'])
        expect(c.groupings!.total.value).toBe(2)
        expect(c.groupings!.unfilteredTotal.value).toBe(3)
        expect(c.groupings!.letters.value).toEqual([{ name: 'S', offset: 0, count: 2 }])
    })
})
