import { describe, it, expect, vi, beforeEach } from 'vitest'
import { defineComponent, h, ref } from 'vue'
import { mount } from '@vue/test-utils'
import { VueQueryPlugin, QueryClient } from '@tanstack/vue-query'

const getAlbumIndex = vi.fn()
vi.mock('@/lib/api/subsonic', () => ({
    subsonicClient: { getAlbumIndex: (...a: unknown[]) => getAlbumIndex(...a) }
}))

import { useAlbumIndex } from '@/composables/useAlbumIndex'

function withComposable(enabled = ref(true)) {
    const captured: { api?: ReturnType<typeof useAlbumIndex> } = {}
    const Host = defineComponent({
        setup() {
            captured.api = useAlbumIndex(ref<number | undefined>(1), { enabled })
            return () => h('div')
        }
    })
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    mount(Host, { global: { plugins: [[VueQueryPlugin, { queryClient }]] } })
    return captured
}

beforeEach(() => getAlbumIndex.mockReset())

describe('useAlbumIndex', () => {
    it('exposes total and letters from the index query', async () => {
        getAlbumIndex.mockResolvedValue({ total: 3, index: [{ name: 'A', offset: 0, count: 3 }] })
        const c = withComposable()
        await vi.waitFor(() => expect(c.api!.total.value).toBe(3))
        expect(c.api!.letters.value[0].name).toBe('A')
    })

    it('asks for the letters of the albums matching the filter text', async () => {
        getAlbumIndex.mockResolvedValue({ total: 1, index: [{ name: 'H', offset: 0, count: 1 }] })
        const q = ref<string | undefined>(undefined)
        const captured: { api?: ReturnType<typeof useAlbumIndex> } = {}
        const Host = defineComponent({
            setup() {
                captured.api = useAlbumIndex(ref<number | undefined>(1), undefined, 'EP', q)
                return () => h('div')
            }
        })
        const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
        mount(Host, { global: { plugins: [[VueQueryPlugin, { queryClient }]] } })
        await vi.waitFor(() => expect(getAlbumIndex).toHaveBeenLastCalledWith(1, 'EP', undefined))

        q.value = 'bjo'
        await vi.waitFor(() => expect(getAlbumIndex).toHaveBeenLastCalledWith(1, 'EP', 'bjo'))
        expect(queryClient.getQueryData(['subsonic', 'albumIndex', 1, 'EP', 'bjo'])).toBeTruthy()
    })

    it('does not fetch when disabled', async () => {
        getAlbumIndex.mockResolvedValue({ total: 3, index: [] })
        const c = withComposable(ref(false))
        await new Promise((r) => setTimeout(r, 20))
        expect(getAlbumIndex).not.toHaveBeenCalled()
        expect(c.api!.total.value).toBe(0)
    })
})
