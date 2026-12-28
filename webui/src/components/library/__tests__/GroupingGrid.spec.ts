import { describe, it, expect, vi, beforeEach } from 'vitest'
import { h, ref, toValue } from 'vue'
import type { MaybeRefOrGetter, SetupContext } from 'vue'
import { mount } from '@vue/test-utils'

const state = {
    total: ref(2),
    unfilteredTotal: ref(2),
    filtering: ref(false),
    letters: ref([{ name: 'S', offset: 0, count: 2 }]),
    items: ref([
        { id: 'g1', name: 'Star Wars' },
        { id: 'g2', name: 'Studio Ghibli' }
    ]),
    isLoading: ref(false),
    error: ref<unknown>(null)
}
let sourceOptions: { q?: MaybeRefOrGetter<string | undefined> } | undefined
vi.mock('@/composables/useLibrarySource', () => ({
    useGroupingSource: (
        _folderId: unknown,
        options?: { q?: MaybeRefOrGetter<string | undefined> }
    ) => {
        sourceOptions = options
        return { ...state }
    }
}))

let mountCount = 0
const VirtualCardGridStub = {
    name: 'VirtualCardGrid',
    props: { items: null, letters: null, total: null },
    setup(props: { items?: unknown[] }, { slots }: SetupContext) {
        mountCount++
        return () => h('div', { class: 'vcg' }, (props.items ?? []).map((item) => slots.card?.({ item })))
    }
}

import GroupingGrid from '@/components/library/GroupingGrid.vue'

const mountGrid = (props: { folderId?: number; q?: string; filterKey?: string } = { folderId: 1 }) =>
    mount(GroupingGrid, {
        props,
        global: { stubs: { VirtualCardGrid: VirtualCardGridStub, GroupingCard: true } }
    })

describe('GroupingGrid', () => {
    // Reset before each test, once the previous test's wrappers are unmounted
    // (test-setup's auto-unmount): resetting after would re-render them.
    beforeEach(() => {
        state.total.value = 2
        state.unfilteredTotal.value = 2
        mountCount = 0
    })

    it('renders a GroupingCard per item, with the source letters', () => {
        const w = mountGrid()
        expect(w.findAll('grouping-card-stub')).toHaveLength(2)
        expect(w.findComponent(VirtualCardGridStub).props('letters')).toEqual(state.letters.value)
    })

    it('hands the live filter text to the source', async () => {
        const w = mountGrid({ folderId: 1, q: 'st' })
        expect(toValue(sourceOptions?.q)).toBe('st')
        await w.setProps({ q: 'sta' })
        expect(toValue(sourceOptions?.q)).toBe('sta')
    })

    it('tells an empty index from a filter that matches nothing', () => {
        state.total.value = 0
        state.unfilteredTotal.value = 0
        expect(mountGrid().text()).toContain('No collections found')

        state.unfilteredTotal.value = 2
        const w = mountGrid({ folderId: 1, q: 'zelda' })
        expect(w.find('.no-matches').text()).toContain('No matches for “zelda”')
        expect(w.text()).not.toContain('No collections found')
    })

    it('re-mounts the grid when the applied filter changes, not on each keystroke', async () => {
        const w = mountGrid()
        await w.setProps({ q: 'st' })
        expect(mountCount).toBe(1)
        await w.setProps({ filterKey: 'st' })
        expect(mountCount).toBe(2)
    })
})
