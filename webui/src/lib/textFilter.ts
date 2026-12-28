/**
 * The one text fold and match every list filter uses (the header filter bar of
 * Library, Playlists, Genres, Radio and Wishlist), so a query narrows every list
 * the same way.
 *
 * Folding: NFD, strip the combining marks, lowercase; then the few Latin
 * letters NFD does not decompose (ß, æ, œ, ø, đ, ł) become the letters the
 * server's unidecode turns them into, so "strasse" finds "Straße" here as it
 * would in a server-side filter. Other scripts stay as they are (lowercased).
 * Last, each run of whitespace becomes one space and the ends are trimmed, so
 * "sigur  ros" finds "Sigur Rós".
 * Matching is a substring test of the folded query in the folded fields.
 */

const LATIN_EXTRAS: Record<string, string> = {
    ß: 'ss',
    æ: 'ae',
    œ: 'oe',
    ø: 'o',
    đ: 'd',
    ł: 'l'
}
const LATIN_EXTRAS_RE = /[ßæœøđł]/g

// Joins an item's fields, so a match never spans the end of one field and the
// start of the next: a folded query is trimmed text from a one-line input and
// never holds it.
const FIELD_SEPARATOR = '\n'

/** Folds one value for matching; a missing value folds to ''. */
export function foldText(value: string | null | undefined): string {
    if (!value) return ''
    return value
        .normalize('NFD')
        .replace(/\p{M}/gu, '')
        .toLowerCase()
        .replace(LATIN_EXTRAS_RE, (ch) => LATIN_EXTRAS[ch])
        .replace(/\s+/g, ' ')
        .trim()
}

/**
 * Folds an item's match fields into one string, to fold once and match many
 * times (see `useListFilter`, which caches it per item).
 */
export function foldFields(...fields: (string | null | undefined)[]): string {
    return fields.map(foldText).filter((f) => f !== '').join(FIELD_SEPARATOR)
}

/** Matches fields folded by `foldFields` against a query folded by `foldText`. */
export function matchesFolded(foldedFields: string, foldedQuery: string): boolean {
    return foldedQuery === '' || foldedFields.includes(foldedQuery)
}

/** Whether `query` matches any of the fields. An empty query matches everything. */
export function matchesQuery(query: string, ...fields: (string | null | undefined)[]): boolean {
    return matchesFolded(foldFields(...fields), foldText(query))
}
