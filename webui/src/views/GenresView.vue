<script setup lang="ts">
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import SelectButton from 'primevue/selectbutton'
import ContentScaffold from '@/components/layout/ContentScaffold.vue'
import SearchField from '@/components/common/SearchField.vue'
import GenreListView from '@/components/library/GenreListView.vue'
import GenreGrid from '@/components/library/GenreGrid.vue'
import { useGenreTable } from '@/composables/useGenreTable'
import { countSummary, useQueryText } from '@/composables/useListFilter'

type Layout = 'grid' | 'list'

const route = useRoute()
const router = useRouter()

const layoutOptions = [
    { label: 'List', value: 'list', icon: 'ms-view-list' },
    { label: 'Grid', value: 'grid', icon: 'ms-grid-view' }
]

const layout = computed<Layout>({
    get: () => (route.query.view === 'list' ? 'list' : 'grid'),
    set: (v) => {
        const query = { ...route.query }
        if (v === 'list') query.view = 'list'
        else delete query.view
        router.replace({ query })
    }
})

// The header filter bar: its text lives in ?q=. The live text narrows the list
// (every keystroke), the applied one keys the bodies' scrollers (once per pause).
const { text: filterModel, applied: filterApplied, clear: clearFilter } = useQueryText()

// The same source the bodies read, with the same text, so the header's
// "N of M" and the list cannot drift.
const genres = useGenreTable(filterModel)

const summary = computed(() =>
    countSummary(
        genres.total.value,
        genres.unfilteredTotal.value,
        genres.filtering.value,
        'genre',
        'genres'
    )
)
</script>

<template>
    <ContentScaffold
        title="Genres"
        :summary="summary"
        :filter-active="filterApplied !== ''"
        @filter-close="clearFilter"
    >
        <template #filter>
            <SearchField
                v-model="filterModel"
                size="compact"
                placeholder="Filter genres"
                :resettable="filterModel !== ''"
                reset-label="Clear filter"
                clear-on-escape
                @reset="clearFilter"
            />
        </template>
        <template #actions>
            <SelectButton
                v-model="layout"
                :options="layoutOptions"
                optionLabel="label"
                optionValue="value"
                :allowEmpty="false"
                dataKey="value"
                aria-label="Layout"
                class="as-button-group"
            >
                <template #option="slotProps">
                    <i :class="slotProps.option.icon"></i>
                </template>
            </SelectButton>
        </template>

        <GenreListView v-if="layout === 'list'" :q="filterModel" :filterKey="filterApplied" />
        <GenreGrid v-else :q="filterModel" :filterKey="filterApplied" />
    </ContentScaffold>
</template>
