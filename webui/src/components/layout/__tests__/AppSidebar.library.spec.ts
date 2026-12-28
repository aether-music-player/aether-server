import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { ref } from 'vue'
import { createPinia, setActivePinia } from 'pinia'

// Guards the libraries in the sidebar: there is no whole-catalog root any more,
// only the libraries, listed strictly in the server's (admin) order. Back-to-back
// single-entry libraries share one run of entries; a library that splits its
// views is a section of its own, wherever the order puts it. Now Playing/Search
// sit above, Playlists/Genres/Radio past the spacer below.

const pushSpy = vi.fn()
const route: { name: string; path: string; params: Record<string, string> } = {
    name: 'home',
    path: '/',
    params: {}
}
vi.mock('vue-router', () => ({
    useRoute: () => route,
    useRouter: () => ({ push: pushSpy })
}))

const foldersRef = ref<MusicFolder[]>([])
vi.mock('@/composables/useSubsonicQueries', () => ({
    useMusicFolders: () => ({ data: foldersRef })
}))
vi.mock('@/composables/useTheme', () => ({
    useTheme: () => ({
        hiddenUnlocked: ref(false),
        unlockHiddenThemes: vi.fn(),
        cycleHiddenTheme: vi.fn(() => ({ label: 'X' }))
    })
}))
// A non-admin: these layouts are about the libraries, and the admin-only
// Wishlist entry (AppSidebar.spec.ts) would only lengthen every one of them.
vi.mock('@/composables/useAuth', () => ({ useAuth: () => ({ isAdmin: ref(false), managementApi: ref(true) }) }))
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: vi.fn() }) }))

import AppSidebar from '@/components/layout/AppSidebar.vue'
import { useUiStore } from '@/store/uiStore'
import type { MusicFolder } from '@/types/subsonic'

const mountSidebar = () =>
    mount(AppSidebar, { global: { directives: { tooltip: {} }, stubs: { UserMenu: true } } })

// The nav in DOM order, each spacer as '---' and a section header by its text,
// so an entry crossing a spacer fails too, not just a reorder within a group.
const navLayout = () =>
    mountSidebar()
        .findAll('.sidebar-nav > *')
        .map((n) => (n.classes('nav-separator') ? '---' : n.text()))

const navItem = (label: string) =>
    mountSidebar()
        .findAll('.sidebar-nav .nav-item')
        .find((n) => n.text() === label)!

const single = (id: number, name: string): MusicFolder => ({ id, name })
const split = (id: number, name: string): MusicFolder => ({
    id,
    name,
    views: ['artists', 'albums'],
    defaultView: 'albums',
    splitViews: true
})

beforeEach(() => {
    setActivePinia(createPinia())
    pushSpy.mockReset()
    foldersRef.value = []
    Object.assign(route, { name: 'home', path: '/', params: {} })
})

describe('AppSidebar libraries', () => {
    it('puts Now Playing and Search above the libraries', () => {
        foldersRef.value = [single(1, 'Main')]
        const labels = mountSidebar()
            .findAll('.sidebar-nav .nav-item')
            .map((n) => n.text())
        expect(labels.slice(0, 2)).toEqual(['Now Playing', 'Search'])
    })

    // The whole-catalog root is gone: no "Library" header, no Discover/Artists/
    // Albums entries of its own.
    it('lists no root block and no generic Library header', () => {
        foldersRef.value = [single(1, 'Main')]
        expect(navLayout()).toEqual([
            'Now Playing',
            'Search',
            '---',
            'Main',
            '---',
            'Playlists',
            'Genres',
            'Radio'
        ])
    })

    it('lists only the fixed entries when there is no library', () => {
        expect(navLayout()).toEqual(['Now Playing', 'Search', '---', 'Playlists', 'Genres', 'Radio'])
    })

    it('routes a single-entry library to its bare path', async () => {
        foldersRef.value = [single(1, 'Main')]
        await navItem('Main').trigger('click')
        expect(pushSpy).toHaveBeenCalledWith('/library/1')
    })

    it('keeps back-to-back single-entry libraries in one run, in server order', () => {
        foldersRef.value = [single(3, 'Zulu'), single(1, 'Alpha')]
        expect(navLayout()).toEqual([
            'Now Playing',
            'Search',
            '---',
            'Zulu',
            'Alpha',
            '---',
            'Playlists',
            'Genres',
            'Radio'
        ])
    })

    // D16: the order is the admin's, so a split library placed first shows first,
    // and the single-entry libraries around it break into runs.
    it('interleaves split sections and single-entry runs strictly in server order', () => {
        foldersRef.value = [split(2, 'Classical'), single(1, 'Main'), single(4, 'Jazz'), split(5, 'Rock'), single(6, 'Pop')]
        expect(navLayout()).toEqual([
            'Now Playing',
            'Search',
            '---',
            'Classical',
            'Artists',
            'Albums',
            '---',
            'Main',
            'Jazz',
            '---',
            'Rock',
            'Artists',
            'Albums',
            '---',
            'Pop',
            '---',
            'Playlists',
            'Genres',
            'Radio'
        ])
    })
})

// A library set to split its views gets a section of its own: a header with its
// name, then an entry per view it offers.
describe('AppSidebar split libraries', () => {
    const sectionItems = () =>
        mountSidebar()
            .findAll('.sidebar-nav .nav-item')
            .filter((n) => n.text() === 'Artists' || n.text() === 'Albums')

    it('routes the view it opens on to the bare path and the others to a segment', async () => {
        foldersRef.value = [split(2, 'Classical')]
        const [artists, albums] = sectionItems()
        await artists.trigger('click')
        expect(pushSpy).toHaveBeenLastCalledWith('/library/2/artists')
        await albums.trigger('click')
        expect(pushSpy).toHaveBeenLastCalledWith('/library/2')
    })

    it('marks only the view shown active, the bare path being the default view', () => {
        foldersRef.value = [split(2, 'Classical')]
        Object.assign(route, { name: 'library-folder', path: '/library/2', params: { folderId: '2' } })
        expect(sectionItems().map((n) => n.classes('active'))).toEqual([false, true])

        route.params = { folderId: '2', mode: 'artists' }
        expect(sectionItems().map((n) => n.classes('active'))).toEqual([true, false])
    })

    // A server without musicFolderViews sends no views: the section offers the
    // base views, opening on Discover, rather than nothing.
    it('offers the base views, Discover first and at the bare path, for a folder without views', async () => {
        foldersRef.value = [{ id: 7, name: 'Elsewhere', splitViews: true }]
        Object.assign(route, {
            name: 'library-folder',
            path: '/library/7',
            params: { folderId: '7' }
        })
        const items = mountSidebar()
            .findAll('.sidebar-nav .nav-item')
            .filter((n) => ['Discover', 'Artists', 'Albums'].includes(n.text()))
        expect(items.map((n) => n.text())).toEqual(['Discover', 'Artists', 'Albums'])
        expect(items.map((n) => n.classes('active'))).toEqual([true, false, false])
        await items[0].trigger('click')
        expect(pushSpy).toHaveBeenLastCalledWith('/library/7')
        await items[1].trigger('click')
        expect(pushSpy).toHaveBeenLastCalledWith('/library/7/artists')
    })

    it('drops the section header when collapsed, keeping the spacer that sets it apart', () => {
        foldersRef.value = [split(2, 'Classical')]
        useUiStore().sidebarCollapsed = true
        const layout = navLayout()
        expect(layout).not.toContain('Classical')
        expect(layout.filter((n) => n === '---')).toHaveLength(2)
    })
})

// D17: the `D` shortcut opens the first library at its default view, so its
// badge sits on that entry — the bare /library/<id> one — and nowhere else.
describe('AppSidebar library shortcut badge', () => {
    const anchors = () => mountSidebar().findAll('[data-shortcut="library"]')

    it('goes on the first library when it is a single entry', () => {
        foldersRef.value = [single(3, 'Zulu'), split(2, 'Classical')]
        const found = anchors()
        expect(found).toHaveLength(1)
        expect(found[0].text()).toBe('Zulu')
    })

    it("goes on a split first library's default-view entry", async () => {
        foldersRef.value = [split(2, 'Classical'), single(1, 'Main')]
        const found = anchors()
        expect(found).toHaveLength(1)
        expect(found[0].text()).toBe('Albums')
        await found[0].trigger('click')
        expect(pushSpy).toHaveBeenCalledWith('/library/2')
    })

    it('is absent with no library', () => {
        expect(anchors()).toHaveLength(0)
    })
})
