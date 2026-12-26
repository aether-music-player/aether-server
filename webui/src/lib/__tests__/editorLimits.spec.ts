import { describe, it, expect } from 'vitest'
import { DEFAULT_LIMITS, limitsFrom } from '@/lib/editorLimits'

describe('limitsFrom', () => {
    it('uses the defaults while capabilities are unknown', () => {
        expect(limitsFrom(undefined)).toEqual(DEFAULT_LIMITS)
    })
    it('takes the server values', () => {
        const caps = { identify: true, limits: { read_paths: 1000, write_paths: 100, identify_paths: 25 } }
        expect(limitsFrom(caps)).toEqual({ read_paths: 1000, write_paths: 100, identify_paths: 25 })
    })
    it('replaces a zero value with the default', () => {
        const caps = { identify: true, limits: { read_paths: 0, write_paths: 100, identify_paths: 25 } }
        expect(limitsFrom(caps).read_paths).toBe(50)
    })
})
