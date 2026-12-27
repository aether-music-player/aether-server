import { describe, it, expect } from 'vitest'
import { chunkByFolder, chunkPaths } from '@/lib/pathChunks'

describe('chunkPaths', () => {
    it('splits into chunks of at most size', () => {
        expect(chunkPaths(['a', 'b', 'c', 'd', 'e'], 2)).toEqual([['a', 'b'], ['c', 'd'], ['e']])
    })
    it('returns no chunks for no paths', () => {
        expect(chunkPaths([], 10)).toEqual([])
    })
    it('treats a size below 1 as 1', () => {
        expect(chunkPaths(['a', 'b'], 0)).toEqual([['a'], ['b']])
    })
})
describe('chunkByFolder', () => {
    it('keeps each folder in one chunk when it fits', () => {
        const p = ['Box/CD1/1.flac', 'Box/CD1/2.flac', 'Box/CD2/1.flac', 'Box/CD2/2.flac']
        expect(chunkByFolder(p, 3)).toEqual([
            ['Box/CD1/1.flac', 'Box/CD1/2.flac'],
            ['Box/CD2/1.flac', 'Box/CD2/2.flac']
        ])
    })
    it('packs several small folders into one chunk', () => {
        expect(chunkByFolder(['A/1', 'B/1', 'C/1'], 2)).toEqual([['A/1', 'B/1'], ['C/1']])
    })
    it('splits a folder larger than the size', () => {
        expect(chunkByFolder(['CD1/1', 'CD1/2', 'CD1/3'], 2)).toEqual([['CD1/1', 'CD1/2'], ['CD1/3']])
    })
})
