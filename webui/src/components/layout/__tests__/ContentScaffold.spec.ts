import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { computed, defineComponent, h, nextTick, ref } from 'vue'
import PrimeVue from 'primevue/config'
import Tooltip from 'primevue/tooltip'
import ContentScaffold from '@/components/layout/ContentScaffold.vue'
import SearchField from '@/components/common/SearchField.vue'

const push = vi.fn()
vi.mock('vue-router', () => ({
    useRouter: () => ({ push })
}))

// Mock useViewport for secondary actions tests
const tier = ref<'phone' | 'tablet' | 'desktop'>('desktop')
vi.mock('@/composables/useViewport', () => ({
    useViewport: () => ({
        tier: computed(() => tier.value),
        shell: computed(() => (tier.value === 'phone' ? 'mobile' : 'desktop')),
        isTouch: ref(false)
    })
}))

describe('ContentScaffold', () => {
    it('renders the title and summary', () => {
        const w = mount(ContentScaffold, { props: { title: 'Playlists', summary: '3 playlists' } })
        expect(w.find('.scaffold-title h1').text()).toBe('Playlists')
        expect(w.find('.scaffold-summary').text()).toBe('3 playlists')
    })

    it('renders a #title-actions slot beside the title', () => {
        const w = mount(ContentScaffold, {
            props: { title: 'My Mix' },
            slots: { 'title-actions': '<button class="rename-probe">edit</button>' }
        })
        const title = w.find('.scaffold-title')
        expect(title.find('.rename-probe').exists()).toBe(true)
    })

    it('renders the #actions slot', () => {
        const w = mount(ContentScaffold, {
            props: { title: 'X' },
            slots: { actions: '<button class="act-probe">go</button>' }
        })
        expect(w.find('.scaffold-actions .act-probe').exists()).toBe(true)
    })

    it('shows no back button by default', () => {
        const w = mount(ContentScaffold, { props: { title: 'X' } })
        expect(w.find('.scaffold-back').exists()).toBe(false)
    })

    it('emits back when the back button is clicked', async () => {
        const w = mount(ContentScaffold, { props: { title: 'X', showBack: true } })
        expect(w.find('.scaffold-back').exists()).toBe(true)
        await w.find('.scaffold-back').trigger('click')
        expect(w.emitted('back')).toHaveLength(1)
    })

    it('centers the header on the shared content column', () => {
        const w = mount(ContentScaffold, { props: { title: 'Library' } })
        const inner = w.find('.content-scaffold-header .scaffold-header-inner')
        expect(inner.exists()).toBe(true)
        expect(inner.classes()).toContain('content-col')
        expect(inner.find('h1').text()).toBe('Library')
    })
})

// Only a body that draws the alphabet rail (Library's Albums and Artists) needs
// the rail's slot kept clear. The scaffold carries the switch, so its header and
// its body reserve the same width and stay on one column.
describe('alphabet rail', () => {
    it("reserves the rail's slot when the body draws the rail", () => {
        const w = mount(ContentScaffold, { props: { title: 'Library', rail: true } })
        expect(w.classes()).toContain('content-scaffold--rail')
    })

    it('reserves nothing for a rail by default', () => {
        const w = mount(ContentScaffold, { props: { title: 'Playlists' } })
        expect(w.classes()).not.toContain('content-scaffold--rail')
    })
})

describe('secondary actions', () => {
    const mountWithSecondary = () =>
        mount(ContentScaffold, {
            props: { title: 'Radio' },
            slots: {
                actions: '<button data-primary>Add</button>',
                'secondary-actions': '<button data-secondary>Import</button>'
            },
            global: { plugins: [PrimeVue] },
            attachTo: document.body
        })

    it('renders secondary actions inline on desktop', () => {
        tier.value = 'desktop'
        const scaffold = mountWithSecondary()
        expect(scaffold.find('[data-secondary]').exists()).toBe(true)
        expect(scaffold.find('.scaffold-overflow-btn').exists()).toBe(false)
    })

    it('collapses secondary actions behind ⋮ on phone', async () => {
        tier.value = 'phone'
        const scaffold = mountWithSecondary()
        // Not inline…
        expect(scaffold.find('[data-secondary]').exists()).toBe(false)
        const overflow = scaffold.find('.scaffold-overflow-btn')
        expect(overflow.exists()).toBe(true)
        // …but reachable through the popover.
        await overflow.trigger('click')
        expect(document.body.querySelector('[data-secondary]')).toBeTruthy()
    })

    it('renders no ⋮ when the slot is absent', () => {
        tier.value = 'phone'
        const scaffold = mount(ContentScaffold, {
            props: { title: 'Radio' },
            global: { plugins: [PrimeVue] }
        })
        expect(scaffold.find('.scaffold-overflow-btn').exists()).toBe(false)
    })
})

// The mobile shell has no persistent nav chrome, so top-level views carry the
// hamburger in their scaffold header; detail views show Back there instead, and
// the desktop shell has the sidebar.
describe('nav hamburger', () => {
    beforeEach(() => push.mockClear())

    it('shows the hamburger on the mobile shell and navigates to the browse page', async () => {
        tier.value = 'phone'
        const scaffold = mount(ContentScaffold, { props: { title: 'Library' } })
        const burger = scaffold.find('.scaffold-nav-btn')
        expect(burger.exists()).toBe(true)
        await burger.trigger('click')
        expect(push).toHaveBeenCalledWith({ name: 'browse' })
    })

    // /browse is the hamburger's destination, so the view that renders it must
    // not offer a button back to itself.
    it('renders no hamburger on the nav root itself', () => {
        tier.value = 'phone'
        const scaffold = mount(ContentScaffold, { props: { title: 'Browse', navRoot: true } })
        expect(scaffold.find('.scaffold-nav-btn').exists()).toBe(false)
    })

    it('yields its spot to the back button on detail views', () => {
        tier.value = 'phone'
        const scaffold = mount(ContentScaffold, { props: { title: '', showBack: true } })
        expect(scaffold.find('.scaffold-nav-btn').exists()).toBe(false)
        expect(scaffold.find('.scaffold-back').exists()).toBe(true)
    })

    it('renders no hamburger on the desktop shell', () => {
        tier.value = 'desktop'
        const scaffold = mount(ContentScaffold, { props: { title: 'Library' } })
        expect(scaffold.find('.scaffold-nav-btn').exists()).toBe(false)
    })
})

// The #filter slot holds the header's filter field: between the title and the
// actions on desktop/tablet, behind a search icon on phones.
describe('filter slot', () => {
    const FIELD = '<input class="filter-probe" />'
    const mountWithFilter = (props: Record<string, unknown> = {}) =>
        mount(ContentScaffold, {
            props: { title: 'Library', ...props },
            slots: { filter: FIELD, actions: '<button class="act-probe">go</button>' },
            global: { plugins: [PrimeVue] },
            attachTo: document.body
        })

    // The header row's title, filter and actions, in order, by their hook class
    // (the phone's hamburger leads the row and is left out).
    const order = (w: ReturnType<typeof mountWithFilter>) =>
        Array.from(w.find('.scaffold-header-inner').element.children)
            .map((el) =>
                ['scaffold-title', 'scaffold-filter', 'scaffold-actions'].find((c) =>
                    el.classList.contains(c)
                )
            )
            .filter((c) => c !== undefined)

    it('sits between the title and the actions on desktop', () => {
        tier.value = 'desktop'
        const w = mountWithFilter()
        expect(order(w)).toEqual(['scaffold-title', 'scaffold-filter', 'scaffold-actions'])
        expect(w.find('.scaffold-filter .filter-probe').exists()).toBe(true)
        expect(w.find('.scaffold-filter-toggle').exists()).toBe(false)
        w.unmount()
    })

    it('renders nothing for a view without a filter', () => {
        tier.value = 'phone'
        const w = mount(ContentScaffold, { props: { title: 'Album' }, global: { plugins: [PrimeVue] } })
        expect(w.find('.scaffold-filter').exists()).toBe(false)
        expect(w.find('.scaffold-filter-toggle').exists()).toBe(false)
    })

    describe('on a phone', () => {
        beforeEach(() => {
            tier.value = 'phone'
        })

        it('shows a search icon that opens the field on a row of its own, focused', async () => {
            const w = mountWithFilter()
            expect(w.find('.filter-probe').exists()).toBe(false)
            const toggle = w.find('.scaffold-filter-toggle')
            expect(toggle.attributes('aria-expanded')).toBe('false')
            expect(toggle.attributes('aria-label')).toBe('Filter')

            await toggle.trigger('click')
            await w.vm.$nextTick()
            expect(w.find('.scaffold-filter--row .filter-probe').exists()).toBe(true)
            // Last in the header: the row below the title and the actions.
            expect(order(w)).toEqual(['scaffold-title', 'scaffold-actions', 'scaffold-filter'])
            expect(w.find('.scaffold-filter-toggle').attributes('aria-expanded')).toBe('true')
            expect(document.activeElement).toBe(w.find('.filter-probe').element)
            w.unmount()
        })

        it('starts open while a filter is applied', () => {
            const w = mountWithFilter({ filterActive: true })
            expect(w.find('.scaffold-filter--row .filter-probe').exists()).toBe(true)
            w.unmount()
        })

        it('opens when a filter gets applied from outside', async () => {
            const w = mountWithFilter()
            await w.setProps({ filterActive: true })
            expect(w.find('.filter-probe').exists()).toBe(true)
            w.unmount()
        })

        it('closes from its icon and tells the host to clear the filter', async () => {
            const w = mountWithFilter({ filterActive: true })
            const toggle = w.find('.scaffold-filter-toggle')
            expect(toggle.attributes('aria-label')).toBe('Close filter')
            await toggle.trigger('click')
            expect(w.find('.filter-probe').exists()).toBe(false)
            expect(w.emitted('filter-close')).toHaveLength(1)
            w.unmount()
        })

        // The field clears its text on Escape itself; an Escape that reaches
        // the header comes from an empty field, and closes it.
        it('closes on an Escape that reaches it', async () => {
            const w = mountWithFilter({ filterActive: true })
            await w.find('.filter-probe').trigger('keydown', { key: 'Escape' })
            expect(w.find('.filter-probe').exists()).toBe(false)
            expect(w.emitted('filter-close')).toHaveLength(1)
            w.unmount()
        })

        // A host whose filter comes and goes (Library: Artists shows it, Albums
        // without favorites does not), with its applied state.
        const mountHost = (initial: { show: boolean; active: boolean }) => {
            const show = ref(initial.show)
            const active = ref(initial.active)
            const Host = defineComponent({
                setup: () => () =>
                    h(
                        ContentScaffold,
                        { title: 'Library', filterActive: active.value },
                        show.value ? { filter: () => h('input', { class: 'filter-probe' }) } : {}
                    )
            })
            const w = mount(Host, { global: { plugins: [PrimeVue] }, attachTo: document.body })
            return { w, show, active }
        }

        // ?q= cleared by something other than the field (a back/forward step, a
        // link): the field closes rather than staying open and empty.
        it('closes when the filter stops applying from outside', async () => {
            const { w, active } = mountHost({ show: true, active: true })
            expect(w.find('.filter-probe').exists()).toBe(true)
            active.value = false
            await nextTick()
            await nextTick()
            expect(w.find('.filter-probe').exists()).toBe(false)
            expect(w.find('.scaffold-filter-toggle').attributes('aria-expanded')).toBe('false')
            w.unmount()
        })

        // Someone erasing the text in the field also stops the filter, but the
        // field they are typing in stays.
        it('stays open while its field has focus when the filter stops applying', async () => {
            const { w, active } = mountHost({ show: true, active: true })
            ;(w.find('.filter-probe').element as HTMLInputElement).focus()
            active.value = false
            await nextTick()
            await nextTick()
            expect(w.find('.filter-probe').exists()).toBe(true)
            w.unmount()
        })

        // The field's clear button removes itself once the text is gone, and a
        // tap leaves focus outside the row (iOS Safari never focuses a tapped
        // button): clearing must still keep the row open, as Escape on a field
        // with text does.
        it('stays open when its clear button is tapped', async () => {
            const text = ref('kid')
            const Host = defineComponent({
                setup: () => () =>
                    h(
                        ContentScaffold,
                        { title: 'Library', filterActive: text.value !== '' },
                        {
                            filter: () =>
                                h(SearchField, {
                                    modelValue: text.value,
                                    'onUpdate:modelValue': (v: string) => (text.value = v),
                                    size: 'compact',
                                    clearOnEscape: true,
                                    resettable: text.value !== '',
                                    onReset: () => (text.value = '')
                                })
                        }
                    )
            })
            const w = mount(Host, {
                global: { plugins: [PrimeVue], directives: { tooltip: Tooltip } },
                attachTo: document.body
            })
            ;(document.activeElement as HTMLElement | null)?.blur()
            await w.find('.reset-search').trigger('click')
            await nextTick()
            await nextTick()
            expect(text.value).toBe('')
            expect(w.find('.scaffold-filter--row input').exists()).toBe(true)
            expect(w.find('.reset-search').exists()).toBe(false)
            expect(w.findComponent(ContentScaffold).emitted('filter-close')).toBeUndefined()
            w.unmount()
        })

        // Library's Albums renders its field only once the extension list has
        // answered, while ?q= is set from the start and the header re-renders
        // meanwhile (its count arrives): the field still starts open.
        it('opens when the slot arrives late while a filter is applied', async () => {
            const show = ref(false)
            const summary = ref('')
            const Host = defineComponent({
                setup: () => () =>
                    h(
                        ContentScaffold,
                        { title: 'Library', summary: summary.value, filterActive: true },
                        show.value ? { filter: () => h('input', { class: 'filter-probe' }) } : {}
                    )
            })
            const w = mount(Host, { global: { plugins: [PrimeVue] }, attachTo: document.body })
            summary.value = '3 of 44 albums'
            await nextTick()
            show.value = true
            await nextTick()
            await nextTick()
            expect(w.find('.scaffold-filter--row .filter-probe').exists()).toBe(true)
            expect(w.find('.scaffold-filter-toggle').attributes('aria-expanded')).toBe('true')
            w.unmount()
        })

        // Library reuses the scaffold across its views: the filter leaving with
        // a view (Albums without favorites) must not leave it open for the next.
        it('closes when the host drops the filter slot', async () => {
            const { w, show, active } = mountHost({ show: true, active: false })
            await w.find('.scaffold-filter-toggle').trigger('click')
            expect(w.find('.filter-probe').exists()).toBe(true)
            ;(document.activeElement as HTMLElement | null)?.blur()
            show.value = false
            await nextTick()
            expect(w.find('.scaffold-filter-toggle').exists()).toBe(false)
            show.value = true
            active.value = false
            await nextTick()
            await nextTick()
            expect(w.find('.filter-probe').exists()).toBe(false)
            expect(w.find('.scaffold-filter-toggle').attributes('aria-expanded')).toBe('false')
            w.unmount()
        })
    })

    it('keeps the field open on Escape on desktop', async () => {
        tier.value = 'desktop'
        const w = mountWithFilter()
        await w.find('.filter-probe').trigger('keydown', { key: 'Escape' })
        expect(w.find('.filter-probe').exists()).toBe(true)
        expect(w.emitted('filter-close')).toBeUndefined()
        w.unmount()
    })
})
