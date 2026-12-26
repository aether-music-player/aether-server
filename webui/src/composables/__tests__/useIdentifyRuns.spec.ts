import { describe, it, expect, vi, beforeEach } from 'vitest'
import { useIdentifyCache } from '@/composables/useIdentifyCache'
import { useIdentifyRuns } from '@/composables/useIdentifyRuns'
import type {
    IdentifyAlbumRequest,
    IdentifyAlbumResponse,
    IdentifyRequest,
    IdentifyTrackResult,
    Track
} from '@/types/metadata'

// The runs composable instantiates the identify mutations (which need a toast
// provider) at setup; stub those and drive the API through spies instead. The
// stubs carry a real isPending that tracks the in-flight call, so the loading
// assertions below are about the composable, not about the stub.
const identifySpy = vi.hoisted(() => vi.fn())
const identifyAlbumSpy = vi.hoisted(() => vi.fn())
const identifyPending = vi.hoisted(() => ({ value: false }))
const identifyAlbumPending = vi.hoisted(() => ({ value: false }))
vi.mock('@/composables/useMetadataEditor', async (importActual) => {
    const actual = await importActual<typeof import('@/composables/useMetadataEditor')>()
    const track = (
        spy: typeof identifySpy,
        pending: { value: boolean }
    ) => async (vars: unknown) => {
        pending.value = true
        try {
            return await spy(vars)
        } finally {
            pending.value = false
        }
    }
    return {
        ...actual,
        useIdentifyTracks: () => ({
            mutateAsync: track(identifySpy, identifyPending),
            isPending: identifyPending
        }),
        useIdentifyAlbum: () => ({
            mutateAsync: track(identifyAlbumSpy, identifyAlbumPending),
            isPending: identifyAlbumPending
        })
    }
})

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
    disc_subtitle: '', grouping: '',
    compilation: false,
    mb_artist_ids: [],
    mb_album_artist_ids: [],
    mb_recording_id: '',
    mb_release_id: '',
    mb_release_group_id: ''
})

const mkResult = (path: string, over: Partial<IdentifyTrackResult> = {}): IdentifyTrackResult => ({
    path,
    candidates: [
        { recording_mbid: `rec-${path}`, title: `Title ${path}`, artists: [], score: 0.9, releases: [] }
    ],
    ...over
})

const mkAlbumResponse = (album: string): IdentifyAlbumResponse => ({
    options: [
        {
            release_mbid: `rel-${album}`,
            release_group_mbid: `rg-${album}`,
            album,
            year: 1991,
            artists: [],
            track_count: 2,
            disc_count: 1,
            enriched: true,
            matched_count: 2,
            mean_score: 0.9,
            assignments: [],
            tracks: []
        }
    ],
    errors: [{ path: 'c.mp3', error: 'could not be read' }],
    missing: []
})

// The body the spies were called with, so a test can assert which paths were
// actually asked for.
function lastBody(spy: typeof identifySpy): IdentifyRequest | IdentifyAlbumRequest {
    return spy.mock.calls[spy.mock.calls.length - 1][0].body
}

beforeEach(() => {
    useIdentifyCache().clear()
    identifySpy.mockReset()
    identifyAlbumSpy.mockReset()
    // The album flow fingerprints through the per-track endpoint first; by default
    // every requested file fingerprints fine.
    identifySpy.mockImplementation(async (vars: { body: IdentifyRequest }) =>
        vars.body.paths.map((p) => mkResult(p))
    )
})

describe('useIdentifyRuns track identification', () => {
    it('asks the server for uncached paths and shows the results', async () => {
        identifySpy.mockResolvedValue([mkResult('a.mp3')])
        const runs = useIdentifyRuns(() => 'Main')

        await runs.identify([mkTrack('a.mp3')])

        expect(identifySpy).toHaveBeenCalledTimes(1)
        expect(lastBody(identifySpy)).toEqual({ scan_folder: 'Main', paths: ['a.mp3'] })
        expect(runs.trackDialog.value).toBe(true)
        expect(runs.trackResults.value.map((r) => r.path)).toEqual(['a.mp3'])
    })

    it('reuses the cached results when the same files are identified again', async () => {
        identifySpy.mockResolvedValue([mkResult('a.mp3')])
        const runs = useIdentifyRuns(() => 'Main')
        await runs.identify([mkTrack('a.mp3')])
        runs.trackDialog.value = false

        await runs.identify([mkTrack('a.mp3')])

        expect(identifySpy).toHaveBeenCalledTimes(1)
        expect(runs.trackDialog.value).toBe(true)
        expect(runs.trackResults.value.map((r) => r.path)).toEqual(['a.mp3'])
    })

    it('asks only for the paths it has no answer for, and merges both in selection order', async () => {
        identifySpy.mockResolvedValue([mkResult('a.mp3')])
        const runs = useIdentifyRuns(() => 'Main')
        await runs.identify([mkTrack('a.mp3')])

        identifySpy.mockResolvedValue([mkResult('b.mp3')])
        await runs.identify([mkTrack('b.mp3'), mkTrack('a.mp3')])

        expect(identifySpy).toHaveBeenCalledTimes(2)
        expect(lastBody(identifySpy)).toEqual({ scan_folder: 'Main', paths: ['b.mp3'] })
        expect(runs.trackResults.value.map((r) => r.path)).toEqual(['b.mp3', 'a.mp3'])
    })

    it('asks again for a path whose identification failed', async () => {
        identifySpy.mockResolvedValue([mkResult('a.mp3', { candidates: [], error: 'fpcalc failed' })])
        const runs = useIdentifyRuns(() => 'Main')
        await runs.identify([mkTrack('a.mp3')])

        await runs.identify([mkTrack('a.mp3')])

        expect(identifySpy).toHaveBeenCalledTimes(2)
    })

    it('keeps the dialog open with the error and caches nothing when the request fails', async () => {
        identifySpy.mockRejectedValue(new Error('boom'))
        const runs = useIdentifyRuns(() => 'Main')

        await runs.identify([mkTrack('a.mp3')])

        expect(runs.trackDialog.value).toBe(true)
        expect(runs.identifyError.value).toBe('boom')
        await runs.identify([mkTrack('a.mp3')])
        expect(identifySpy).toHaveBeenCalledTimes(2)
    })

    it('refetches the paths of a forced re-identify instead of serving the cache', async () => {
        identifySpy.mockResolvedValue([mkResult('a.mp3')])
        const runs = useIdentifyRuns(() => 'Main')
        await runs.identify([mkTrack('a.mp3')])

        await runs.identify([mkTrack('a.mp3')], { force: true })

        expect(identifySpy).toHaveBeenCalledTimes(2)
        expect(lastBody(identifySpy)).toEqual({ scan_folder: 'Main', paths: ['a.mp3'] })
    })

    it('does nothing without a scan folder or without files', async () => {
        const runs = useIdentifyRuns(() => null)
        await runs.identify([mkTrack('a.mp3')])
        const withScanFolder = useIdentifyRuns(() => 'Main')
        await withScanFolder.identify([])
        expect(identifySpy).not.toHaveBeenCalled()
    })

    it('reports a run that reaches the server as loading', async () => {
        identifySpy.mockImplementation(() => new Promise(() => {}))
        const runs = useIdentifyRuns(() => 'Main')

        void runs.identify([mkTrack('a.mp3')])

        expect(runs.isIdentifying.value).toBe(true)
        runs.cancelIdentify()
    })

    it('reports a cached run as not loading, so no spinner replaces the results', async () => {
        identifySpy.mockResolvedValue([mkResult('a.mp3')])
        const runs = useIdentifyRuns(() => 'Main')
        await runs.identify([mkTrack('a.mp3')])
        runs.trackDialog.value = false

        // Synchronous by design for a full cache hit: there is nothing to await,
        // so the dialog never passes through a loading state.
        const done = runs.identify([mkTrack('a.mp3')])
        expect(runs.isIdentifying.value).toBe(false)
        expect(runs.trackResults.value).toHaveLength(1)
        await done
    })

    it('cancelling a run aborts the request', async () => {
        let seen: AbortSignal | undefined
        identifySpy.mockImplementation((vars: { signal?: AbortSignal }) => {
            seen = vars.signal
            return new Promise(() => {})
        })
        const runs = useIdentifyRuns(() => 'Main')
        void runs.identify([mkTrack('a.mp3')])

        runs.cancelIdentify()

        expect(seen?.aborted).toBe(true)
    })
})

describe('useIdentifyRuns forgetAll', () => {
    it('drops the cached answers, so the next run asks the server again', async () => {
        identifySpy.mockResolvedValue([mkResult('a.mp3')])
        identifyAlbumSpy.mockResolvedValue(mkAlbumResponse('Album A'))
        const runs = useIdentifyRuns(() => 'Main')
        await runs.identify([mkTrack('a.mp3')])
        await runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')])

        runs.forgetAll()

        await runs.identify([mkTrack('a.mp3')])
        await runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')])
        // identify(a), the album's phase 1 for b only (a is cached), then the same
        // two again after the cache was dropped.
        expect(identifySpy).toHaveBeenCalledTimes(4)
        expect(identifyAlbumSpy).toHaveBeenCalledTimes(2)
    })
})

describe('useIdentifyRuns album identification', () => {
    it('asks the server and shows the options and per-path errors', async () => {
        identifyAlbumSpy.mockResolvedValue(mkAlbumResponse('Album A'))
        const runs = useIdentifyRuns(() => 'Main')

        await runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')])

        expect(identifyAlbumSpy).toHaveBeenCalledTimes(1)
        expect(runs.albumDialog.value).toBe(true)
        expect(runs.albumOptions.value.map((o) => o.album)).toEqual(['Album A'])
        expect(runs.albumPathErrors.value).toEqual([{ path: 'c.mp3', error: 'could not be read' }])
    })

    it('reuses the cached response for the same selection', async () => {
        identifyAlbumSpy.mockResolvedValue(mkAlbumResponse('Album A'))
        const runs = useIdentifyRuns(() => 'Main')
        await runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')])
        runs.albumDialog.value = false

        await runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')])

        expect(identifyAlbumSpy).toHaveBeenCalledTimes(1)
        expect(runs.albumDialog.value).toBe(true)
        expect(runs.albumOptions.value.map((o) => o.album)).toEqual(['Album A'])
        expect(runs.albumPathErrors.value).toHaveLength(1)
    })

    it('asks again for a different selection', async () => {
        identifyAlbumSpy.mockResolvedValue(mkAlbumResponse('Album A'))
        const runs = useIdentifyRuns(() => 'Main')
        await runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')])

        await runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3'), mkTrack('c.mp3')])

        expect(identifyAlbumSpy).toHaveBeenCalledTimes(2)
    })

    it('refetches a forced re-identify instead of serving the cache', async () => {
        identifyAlbumSpy.mockResolvedValue(mkAlbumResponse('Album A'))
        const runs = useIdentifyRuns(() => 'Main')
        await runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')])

        await runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')], { force: true })

        expect(identifyAlbumSpy).toHaveBeenCalledTimes(2)
    })

    it('keeps the dialog open with the error and caches nothing when the request fails', async () => {
        identifySpy.mockResolvedValue([mkResult('a.mp3'), mkResult('b.mp3')])
        identifyAlbumSpy.mockRejectedValue(new Error('boom'))
        const runs = useIdentifyRuns(() => 'Main')

        await runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')])

        expect(runs.albumDialog.value).toBe(true)
        expect(runs.albumError.value).toBe('boom')
        await runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')])
        expect(identifyAlbumSpy).toHaveBeenCalledTimes(2)
    })

    it('needs two files, since one file is not an album', async () => {
        const runs = useIdentifyRuns(() => 'Main')
        await runs.identifyAlbum([mkTrack('a.mp3')])
        expect(identifyAlbumSpy).not.toHaveBeenCalled()
    })

    it('cancelling a run aborts the request', async () => {
        let seen: AbortSignal | undefined
        identifyAlbumSpy.mockImplementation((vars: { signal?: AbortSignal }) => {
            seen = vars.signal
            return new Promise(() => {})
        })
        const runs = useIdentifyRuns(() => 'Main')
        void runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')])
        // Let the fingerprint phase finish so the resolve is the request in flight.
        await vi.waitFor(() => expect(seen).toBeDefined())

        runs.cancelAlbumIdentify()

        expect(seen?.aborted).toBe(true)
    })

    it('reports a run that reaches the server as loading, a cached one as not', async () => {
        identifyAlbumSpy.mockImplementation(() => new Promise(() => {}))
        const runs = useIdentifyRuns(() => 'Main')
        void runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')])
        expect(runs.isIdentifyingAlbum.value).toBe(true)
        runs.cancelAlbumIdentify()

        identifyAlbumSpy.mockResolvedValue(mkAlbumResponse('Album A'))
        await runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')])
        runs.albumDialog.value = false

        const done = runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')])
        expect(runs.isIdentifyingAlbum.value).toBe(false)
        expect(runs.albumOptions.value).toHaveLength(1)
        await done
    })

    it('keeps the tracks the run was launched for, so the dialog can list them', async () => {
        identifyAlbumSpy.mockResolvedValue(mkAlbumResponse('Album A'))
        const runs = useIdentifyRuns(() => 'Main')
        await runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')])
        expect(runs.albumTracks.value.map((t) => t.path)).toEqual(['a.mp3', 'b.mp3'])
    })
})

// ----- Batched identification of big selections -----

const smallLimits = () => ({ read_paths: 50, write_paths: 50, identify_paths: 2 })
const five = ['a.mp3', 'b.mp3', 'c.mp3', 'd.mp3', 'e.mp3']
const fiveTracks = () => five.map(mkTrack)
const calledPaths = () => identifySpy.mock.calls.map((c) => c[0].body.paths)

const OUTAGE = 'The identification service (AcoustID) is not answering. Try again in a moment.'
const BUSY_HINT =
    ' The server may be busy fingerprinting other files; try again, or ask the admin to raise Identify.FingerprintWorkers.'

// A rejection shaped like axios', so apiErrorMessage reads its message and the
// busy hint reads its status.
function httpError(status: number, message: string) {
    return Object.assign(new Error(message), { response: { status } })
}

// A row whose AcoustID lookup failed: the service's fault, not the file's.
const lookupFailed = (p: string) =>
    mkResult(p, { candidates: [], error: 'lookup failed', error_kind: 'lookup' })

describe('useIdentifyRuns batched track identification', () => {
    it('identifies uncached tracks in chunks of the identify cap', async () => {
        const steps: Array<{ done: number; total: number } | null> = []
        const seenResults: number[] = []
        const runs = useIdentifyRuns(() => 'Main', smallLimits)
        identifySpy.mockImplementation(async (vars: { body: IdentifyRequest }) => {
            steps.push(runs.identifyProgress.value && { ...runs.identifyProgress.value })
            seenResults.push(runs.trackResults.value.length)
            return vars.body.paths.map((p) => mkResult(p))
        })

        await runs.identify(fiveTracks())

        expect(calledPaths()).toEqual([
            ['a.mp3', 'b.mp3'],
            ['c.mp3', 'd.mp3'],
            ['e.mp3']
        ])
        // Progress before each request: nothing, 2/5 and 4/5 done; null once finished.
        expect(steps).toEqual([
            { done: 0, total: 5 },
            { done: 2, total: 5 },
            { done: 4, total: 5 }
        ])
        // The results grow chunk by chunk.
        expect(seenResults).toEqual([0, 2, 4])
        expect(runs.trackResults.value.map((r) => r.path)).toEqual(five)
        expect(runs.identifyProgress.value).toBeNull()
        expect(runs.isIdentifying.value).toBe(false)
    })

    it('stops at the first failing chunk and keeps earlier results', async () => {
        identifySpy
            .mockResolvedValueOnce([mkResult('a.mp3'), mkResult('b.mp3')])
            .mockRejectedValueOnce(httpError(500, 'The lookup broke.'))
        const runs = useIdentifyRuns(() => 'Main', smallLimits)

        await runs.identify(fiveTracks())

        expect(identifySpy).toHaveBeenCalledTimes(2)
        expect(runs.trackResults.value.map((r) => r.path)).toEqual(['a.mp3', 'b.mp3'])
        expect(runs.identifyError.value).toBe('The lookup broke.')
        expect(runs.trackDialog.value).toBe(true)
        expect(runs.isIdentifying.value).toBe(false)
        expect(runs.identifyProgress.value).toBeNull()
    })

    it('cancel stops the later chunks', async () => {
        let release: (rows: IdentifyTrackResult[]) => void = () => {}
        identifySpy.mockImplementationOnce(
            () => new Promise<IdentifyTrackResult[]>((resolve) => (release = resolve))
        )
        const runs = useIdentifyRuns(() => 'Main', smallLimits)
        const done = runs.identify(fiveTracks())

        runs.cancelIdentify()
        release([mkResult('a.mp3'), mkResult('b.mp3')])
        await done

        expect(identifySpy).toHaveBeenCalledTimes(1)
        expect(runs.trackResults.value).toEqual([])
        expect(runs.identifyProgress.value).toBeNull()
    })

    it('reports a service outage once, not per file', async () => {
        const lookup = (p: string) =>
            mkResult(p, { candidates: [], error: 'lookup failed', error_kind: 'lookup' })
        identifySpy.mockImplementation(async (vars: { body: IdentifyRequest }) =>
            vars.body.paths.map(lookup)
        )
        const runs = useIdentifyRuns(() => 'Main', smallLimits)

        await runs.identify(fiveTracks())

        expect(runs.identifyError.value).toBe(OUTAGE)
        expect(runs.trackResults.value).toEqual([])
        expect(runs.trackDialog.value).toBe(true)
    })

    it('stops at the first batch whose every lookup failed', async () => {
        identifySpy.mockImplementation(async (vars: { body: IdentifyRequest }) =>
            vars.body.paths.map(lookupFailed)
        )
        const runs = useIdentifyRuns(() => 'Main', smallLimits)

        await runs.identify(fiveTracks())

        expect(identifySpy).toHaveBeenCalledTimes(1)
        expect(runs.identifyError.value).toBe(OUTAGE)
        expect(runs.trackResults.value).toEqual([])
    })

    it('stops on an outage mid-run and keeps the rows it already has', async () => {
        identifySpy
            .mockResolvedValueOnce([mkResult('a.mp3'), mkResult('b.mp3')])
            .mockResolvedValueOnce([lookupFailed('c.mp3'), lookupFailed('d.mp3')])
        const runs = useIdentifyRuns(() => 'Main', smallLimits)

        await runs.identify(fiveTracks())

        expect(identifySpy).toHaveBeenCalledTimes(2)
        expect(runs.identifyError.value).toBe(OUTAGE)
        expect(runs.trackResults.value.map((r) => r.path)).toEqual(['a.mp3', 'b.mp3'])
    })

    it('reads a lone failed lookup after identified files as that file’s error', async () => {
        identifySpy.mockImplementation(async (vars: { body: IdentifyRequest }) =>
            vars.body.paths.map((p) => (p === 'e.mp3' ? lookupFailed(p) : mkResult(p)))
        )
        const runs = useIdentifyRuns(() => 'Main', smallLimits)

        await runs.identify(fiveTracks())

        expect(identifySpy).toHaveBeenCalledTimes(3)
        expect(runs.identifyError.value).toBeNull()
        expect(runs.trackResults.value).toHaveLength(5)
    })

    it('keeps per-file rows when only some lookups failed', async () => {
        identifySpy.mockImplementation(async (vars: { body: IdentifyRequest }) =>
            vars.body.paths.map((p) =>
                p === 'b.mp3'
                    ? mkResult(p, { candidates: [], error: 'lookup failed', error_kind: 'lookup' })
                    : mkResult(p)
            )
        )
        const runs = useIdentifyRuns(() => 'Main', smallLimits)

        await runs.identify(fiveTracks())

        expect(runs.identifyError.value).toBeNull()
        expect(runs.trackResults.value).toHaveLength(5)
    })

    it('clears the previous error when a new run starts', async () => {
        identifySpy.mockRejectedValueOnce(new Error('boom'))
        const runs = useIdentifyRuns(() => 'Main', smallLimits)
        await runs.identify([mkTrack('a.mp3')])
        expect(runs.identifyError.value).toBe('boom')

        await runs.identify([mkTrack('a.mp3')])

        expect(runs.identifyError.value).toBeNull()
    })
})

describe('useIdentifyRuns batched album identification', () => {
    it('fingerprints the album in chunks, then resolves once', async () => {
        const phases: Array<string | null> = []
        const runs = useIdentifyRuns(() => 'Main', smallLimits)
        identifySpy.mockImplementation(async (vars: { body: IdentifyRequest }) => {
            phases.push(runs.albumPhase.value)
            return vars.body.paths.map((p) => mkResult(p))
        })
        identifyAlbumSpy.mockImplementation(async () => {
            phases.push(runs.albumPhase.value)
            return mkAlbumResponse('Album A')
        })

        await runs.identifyAlbum(fiveTracks())

        expect(calledPaths()).toEqual([
            ['a.mp3', 'b.mp3'],
            ['c.mp3', 'd.mp3'],
            ['e.mp3']
        ])
        expect(identifyAlbumSpy).toHaveBeenCalledTimes(1)
        expect(lastBody(identifyAlbumSpy)).toEqual({ scan_folder: 'Main', paths: five })
        expect(phases).toEqual(['fingerprinting', 'fingerprinting', 'fingerprinting', 'matching'])
        expect(runs.albumPhase.value).toBeNull()
        expect(runs.albumProgress.value).toBeNull()
        expect(runs.isIdentifyingAlbum.value).toBe(false)
        expect(runs.albumOptions.value.map((o) => o.album)).toEqual(['Album A'])
    })

    it('reports album fingerprint progress', async () => {
        const steps: Array<{ done: number; total: number } | null> = []
        const runs = useIdentifyRuns(() => 'Main', smallLimits)
        identifySpy.mockImplementation(async (vars: { body: IdentifyRequest }) => {
            steps.push(runs.albumProgress.value && { ...runs.albumProgress.value })
            return vars.body.paths.map((p) => mkResult(p))
        })
        identifyAlbumSpy.mockResolvedValue(mkAlbumResponse('Album A'))

        await runs.identifyAlbum(fiveTracks())

        expect(steps).toEqual([
            { done: 0, total: 5 },
            { done: 2, total: 5 },
            { done: 4, total: 5 }
        ])
    })

    it('leaves files that failed to fingerprint out of the resolve', async () => {
        identifySpy.mockImplementation(async (vars: { body: IdentifyRequest }) =>
            vars.body.paths.map((p) =>
                p === 'c.mp3'
                    ? mkResult(p, { candidates: [], error: 'could not be read', error_kind: 'fingerprint' })
                    : mkResult(p)
            )
        )
        identifyAlbumSpy.mockResolvedValue({ options: mkAlbumResponse('A').options, errors: [], missing: [] })
        const runs = useIdentifyRuns(() => 'Main', smallLimits)

        await runs.identifyAlbum(fiveTracks())

        expect(lastBody(identifyAlbumSpy)).toEqual({
            scan_folder: 'Main',
            paths: ['a.mp3', 'b.mp3', 'd.mp3', 'e.mp3']
        })
        expect(runs.albumPathErrors.value).toEqual([{ path: 'c.mp3', error: 'could not be read' }])
    })

    it('re-fingerprints missing paths once, then reports them', async () => {
        identifyAlbumSpy
            .mockResolvedValueOnce({ ...mkAlbumResponse('A'), errors: [], missing: ['b.mp3'] })
            .mockResolvedValueOnce({ ...mkAlbumResponse('A'), errors: [], missing: ['b.mp3'] })
        const runs = useIdentifyRuns(() => 'Main')

        await runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')])

        // Phase 1 (both), the retry round for the missing path only.
        expect(calledPaths()).toEqual([['a.mp3', 'b.mp3'], ['b.mp3']])
        expect(identifyAlbumSpy).toHaveBeenCalledTimes(2)
        expect(runs.albumPathErrors.value).toEqual([
            { path: 'b.mp3', error: 'could not be fingerprinted' }
        ])
        expect(runs.albumError.value).toBeNull()
        expect(runs.albumOptions.value).toHaveLength(1)
    })

    it('reads a missing field an older server left out as nothing missing', async () => {
        const old = mkAlbumResponse('A') as Partial<IdentifyAlbumResponse>
        delete old.missing
        identifyAlbumSpy.mockResolvedValue(old)
        const runs = useIdentifyRuns(() => 'Main')

        await runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')])

        expect(identifyAlbumSpy).toHaveBeenCalledTimes(1)
        expect(runs.albumError.value).toBeNull()
    })

    it('shows an album error instead of closing the dialog', async () => {
        identifySpy
            .mockResolvedValueOnce([mkResult('a.mp3'), mkResult('b.mp3')])
            .mockRejectedValueOnce(httpError(500, 'The lookup broke.'))
        const runs = useIdentifyRuns(() => 'Main', smallLimits)

        await runs.identifyAlbum(fiveTracks())

        expect(identifyAlbumSpy).not.toHaveBeenCalled()
        expect(runs.albumError.value).toBe('The lookup broke.')
        expect(runs.albumDialog.value).toBe(true)
        expect(runs.isIdentifyingAlbum.value).toBe(false)
        expect(runs.albumPhase.value).toBeNull()
    })

    it('does not resolve when fewer than 2 files fingerprinted', async () => {
        identifySpy.mockImplementation(async (vars: { body: IdentifyRequest }) =>
            vars.body.paths.map((p) =>
                p === 'a.mp3'
                    ? mkResult(p)
                    : mkResult(p, { candidates: [], error: 'could not be read', error_kind: 'fingerprint' })
            )
        )
        const runs = useIdentifyRuns(() => 'Main')

        await runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')])

        expect(identifyAlbumSpy).not.toHaveBeenCalled()
        expect(runs.albumError.value).toBe(
            'Fewer than 2 files could be fingerprinted, so there is no album to match.'
        )
        expect(runs.albumDialog.value).toBe(true)
    })

    it('reports a service outage once, not per file', async () => {
        identifySpy.mockImplementation(async (vars: { body: IdentifyRequest }) =>
            vars.body.paths.map((p) =>
                mkResult(p, { candidates: [], error: 'lookup failed', error_kind: 'lookup' })
            )
        )
        const runs = useIdentifyRuns(() => 'Main')

        await runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')])

        expect(identifyAlbumSpy).not.toHaveBeenCalled()
        expect(runs.albumError.value).toBe(OUTAGE)
    })

    it('stops fingerprinting the album at the first batch whose every lookup failed', async () => {
        identifySpy.mockImplementation(async (vars: { body: IdentifyRequest }) =>
            vars.body.paths.map(lookupFailed)
        )
        const runs = useIdentifyRuns(() => 'Main', smallLimits)

        await runs.identifyAlbum(fiveTracks())

        expect(identifySpy).toHaveBeenCalledTimes(1)
        expect(identifyAlbumSpy).not.toHaveBeenCalled()
        expect(runs.albumError.value).toBe(OUTAGE)
        expect(runs.albumPhase.value).toBeNull()
    })

    it('keeps the album when the one re-fingerprinted file fails its lookup', async () => {
        const three = [mkTrack('a.mp3'), mkTrack('b.mp3'), mkTrack('c.mp3')]
        identifySpy
            .mockImplementationOnce(async (vars: { body: IdentifyRequest }) =>
                vars.body.paths.map((p) => mkResult(p))
            )
            .mockResolvedValueOnce([lookupFailed('c.mp3')])
        identifyAlbumSpy
            .mockResolvedValueOnce({ ...mkAlbumResponse('A'), errors: [], missing: ['c.mp3'] })
            .mockResolvedValueOnce({ ...mkAlbumResponse('A'), errors: [], missing: [] })
        const runs = useIdentifyRuns(() => 'Main')

        await runs.identifyAlbum(three)

        expect(identifyAlbumSpy).toHaveBeenCalledTimes(2)
        expect(lastBody(identifyAlbumSpy)).toEqual({ scan_folder: 'Main', paths: ['a.mp3', 'b.mp3'] })
        expect(runs.albumError.value).toBeNull()
        expect(runs.albumOptions.value).toHaveLength(1)
        expect(runs.albumPathErrors.value).toEqual([{ path: 'c.mp3', error: 'lookup failed' }])
    })

    it('shows an error when the resolve itself fails', async () => {
        identifyAlbumSpy.mockRejectedValue(httpError(500, 'MusicBrainz is down.'))
        const runs = useIdentifyRuns(() => 'Main')

        await runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')])

        expect(runs.albumError.value).toBe('MusicBrainz is down.')
        expect(runs.albumDialog.value).toBe(true)
    })

    it('skips fingerprinting for paths the per-track cache already answered', async () => {
        const runs = useIdentifyRuns(() => 'Main')
        await runs.identify([mkTrack('a.mp3'), mkTrack('b.mp3')])
        identifySpy.mockClear()
        identifyAlbumSpy.mockResolvedValue(mkAlbumResponse('A'))

        await runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')])

        expect(identifySpy).not.toHaveBeenCalled()
        expect(identifyAlbumSpy).toHaveBeenCalledTimes(1)
    })
})

describe('useIdentifyRuns busy hint', () => {
    it.each([
        ['a 504', httpError(504, 'Gateway Timeout')],
        ['a 502', httpError(502, 'Bad Gateway')],
        ['a network failure', 'connect ECONNREFUSED']
    ])('adds a busy hint when a batch fails with %s', async (_name, err) => {
        identifySpy.mockRejectedValue(err)
        const runs = useIdentifyRuns(() => 'Main')

        await runs.identify([mkTrack('a.mp3')])

        expect(runs.identifyError.value?.endsWith(BUSY_HINT)).toBe(true)
    })

    it('adds no hint to a 4xx', async () => {
        identifySpy.mockRejectedValue(httpError(400, 'Too many paths.'))
        const runs = useIdentifyRuns(() => 'Main')

        await runs.identify([mkTrack('a.mp3')])

        expect(runs.identifyError.value).toBe('Too many paths.')
    })

    it('adds the hint on the album flow too', async () => {
        identifyAlbumSpy.mockRejectedValue(httpError(504, 'Gateway Timeout'))
        const runs = useIdentifyRuns(() => 'Main')

        await runs.identifyAlbum([mkTrack('a.mp3'), mkTrack('b.mp3')])

        expect(runs.albumError.value).toBe(`Gateway Timeout${BUSY_HINT}`)
    })
})
