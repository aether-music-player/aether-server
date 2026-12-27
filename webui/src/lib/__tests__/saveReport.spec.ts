import { describe, it, expect } from 'vitest'
import { emptyReport, hasWriteProblem, isIdentityPatch, type SaveReport } from '@/lib/saveReport'

describe('hasWriteProblem', () => {
    it('is false for an empty report', () => {
        expect(hasWriteProblem(emptyReport())).toBe(false)
    })

    it('ignores an unconfirmed index', () => {
        expect(hasWriteProblem({ ...emptyReport(), indexUnconfirmed: 3 })).toBe(false)
    })

    const problems: [string, Partial<SaveReport>][] = [
        ['failed', { failed: [{ path: 'a', error: 'x' }] }],
        ['unknown', { unknown: ['a'] }],
        ['notSent', { notSent: 4 }],
        ['transportError', { transportError: 'Network Error' }],
        ['albumMaySplit', { albumMaySplit: true }],
        ['pictureErrors', { pictureErrors: ['cover failed'] }],
        ['skippedTagTracks', { skippedTagTracks: 2 }]
    ]
    it.each(problems)('is true when %s is set', (_name, patch) => {
        expect(hasWriteProblem({ ...emptyReport(), ...patch })).toBe(true)
    })
})

describe('isIdentityPatch', () => {
    it('is true for album, album_artists and mb_release_id', () => {
        expect(isIdentityPatch({ album: 'A' })).toBe(true)
        expect(isIdentityPatch({ album_artists: ['A'] })).toBe(true)
        expect(isIdentityPatch({ mb_release_id: 'id' })).toBe(true)
    })

    it('is false for other fields', () => {
        expect(isIdentityPatch({ genres: ['Rock'] })).toBe(false)
    })
})
