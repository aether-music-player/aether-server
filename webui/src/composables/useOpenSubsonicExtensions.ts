import { computed } from 'vue'
import { useQuery } from '@tanstack/vue-query'
import { subsonicClient } from '@/lib/api/subsonic'
import { queryKeys } from '@/composables/useSubsonicQueries'

/**
 * The OpenSubsonic extensions the server advertises, for feature detection: the
 * SPA may be pointed at an older Aether or another server, so a feature built on
 * an extension shows only when `has(name)` says the server speaks it.
 *
 * - `has(name, version?)`: whether the server advertises `name` (and, given a
 *   version, that version of it). False until the list arrives, and when the
 *   request fails — an unknown server gets the plain standard behaviour.
 * - `isLoading` / `isError`: the list has not arrived yet / could not be read.
 *
 * The list rarely changes during a session; it is fetched once and shared.
 */
export function useOpenSubsonicExtensions() {
    const query = useQuery({
        queryKey: queryKeys.openSubsonicExtensions,
        queryFn: () => subsonicClient.getOpenSubsonicExtensions(),
        staleTime: 30 * 60 * 1000
    })

    const byName = computed(() => {
        const out = new Map<string, number[]>()
        for (const ext of query.data.value ?? []) {
            out.set(ext.name, ext.versions ?? [])
        }
        return out
    })

    function has(name: string, version?: number): boolean {
        const versions = byName.value.get(name)
        if (!versions) return false
        return version === undefined || versions.includes(version)
    }

    return { has, isLoading: query.isLoading, isError: query.isError }
}
