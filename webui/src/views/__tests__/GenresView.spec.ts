import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { ref } from 'vue'
import { mount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import type { Genre } from '@/types/subsonic'

const route = { query: {} as Record<string, string> }
const replace = vi.fn()
vi.mock('vue-router', () => ({
    useRoute: () => route,
    useRouter: () => ({ replace })
}))

const genres = ref<Genre[] | undefined>([])
vi.mock('@/composables/useSubsonicQueries', () => ({
    useGenres: () => ({ data: genres, isLoading: ref(false), error: ref(null) })
}))

// Stub the scaffold so the test asserts what GenresView passes to it; the
// scaffold has its own spec.
const ScaffoldStub = {
    name: 'ContentScaffold',
    props: ['title', 'summary', 'filterActive'],
    emits: ['filter-close'],
    template: '<div><slot name="filter" /><slot name="actions" /><slot /></div>'
}
const GridStub = { name: 'GenreGrid', props: ['q', 'filterKey'], template: '<div class="genre-grid-stub" />' }
const ListStub = {
    name: 'GenreListView',
    props: ['q', 'filterKey'],
    template: '<div class="genre-list-stub" />'
}
import GenresView from '@/views/GenresView.vue'

const mountView = () =>
    mount(GenresView, {
        global: {
            plugins: [PrimeVue],
            directives: { tooltip: {} },
            stubs: { ContentScaffold: ScaffoldStub, GenreGrid: GridStub, GenreListView: ListStub }
        }
    })

const genre = (value: string): Genre => ({ value, songCount: 1, albumCount: 1 })

beforeEach(() => {
    replace.mockReset()
    route.query = {}
    genres.value = [genre('Rock'), genre('Électro'), genre('Jazz')]
})

afterEach(() => {
    vi.useRealTimers()
})

describe('GenresView', () => {
    it('passes the Genres title and the pluralised genre count to the scaffold', () => {
        const scaffold = mountView().findComponent(ScaffoldStub)
        expect(scaffold.props('title')).toBe('Genres')
        expect(scaffold.props('summary')).toBe('3 genres')
        genres.value = [genre('Rock')]
        expect(mountView().findComponent(ScaffoldStub).props('summary')).toBe('1 genre')
    })

    it('passes an empty summary when there are no genres', () => {
        genres.value = []
        expect(mountView().findComponent(ScaffoldStub).props('summary')).toBe('')
    })

    it('renders the grid by default and the list on ?view=list', () => {
        expect(mountView().findComponent(GridStub).exists()).toBe(true)
        route.query = { view: 'list' }
        expect(mountView().findComponent(ListStub).exists()).toBe(true)
    })
})

describe('GenresView filter bar', () => {
    it('reads ?q= on load, narrows the body and summarises "N of M"', () => {
        route.query = { q: 'electro' }
        const w = mountView()
        expect((w.find('input').element as HTMLInputElement).value).toBe('electro')
        expect(w.findComponent(GridStub).props('q')).toBe('electro')
        expect(w.findComponent(GridStub).props('filterKey')).toBe('electro')
        expect(w.findComponent(ScaffoldStub).props('summary')).toBe('1 of 3 genres')
        expect(w.findComponent(ScaffoldStub).props('filterActive')).toBe(true)
    })

    it('narrows on each keystroke and writes ?q= once typing pauses', async () => {
        vi.useFakeTimers()
        route.query = { view: 'list' }
        const w = mountView()
        await w.find('input').setValue('j')
        expect(w.findComponent(ListStub).props('q')).toBe('j')
        expect(w.findComponent(ScaffoldStub).props('summary')).toBe('1 of 3 genres')
        expect(replace).not.toHaveBeenCalled()
        vi.advanceTimersByTime(150)
        expect(replace).toHaveBeenCalledWith({ query: { view: 'list', q: 'j' } })
    })

    it('clearing the field restores the list and drops ?q= at once', async () => {
        route.query = { q: 'rock' }
        const w = mountView()
        await w.find('.reset-search').trigger('click')
        expect(replace).toHaveBeenCalledWith({ query: {} })
        expect(w.findComponent(ScaffoldStub).props('summary')).toBe('3 genres')
    })
})
