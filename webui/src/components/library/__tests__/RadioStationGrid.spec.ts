import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { h, ref, toValue } from 'vue'
import type { MaybeRefOrGetter } from 'vue'
import { mount } from '@vue/test-utils'

const state = {
    total: ref(2),
    unfilteredTotal: ref(2),
    filtering: ref(false),
    items: ref<Array<{ id: string; name: string }>>([
        { id: 's1', name: 'ABBA FM' },
        { id: 's2', name: 'Blues FM' }
    ]),
    isLoading: ref(false),
    error: ref<unknown>(null)
}
let filterText: MaybeRefOrGetter<string | undefined> = undefined
vi.mock('@/composables/useRadioTable', () => ({
    useRadioTable: (q?: MaybeRefOrGetter<string | undefined>) => {
        filterText = q
        return { ...state }
    }
}))

let mountCount = 0
const VirtualCardGridStub = {
    name: 'VirtualCardGrid',
    props: { items: null, letters: null, total: null, showRail: null },
    setup(props: any, { slots }: any) {
        mountCount++
        return () =>
            h('div', { class: 'vcg' }, (props.items ?? []).map((item: unknown) => slots.card?.({ item })))
    }
}

import RadioStationGrid from '@/components/library/RadioStationGrid.vue'

const mountGrid = (props: { q?: string; filterKey?: string } = {}) =>
    mount(RadioStationGrid, {
        props,
        global: { stubs: { VirtualCardGrid: VirtualCardGridStub, RadioStationCard: true } }
    })

describe('RadioStationGrid', () => {
    beforeEach(() => {
        mountCount = 0
    })

    afterEach(() => {
        state.total.value = 2
        state.unfilteredTotal.value = 2
        state.items.value = [
            { id: 's1', name: 'ABBA FM' },
            { id: 's2', name: 'Blues FM' }
        ]
        state.isLoading.value = false
        state.error.value = null
    })

    it('renders a RadioStationCard per item through VirtualCardGrid', () => {
        const w = mountGrid()
        expect(w.findAll('radio-station-card-stub')).toHaveLength(2)
    })

    it('hides the alphabet rail (passes showRail false and empty letters)', () => {
        const grid = mountGrid().findComponent(VirtualCardGridStub)
        expect(grid.props('showRail')).toBe(false)
        expect(grid.props('letters')).toEqual([])
    })

    it('shows an empty state when there are no stations', () => {
        state.total.value = 0
        state.unfilteredTotal.value = 0
        state.items.value = []
        const w = mountGrid()
        expect(w.text()).toContain('No radio stations')
    })

    it('hands the live filter text to the source', async () => {
        const w = mountGrid({ q: 'ab' })
        expect(toValue(filterText)).toBe('ab')
        await w.setProps({ q: 'abb' })
        expect(toValue(filterText)).toBe('abb')
    })

    // A filter that matches nothing is not an empty station list.
    it('names the filter text when nothing matches', () => {
        state.total.value = 0
        state.items.value = []
        const w = mountGrid({ q: 'jazz' })
        expect(w.find('.no-matches').text()).toContain('No matches for “jazz”')
        expect(w.text()).not.toContain('No radio stations')
    })

    it('re-mounts the grid when the applied filter changes, not on each keystroke', async () => {
        const w = mountGrid()
        await w.setProps({ q: 'a' })
        expect(mountCount).toBe(1)
        await w.setProps({ filterKey: 'a' })
        expect(mountCount).toBe(2)
    })
})
