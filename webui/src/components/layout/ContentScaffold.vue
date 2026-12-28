<script setup lang="ts">
import { computed, nextTick, onBeforeUpdate, ref, useSlots, watch } from 'vue'
import { useRouter } from 'vue-router'
import Button from 'primevue/button'
import Popover from 'primevue/popover'
import { useViewport } from '@/composables/useViewport'

const props = defineProps<{
    title: string
    summary?: string
    showBack?: boolean
    // Set by the view the hamburger LEADS to (MobileBrowseView), which must not
    // offer a button back to itself.
    navRoot?: boolean
    // Set by a view whose body draws the alphabet rail (Library's Albums and
    // Artists): the header and the body then keep the rail's slot clear.
    rail?: boolean
    // Whether the #filter slot's filter is applied (?q= set): on a phone the
    // field then starts, or comes, open.
    filterActive?: boolean
}>()
const emit = defineEmits<{
    (e: 'back'): void
    // The phone's filter field was closed: the host clears its filter.
    (e: 'filter-close'): void
}>()

const slots = useSlots()
const router = useRouter()
const { tier, shell } = useViewport()

// The mobile shell has no persistent nav chrome (no sidebar, no tab bar), so
// top-level views carry the hamburger in their header. It NAVIGATES — /browse is
// the phone's nav surface, a route rather than the overlay drawer it replaced —
// so there is no open state to track and system-back leaves it for free. Detail
// views show Back in that spot instead: backing out before branching off is the
// standard mobile flow.
const showNavButton = computed(
    () => shell.value === 'mobile' && !props.showBack && !props.navRoot
)
const goBrowse = (): void => {
    void router.push({ name: 'browse' })
}

// The slot convention (spec §3.2): #actions is always visible; a view that has
// more controls than a phone header fits moves the collapsible ones to
// #secondary-actions. Inline on desktop/tablet, behind ⋮ on phones.
const collapseSecondary = computed(() => tier.value === 'phone' && !!slots['secondary-actions'])

// A detail view passes no title (its name lives in the hero below), so the header
// is just the Back button + any actions: collapse it to a slimmer bar.
const isNavOnly = computed(() => !props.title && !slots['title-actions'])

const overflowRef = ref<InstanceType<typeof Popover> | null>(null)
const toggleOverflow = (event: Event) => overflowRef.value?.toggle(event)

// The #filter slot (the list views' filter field): between the title and the
// actions on desktop/tablet. A phone header has no room for it, so there it
// hides behind a search icon and opens on a row of its own below the header's
// first row — already open while a filter is applied. Closing it clears the
// filter (the host does, on filter-close): a hidden filter would only confuse.
// A function, not a computed: slots are not reactive, so a computed would keep
// its first answer while a host adds or drops the slot.
const hasFilter = (): boolean => !!slots.filter
const filterCollapses = computed(() => tier.value === 'phone')
const filterOpen = ref(!!props.filterActive)
const filterRow = ref<HTMLElement | null>(null)
// It also follows a filter applied or cleared from outside the field (a link,
// a back/forward step): open while one applies, closed once none does — unless
// the field has focus, where the filter stopping means its text was erased.
watch(
    () => props.filterActive,
    (on) => {
        if (on) filterOpen.value = true
        else if (!filterRow.value?.contains(document.activeElement)) filterOpen.value = false
    }
)
// A host that drops the slot (Library leaving Artists for Albums) takes the
// open field with it, so the slot coming back finds it closed — unless a filter
// applies by then, as on Library's Albums, whose field waits for the extension
// list while ?q= is set from the start: that one opens, as on a first render.
// Slots are not reactive, hence the check before each render rather than a
// watcher.
let hadFilter = hasFilter()
onBeforeUpdate(() => {
    const has = hasFilter()
    if (!has) filterOpen.value = false
    else if (!hadFilter && props.filterActive) filterOpen.value = true
    hadFilter = has
})

function closeFilter(): void {
    filterOpen.value = false
    emit('filter-close')
}

async function toggleFilter(): Promise<void> {
    if (filterOpen.value) {
        closeFilter()
        return
    }
    filterOpen.value = true
    await nextTick()
    filterRow.value?.querySelector<HTMLElement>('input')?.focus()
}

// The field clears its own text on Escape; one that reaches the header comes
// from an empty field. On a phone that closes it; desktop keeps it in place.
function onFilterEscape(): void {
    if (filterCollapses.value) closeFilter()
}
</script>

<template>
    <div class="content-scaffold" :class="{ 'content-scaffold--rail': rail }">
        <header class="content-scaffold-header" :class="{ 'nav-only': isNavOnly }">
            <div class="scaffold-header-inner content-col">
                <Button
                    v-if="showNavButton"
                    class="scaffold-nav-btn"
                    icon="ms-menu"
                    text
                    rounded
                    aria-label="Open navigation"
                    @click="goBrowse"
                />
                <Button
                    v-if="showBack"
                    class="scaffold-back"
                    icon="ms-arrow-back"
                    text
                    rounded
                    aria-label="Back"
                    @click="$emit('back')"
                />
                <div class="scaffold-title">
                    <h1 v-if="title">{{ title }}</h1>
                    <slot name="title-actions" />
                    <span v-if="summary" class="scaffold-summary">{{ summary }}</span>
                </div>
                <div
                    v-if="hasFilter() && !filterCollapses"
                    class="scaffold-filter"
                    @keydown.esc="onFilterEscape"
                >
                    <slot name="filter" />
                </div>
                <div class="scaffold-actions">
                    <Button
                        v-if="hasFilter() && filterCollapses"
                        class="scaffold-filter-toggle"
                        :icon="filterOpen ? 'ms-close' : 'ms-search'"
                        text
                        rounded
                        :aria-label="filterOpen ? 'Close filter' : 'Filter'"
                        :aria-expanded="filterOpen"
                        @click="toggleFilter"
                    />
                    <slot name="actions" />
                    <template v-if="!collapseSecondary">
                        <slot name="secondary-actions" />
                    </template>
                    <template v-else>
                        <Button
                            class="scaffold-overflow-btn"
                            icon="ms-more-vert"
                            text
                            rounded
                            aria-label="More actions"
                            @click="toggleOverflow"
                        />
                        <Popover ref="overflowRef">
                            <div class="scaffold-overflow-panel">
                                <slot name="secondary-actions" />
                            </div>
                        </Popover>
                    </template>
                </div>
                <div
                    v-if="hasFilter() && filterCollapses && filterOpen"
                    ref="filterRow"
                    class="scaffold-filter scaffold-filter--row"
                    @keydown.esc="onFilterEscape"
                >
                    <slot name="filter" />
                </div>
            </div>
        </header>
        <div class="content-scaffold-body">
            <slot />
        </div>
    </div>
</template>

<style scoped>
.content-scaffold {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
}

/* Set on the frame both the header and the body sit in, so the two keep the
   same width clear for the rail and stay on one column. Every other view keeps
   none (_variables.scss). */
.content-scaffold--rail {
    --app-rail-clearance: var(--app-rail-slot);
}

.content-scaffold-header {
    flex-shrink: 0;
    box-sizing: border-box;
    /* Recipe A: the header has no scrollbar of its own, so it reserves the body
       scroller's (and the rail's slot, in a view that draws the rail) to sit
       exactly over the body column. */
    padding-right: calc(var(--app-rail-clearance) + var(--sb-w, 0px));
    border-bottom: 1px solid var(--app-border);
}

/* Detail views pass no title (the name lives in the hero), so the header is just
   the Back button + actions: slim it down rather than reserving a full title row,
   and center its controls (the base `baseline` alignment would sit an icon-only
   Back button low in the slim bar). */
.content-scaffold-header.nav-only .scaffold-header-inner {
    padding-top: 0.3rem;
    padding-bottom: 0.3rem;
    align-items: center;
}

/* .content-col supplies the centering + inline gutter. */
.scaffold-header-inner {
    display: flex;
    align-items: baseline;
    gap: 1rem;
    padding-top: 0.75rem;
    padding-bottom: 0.75rem;
    /* Wraps only on genuine overflow — wide desktop keeps one row; fixes the
       narrow-desktop title crush (phase-3 M9). */
    flex-wrap: wrap;
}

.scaffold-back,
.scaffold-nav-btn {
    flex-shrink: 0;
    align-self: center;
}

.scaffold-title {
    flex: 1;
    min-width: 12rem;
    display: flex;
    align-items: baseline;
    gap: 0.75rem;
}

.scaffold-title:empty {
    min-width: 0;
}

.scaffold-title h1 {
    margin: 0;
    font-size: 1.5rem;
    font-weight: 700;
}

.scaffold-summary {
    font-size: 0.85rem;
    font-weight: 400;
    color: var(--app-text-secondary);
}

.scaffold-actions {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    flex-shrink: 0;
}

/* The filter field between the title and the actions: grows with the title up
   to a field's comfortable width, and wraps below before it gets too narrow
   to type in. */
.scaffold-filter {
    flex: 1 1 14rem;
    min-width: 10rem;
    max-width: 24rem;
    align-self: center;
    display: flex;
}

/* The phone's opened field: a full row of its own under the title and the
   actions. */
.scaffold-filter--row {
    flex-basis: 100%;
    max-width: none;
}

/* A view's icon-only action button (Playlists/Radio's add) comes in round and
   borderless — it floats beside the square, bordered SelectButton controls
   instead of reading as one of the header controls. Square it off with the same
   height, radius and border as the button groups; the accent colour keeps it
   legible as the action. The phone overflow ⋮ is excluded — it stays a plain
   trigger. Direct children only: a button that is part of a deliberate group
   (a ButtonGroup, nested under .p-buttongroup) owns its own segmented look and
   must not pick up the lone-button accent. */
.scaffold-actions > :deep(.p-button-icon-only:not(.scaffold-overflow-btn)) {
    width: 2.125rem;
    height: 2.125rem;
    padding: 0;
    background: var(--app-surface-2);
    border: 1px solid var(--app-border);
    border-radius: 6px;
    color: var(--app-accent);
}

.scaffold-actions > :deep(.p-button-icon-only:not(.scaffold-overflow-btn):hover) {
    background: color-mix(in srgb, var(--app-accent) 12%, var(--app-surface-2));
    border-color: var(--app-border);
    color: var(--app-accent);
}

/* A destructive action (EditActionBar's Delete) keeps its danger ink in the
   squared chip — in the accent it would read as one more harmless control. */
.scaffold-actions > :deep(.p-button-icon-only.p-button-danger),
.scaffold-actions > :deep(.p-button-icon-only.p-button-danger:hover) {
    color: var(--app-danger);
}
.scaffold-actions > :deep(.p-button-icon-only.p-button-danger:hover) {
    background: color-mix(in srgb, var(--app-danger) 12%, var(--app-surface-2));
}

.scaffold-overflow-panel {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
}

/* Compact header on phones: smaller title, and the title row is allowed to
   wrap so the summary drops below the h1 instead of squeezing it.
   767.98px = $bp-phone-max - 0.02px (guarded by breakpoints.spec.ts). */
@media (max-width: 767.98px) {
    /* No flex override on .scaffold-title here: the base `flex: 1` +
       `min-width: 12rem` keep the hamburger (or Back) and the title together
       on the first row while a wide #actions (Library's three-option tab
       SelectButton) still wraps below rather than crushing the title. A
       `flex: 1 1 100%` full-row title — the pre-hamburger phone layout —
       would strand the hamburger alone on its own row. When the actions DO
       wrap they land left-aligned; no `margin-left: auto` on
       .scaffold-actions, which would right-align that second row too. */
    .scaffold-header-inner {
        gap: 0.5rem;
    }

    .scaffold-title {
        flex-wrap: wrap;
        row-gap: 0;
    }

    .scaffold-title h1 {
        font-size: 1.2rem;
    }

    .scaffold-summary {
        flex-basis: 100%;
    }
}

.content-scaffold-body {
    flex: 1;
    min-height: 0;
    /* No gutter here: each body owns its full width so its scrollbar and the
       alphabet rail stay flush right; bodies center content per the recipes in
       docs/architecture/main-content-view-layout.md. */
}
</style>
