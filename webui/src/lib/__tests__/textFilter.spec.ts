import { describe, it, expect } from 'vitest'
import { foldText, foldFields, matchesFolded, matchesQuery } from '@/lib/textFilter'

describe('foldText', () => {
    it('lowercases, strips diacritics and trims', () => {
        expect(foldText('  Björk ')).toBe('bjork')
        expect(foldText('Sigur Rós')).toBe('sigur ros')
        expect(foldText('ÉLAN')).toBe('elan')
    })

    // The letters NFD does not decompose, mapped like the server's unidecode.
    it('maps ß, æ, œ, ø, đ and ł (either case) to Latin letters', () => {
        expect(foldText('Straße')).toBe('strasse')
        expect(foldText('Æther')).toBe('aether')
        expect(foldText('Œuvre')).toBe('oeuvre')
        expect(foldText('Mø')).toBe('mo')
        expect(foldText('Đorđe')).toBe('dorde')
        expect(foldText('Łódź')).toBe('lodz')
    })

    it('keeps other scripts as they are, only lowercased', () => {
        expect(foldText('Кино')).toBe('кино')
        expect(foldText('坂本龍一')).toBe('坂本龍一')
    })

    it('collapses each run of whitespace to one space', () => {
        expect(foldText('Sigur  Rós')).toBe('sigur ros')
        expect(foldText('Sigur\t \nRós')).toBe('sigur ros')
    })

    it('folds a missing value to the empty string', () => {
        expect(foldText(undefined)).toBe('')
        expect(foldText(null)).toBe('')
        expect(foldText('')).toBe('')
    })
})

describe('matchesQuery', () => {
    it('matches a substring of any field, ignoring case and accents', () => {
        expect(matchesQuery('bjo', 'Björk')).toBe(true)
        expect(matchesQuery('ROS', 'Sigur Rós')).toBe(true)
        expect(matchesQuery('radiohead', 'OK Computer', 'Radiohead')).toBe(true)
        expect(matchesQuery('xyz', 'OK Computer', 'Radiohead')).toBe(false)
    })

    it('folds the query too', () => {
        expect(matchesQuery('  Björ ', 'bjork')).toBe(true)
        expect(matchesQuery('strasse', 'Straße')).toBe(true)
    })

    // Runs of whitespace fold to one space in the query and the fields alike.
    it('matches across a run of whitespace on either side', () => {
        expect(matchesQuery('sigur  ros', 'Sigur Rós')).toBe(true)
        expect(matchesQuery('sigur ros', 'Sigur   Rós')).toBe(true)
    })

    it('matches everything on an empty or blank query', () => {
        expect(matchesQuery('', 'anything')).toBe(true)
        expect(matchesQuery('   ', 'anything')).toBe(true)
        expect(matchesQuery('', undefined)).toBe(true)
    })

    it('skips missing fields', () => {
        expect(matchesQuery('abba', undefined, null, 'ABBA')).toBe(true)
        expect(matchesQuery('abba', undefined, null)).toBe(false)
    })

    // A match never spans two fields: the name's end and the artist's start
    // are not one word.
    it('does not match across the boundary of two fields', () => {
        expect(matchesQuery('kidradio', 'Kid A', 'Radiohead')).toBe(false)
        expect(matchesQuery('a r', 'Kid A', 'Radiohead')).toBe(false)
    })
})

describe('foldFields / matchesFolded', () => {
    it('folds the fields once, to be matched against a folded query', () => {
        const hay = foldFields('Kid A', undefined, 'Radiohead')
        expect(matchesFolded(hay, foldText('RADIO'))).toBe(true)
        expect(matchesFolded(hay, foldText('kid a'))).toBe(true)
        expect(matchesFolded(hay, foldText('beatles'))).toBe(false)
        expect(matchesFolded(hay, '')).toBe(true)
    })
})
