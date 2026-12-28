import { describe, it, expect, vi, beforeEach } from 'vitest'
import { ref } from 'vue'
import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import type { MusicFolder } from '@/types/subsonic'

// Bare /library is no library of its own (D1): it sends the reader on to the
// first library in the admin order, at its default view, or — with none —
// says so, pointing admins at the settings that create one.
const replace = vi.fn()
vi.mock('vue-router', () => ({
    useRoute: () => ({ params: {}, query: {}, hash: '' }),
    useRouter: () => ({ replace, push: vi.fn() })
}))

// undefined = the music folders are still loading.
const foldersRef = ref<MusicFolder[] | undefined>(undefined)
const foldersError = ref<Error | null>(null)
vi.mock('@/composables/useSubsonicQueries', () => ({
    useMusicFolders: () => ({ data: foldersRef, error: foldersError })
}))

const isAdmin = ref(false)
const managementApi = ref(true)
vi.mock('@/composables/useAuth', () => ({
    useAuth: () => ({ isAdmin, managementApi })
}))

import LibraryRootView from '@/views/LibraryRootView.vue'

const folder = (id: number, name: string): MusicFolder => ({
    id,
    name,
    views: ['discover', 'artists', 'albums'],
    defaultView: 'discover'
})

const mountView = () =>
    mount(LibraryRootView, {
        global: { plugins: [PrimeVue], stubs: { RouterLink: RouterLinkStub } }
    })

beforeEach(() => {
    replace.mockReset()
    foldersRef.value = undefined
    foldersError.value = null
    isAdmin.value = false
    managementApi.value = true
})

describe('LibraryRootView', () => {
    it('replaces itself with the first library in order, at its bare path', () => {
        foldersRef.value = [folder(7, 'Main'), folder(2, 'Jazz')]
        mountView()
        expect(replace).toHaveBeenCalledTimes(1)
        expect(replace).toHaveBeenCalledWith({ name: 'library-folder', params: { folderId: '7' } })
    })

    it('waits for the music folders, then redirects once they arrive', async () => {
        const w = mountView()
        expect(replace).not.toHaveBeenCalled()
        expect(w.find('.empty-state').exists()).toBe(false)

        foldersRef.value = [folder(3, 'Main')]
        await flushPromises()
        expect(replace).toHaveBeenCalledWith({ name: 'library-folder', params: { folderId: '3' } })
    })

    // With no library there is nowhere to go: the page stays put and says so,
    // so nothing bounces between /library and itself.
    it('shows an empty state and never redirects when there is no library', async () => {
        foldersRef.value = []
        const w = mountView()
        await flushPromises()
        expect(replace).not.toHaveBeenCalled()
        expect(w.find('.empty-state').text()).toContain('No libraries')
    })

    it('links admins to the library settings', () => {
        foldersRef.value = []
        isAdmin.value = true
        const link = mountView().findComponent(RouterLinkStub)
        expect(link.exists()).toBe(true)
        expect(link.props('to')).toBe('/settings/libraries')
    })

    it('gives everyone else no settings link, only who can add one', () => {
        foldersRef.value = []
        const w = mountView()
        expect(w.findComponent(RouterLinkStub).exists()).toBe(false)
        expect(w.find('.empty-state').text()).toContain('administrator')
    })

    // A key session has no /api/v0, so the settings would not open for it.
    it('gives an admin without the management API no settings link', () => {
        foldersRef.value = []
        isAdmin.value = true
        managementApi.value = false
        expect(mountView().findComponent(RouterLinkStub).exists()).toBe(false)
    })

    it('says the libraries could not be loaded when the folders fail', () => {
        foldersError.value = new Error('boom')
        const w = mountView()
        expect(replace).not.toHaveBeenCalled()
        expect(w.find('.empty-state').text()).toContain('Could not load the libraries')
    })
})
