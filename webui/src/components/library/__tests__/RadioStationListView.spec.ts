import { describe, it, expect, vi } from 'vitest'
import { ref, toValue } from 'vue'
import type { MaybeRefOrGetter } from 'vue'
import { mount } from '@vue/test-utils'

const state = {
    total: ref(2),
    unfilteredTotal: ref(2),
    filtering: ref(false),
    items: ref([
        { id: 's1', name: 'ABBA FM' },
        { id: 's2', name: 'Blues FM' }
    ]),
    isLoading: ref(false),
    error: ref(null)
}
let filterText: MaybeRefOrGetter<string | undefined> = undefined
vi.mock('@/composables/useRadioTable', () => ({
    useRadioTable: (q?: MaybeRefOrGetter<string | undefined>) => {
        filterText = q
        return state
    }
}))

const VirtualScrollerStub = {
    name: 'VirtualScroller',
    props: { items: null, itemSize: null },
    setup: () => () => null
}

import RadioStationListView from '@/components/library/RadioStationListView.vue'
import { LIST_CARD_METRICS } from '@/composables/useListCardMetrics'

const mountView = (props: { q?: string } = {}) =>
    mount(RadioStationListView, {
        props,
        global: { stubs: { VirtualScroller: VirtualScrollerStub } }
    })

describe('RadioStationListView', () => {
    it('renders the virtual scroller with all items, one list card per slot', () => {
        const w = mountView()
        const vs = w.findComponent(VirtualScrollerStub)
        expect(vs.props('items')).toHaveLength(2)
        // jsdom has no matchMedia, so the viewport reads as the desktop tier.
        const { cover, pad, gap } = LIST_CARD_METRICS.wide
        expect(vs.props('itemSize')).toBe(cover + 2 * pad + gap)
    })

    it('shows an empty state when there are no stations', () => {
        state.total.value = 0
        state.unfilteredTotal.value = 0
        const w = mountView()
        expect(w.text()).toContain('No radio stations')
        state.total.value = 2
        state.unfilteredTotal.value = 2
    })

    it('hands the filter text to the source', () => {
        mountView({ q: 'blues' })
        expect(toValue(filterText)).toBe('blues')
    })

    // A filter that matches nothing is not an empty station list.
    it('names the filter text when nothing matches', () => {
        state.total.value = 0
        const w = mountView({ q: 'jazz' })
        expect(w.find('.no-matches').text()).toContain('No matches for “jazz”')
        expect(w.text()).not.toContain('No radio stations')
        state.total.value = 2
    })
})
