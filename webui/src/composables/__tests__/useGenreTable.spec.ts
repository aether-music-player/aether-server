import { describe, it, expect, vi } from 'vitest'
import { defineComponent, h, ref } from 'vue'
import type { Ref } from 'vue'
import { mount } from '@vue/test-utils'
import type { Genre } from '@/types/subsonic'

const genres = ref<Genre[] | undefined>([])
vi.mock('@/composables/useSubsonicQueries', () => ({
    useGenres: () => ({ data: genres, isLoading: ref(false), error: ref(null) })
}))

import { useGenreTable } from '@/composables/useGenreTable'

function withComposable(q?: Ref<string>) {
    let api!: ReturnType<typeof useGenreTable>
    mount(
        defineComponent({
            setup() {
                api = useGenreTable(q)
                return () => h('div')
            }
        })
    )
    return api
}

describe('useGenreTable', () => {
    it('lists the genres, keyed by their name for the grid', () => {
        genres.value = [
            { value: 'Rock', songCount: 3, albumCount: 1 },
            { value: 'Électro', songCount: 2, albumCount: 1 }
        ]
        const api = withComposable()
        expect(api.total.value).toBe(2)
        expect(api.items.value.map((g) => g.id)).toEqual(['Rock', 'Électro'])
        expect(api.filtering.value).toBe(false)
    })

    it('narrows the genres to the filter text, counting before and after', () => {
        genres.value = [
            { value: 'Rock', songCount: 3, albumCount: 1 },
            { value: 'Électro', songCount: 2, albumCount: 1 }
        ]
        const q = ref('electro')
        const api = withComposable(q)
        expect(api.filtering.value).toBe(true)
        expect(api.items.value.map((g) => g.value)).toEqual(['Électro'])
        expect(api.total.value).toBe(1)
        expect(api.unfilteredTotal.value).toBe(2)
    })

    it('reports nothing while the genres load', () => {
        genres.value = undefined
        const api = withComposable()
        expect(api.total.value).toBe(0)
        expect(api.items.value).toEqual([])
    })
})
