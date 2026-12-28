import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { defineComponent, h, nextTick, ref } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createRouter, createMemoryHistory } from 'vue-router'
import type { Router } from 'vue-router'
import {
    countSummary,
    useListFilter,
    useQueryText,
    QUERY_TEXT_DEBOUNCE_MS
} from '@/composables/useListFilter'
import type { AlbumLetter } from '@/types/subsonic'

type Item = { id: string; name: string; artist?: string }
const nameAndArtist = (it: Item) => [it.name, it.artist]

const artists: Item[] = [
    { id: '1', name: 'ABBA' },
    { id: '2', name: 'Air' },
    { id: '3', name: 'Björk' },
    { id: '4', name: 'Blur' },
    { id: '5', name: 'Élan' },
    { id: '6', name: 'Кино' }
]
// The server's buckets: it keeps É and Б as letters of their own, which the
// client's own fold (firstLetter) would rename E and #.
const serverLetters: AlbumLetter[] = [
    { name: 'A', offset: 0, count: 2 },
    { name: 'B', offset: 2, count: 2 },
    { name: 'É', offset: 4, count: 1 },
    { name: 'К', offset: 5, count: 1 }
]

describe('useListFilter', () => {
    it('passes everything through while the query is empty', () => {
        const f = useListFilter(artists, '', nameAndArtist, serverLetters)
        expect(f.active.value).toBe(false)
        expect(f.items.value).toEqual(artists)
        expect(f.total.value).toBe(6)
        expect(f.unfilteredTotal.value).toBe(6)
        expect(f.letters.value).toEqual(serverLetters)
    })

    it('treats a blank query as no query', () => {
        const f = useListFilter(artists, '   ', nameAndArtist)
        expect(f.active.value).toBe(false)
        expect(f.total.value).toBe(6)
    })

    it('narrows to the items whose fields match, ignoring case and accents', () => {
        const f = useListFilter(artists, 'BJO', nameAndArtist)
        expect(f.active.value).toBe(true)
        expect(f.items.value.map((a) => a.id)).toEqual(['3'])
        expect(f.total.value).toBe(1)
        expect(f.unfilteredTotal.value).toBe(6)
    })

    it('matches any of the fields', () => {
        const albums: Item[] = [
            { id: 'a', name: 'Kid A', artist: 'Radiohead' },
            { id: 'b', name: 'Homogenic', artist: 'Björk' }
        ]
        const f = useListFilter(albums, 'radio', nameAndArtist)
        expect(f.items.value.map((a) => a.id)).toEqual(['a'])
    })

    it('recounts the letters from the kept items, offsets into the filtered list', () => {
        const f = useListFilter(artists, 'b', nameAndArtist, serverLetters)
        // ABBA, Björk, Blur.
        expect(f.items.value.map((a) => a.id)).toEqual(['1', '3', '4'])
        expect(f.letters.value).toEqual([
            { name: 'A', offset: 0, count: 1 },
            { name: 'B', offset: 1, count: 2 }
        ])
    })

    it("keeps each item's server bucket rather than recomputing it", () => {
        const f = useListFilter(artists, 'n', nameAndArtist, serverLetters)
        // Only Élan holds a Latin n (Кино's н is Cyrillic).
        expect(f.items.value.map((a) => a.id)).toEqual(['5'])
        expect(f.letters.value).toEqual([{ name: 'É', offset: 0, count: 1 }])

        const cyr = useListFilter(artists, 'кин', nameAndArtist, serverLetters)
        expect(cyr.letters.value).toEqual([{ name: 'К', offset: 0, count: 1 }])
    })

    it('returns no letters when none are given', () => {
        expect(useListFilter(artists, 'b', nameAndArtist).letters.value).toEqual([])
    })

    it('follows reactive items and query', () => {
        const items = ref<Item[]>([])
        const q = ref('')
        const f = useListFilter(items, q, nameAndArtist)
        expect(f.total.value).toBe(0)
        items.value = artists
        q.value = 'air'
        expect(f.items.value.map((a) => a.id)).toEqual(['2'])
        q.value = ''
        expect(f.total.value).toBe(6)
    })

    // Folding a big artist list on every keystroke is the cost the cache saves.
    it('folds each item once per list load, not per keystroke', () => {
        const fields = vi.fn(nameAndArtist)
        const list = artists.map((a) => ({ ...a }))
        const q = ref('a')
        const f = useListFilter(list, q, fields)
        void f.items.value
        expect(fields).toHaveBeenCalledTimes(list.length)
        q.value = 'ab'
        void f.items.value
        q.value = 'abb'
        void f.items.value
        expect(fields).toHaveBeenCalledTimes(list.length)
        // A second consumer of the same items and fields shares the cache.
        void useListFilter(list, 'bl', fields).items.value
        expect(fields).toHaveBeenCalledTimes(list.length)
    })
})

describe('countSummary', () => {
    it('counts the whole list, pluralised by its size', () => {
        expect(countSummary(12, 12, false, 'artist', 'artists')).toBe('12 artists')
        expect(countSummary(1, 1, false, 'artist', 'artists')).toBe('1 artist')
    })

    it('reads "N of M" while a filter narrows the list, even at 0', () => {
        expect(countSummary(3, 12, true, 'favorite', 'favorites')).toBe('3 of 12 favorites')
        expect(countSummary(0, 12, true, 'artist', 'artists')).toBe('0 of 12 artists')
        expect(countSummary(0, 1, true, 'station', 'stations')).toBe('0 of 1 station')
    })

    it('is empty when there is nothing to count', () => {
        expect(countSummary(0, 0, false, 'artist', 'artists')).toBe('')
        expect(countSummary(0, 0, true, 'artist', 'artists')).toBe('')
    })
})

// useQueryText keeps the filter text in ?q=, written with router.replace and
// debounced, while the field reads a local ref that follows every keystroke.
describe('useQueryText', () => {
    let router: Router

    beforeEach(async () => {
        vi.useFakeTimers()
        router = createRouter({
            history: createMemoryHistory(),
            routes: [
                { path: '/a', component: { render: () => null } },
                { path: '/b', component: { render: () => null } }
            ]
        })
    })

    afterEach(() => {
        vi.useRealTimers()
    })

    async function host(path: string) {
        await router.push(path)
        await router.isReady()
        let api!: ReturnType<typeof useQueryText>
        const Host = defineComponent({
            setup() {
                api = useQueryText()
                return () => h('div')
            }
        })
        const wrapper = mount(Host, { global: { plugins: [router] } })
        return { api, wrapper }
    }

    it('reads ?q= on mount', async () => {
        const { api } = await host('/a?q=bjo')
        expect(api.text.value).toBe('bjo')
        expect(api.applied.value).toBe('bjo')
    })

    it('follows each keystroke locally and writes ?q= once typing pauses', async () => {
        const replace = vi.spyOn(router, 'replace')
        const { api } = await host('/a?view=list')
        api.text.value = 'b'
        api.text.value = 'bj'
        expect(api.text.value).toBe('bj')
        expect(replace).not.toHaveBeenCalled()

        vi.advanceTimersByTime(QUERY_TEXT_DEBOUNCE_MS)
        await flushPromises()
        expect(replace).toHaveBeenCalledTimes(1)
        expect(router.currentRoute.value.query).toEqual({ view: 'list', q: 'bj' })
        expect(api.applied.value).toBe('bj')
    })

    it('drops the key when the text is emptied', async () => {
        const { api } = await host('/a?q=bjo&view=list')
        api.text.value = ''
        vi.advanceTimersByTime(QUERY_TEXT_DEBOUNCE_MS)
        await flushPromises()
        expect(router.currentRoute.value.query).toEqual({ view: 'list' })
    })

    it('clear() empties the text and drops ?q= at once', async () => {
        const { api } = await host('/a?q=bjo')
        api.clear()
        expect(api.text.value).toBe('')
        await flushPromises()
        expect(router.currentRoute.value.query).toEqual({})
    })

    it('clear() cancels a pending write', async () => {
        const { api } = await host('/a')
        api.text.value = 'bj'
        api.clear()
        vi.advanceTimersByTime(QUERY_TEXT_DEBOUNCE_MS)
        await flushPromises()
        expect(router.currentRoute.value.query).toEqual({})
    })

    // The debounced write already started but has not landed: the URL still
    // reads no ?q=, yet clear() must not leave that write to land afterwards.
    it('clear() overrides a write still in flight', async () => {
        const { api } = await host('/a')
        api.text.value = 'bj'
        vi.advanceTimersByTime(QUERY_TEXT_DEBOUNCE_MS)
        api.clear()
        await flushPromises()
        expect(router.currentRoute.value.query).toEqual({})
        expect(api.text.value).toBe('')
    })

    // A view reused across a route change must not write the old text onto the
    // new route when its timer fires late.
    it('drops a pending write when the route changes, and resyncs the text', async () => {
        const { api } = await host('/a')
        api.text.value = 'bj'
        await router.push('/b')
        await nextTick()
        expect(api.text.value).toBe('')
        vi.advanceTimersByTime(QUERY_TEXT_DEBOUNCE_MS)
        await flushPromises()
        expect(router.currentRoute.value.fullPath).toBe('/b')
    })

    it('takes a ?q= set from outside (back/forward, a link)', async () => {
        const { api } = await host('/a?q=one')
        await router.push('/a?q=two')
        await nextTick()
        expect(api.text.value).toBe('two')
    })

    // The URL catching up with an earlier write must not undo the keystrokes
    // typed since.
    it('keeps keystrokes typed while its own write lands', async () => {
        const { api } = await host('/a')
        api.text.value = 'bj'
        vi.advanceTimersByTime(QUERY_TEXT_DEBOUNCE_MS)
        api.text.value = 'bjo'
        await flushPromises()
        expect(router.currentRoute.value.query.q).toBe('bj')
        expect(api.text.value).toBe('bjo')
        vi.advanceTimersByTime(QUERY_TEXT_DEBOUNCE_MS)
        await flushPromises()
        expect(router.currentRoute.value.query.q).toBe('bjo')
    })

    // For a host that drops ?q= in a navigation of its own (Albums turning
    // favorites off): the text goes, and no late write puts ?q= back.
    it('discard() forgets the text and a pending write without writing', async () => {
        const replace = vi.spyOn(router, 'replace')
        const { api } = await host('/a')
        api.text.value = 'bj'
        api.discard()
        expect(api.text.value).toBe('')
        vi.advanceTimersByTime(QUERY_TEXT_DEBOUNCE_MS)
        await flushPromises()
        expect(replace).not.toHaveBeenCalled()
    })

    it('cancels a pending write when the host unmounts', async () => {
        const { api, wrapper } = await host('/a')
        api.text.value = 'bj'
        wrapper.unmount()
        vi.advanceTimersByTime(QUERY_TEXT_DEBOUNCE_MS)
        await flushPromises()
        expect(router.currentRoute.value.query).toEqual({})
    })
})
