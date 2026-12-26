import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { createMemoryHistory, createRouter, RouterView } from 'vue-router'
import MetadataEditorView from '@/views/settings/MetadataEditorView.vue'
import type { Track } from '@/types/metadata'

// The real edit session runs here (it owns the report and the saving state);
// only the network edge and the query plumbing are stubbed.
const updateTracksSpy = vi.hoisted(() => vi.fn())
const reindexTracksSpy = vi.hoisted(() => vi.fn())
const pollReindexSpy = vi.hoisted(() => vi.fn())
const confirmRequire = vi.hoisted(() => vi.fn())
const tracksRef = vi.hoisted(() => ({ value: [] as Track[] }))
const capsRef = vi.hoisted(() => ({ value: { identify: true } as Record<string, unknown> }))

vi.mock('@/lib/api/Metadata', async (importActual) => {
    const actual = await importActual<typeof import('@/lib/api/Metadata')>()
    return {
        ...actual,
        updateTracks: (...args: unknown[]) => updateTracksSpy(...args),
        reindexTracks: (...args: unknown[]) => reindexTracksSpy(...args)
    }
})
vi.mock('@/composables/useReindexPolling', () => ({
    pollReindex: (...args: unknown[]) => pollReindexSpy(...args)
}))
vi.mock('@/composables/useMetadataEditor', async (importActual) => {
    const actual = await importActual<typeof import('@/composables/useMetadataEditor')>()
    return {
        ...actual,
        useTracks: () => ({
            data: tracksRef,
            isLoading: { value: false },
            refetch: vi.fn()
        }),
        useMetadataCapabilities: () => ({
            data: capsRef,
            isPending: { value: false }
        }),
        useIdentifyTracks: () => ({ mutateAsync: vi.fn(), isPending: { value: false } }),
        useIdentifyAlbum: () => ({ mutateAsync: vi.fn(), isPending: { value: false } }),
        useApplyPicture: () => ({ mutateAsync: vi.fn() }),
        useDeletePicture: () => ({ mutateAsync: vi.fn() })
    }
})
vi.mock('@/composables/useScanFolders', () => ({
    useScanFolders: () => ({ data: { value: [{ name: 'Music', available: true }] } })
}))
vi.mock('@tanstack/vue-query', async (importActual) => {
    const actual = await importActual<typeof import('@tanstack/vue-query')>()
    return { ...actual, useQueryClient: () => ({ invalidateQueries: vi.fn() }) }
})
vi.mock('primevue/usetoast', () => ({ useToast: () => ({ add: vi.fn() }) }))
vi.mock('primevue/useconfirm', () => ({ useConfirm: () => ({ require: confirmRequire }) }))

const mkTrack = (path: string): Track => ({
    path,
    name: path,
    title: '',
    artists: [],
    album_artists: [],
    album: '',
    genres: [],
    release_types: [],
    year: 0,
    track_number: 0,
    disc_number: 0,
    disc_subtitle: '',
    grouping: '',
    compilation: false,
    mb_artist_ids: [],
    mb_album_artist_ids: [],
    mb_recording_id: '',
    mb_release_id: '',
    mb_release_group_id: ''
})

const stubs = {
    Dialog: {
        name: 'Dialog',
        props: ['visible'],
        template: '<div v-if="visible"><slot /><slot name="footer" /></div>'
    },
    ConfirmDialog: true,
    Splitter: { name: 'Splitter', template: '<div><slot /></div>' },
    SplitterPanel: { name: 'SplitterPanel', template: '<div><slot /></div>' },
    Button: {
        name: 'Button',
        props: ['label'],
        inheritAttrs: false,
        template:
            '<button :data-test="$attrs[\'data-test\']" :aria-label="$attrs[\'aria-label\']" @click="$emit(\'click\')">{{ label }}</button>'
    },
    InputText: { name: 'InputText', props: ['modelValue'], template: '<input />' },
    FolderTree: { name: 'FolderTree', template: '<div />' },
    TrackList: { name: 'TrackList', template: '<div />' },
    EditPanel: { name: 'EditPanel', props: ['session'], template: '<div />' },
    IdentifyReviewDialog: true,
    IdentifyAlbumDialog: true
}

const names = ['a', 'b', 'c', 'd', 'e'].map((n) => `${n}.mp3`)

async function mountView() {
    const router = createRouter({
        history: createMemoryHistory(),
        routes: [
            { path: '/', component: MetadataEditorView },
            { path: '/other', component: defineComponent({ render: () => h('div', 'other') }) }
        ]
    })
    await router.push('/')
    await router.isReady()
    const w = mount(
        defineComponent({ render: () => h(RouterView) }),
        { global: { plugins: [router], stubs, directives: { tooltip: () => {} } } }
    )
    // Open the folder dialog and pick a folder so the session has a scan folder
    // and the tracks to diff against.
    await w.findAll('button')[0].trigger('click')
    w.findComponent({ name: 'FolderTree' }).vm.$emit('select', 'Artist/Album')
    await flushPromises()
    return { w, router }
}

type StagingSession = {
    stageField: (paths: string[], key: 'title', value: string) => void
    save: () => Promise<void>
    discardAll: () => void
}
function sessionOf(w: Awaited<ReturnType<typeof mountView>>['w']) {
    return w.findComponent({ name: 'EditPanel' }).props('session') as unknown as StagingSession
}

const okRows = (paths: string[]) => ({ results: paths.map((path) => ({ path, ok: true })) })

beforeEach(() => {
    updateTracksSpy.mockReset()
    reindexTracksSpy.mockReset()
    reindexTracksSpy.mockResolvedValue({ reindex: { execution_id: 'r1' } })
    pollReindexSpy.mockReset()
    pollReindexSpy.mockResolvedValue({ failed: 0, pending: 0 })
    confirmRequire.mockReset()
    capsRef.value = { identify: true }
    tracksRef.value = names.map(mkTrack)
})

afterEach(() => {
    vi.restoreAllMocks()
})

describe('MetadataEditorView save report', () => {
    it('opens the report dialog when a save has a failed file', async () => {
        updateTracksSpy.mockResolvedValue({
            results: [
                { path: 'a.mp3', ok: true },
                { path: 'b.mp3', ok: false, error: 'read-only' }
            ]
        })
        const { w } = await mountView()
        const s = sessionOf(w)
        s.stageField(['a.mp3', 'b.mp3'], 'title', 'New')
        await s.save()
        await flushPromises()

        const dlg = w.find('[data-test="save-report"]')
        expect(dlg.exists()).toBe(true)
        expect(dlg.text()).toContain('b.mp3 — read-only')

        await w.find('[data-test="save-report-close"]').trigger('click')
        expect(w.find('[data-test="save-report"]').exists()).toBe(false)
    })

    it('shows no dialog after a clean save', async () => {
        updateTracksSpy.mockImplementation(async (b: { paths: string[] }) => okRows(b.paths))
        const { w } = await mountView()
        const s = sessionOf(w)
        s.stageField(['a.mp3'], 'title', 'New')
        await s.save()
        await flushPromises()
        expect(w.find('[data-test="save-report"]').exists()).toBe(false)
    })

    it('shows the progress in the saving note while a save runs', async () => {
        capsRef.value = { identify: true, limits: { write_paths: 2 } }
        let release: () => void = () => {}
        const gate = new Promise<void>((r) => (release = r))
        updateTracksSpy
            .mockImplementationOnce(async (b: { paths: string[] }) => okRows(b.paths))
            .mockImplementation(async (b: { paths: string[] }) => {
                await gate
                return okRows(b.paths)
            })
        const { w } = await mountView()
        const s = sessionOf(w)
        s.stageField(names, 'title', 'New')
        const saving = s.save()
        await flushPromises()

        expect(w.find('[data-test="saving-note"]').text()).toBe('Saving 2 / 5…')

        release()
        await saving
        await flushPromises()
        expect(w.find('[data-test="saving-note"]').exists()).toBe(false)
    })
})

describe('MetadataEditorView leaving', () => {
    it('blocks route leave while a save runs', async () => {
        let release: () => void = () => {}
        const gate = new Promise<void>((r) => (release = r))
        updateTracksSpy.mockImplementation(async (b: { paths: string[] }) => {
            await gate
            return okRows(b.paths)
        })
        const { w, router } = await mountView()
        const s = sessionOf(w)
        const discard = vi.spyOn(s, 'discardAll')
        s.stageField(['a.mp3'], 'title', 'New')
        const saving = s.save()
        await flushPromises()

        const nav = router.push('/other')
        await flushPromises()
        expect(confirmRequire).toHaveBeenCalledTimes(1)
        const opts = confirmRequire.mock.calls[0][0]
        expect(opts.header).toBe('Save in progress')
        expect(opts.message).toBe(
            'A save is in progress. Wait until it finishes before leaving this page.'
        )
        expect(opts.acceptLabel).toBe('Stay')
        expect(opts.rejectLabel).toBeUndefined()

        // Accepting keeps the route.
        opts.accept()
        await nav
        await flushPromises()
        expect(router.currentRoute.value.path).toBe('/')
        expect(discard).not.toHaveBeenCalled()

        release()
        await saving
    })

    it('asks to discard staged changes when no save runs', async () => {
        const { w, router } = await mountView()
        sessionOf(w).stageField(['a.mp3'], 'title', 'New')
        await flushPromises()

        void router.push('/other')
        await flushPromises()
        expect(confirmRequire).toHaveBeenCalledTimes(1)
        expect(confirmRequire.mock.calls[0][0].header).toBe('Unsaved changes')
    })

    it('warns before closing the tab while a save runs', async () => {
        let release: () => void = () => {}
        const gate = new Promise<void>((r) => (release = r))
        updateTracksSpy.mockImplementation(async (b: { paths: string[] }) => {
            await gate
            return okRows(b.paths)
        })
        const { w } = await mountView()
        const s = sessionOf(w)

        const fire = () => {
            const ev = new Event('beforeunload', { cancelable: true })
            const prevent = vi.spyOn(ev, 'preventDefault')
            window.dispatchEvent(ev)
            return prevent
        }

        expect(fire()).not.toHaveBeenCalled()

        s.stageField(['a.mp3'], 'title', 'New')
        const saving = s.save()
        await flushPromises()
        expect(fire()).toHaveBeenCalled()

        release()
        await saving
        await flushPromises()
        expect(fire()).not.toHaveBeenCalled()
        w.unmount()
        expect(fire()).not.toHaveBeenCalled()
    })
})
