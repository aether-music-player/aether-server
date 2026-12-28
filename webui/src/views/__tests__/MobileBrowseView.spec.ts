import { describe, it, expect, vi, beforeEach } from 'vitest'
import { ref } from 'vue'
import { mount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import type { ConfirmationOptions } from 'primevue/confirmationoptions'
import type { MenuItem } from 'primevue/menuitem'
import BrandMark from '@/components/common/BrandMark.vue'
import { CHANGE_SERVER_GROUP } from '@/composables/useChangeServer'
import { BROWSE_SHELF_SIZE } from '@/lib/browseShelf'

const push = vi.fn()
const replace = vi.fn()
vi.mock('vue-router', () => ({
    useRouter: () => ({ push, replace })
}))

const shell = ref<'desktop' | 'mobile'>('mobile')
vi.mock('@/composables/useViewport', () => ({
    useViewport: () => ({ shell })
}))

// The page no longer samples the whole catalog's Discovery feed (there is no
// root Library shelf), so it must not even start that request.
const useDiscoveryFeed = vi.fn()
vi.mock('@/composables/useDiscovery', () => ({
    useDiscoveryFeed: (...args: unknown[]) => {
        useDiscoveryFeed(...args)
        return { items: ref([]), isLoading: ref(false), isError: ref(false) }
    }
}))

const folders = ref<Array<{ id: number; name: string; icon?: string }> | undefined>([])
const foldersPending = ref(false)
const foldersError = ref(false)
const playlists = ref<Array<{ id: string; name: string }>>([])
const playlistsPending = ref(false)
const playlistsError = ref(false)
const genres = ref<Array<{ value: string }>>([])
const genresPending = ref(false)
const stations = ref<Array<{ id: string; name: string }>>([])
const stationsPending = ref(false)
vi.mock('@/composables/useSubsonicQueries', () => ({
    useMusicFolders: () => ({ data: folders, isPending: foldersPending, isError: foldersError }),
    usePlaylists: () => ({
        data: playlists,
        isPending: playlistsPending,
        isLoading: ref(false),
        isError: playlistsError
    }),
    useGenres: () => ({ data: genres, isPending: genresPending, isLoading: ref(false), isError: ref(false) }),
    useRadioStations: () => ({
        data: stations,
        isPending: stationsPending,
        isLoading: ref(false),
        isError: ref(false)
    })
}))

const logoutMutate = vi.fn()
const switchServer = vi.fn()
const isAdmin = ref(false)
const canSignOut = ref(true)
const managementApi = ref(true)
const wishlist = ref<Array<{ id: number; in_library: boolean }> | undefined>([])
const wishlistError = ref(false)
const wishlistEnabled = vi.fn()
vi.mock('@/composables/useWishlist', () => ({
    useWishlist: (enabled: unknown) => {
        wishlistEnabled(enabled)
        return { data: wishlist, isError: wishlistError }
    }
}))
vi.mock('@/composables/useAuth', () => ({
    useAuth: () => ({
        isAdmin,
        canSignOut,
        managementApi,
        logout: { mutate: logoutMutate },
        switchServer
    })
}))

// A browser tab unless a case says otherwise; the rest of the host layer stays real.
const host = vi.hoisted(() => ({ desktopApp: false }))
vi.mock('@/lib/host', async (importOriginal) => ({
    ...(await importOriginal<typeof import('@/lib/host')>()),
    isDesktopApp: () => host.desktopApp
}))

// Change server asks through PrimeVue's confirmation service; the dialog showing
// the question is PlayerLayout's, so here only the question itself is observed.
const confirmRequire = vi.fn<(options: ConfirmationOptions) => void>()
vi.mock('primevue/useconfirm', () => ({ useConfirm: () => ({ require: confirmRequire }) }))

// Stubs so the spec asserts what the view PASSES to the shelves (its own
// responsibility) rather than their markup — BrowseShelf has its own spec.
const ScaffoldStub = {
    name: 'ContentScaffold',
    // navRoot typed, not just named: the view passes it as a valueless attribute,
    // which only casts to `true` for a declared Boolean prop.
    props: { title: String, navRoot: Boolean },
    template: '<div><slot name="title-actions" /><slot name="actions" /><slot /></div>'
}
const ShelfStub = {
    name: 'BrowseShelf',
    props: ['title', 'to', 'items', 'icon', 'loading', 'error', 'errorText', 'emptyText'],
    template: '<div class="shelf-stub">{{ title }}</div>'
}
const AlbumShelfStub = {
    name: 'BrowseAlbumShelf',
    props: ['folderId', 'title', 'icon'],
    template: '<div class="album-shelf-stub">{{ title }}</div>'
}
const MenuStub = {
    name: 'Menu',
    props: ['model'],
    methods: { toggle: () => {} },
    template: '<div class="menu-stub" />'
}

import MobileBrowseView from '@/views/MobileBrowseView.vue'
import { serverUrl } from '@/lib/host'

const mountView = () =>
    mount(MobileBrowseView, {
        global: {
            plugins: [PrimeVue],
            stubs: {
                ContentScaffold: ScaffoldStub,
                BrowseShelf: ShelfStub,
                BrowseAlbumShelf: AlbumShelfStub,
                Menu: MenuStub,
                RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' },
                Button: {
                    inheritAttrs: false,
                    template: '<button :class="$attrs.class" @click="$emit(\'click\')" />'
                }
            }
        }
    })

const sectionTitles = (w: ReturnType<typeof mountView>) =>
    w.findAll('.shelf-stub, .album-shelf-stub').map((el) => el.text())

const shelfByTitle = (w: ReturnType<typeof mountView>, title: string) =>
    w.findAllComponents(ShelfStub).find((s) => s.props('title') === title)!

// Playlists, Genres and Radio only render when they hold something, so any test
// about the page's shape has to put something in them first.
const fillSections = (): void => {
    playlists.value = [{ id: 'pl-1', name: 'Roadtrip' }]
    genres.value = [{ value: 'Jazz' }]
    stations.value = [{ id: 'st-1', name: 'Radio One' }]
}

const menuLabels = (w: ReturnType<typeof mountView>) =>
    (w.findComponent(MenuStub).props('model') as MenuItem[]).map((item) =>
        item.separator ? '—' : item.label
    )

beforeEach(() => {
    push.mockReset()
    replace.mockReset()
    logoutMutate.mockReset()
    switchServer.mockReset()
    confirmRequire.mockReset()
    host.desktopApp = false
    serverUrl.value = 'http://nas.local:8075'
    shell.value = 'mobile'
    useDiscoveryFeed.mockClear()
    folders.value = []
    foldersPending.value = false
    foldersError.value = false
    playlists.value = []
    playlistsPending.value = false
    playlistsError.value = false
    genres.value = []
    genresPending.value = false
    stations.value = []
    stationsPending.value = false
    isAdmin.value = false
    canSignOut.value = true
    managementApi.value = true
    wishlist.value = []
    wishlistError.value = false
    wishlistEnabled.mockReset()
})

describe('MobileBrowseView sections', () => {
    it('renders the sections in the sidebar’s order, libraries first in server order', () => {
        fillSections()
        folders.value = [
            { id: 1, name: 'Music' },
            { id: 2, name: 'Audiobooks' }
        ]
        expect(sectionTitles(mountView())).toEqual([
            'Music',
            'Audiobooks',
            'Playlists',
            'Genres',
            'Radio'
        ])
    })

    it('gives the only library its own shelf', () => {
        fillSections()
        folders.value = [{ id: 1, name: 'Music' }]
        expect(sectionTitles(mountView())).toEqual([
            'Music',
            'Playlists',
            'Genres',
            'Radio'
        ])
    })

    it('adds no per-library shelf when there is no library', () => {
        fillSections()
        folders.value = []
        expect(sectionTitles(mountView())).toEqual(['Playlists', 'Genres', 'Radio'])
    })

    // D5: each library has its own shelf, so the whole-catalog Library shelf
    // and its Discovery request are gone.
    it('has no whole-catalog Library shelf and loads no Discovery feed', () => {
        fillSections()
        folders.value = [{ id: 1, name: 'Main' }]
        const w = mountView()
        expect(sectionTitles(w)).not.toContain('Library')
        expect(w.findAllComponents(ShelfStub).map((s) => s.props('to'))).not.toContainEqual({ name: 'library' })
        expect(useDiscoveryFeed).not.toHaveBeenCalled()
    })

    it('points every section at the full view it samples', () => {
        fillSections()
        folders.value = [
            { id: 1, name: 'Music' },
            { id: 2, name: 'Audiobooks' }
        ]
        const w = mountView()
        expect(shelfByTitle(w, 'Playlists').props('to')).toEqual({ name: 'playlists' })
        expect(shelfByTitle(w, 'Genres').props('to')).toEqual({ name: 'genres' })
        expect(shelfByTitle(w, 'Radio').props('to')).toEqual({ name: 'radio' })
        expect(w.findComponent(AlbumShelfStub).props('folderId')).toBe(1)
    })

    it('caps and keys the playlist, genre and radio shelves', () => {
        playlists.value = Array.from({ length: BROWSE_SHELF_SIZE + 2 }, (_, i) => ({
            id: `pl-${i}`,
            name: `List ${i}`
        }))
        // Genres are keyed by `value`: they carry no id at all.
        genres.value = [{ value: 'Jazz' }, { value: 'Rock' }]
        stations.value = [{ id: 'st-1', name: 'Radio One' }]
        const w = mountView()
        expect(shelfByTitle(w, 'Playlists').props('items')).toHaveLength(BROWSE_SHELF_SIZE)
        expect(
            (shelfByTitle(w, 'Genres').props('items') as Array<{ key: string }>).map((i) => i.key)
        ).toEqual(['Jazz', 'Rock'])
        expect(
            (shelfByTitle(w, 'Radio').props('items') as Array<{ key: string }>)[0].key
        ).toBe('st-1')
    })

    it('passes each section its own loading and error state', () => {
        fillSections()
        playlistsError.value = true
        const w = mountView()
        expect(shelfByTitle(w, 'Playlists').props('error')).toBe(true)
        expect(shelfByTitle(w, 'Genres').props('error')).toBe(false)
    })
})

// A heading and a "See all" over empty space is chrome pointing at nothing, so
// these three sections are left out rather than shown empty.
describe('MobileBrowseView empty sections', () => {
    it('leaves out Playlists, Genres and Radio when they hold nothing', () => {
        expect(sectionTitles(mountView())).toEqual([])
    })

    it('leaves out only the sections that are empty', () => {
        genres.value = [{ value: 'Jazz' }]
        expect(sectionTitles(mountView())).toEqual(['Genres'])
    })

    // Hiding this one would report a network failure as "you have no playlists".
    it('keeps an item-less section that failed to load, for its error line', () => {
        playlistsError.value = true
        const w = mountView()
        expect(sectionTitles(w)).toEqual(['Playlists'])
        expect(shelfByTitle(w, 'Playlists').props('error')).toBe(true)
    })
})

// With no library and nothing in Playlists, Genres or Radio there is no shelf
// at all, so the page says why instead of looking blank.
describe('MobileBrowseView empty page', () => {
    const hint = (w: ReturnType<typeof mountView>) => w.find('.empty-state')

    it('says there is no library yet when nothing has a shelf', () => {
        const w = mountView()
        expect(hint(w).exists()).toBe(true)
        expect(hint(w).find('.empty-title').text()).toBe('No libraries yet')
        expect(hint(w).text()).toContain('Ask an administrator to create a library.')
        expect(hint(w).find('a').exists()).toBe(false)
    })

    it('links an admin with the management API to the library settings', () => {
        isAdmin.value = true
        const link = hint(mountView()).find('a')
        expect(link.exists()).toBe(true)
        expect(link.attributes('href')).toBe('/settings/libraries')
    })

    it('sends an admin without the management API to an administrator', () => {
        isAdmin.value = true
        managementApi.value = false
        const w = mountView()
        expect(hint(w).find('a').exists()).toBe(false)
        expect(hint(w).text()).toContain('Ask an administrator to create a library.')
    })

    it('is gone once a library or any other section has something to show', () => {
        folders.value = [{ id: 1, name: 'Music' }]
        expect(hint(mountView()).exists()).toBe(false)
        folders.value = []
        stations.value = [{ id: 'st-1', name: 'Radio One' }]
        expect(hint(mountView()).exists()).toBe(false)
    })

    it('is not shown before the libraries have loaded', () => {
        folders.value = undefined
        foldersPending.value = true
        expect(hint(mountView()).exists()).toBe(false)
    })

    // Any of them may still bring a shelf, so the hint would flash and vanish.
    it.each([
        ['Playlists', playlistsPending],
        ['Genres', genresPending],
        ['Radio', stationsPending]
    ])('is not shown while the %s request is still loading', (_, pending) => {
        pending.value = true
        expect(hint(mountView()).exists()).toBe(false)
    })

    // The same message as bare /library (LibraryRootView), not a blank page and
    // not "No libraries yet" for a request that never answered.
    it('says it could not load the libraries when that request fails', () => {
        folders.value = undefined
        foldersError.value = true
        const w = mountView()
        expect(hint(w).exists()).toBe(true)
        expect(hint(w).find('.empty-title').text()).toBe('Could not load the libraries')
        expect(hint(w).text()).not.toContain('No libraries yet')
    })

    // The other shelves still render, but the missing libraries are a failure,
    // not an absence.
    it('says it could not load the libraries above the shelves that did load', () => {
        fillSections()
        folders.value = undefined
        foldersError.value = true
        const w = mountView()
        expect(hint(w).find('.empty-title').text()).toBe('Could not load the libraries')
        expect(sectionTitles(w)).toEqual(['Playlists', 'Genres', 'Radio'])
    })
})

describe('MobileBrowseView wishlist section', () => {
    it('is an admin-only section after Radio, linking to the wishlist', () => {
        fillSections()
        isAdmin.value = true
        const w = mountView()
        expect(sectionTitles(w).slice(-2)).toEqual(['Radio', 'Wishlist'])
        expect(shelfByTitle(w, 'Wishlist').props('to')).toEqual({ name: 'wishlist' })
    })

    it('summarizes the list instead of a strip of cards', () => {
        isAdmin.value = true
        wishlist.value = [
            { id: 1, in_library: true },
            { id: 2, in_library: false }
        ]
        const shelf = shelfByTitle(mountView(), 'Wishlist')
        expect(shelf.props('items')).toEqual([])
        expect(shelf.props('emptyText')).toBe('2 items · 1 in library')
    })

    it('is left out for a non-admin and in a key session, without a request', () => {
        expect(sectionTitles(mountView())).not.toContain('Wishlist')
        const gate = wishlistEnabled.mock.calls[0][0] as { value: boolean }
        expect(gate.value).toBe(false)

        isAdmin.value = true
        managementApi.value = false
        expect(sectionTitles(mountView())).not.toContain('Wishlist')
    })
})

describe('MobileBrowseView header', () => {
    it('tells the scaffold it is the nav root, so it grows no hamburger to itself', () => {
        expect(mountView().findComponent(ScaffoldStub).props('navRoot')).toBe(true)
    })

    // The phone's home surface carries the app's identity, like the desktop
    // sidebar's brand — and it is the h1, so the scaffold's own title stays
    // empty rather than the page having two headings.
    it('heads the page with the Aether brand instead of a title', () => {
        const w = mountView()
        expect(w.findComponent(ScaffoldStub).props('title')).toBe('')
        const brand = w.find('h1.browse-brand')
        expect(brand.exists()).toBe(true)
        expect(brand.text()).toBe('Aether')
        expect(brand.findComponent(BrandMark).exists()).toBe(true)
    })

    it('the search action opens the search view', async () => {
        const w = mountView()
        await w.find('.browse-search-btn').trigger('click')
        expect(push).toHaveBeenCalledWith({ name: 'search' })
    })

    // Same entries and order as UserMenu's popup — the desktop's account
    // surface — and this is the phone's only way out, since UserMenu lives in
    // the desktop sidebar.
    it('the ⋮ menu mirrors the desktop account menu', () => {
        expect(menuLabels(mountView())).toEqual(['User settings', 'About', '—', 'Log out'])
    })

    it('offers Admin only to admins', () => {
        isAdmin.value = true
        expect(menuLabels(mountView())).toEqual([
            'User settings',
            'Admin',
            'About',
            '—',
            'Log out'
        ])
    })

    it('offers Admin only with the management API, even to an admin', () => {
        isAdmin.value = true
        managementApi.value = false
        expect(menuLabels(mountView())).toEqual(['User settings', 'About', '—', 'Log out'])
    })

    it('drops Log out when there is no session (auth method none)', () => {
        canSignOut.value = false
        expect(menuLabels(mountView())).toEqual(['User settings', 'About'])
    })

    it('the ⋮ entries navigate and log out', () => {
        isAdmin.value = true
        const items = mountView().findComponent(MenuStub).props('model') as MenuItem[]
        const run = (label: string) =>
            items.find((i) => i.label === label)!.command!({ originalEvent: new Event('click'), item: {} })
        run('User settings')
        expect(push).toHaveBeenCalledWith('/user-settings')
        run('Admin')
        expect(push).toHaveBeenCalledWith('/settings')
        run('About')
        expect(push).toHaveBeenCalledWith('/about')
        run('Log out')
        expect(logoutMutate).toHaveBeenCalled()
    })
})

// The ⋮ menu is the phone's whole account surface, so Change server has to be
// there too (UserMenu, the desktop's, is not on the phone shell). What the
// question says and how it is answered is useChangeServer's own spec; the menu
// has to put the entry in place and raise the question.
describe('MobileBrowseView Change server', () => {
    const items = (w: ReturnType<typeof mountView>) =>
        w.findComponent(MenuStub).props('model') as MenuItem[]
    const run = (w: ReturnType<typeof mountView>, label: string) =>
        items(w).find((i) => i.label === label)!.command!({
            originalEvent: new Event('click'),
            item: {}
        })

    // The page's own origin is the server there, so there is none to change: even
    // with an address known, the menu lists what it always did.
    it('is not offered in a browser tab', () => {
        expect(menuLabels(mountView())).toEqual(['User settings', 'About', '—', 'Log out'])
    })

    describe('in the desktop app', () => {
        beforeEach(() => {
            host.desktopApp = true
        })

        it('sits between the separator and Log out, as in the desktop account menu', () => {
            expect(menuLabels(mountView())).toEqual([
                'User settings',
                'About',
                '—',
                'Change server',
                'Log out'
            ])
        })

        it('keeps the entries admins get', () => {
            isAdmin.value = true
            expect(menuLabels(mountView())).toEqual([
                'User settings',
                'Admin',
                'About',
                '—',
                'Change server',
                'Log out'
            ])
        })

        it('is the only entry below the separator when there is no session to end', () => {
            canSignOut.value = false
            expect(menuLabels(mountView())).toEqual([
                'User settings',
                'About',
                '—',
                'Change server'
            ])
        })

        it('has the same icon as the desktop menu’s entry', () => {
            const entry = items(mountView()).find((i) => i.label === 'Change server')!
            expect(entry.icon).toBe('ms-dns')
        })

        it('asks before leaving, naming the server', () => {
            run(mountView(), 'Change server')

            expect(confirmRequire).toHaveBeenCalledOnce()
            expect(confirmRequire).toHaveBeenCalledWith(
                expect.objectContaining({
                    group: CHANGE_SERVER_GROUP,
                    header: 'Change server',
                    // the wording is useChangeServer.spec's to pin
                    message: expect.stringMatching(/^Disconnect from nas\.local:8075\? /),
                    acceptLabel: 'Change server',
                    rejectLabel: 'Cancel'
                })
            )
            // Nothing happens before the answer.
            expect(switchServer).not.toHaveBeenCalled()
        })

        it('switches server once the question is accepted, without logging out twice', () => {
            run(mountView(), 'Change server')

            confirmRequire.mock.calls[0][0].accept!()

            expect(switchServer).toHaveBeenCalledOnce()
            expect(switchServer).toHaveBeenCalledWith()
            // switchServer signs out by itself; the Log out entry would repeat it.
            expect(logoutMutate).not.toHaveBeenCalled()
        })
    })
})

// The desktop shell has the sidebar, so this page has no place there — the
// mirror of HomeView's mobile-side redirect.
describe('MobileBrowseView shell guard', () => {
    it('replaces the route with the library on the desktop shell', () => {
        shell.value = 'desktop'
        mountView()
        expect(replace).toHaveBeenCalledWith({ name: 'library' })
    })

    it('stays put on the mobile shell', () => {
        mountView()
        expect(replace).not.toHaveBeenCalled()
    })
})
