<script setup lang="ts">
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import SelectButton from 'primevue/selectbutton'
import Button from 'primevue/button'
import ContentScaffold from '@/components/layout/ContentScaffold.vue'
import SearchField from '@/components/common/SearchField.vue'
import RadioStationListView from '@/components/library/RadioStationListView.vue'
import RadioStationGrid from '@/components/library/RadioStationGrid.vue'
import { useRadioTable } from '@/composables/useRadioTable'
import { countSummary, useQueryText } from '@/composables/useListFilter'
import { useAuth } from '@/composables/useAuth'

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
const stations = useRadioTable(filterModel)
// Station CRUD is admin-only on the server (Subsonic spec), so the add
// entry point is hidden for regular users rather than offering a doomed form.
const { isAdmin } = useAuth()

const summary = computed(() =>
    countSummary(
        stations.total.value,
        stations.unfilteredTotal.value,
        stations.filtering.value,
        'station',
        'stations'
    )
)

function openAdd() {
    router.push({ name: 'radio-station-new' })
}
</script>

<template>
    <ContentScaffold
        title="Radio"
        :summary="summary"
        :filter-active="filterApplied !== ''"
        @filter-close="clearFilter"
    >
        <template #filter>
            <SearchField
                v-model="filterModel"
                size="compact"
                placeholder="Filter stations"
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
            <Button
                v-if="isAdmin"
                class="add-station"
                icon="ms-add"
                text
                rounded
                v-tooltip.bottom="'Add station'"
                aria-label="Add station"
                @click="openAdd"
            />
        </template>

        <RadioStationListView v-if="layout === 'list'" :q="filterModel" :filterKey="filterApplied" />
        <RadioStationGrid v-else :q="filterModel" :filterKey="filterApplied" />
    </ContentScaffold>
</template>
