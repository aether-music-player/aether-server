import { describe, it, expect, vi } from 'vitest'
import { defineComponent, h, ref } from 'vue'
import type { Ref } from 'vue'
import { mount } from '@vue/test-utils'

const stations = ref<Array<{ id: string; name: string; streamUrl: string }>>([])
vi.mock('@/composables/useSubsonicQueries', () => ({
    useRadioStations: () => ({ data: stations, isLoading: ref(false), error: ref(null) })
}))

import { useRadioTable } from '@/composables/useRadioTable'

function withComposable(q?: Ref<string>) {
    const captured: { api?: ReturnType<typeof useRadioTable> } = {}
    const Host = defineComponent({
        setup() {
            captured.api = useRadioTable(q)
            return () => h('div')
        }
    })
    mount(Host)
    return captured
}

describe('useRadioTable', () => {
    it('exposes total and items sorted by name (case-insensitive)', () => {
        stations.value = [
            { id: 's1', name: 'beta', streamUrl: 'b' },
            { id: 's2', name: 'Alpha', streamUrl: 'a' }
        ]
        const c = withComposable()
        expect(c.api!.total.value).toBe(2)
        expect(c.api!.items.value.map((s) => s.name)).toEqual(['Alpha', 'beta'])
    })

    it('narrows the stations to the filter text by name, counting before and after', () => {
        stations.value = [
            { id: 's1', name: 'Radio Élan', streamUrl: 'e' },
            { id: 's2', name: 'Blues FM', streamUrl: 'b' }
        ]
        const q = ref('')
        const c = withComposable(q)
        expect(c.api!.filtering.value).toBe(false)
        q.value = 'ELAN'
        expect(c.api!.filtering.value).toBe(true)
        expect(c.api!.items.value.map((s) => s.id)).toEqual(['s1'])
        expect(c.api!.total.value).toBe(1)
        expect(c.api!.unfilteredTotal.value).toBe(2)
    })

    it('reports zero total when there are no stations', () => {
        stations.value = []
        const c = withComposable()
        expect(c.api!.total.value).toBe(0)
        expect(c.api!.items.value).toEqual([])
    })
})
