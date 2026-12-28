import { describe, it, expect, vi } from 'vitest'
import router from '@/router'

// The Library browse mode (Discover / Albums / Artists / Groupings) is a real
// path segment inside a library, not a URL hash. Bare /library is no view of its
// own: LibraryRootView sends it on to the first library.
describe('library routes', () => {
    it('resolves bare /library to the root view that picks the first library', async () => {
        const root = router.resolve('/library')
        expect(root.name).toBe('library')
        expect(root.params.folderId).toBeUndefined()
        expect(root.params.mode).toBeUndefined()
        const record = root.matched[0]
        const load = record.components?.default as () => Promise<{ default: { __name?: string } }>
        expect((await load()).default.__name).toBe('LibraryRootView')
    })

    // There is no whole-catalog library any more, so its view paths are gone
    // rather than forwarded (D9).
    it.each(['/library/artists', '/library/albums', '/library/groupings', '/library/discover'])(
        'no longer matches the root view path %s',
        (path) => {
            const warnSpy = vi.spyOn(console, 'warn').mockImplementation(() => {})
            expect(router.resolve(path).matched.length).toBe(0)
            warnSpy.mockRestore()
        }
    )

    it('resolves a numeric folder to its own route, with an optional trailing mode', () => {
        const folder = router.resolve('/library/5')
        expect(folder.name).toBe('library-folder')
        expect(folder.params.folderId).toBe('5')
        expect(folder.params.mode).toBe('')

        const folderArtists = router.resolve('/library/5/artists')
        expect(folderArtists.name).toBe('library-folder')
        expect(folderArtists.params.folderId).toBe('5')
        expect(folderArtists.params.mode).toBe('artists')
    })

    // A library's own Discover is a segment like its other views, since a
    // library may open on a different one.
    it('addresses discover as a segment inside a library', () => {
        const folderDiscover = router.resolve('/library/5/discover')
        expect(folderDiscover.name).toBe('library-folder')
        expect(folderDiscover.params.folderId).toBe('5')
        expect(folderDiscover.params.mode).toBe('discover')
    })

    // Per-folder deep links (e.g. BrowseAlbumShelf) navigate by name; the folderId
    // param must land on the folder route.
    it('resolves the folder route by name with a folderId param', () => {
        expect(
            router.resolve({ name: 'library-folder', params: { folderId: '5' } }).path
        ).toBe('/library/5')
    })
})
