<script setup lang="ts">
import VirtualCardGrid from '@/components/library/VirtualCardGrid.vue'
import GenreCard from '@/components/library/GenreCard.vue'
import { useGenreTable } from '@/composables/useGenreTable'

// q: the header filter text, applied on every keystroke. filterKey: the same
// text once typing pauses (?q=), which keys the grid so it scrolls back to the
// top once per pause rather than per keystroke.
const props = defineProps<{ q?: string; filterKey?: string }>()

// Items carry an `id` (the genre's name), as VirtualCardGrid keys them by id.
const { total, unfilteredTotal, items, isLoading, error } = useGenreTable(() => props.q)
</script>

<template>
    <div class="genre-grid-view">
        <div v-if="isLoading" class="loading">
            <i class="icon-spin ms-progress-activity" style="font-size: 2rem"></i>
        </div>
        <div v-else-if="error" class="empty-state">
            <i class="ms-warning" style="font-size: 3rem"></i>
            <p>Could not load genres</p>
        </div>
        <div v-else-if="unfilteredTotal === 0" class="empty-state">
            <i class="ms-genres" style="font-size: 3rem"></i>
            <p>No genres found</p>
        </div>
        <div v-else-if="total === 0" class="empty-state no-matches">
            <i class="ms-search-off" style="font-size: 3rem"></i>
            <p>No matches for “{{ q?.trim() }}”</p>
        </div>
        <VirtualCardGrid
            v-else
            :key="filterKey ?? ''"
            :items="items"
            :letters="[]"
            :total="total"
            :showRail="false"
        >
            <template #card="{ item }">
                <GenreCard v-if="item" :genre="item" />
            </template>
        </VirtualCardGrid>
    </div>
</template>

<style scoped>
.genre-grid-view {
    height: 100%;
    min-height: 0;
}

.loading {
    display: flex;
    justify-content: center;
    padding: 3rem;
    color: var(--app-text-secondary);
}

.empty-state {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    padding: 4rem;
    gap: 1rem;
    color: var(--app-text-secondary);
}
</style>
