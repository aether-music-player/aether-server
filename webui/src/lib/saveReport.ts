import type { PatchFields } from '@/types/metadata'

export interface FailedFile {
    path: string
    error: string
}

// SaveReport is everything one save did and did not manage to write.
export interface SaveReport {
    // Distinct tag paths the save tried.
    attempted: number
    // Distinct tag paths with ok results.
    saved: number
    // Per-file errors from the server, and every path of a request the server
    // refused (a 4xx) with its reason: nothing of those was written.
    failed: FailedFile[]
    // Paths of a batch whose request failed in transit or with a 5xx: they may
    // or may not be written.
    unknown: string[]
    // Distinct tag paths never sent because the save stopped at a failed
    // request; they stay staged.
    notSent: number
    transportError: string | null
    // An identity edit (album, album artists, release) landed on only some files.
    albumMaySplit: boolean
    // One sentence per picture / artist-image op that failed.
    pictureErrors: string[]
    // Tag edits not attempted because a picture write failed.
    skippedTagTracks: number
    // Reindex failed or pending or not queued.
    indexUnconfirmed: number
}

export function emptyReport(): SaveReport {
    return {
        attempted: 0,
        saved: 0,
        failed: [],
        unknown: [],
        notSent: 0,
        transportError: null,
        albumMaySplit: false,
        pictureErrors: [],
        skippedTagTracks: 0,
        indexUnconfirmed: 0
    }
}

// hasWriteProblem reports whether a write failed or may have failed — every
// problem but an index that is merely behind (the data is on disk then).
export function hasWriteProblem(r: SaveReport): boolean {
    return (
        r.failed.length > 0 ||
        r.unknown.length > 0 ||
        r.notSent > 0 ||
        r.transportError !== null ||
        r.albumMaySplit ||
        r.pictureErrors.length > 0 ||
        r.skippedTagTracks > 0
    )
}

// isIdentityPatch reports whether a patch sets a field that decides which album
// a track belongs to, so a partial write can split the album.
export function isIdentityPatch(fields: PatchFields): boolean {
    return (
        fields.album !== undefined ||
        fields.album_artists !== undefined ||
        fields.mb_release_id !== undefined
    )
}
