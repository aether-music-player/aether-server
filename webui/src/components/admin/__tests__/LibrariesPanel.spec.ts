import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import type { Library } from '@/types/libraries'

vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: vi.fn() }) }))

// A stable spy so a test can inspect what confirm.require() was called with —
// the mock factory below must keep returning the SAME spy across the panel's
// (single) useConfirm() call, not a fresh vi.fn() per mock invocation.
const confirmRequire = vi.hoisted(() => vi.fn())
vi.mock('primevue/useconfirm', () => ({ useConfirm: () => ({ require: confirmRequire }) }))

// The panel destructures these, so the mocks must hand back real refs —
// a plain { value } object does not unwrap in the template. `current` can be
// undefined — that's the real TanStack Query shape of a failed query (data
// stays undefined, isLoading goes back to false).
const libraries = vi.hoisted(() => {
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    return { current: [] as any[] | undefined, isError: false }
})

// The mutation doubles are shared so a test can drive .error and assert .reset,
// which the panel now reads (pass the error to the dialog) and calls (clear a
// stale error when the dialog opens).
const mutations = vi.hoisted(() => {
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    return { create: null as any, update: null as any, reorder: null as any }
})

// Sortable is mocked: jsdom has no drag events, so a test drives the options'
// onEnd directly, the way SortableJS calls it after it moved a row in the DOM.
type SortableOpts = { handle: string; onEnd: (evt: Record<string, unknown>) => void }
const sortable = vi.hoisted(() => ({
    create: vi.fn(),
    destroy: vi.fn()
}))
vi.mock('sortablejs', () => ({
    default: {
        create: (...args: unknown[]) => {
            sortable.create(...args)
            return { destroy: sortable.destroy }
        }
    }
}))

// The tier decides whether the drag-handle column shows (not on phones).
const viewport = vi.hoisted(() => ({ tier: null as unknown as { value: string } }))
vi.mock('@/composables/useViewport', async () => {
    const { ref: vueRef } = await import('vue')
    viewport.tier = vueRef('desktop')
    return { useViewport: () => ({ tier: viewport.tier }) }
})

vi.mock('@/composables/useLibraries', async () => {
    const { ref: vueRef } = await import('vue')
    mutations.create = { mutate: vi.fn(), isPending: vueRef(false), error: vueRef(null), reset: vi.fn() }
    mutations.update = { mutate: vi.fn(), isPending: vueRef(false), error: vueRef(null), reset: vi.fn() }
    mutations.reorder = { mutate: vi.fn(), isPending: vueRef(false), error: vueRef(null), reset: vi.fn() }
    return {
        useLibraries: () => ({
            data: vueRef(libraries.current),
            isLoading: vueRef(false),
            isError: vueRef(libraries.isError)
        }),
        useCreateLibrary: () => mutations.create,
        useUpdateLibrary: () => mutations.update,
        useDeleteLibrary: () => ({ mutate: vi.fn(), isPending: vueRef(false), error: vueRef(null), reset: vi.fn() }),
        useReorderLibraries: () => mutations.reorder
    }
})

import LibrariesPanel from '@/components/admin/LibrariesPanel.vue'
import LibraryDialog from '@/components/admin/LibraryDialog.vue'

// Records what each tooltip binding carried, as a plain attribute — the real
// PrimeVue Tooltip directive stores the value on a JS property, not the DOM,
// so content can't be asserted through it (only presence can, via
// data-pd-tooltip). A falsy value sets no attribute, mirroring the real
// directive. Mirrors FieldRow.spec.ts's recorder.
const tooltipRecorder = {
    mounted(el: HTMLElement, binding: { value: unknown }) {
        if (binding.value) el.setAttribute('data-tooltip', String(binding.value))
    },
    updated(el: HTMLElement, binding: { value: unknown }) {
        if (binding.value) el.setAttribute('data-tooltip', String(binding.value))
        else el.removeAttribute('data-tooltip')
    }
}

function library(over: Partial<Library> = {}): Library {
    return {
        id: 1,
        name: 'Main',
        views: ['discover', 'artists', 'albums'],
        default_view: 'discover',
        hide_from_artist_index: false,
        split_views: false,
        icon: 'folder',
        filters: [],
        created_at: '',
        updated_at: '',
        track_count: 0,
        ...over
    }
}

beforeEach(() => {
    mutations.create.error.value = null
    mutations.update.error.value = null
    mutations.create.reset.mockClear()
    mutations.update.reset.mockClear()
    confirmRequire.mockClear()
    mutations.reorder.mutate.mockClear()
    sortable.create.mockClear()
    sortable.destroy.mockClear()
    viewport.tier.value = 'desktop'
    libraries.isError = false
})

const mountPanel = (libs: Library[] | undefined, isError = false) => {
    libraries.current = libs
    libraries.isError = isError
    return mount(LibrariesPanel, {
        global: {
            plugins: [PrimeVue],
            directives: { tooltip: tooltipRecorder },
            stubs: { teleport: true, ConfirmDialog: true, LibraryDialog: true }
        }
    })
}

// A failed create/update leaves its error on the mutation; the panel forwards
// that to the dialog so the field-level message shows on the offending input,
// and clears any stale error when the dialog is (re)opened.
describe('LibrariesPanel forwards validation errors to the dialog', () => {
    const addBtn = (w: ReturnType<typeof mountPanel>) =>
        w.findAll('button').find((b) => b.text().includes('Add library'))!

    it('passes the create mutation error down to the dialog', async () => {
        const w = mountPanel([])
        await addBtn(w).trigger('click')
        mutations.create.error.value = {
            response: { status: 422, data: { errors: [{ pointer: '/name', detail: 'name is required' }] } }
        }
        await flushPromises()
        expect(w.findComponent(LibraryDialog).props('error')).toBe(mutations.create.error.value)
    })

    it('resets both mutations when opening the dialog so no stale error shows', async () => {
        const w = mountPanel([])
        await addBtn(w).trigger('click')
        expect(mutations.create.reset).toHaveBeenCalled()
        expect(mutations.update.reset).toHaveBeenCalled()
    })
})

// A library owns no directory — it is a filtered view — so the table summarizes
// what the filters select instead of a path, one Tag per summarize() line.
describe('LibrariesPanel filter summary', () => {
    it('shows one tag per summarize(filters) line', async () => {
        const w = mountPanel([library({ filters: [{ field: 'genre', values: ['Jazz', 'Ambient'] }] })])
        await flushPromises()
        expect(w.text()).toContain('Genre: Jazz, Ambient')
    })

    it('renders a separate line per filter, in order', async () => {
        const w = mountPanel([
            library({
                filters: [
                    { field: 'release_type', values: [''] },
                    { field: 'compilation', values: ['false'] }
                ]
            })
        ])
        await flushPromises()
        // Compare the actual rendered order, not just presence — two
        // toContain() checks would still pass with the lines swapped.
        const tags = w.findAll('[data-test="filter-summary-tag"]').map((t) => t.text())
        expect(tags).toEqual(['Release type: (none)', 'Compilation: No'])
    })

    it('shows "Whole catalog" when a library has no filters', async () => {
        const w = mountPanel([library({ filters: [] })])
        await flushPromises()
        expect(w.text()).toContain('Whole catalog')
    })
})

// `warnings` is the server's signal that a stored filter value no longer
// matches anything configured (e.g. a renamed/removed scan folder) — surfaced
// as a badge next to the name, never silently.
describe('LibrariesPanel warnings tag', () => {
    it('shows a "Needs attention" tag with the warnings\' details as its tooltip', async () => {
        const w = mountPanel([
            library({
                warnings: [{ pointer: '/filters/0/values/0', detail: 'scan folder "Old" is not configured' }]
            })
        ])
        await flushPromises()
        const tag = w.find('[data-test="warnings-tag"]')
        expect(tag.exists()).toBe(true)
        expect(tag.text()).toBe('Needs attention')
        expect(tag.attributes('data-tooltip')).toBe('scan folder "Old" is not configured')
    })

    it('joins multiple warning details into the tooltip', async () => {
        const w = mountPanel([
            library({
                warnings: [
                    { pointer: '/filters/0/values/0', detail: 'first problem' },
                    { pointer: '/filters/1/values/0', detail: 'second problem' }
                ]
            })
        ])
        await flushPromises()
        const tag = w.find('[data-test="warnings-tag"]')
        expect(tag.attributes('data-tooltip')).toBe('first problem\nsecond problem')
    })

    it('does not show the warnings tag when a library has an empty warnings list', async () => {
        const w = mountPanel([library({ warnings: [] })])
        await flushPromises()
        expect(w.find('[data-test="warnings-tag"]').exists()).toBe(false)
    })

    it('does not show the warnings tag when warnings is absent', async () => {
        // library() sets no `warnings` key at all unless told to — this is the
        // "never fetched/no issues" shape the API sends for a healthy library.
        const w = mountPanel([library({})])
        await flushPromises()
        expect(w.find('[data-test="warnings-tag"]').exists()).toBe(false)
    })
})

// Deleting a library only removes the saved filter — it owns no tracks — so the
// confirmation must not threaten track/star/play-history loss.
describe('LibrariesPanel delete confirmation', () => {
    it('asks to delete by name and says only the view is removed', async () => {
        const w = mountPanel([library({ id: 7, name: 'Jazz Picks' })])
        await flushPromises()
        const deleteBtn = w.findAll('button').find((b) => b.classes().includes('p-button-danger'))!
        await deleteBtn.trigger('click')
        expect(confirmRequire).toHaveBeenCalledWith(
            expect.objectContaining({
                message:
                    'Delete library "Jazz Picks"? Only this view is removed — no track, star or play history is touched.'
            })
        )
    })
})

// A library is a filtered view, not a directory: nothing here may still imply a
// path, a scan timestamp, or a config-provisioned badge (all removed pre-3b).
describe('LibrariesPanel no longer shows removed columns', () => {
    it('renders no Path, Last scan or config-badge copy', async () => {
        const w = mountPanel([library({ name: 'Main' })])
        await flushPromises()
        expect(w.text()).not.toContain('Path')
        expect(w.text()).not.toContain('Last scan')
        expect(w.text()).not.toContain('From config')
    })
})

describe('LibrariesPanel empty state', () => {
    it('shows the exact empty-state copy when there are no libraries', async () => {
        const w = mountPanel([])
        await flushPromises()
        expect(w.text()).toContain(
            'No libraries yet. A library is a filtered view over your music — add one to give clients a music folder to browse.'
        )
    })
})

// A failed request must never be mistaken for "there are no libraries yet" —
// that would tell the admin a false thing and invite them to just add one.
describe('LibrariesPanel load error', () => {
    it('shows an error message instead of the empty state when the request fails', async () => {
        const w = mountPanel(undefined, true)
        await flushPromises()
        const err = w.find('[data-test="libraries-error"]')
        expect(err.exists()).toBe(true)
        expect(err.text()).toBe(
            'Could not load the libraries. Check that the server is reachable and reload the page.'
        )
        expect(w.text()).not.toContain('No libraries yet')
    })

    it('shows the empty state, not the error, once the libraries load empty', async () => {
        const w = mountPanel([])
        await flushPromises()
        expect(w.find('[data-test="libraries-error"]').exists()).toBe(false)
        expect(w.text()).toContain('No libraries yet')
    })

    it('keeps the Add library button available even when the load failed', async () => {
        const w = mountPanel(undefined, true)
        await flushPromises()
        expect(w.findAll('button').some((b) => b.text().includes('Add library'))).toBe(true)
    })
})

// D18: the order is the admin's. A drag handle (not on phones) and Move up /
// Move down buttons (everywhere) all save the new order through
// useReorderLibraries, which updates the list at once and rolls back on error.
describe('LibrariesPanel ordering', () => {
    const three = () => [
        library({ id: 1, name: 'Main' }),
        library({ id: 2, name: 'Jazz' }),
        library({ id: 3, name: 'Rock' })
    ]
    const button = (w: ReturnType<typeof mountPanel>, label: string) =>
        w.findAll('button').find((b) => b.attributes('aria-label') === label)!
    const rowNames = (w: ReturnType<typeof mountPanel>) =>
        w.findAll('tbody tr').map((tr) => tr.find('.library-name').text())
    const sortableOpts = () => sortable.create.mock.calls[0][1] as SortableOpts

    it('moves a library down by sending the swapped id list', async () => {
        const w = mountPanel(three())
        await flushPromises()
        await button(w, 'Move library Main down').trigger('click')
        expect(mutations.reorder.mutate).toHaveBeenCalledWith([2, 1, 3])
    })

    it('moves a library up by sending the swapped id list', async () => {
        const w = mountPanel(three())
        await flushPromises()
        await button(w, 'Move library Rock up').trigger('click')
        expect(mutations.reorder.mutate).toHaveBeenCalledWith([1, 3, 2])
    })

    it('disables Move up on the first library and Move down on the last', async () => {
        const w = mountPanel(three())
        await flushPromises()
        expect(button(w, 'Move library Main up').attributes('disabled')).toBeDefined()
        expect(button(w, 'Move library Main down').attributes('disabled')).toBeUndefined()
        expect(button(w, 'Move library Rock down').attributes('disabled')).toBeDefined()
        expect(button(w, 'Move library Rock up').attributes('disabled')).toBeUndefined()
    })

    it('puts Move up and Move down before Edit and Delete', async () => {
        const w = mountPanel([library({ id: 1, name: 'Main' })])
        await flushPromises()
        const labels = w.findAll('tbody tr button').map((b) => b.attributes('aria-label'))
        expect(labels).toEqual([
            'Move library Main up',
            'Move library Main down',
            'Edit library Main',
            'Delete library Main'
        ])
    })

    it('makes the table body sortable by its drag handle', async () => {
        mountPanel(three())
        await flushPromises()
        expect(sortable.create).toHaveBeenCalledTimes(1)
        expect((sortable.create.mock.calls[0][0] as HTMLElement).tagName).toBe('TBODY')
        expect(sortableOpts().handle).toBe('.drag-handle')
    })

    it('sends the dropped order and reverts the DOM move so the list stays data-driven', async () => {
        const w = mountPanel(three())
        await flushPromises()
        // What SortableJS leaves behind after dragging Main below Rock.
        const tbody = w.find('tbody').element
        const first = tbody.children[0]
        tbody.appendChild(first)
        sortableOpts().onEnd({ item: first, from: tbody, oldIndex: 0, newIndex: 2 })
        expect(mutations.reorder.mutate).toHaveBeenCalledWith([2, 3, 1])
        // The cache, not Sortable, moves the rows: until it does (or after a
        // rollback) they read in the data's order.
        expect(rowNames(w)).toEqual(['Main', 'Jazz', 'Rock'])
    })

    it('reverts a drag upwards too', async () => {
        const w = mountPanel(three())
        await flushPromises()
        // What SortableJS leaves behind after dragging Rock above Main.
        const tbody = w.find('tbody').element
        const last = tbody.children[2]
        tbody.insertBefore(last, tbody.children[0])
        sortableOpts().onEnd({ item: last, from: tbody, oldIndex: 2, newIndex: 0 })
        expect(mutations.reorder.mutate).toHaveBeenCalledWith([3, 1, 2])
        expect(rowNames(w)).toEqual(['Main', 'Jazz', 'Rock'])
    })

    it('sends nothing when a row is dropped where it was', async () => {
        const w = mountPanel(three())
        await flushPromises()
        const tbody = w.find('tbody').element
        sortableOpts().onEnd({ item: tbody.children[1], from: tbody, oldIndex: 1, newIndex: 1 })
        expect(mutations.reorder.mutate).not.toHaveBeenCalled()
    })

    it('shows the drag handle on desktop', async () => {
        const w = mountPanel(three())
        await flushPromises()
        expect(w.findAll('.drag-handle')).toHaveLength(3)
    })

    it('hides the drag handle on phones but keeps Move up and Move down', async () => {
        viewport.tier.value = 'phone'
        const w = mountPanel(three())
        await flushPromises()
        expect(w.findAll('.drag-handle')).toHaveLength(0)
        expect(button(w, 'Move library Main down').exists()).toBe(true)
        expect(button(w, 'Move library Rock up').exists()).toBe(true)
    })
})
