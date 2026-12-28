import { describe, it, expect, vi, beforeEach } from 'vitest'
import { ref } from 'vue'
import { mount } from '@vue/test-utils'

// Guards `isActive` in AppSidebar for the library entries. Every library
// resolves to the 'library-folder' route; an entry is active only on its own
// folder. There is no whole-catalog root to highlight any more.

const route: {
    name: string
    path: string
    params: Record<string, string>
    hash: string
} = { name: 'library-folder', path: '/library/1', params: { folderId: '1' }, hash: '' }

vi.mock('vue-router', () => ({
    useRoute: () => route,
    useRouter: () => ({ push: vi.fn() })
}))

const foldersRef = ref<Array<{ id: number; name: string; icon?: string }>>([])
vi.mock('@/composables/useSubsonicQueries', () => ({
    useMusicFolders: () => ({ data: foldersRef })
}))
vi.mock('@/store/uiStore', () => ({
    useUiStore: () => ({ sidebarCollapsed: false, toggleSidebar: vi.fn() })
}))
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ isAdmin: ref(true), managementApi: ref(true) }) }))
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: vi.fn() }) }))
vi.mock('@/composables/usePlayer', () => ({ usePlayer: () => ({ queue: ref([]) }) }))
vi.mock('@/composables/useTheme', () => ({
    useTheme: () => ({
        hiddenUnlocked: ref(false),
        unlockHiddenThemes: vi.fn(),
        cycleHiddenTheme: vi.fn(() => ({ label: 'X' }))
    })
}))

import AppSidebar from '@/components/layout/AppSidebar.vue'

const mountSidebar = () =>
    mount(AppSidebar, { global: { directives: { tooltip: {} }, stubs: { UserMenu: true } } })

// Locate a nav entry by its rendered label (icons carry no text of their own),
// then read the `active` class straight off it — the same signal the user sees.
const navItem = (w: ReturnType<typeof mountSidebar>, label: string) =>
    w.findAll('.nav-item').find((n) => n.text() === label)!

const isActive = (w: ReturnType<typeof mountSidebar>, label: string) =>
    navItem(w, label).classes().includes('active')

beforeEach(() => {
    route.name = 'library-folder'
    route.path = '/library/1'
    route.params = { folderId: '1' }
    route.hash = ''
    foldersRef.value = [
        { id: 1, name: 'Main' },
        { id: 2, name: 'Archive' }
    ]
})

describe('AppSidebar isActive', () => {
    it('activates the matching folder entry only', () => {
        route.path = '/library/2'
        route.params = { folderId: '2' }
        const w = mountSidebar()
        expect(isActive(w, 'Archive')).toBe(true)
        expect(isActive(w, 'Main')).toBe(false)
    })

    it('keeps a single-entry library active on any of its views', () => {
        route.path = '/library/1/albums'
        route.params = { folderId: '1', mode: 'albums' }
        const w = mountSidebar()
        expect(isActive(w, 'Main')).toBe(true)
        expect(isActive(w, 'Archive')).toBe(false)
    })

    // Bare /library only redirects to the first library; no entry claims it.
    it('activates no library entry on the bare /library route', () => {
        route.name = 'library'
        route.path = '/library'
        route.params = {}
        const w = mountSidebar()
        expect(isActive(w, 'Main')).toBe(false)
        expect(isActive(w, 'Archive')).toBe(false)
    })

    it('activates no library entry off the library routes', () => {
        route.name = 'playlists'
        route.path = '/playlists'
        route.params = {}
        const w = mountSidebar()
        expect(isActive(w, 'Main')).toBe(false)
        expect(isActive(w, 'Playlists')).toBe(true)
    })
})
