import { describe, it, expect, vi, beforeEach } from 'vitest'
import { defineComponent, h } from 'vue'
import { mount } from '@vue/test-utils'
import { VueQueryPlugin, QueryClient } from '@tanstack/vue-query'

const getOpenSubsonicExtensions = vi.fn()
vi.mock('@/lib/api/subsonic', () => ({
    subsonicClient: {
        getOpenSubsonicExtensions: () => getOpenSubsonicExtensions()
    }
}))

import { useOpenSubsonicExtensions } from '@/composables/useOpenSubsonicExtensions'

function withComposable() {
    const captured: { api?: ReturnType<typeof useOpenSubsonicExtensions> } = {}
    const Host = defineComponent({
        setup() {
            captured.api = useOpenSubsonicExtensions()
            return () => h('div')
        }
    })
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    mount(Host, { global: { plugins: [[VueQueryPlugin, { queryClient }]] } })
    return captured
}

// A block body: a function returned from beforeEach runs as its teardown, and
// mockReset returns the mock itself.
beforeEach(() => {
    getOpenSubsonicExtensions.mockReset()
})

describe('useOpenSubsonicExtensions', () => {
    it('reports an advertised extension, and its versions', async () => {
        getOpenSubsonicExtensions.mockResolvedValue([
            { name: 'albumTextFilter', versions: [1] },
            { name: 'releaseTypeFilter', versions: [1, 2] }
        ])
        const c = withComposable()
        expect(c.api!.has('albumTextFilter')).toBe(false)
        await vi.waitFor(() => expect(c.api!.has('albumTextFilter')).toBe(true))
        expect(c.api!.has('releaseTypeFilter', 2)).toBe(true)
        expect(c.api!.has('releaseTypeFilter', 3)).toBe(false)
    })

    it('reports an extension the server does not advertise as missing', async () => {
        getOpenSubsonicExtensions.mockResolvedValue([{ name: 'discovery', versions: [1] }])
        const c = withComposable()
        await vi.waitFor(() => expect(c.api!.isLoading.value).toBe(false))
        expect(c.api!.has('albumTextFilter')).toBe(false)
    })

    it('reports every extension as missing when the request fails', async () => {
        getOpenSubsonicExtensions.mockRejectedValue(new Error('boom'))
        const c = withComposable()
        await vi.waitFor(() => expect(c.api!.isError.value).toBe(true))
        expect(c.api!.has('albumTextFilter')).toBe(false)
    })
})
