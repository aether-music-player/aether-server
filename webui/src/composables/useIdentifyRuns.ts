import { ref, type Ref } from 'vue'
import { useIdentifyAlbum, useIdentifyTracks } from '@/composables/useMetadataEditor'
import { mergeTrackResults, useIdentifyCache } from '@/composables/useIdentifyCache'
import { apiErrorMessage, isCanceledError } from '@/lib/apiError'
import { DEFAULT_LIMITS, type EditorLimits } from '@/lib/editorLimits'
import { chunkPaths } from '@/lib/pathChunks'
import { isNetworkFailure } from '@/lib/retry'
import type {
    AlbumOption,
    IdentifyAlbumResponse,
    IdentifyTrackResult,
    Track
} from '@/types/metadata'

// RunOptions.force skips the cache for this run: the user explicitly asked for a
// fresh answer (re-identify), which is the only way past a cached one.
export interface RunOptions {
    force?: boolean
}

// How far a batched run has got: files finished out of files asked for.
export interface RunProgress {
    done: number
    total: number
}

// The album run's two steps: fingerprinting the files batch by batch, then the
// single request that matches them onto a release.
export type AlbumPhase = 'fingerprinting' | 'matching'

const OUTAGE_MESSAGE =
    'The identification service (AcoustID) is not answering. Try again in a moment.'
const TOO_FEW_MESSAGE = 'Fewer than 2 files could be fingerprinted, so there is no album to match.'
const NOT_FINGERPRINTED = 'could not be fingerprinted'
// Starts with a space: it is appended to the message it explains.
const BUSY_HINT =
    ' The server may be busy fingerprinting other files; try again, or ask the admin to raise Identify.FingerprintWorkers.'

// A batch that times out at a gateway (502/504) or never gets an answer usually
// means the server is busy fingerprinting other files, not that this request is
// wrong; say so, because the bare "Gateway Timeout" gives the user no next step.
// A 4xx is a real answer about the request and gets no hint.
export function identifyErrorMessage(err: unknown): string {
    const base = apiErrorMessage(err)
    const status = (err as { response?: { status?: number } } | null)?.response?.status
    const busy = status !== undefined ? status === 502 || status === 504 : isNetworkFailure(err)
    return busy ? `${base}${BUSY_HINT}` : base
}

// Every row of a batch failed at the AcoustID lookup: the service is down, not
// the files. One sentence beats a row of identical errors.
function isOutage(rows: IdentifyTrackResult[]): boolean {
    return rows.length > 0 && rows.every((r) => r.error && r.error_kind === 'lookup')
}

/**
 * useIdentifyRuns drives the metadata editor's two identify flows — per-track
 * and per-album — over the shared identify cache. It owns the dialog visibility,
 * the results the dialogs render, and the abort controllers behind Cancel.
 *
 * A big selection never goes to the server in one request: both flows
 * fingerprint through `/metadata/identify` in batches of `limits().identify_paths`
 * and stop at the first batch that fails. The album flow then asks
 * `/metadata/identify-album` once, which ranks the whole selection from the
 * fingerprints the batches left in the server's cache.
 *
 * The cache is what makes reopening a dialog free: a run whose answers are all
 * cached never touches the network, so `isIdentifying` stays false and the
 * dialog opens straight onto the results rather than flashing its progress note.
 */
export function useIdentifyRuns(
    scanFolder: () => string | null,
    limits: () => EditorLimits = () => DEFAULT_LIMITS
) {
    const cache = useIdentifyCache()
    const identifyMutation = useIdentifyTracks()
    const identifyAlbumMutation = useIdentifyAlbum()

    // What a batched fingerprint pass ended with. `stopped` means the run was
    // cancelled or superseded and nobody is listening any more; `failed` carries
    // the rejection of the first batch that did not answer, or, with `outage`,
    // marks the batch whose every lookup failed (its rows are left out).
    interface BatchOutcome {
        rows: IdentifyTrackResult[]
        stopped: boolean
        failed: boolean
        outage?: boolean
        error?: unknown
    }

    interface PassOptions {
        // Sees the rows so far after every batch.
        onBatch?: (rows: IdentifyTrackResult[]) => void
        // Stop the pass at an AcoustID outage instead of running every batch
        // into the same failed lookup. Off for the album's retry round, which
        // only runs after files were identified: there a failed lookup is that
        // file's error and the album already matched stays.
        stopOnOutage: boolean
    }

    // fingerprintInBatches identifies `paths` one batch after another under the
    // run's controller, caching each batch's rows as it lands (which also warms
    // the server's fingerprint cache for the album resolve).
    //
    // A batch whose every lookup failed means AcoustID is down, so the pass
    // stops there rather than spend a fingerprint and a lookup on each file
    // left. One exception: a lone file after the pass identified others is
    // only that file's failure, not evidence of an outage.
    async function fingerprintInBatches(
        folder: string,
        paths: string[],
        abort: AbortController,
        progress: Ref<RunProgress | null>,
        opts: PassOptions
    ): Promise<BatchOutcome> {
        const rows: IdentifyTrackResult[] = []
        let identified = false
        let done = 0
        progress.value = { done, total: paths.length }
        for (const batch of chunkPaths(paths, limits().identify_paths)) {
            if (abort.signal.aborted) return { rows, stopped: true, failed: false }
            let fresh: IdentifyTrackResult[]
            try {
                fresh = await identifyMutation.mutateAsync({
                    body: { scan_folder: folder, paths: batch },
                    signal: abort.signal
                })
            } catch (error) {
                if (abort.signal.aborted || isCanceledError(error)) {
                    return { rows, stopped: true, failed: false }
                }
                return { rows, stopped: false, failed: true, error }
            }
            // A late answer must not land in the cache or the dialog of a run
            // the user already dismissed.
            if (abort.signal.aborted) return { rows, stopped: true, failed: false }
            if (opts.stopOnOutage && isOutage(fresh) && !(identified && fresh.length === 1)) {
                return { rows, stopped: false, failed: true, outage: true }
            }
            if (fresh.some((r) => !r.error)) identified = true
            cache.putTrackResults(folder, fresh)
            rows.push(...fresh)
            done += batch.length
            progress.value = { done, total: paths.length }
            opts.onBatch?.(rows)
        }
        return { rows, stopped: false, failed: false }
    }

    // ----- Per-track identification -----

    const trackResults = ref<IdentifyTrackResult[]>([])
    const trackDialog = ref(false)
    // The files the current run was launched for, so the dialog's progress note
    // can name a count before any result exists.
    const pendingTracks = ref<Track[]>([])
    // Only a run that actually reaches the server is "identifying": a fully
    // cached run resolves before the dialog can render, and a spinner for it
    // would flicker over results that are already there. Tracked here rather
    // than read off the mutation's isPending, which cannot tell the difference.
    const isIdentifying = ref(false)
    // Files done out of files asked for, while a batched run is in flight.
    const identifyProgress = ref<RunProgress | null>(null)
    // Why the run stopped early, shown in the dialog: an error toast alone is gone
    // in seconds, and the dialog is where the user is looking.
    const identifyError = ref<string | null>(null)

    // The controller for the request currently in flight, so Cancel can abort it.
    let identifyAbort: AbortController | null = null

    async function identify(tracks: Track[], opts: RunOptions = {}) {
        const folder = scanFolder()
        if (folder === null || tracks.length === 0) return

        // A new run supersedes any in-flight one: abort it so its fingerprint
        // pass and rate-limited AcoustID lookups stop, and its late response
        // cannot repopulate this run's dialog.
        cancelIdentify()

        const paths = tracks.map((t) => t.path)
        const { cached, missing } = opts.force
            ? { cached: [], missing: paths }
            : cache.getTrackResults(folder, paths)

        // Open on click, before any request resolves: each uncached file costs a
        // fingerprint run plus a rate-limited AcoustID call, so a button that
        // looks inert that long reads as broken. Seeding the results with the
        // cached ones means a fully cached run opens straight onto the review
        // table with no progress state at all.
        pendingTracks.value = tracks
        trackResults.value = cached
        identifyError.value = null
        identifyProgress.value = null
        trackDialog.value = true
        if (missing.length === 0) return

        const abort = new AbortController()
        identifyAbort = abort
        isIdentifying.value = true
        try {
            const run = await fingerprintInBatches(folder, missing, abort, identifyProgress, {
                stopOnOutage: true,
                onBatch: (rows) => (trackResults.value = mergeTrackResults(paths, cached, rows))
            })
            // Cancelled or superseded: the dialog belongs to someone else now.
            if (run.stopped) return
            if (run.failed) {
                // The batches before the failure stay on screen and in the cache;
                // the dialog stays open so the message is read, not toasted away.
                // An outage is one sentence instead of a row of identical failures.
                identifyError.value = run.outage ? OUTAGE_MESSAGE : identifyErrorMessage(run.error)
            }
        } finally {
            if (identifyAbort === abort) {
                identifyAbort = null
                isIdentifying.value = false
                identifyProgress.value = null
            }
        }
    }

    // Cancel means stop the work, not just hide the dialog: the request is
    // holding a fingerprint pass and rate-limited AcoustID lookups open.
    function cancelIdentify() {
        identifyAbort?.abort()
        identifyAbort = null
        isIdentifying.value = false
        identifyProgress.value = null
    }

    // ----- Album identification -----

    const albumOptions = ref<AlbumOption[]>([])
    const albumPathErrors = ref<Array<{ path: string; error: string }>>([])
    const albumTracks = ref<Track[]>([])
    const albumDialog = ref(false)
    // Same rule as isIdentifying: a cache hit is not a load.
    const isIdentifyingAlbum = ref(false)
    // Which step an album run is in, and how far its fingerprint step has got.
    const albumPhase = ref<AlbumPhase | null>(null)
    const albumProgress = ref<RunProgress | null>(null)
    // Why the run could not produce options, shown in the dialog.
    const albumError = ref<string | null>(null)

    let albumAbort: AbortController | null = null

    // Album identification in two phases. Phase 1 fingerprints the files that have
    // no answer yet in batches (filling the server's fingerprint cache); phase 2
    // asks identify-album once, which ranks the whole selection from that cache.
    // The server names the paths it holds no fingerprint for (evicted, say) in
    // `missing`: those are fingerprinted once more and resolved once more, and a
    // path still missing after that is reported rather than looped on.
    async function identifyAlbum(tracks: Track[], opts: RunOptions = {}) {
        const folder = scanFolder()
        // Album identification maps a SET onto one release, so a lone file has
        // nothing to map; per-track Identify is strictly better there.
        if (folder === null || tracks.length < 2) return

        // Supersede any in-flight album run (see identify()).
        cancelAlbumIdentify()

        const paths = tracks.map((t) => t.path)
        const hit = opts.force ? undefined : cache.getAlbumResponse(folder, paths)

        albumTracks.value = tracks
        albumOptions.value = hit?.options ?? []
        albumPathErrors.value = hit?.errors ?? []
        albumError.value = null
        albumDialog.value = true
        if (hit) return

        const abort = new AbortController()
        albumAbort = abort
        isIdentifyingAlbum.value = true
        // Files that cannot join the album, with the reason, in the order found.
        const failed = new Map<string, string>()
        const failedErrors = () => [...failed].map(([path, error]) => ({ path, error }))
        const usable = () => paths.filter((p) => !failed.has(p))
        const resolve = (resolvePaths: string[]) =>
            identifyAlbumMutation.mutateAsync({
                body: { scan_folder: folder, paths: resolvePaths },
                signal: abort.signal
            })
        // fingerprint runs a batched pass and reports whether the run may go on;
        // when it may not, the dialog already says why (or the run was cancelled).
        // Only phase 1 stops on an outage: the retry round runs after files were
        // identified, so its failed lookups are per-file errors and the album
        // matched from the rest stays.
        async function fingerprint(toDo: string[], retry: boolean): Promise<boolean> {
            albumPhase.value = 'fingerprinting'
            const run = await fingerprintInBatches(folder as string, toDo, abort, albumProgress, {
                stopOnOutage: !retry
            })
            albumProgress.value = null
            if (run.stopped) return false
            if (run.failed) {
                albumError.value = run.outage ? OUTAGE_MESSAGE : identifyErrorMessage(run.error)
                return false
            }
            for (const r of run.rows) if (r.error) failed.set(r.path, r.error)
            if (usable().length < 2) {
                albumPathErrors.value = failedErrors()
                albumError.value = TOO_FEW_MESSAGE
                return false
            }
            return true
        }

        try {
            const toFingerprint = opts.force
                ? paths
                : cache.getTrackResults(folder, paths).missing
            if (toFingerprint.length > 0 && !(await fingerprint(toFingerprint, false))) return

            albumPhase.value = 'matching'
            let out = await resolve(usable())
            if (abort.signal.aborted) return
            const unfingerprinted = out.missing ?? []
            if (unfingerprinted.length > 0) {
                if (!(await fingerprint(unfingerprinted, true))) return
                albumPhase.value = 'matching'
                out = await resolve(usable())
                if (abort.signal.aborted) return
                for (const p of out.missing ?? []) failed.set(p, NOT_FINGERPRINTED)
            }

            const final: IdentifyAlbumResponse = {
                options: out.options,
                errors: [...failedErrors(), ...out.errors],
                missing: []
            }
            cache.putAlbumResponse(folder, paths, final)
            albumOptions.value = final.options
            albumPathErrors.value = final.errors
        } catch (error) {
            if (abort.signal.aborted || isCanceledError(error)) return
            // The dialog stays open on the message: there is nothing to review,
            // but a dialog that vanishes leaves the user guessing why.
            albumError.value = identifyErrorMessage(error)
        } finally {
            if (albumAbort === abort) {
                albumAbort = null
                isIdentifyingAlbum.value = false
                albumPhase.value = null
                albumProgress.value = null
            }
        }
    }

    function cancelAlbumIdentify() {
        albumAbort?.abort()
        albumAbort = null
        isIdentifyingAlbum.value = false
        albumPhase.value = null
        albumProgress.value = null
    }

    // forgetAll throws away every cached answer. Wired to the editor's Reload
    // button: reloading is the user saying "read this folder again", and a
    // cached fingerprint answer for a file that has since been replaced on disk
    // is exactly the stale case they are trying to clear.
    function forgetAll() {
        cache.clear()
    }

    return {
        trackResults,
        trackDialog,
        pendingTracks,
        isIdentifying,
        identifyProgress,
        identifyError,
        identify,
        cancelIdentify,
        albumOptions,
        albumPathErrors,
        albumTracks,
        albumDialog,
        isIdentifyingAlbum,
        albumPhase,
        albumProgress,
        albumError,
        identifyAlbum,
        cancelAlbumIdentify,
        forgetAll
    }
}
