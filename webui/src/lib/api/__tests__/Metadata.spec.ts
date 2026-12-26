import { describe, it, expect, vi, beforeEach } from 'vitest'

const get = vi.fn()
const post = vi.fn()

vi.mock('@/lib/api/client', () => ({
    apiClient: {
        get: (...a: unknown[]) => get(...a),
        post: (...a: unknown[]) => post(...a)
    }
}))

import * as Metadata from '@/lib/api/Metadata'

beforeEach(() => {
    get.mockReset()
    post.mockReset()
})

describe('Metadata API — picture writes', () => {
    it('deletePicture marks the removal safe to retry', async () => {
        post.mockResolvedValue({ data: { ok: true } })
        await Metadata.deletePicture('Main', ['a.mp3'], 'Front Cover', 'folder')
        expect(post).toHaveBeenCalledWith(
            '/metadata/pictures/removals',
            { scan_folder: 'Main', paths: ['a.mp3'], type: 'Front Cover', slot: 'folder' },
            expect.objectContaining({ idempotent: true })
        )
    })

    it('applyPicture stays unmarked (it re-uploads the image)', async () => {
        post.mockResolvedValue({ data: { ok: true } })
        await Metadata.applyPicture(new FormData())
        expect(post.mock.calls[0][2]).not.toHaveProperty('idempotent')
    })
})

describe('Metadata API — identify', () => {
    it('identifyTracks and identifyAlbum mark themselves safe to retry', async () => {
        post.mockResolvedValue({ data: { results: [], options: [], errors: [], missing: [] } })
        const signal = new AbortController().signal

        await Metadata.identifyTracks({ scan_folder: 'Main', paths: ['a.mp3'] }, signal)
        await Metadata.identifyAlbum({ scan_folder: 'Main', paths: ['a.mp3', 'b.mp3'] }, signal)

        expect(post).toHaveBeenNthCalledWith(
            1,
            '/metadata/identify',
            { scan_folder: 'Main', paths: ['a.mp3'] },
            expect.objectContaining({ idempotent: true, signal })
        )
        expect(post).toHaveBeenNthCalledWith(
            2,
            '/metadata/identify-album',
            { scan_folder: 'Main', paths: ['a.mp3', 'b.mp3'] },
            expect.objectContaining({ idempotent: true, signal })
        )
    })
})

describe('Metadata API — searchFolders', () => {
    it('GETs /metadata/folders with the query and returns folders + truncated', async () => {
        get.mockResolvedValue({
            data: {
                folders: [{ name: 'fire up', path: 'Alexia dixon/fire up', has_subfolders: false }],
                truncated: true
            }
        })
        const res = await Metadata.searchFolders('Music', 'up')
        expect(get).toHaveBeenCalledWith('/metadata/folders', {
            params: { scan_folder: 'Music', q: 'up' }
        })
        expect(res.folders.map((f) => f.path)).toEqual(['Alexia dixon/fire up'])
        expect(res.truncated).toBe(true)
    })

    it('defaults truncated to false when the server omits it', async () => {
        get.mockResolvedValue({ data: { folders: [] } })
        const res = await Metadata.searchFolders('Music', 'x')
        expect(res.truncated).toBe(false)
    })
})

describe('Metadata API — candidate image info', () => {
    it('getArtistImageCandidateInfo GETs the artist probe with mbid + url', async () => {
        const meta = { width: 1000, height: 1000, format: 'jpeg', bytes: 250880 }
        get.mockResolvedValue({ data: meta })
        const res = await Metadata.getArtistImageCandidateInfo('mbid-1', 'https://p.example/a.jpg')
        expect(get).toHaveBeenCalledWith('/metadata/artist-image/candidate-info', {
            params: { mbid: 'mbid-1', url: 'https://p.example/a.jpg' }
        })
        expect(res).toEqual(meta)
    })

    it('getPictureCandidateInfo GETs the cover probe with the url', async () => {
        const meta = { width: 500, height: 500, format: 'png', bytes: 1536 }
        get.mockResolvedValue({ data: meta })
        const res = await Metadata.getPictureCandidateInfo('https://caa.example/f.jpg')
        expect(get).toHaveBeenCalledWith('/metadata/pictures/candidate-info', {
            params: { url: 'https://caa.example/f.jpg' }
        })
        expect(res).toEqual(meta)
    })
})
