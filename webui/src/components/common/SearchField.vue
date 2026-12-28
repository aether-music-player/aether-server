<script setup lang="ts">
import { ref } from 'vue'
import InputText from 'primevue/inputtext'
import Button from 'primevue/button'

/**
 * The pill-shaped search box: a leading search icon, the input, and a reset
 * button inside its right edge while there is something to reset. Shared by the
 * library search (`SearchView`, which searches as you type) and the wishlist's
 * MusicBrainz search (`WishlistAddView`, which searches on `submit` — Enter or
 * its own button — to spare the rate-limited API), and by the header filter
 * bar of the list views (`size="compact"`, `clearOnEscape`), which sits in
 * `ContentScaffold`'s `#filter` slot.
 */
const props = withDefaults(
    defineProps<{
        modelValue: string
        placeholder?: string
        // Names the input for screen readers; the placeholder when absent.
        ariaLabel?: string
        // Shows the reset button; the host decides what counts as resettable
        // (SearchView: a term OR a narrowed scope).
        resettable?: boolean
        resetLabel?: string
        autofocus?: boolean
        // 'compact' fits a header row: the height of the header's controls.
        size?: 'default' | 'compact'
        // Escape clears the text. On an empty field the key goes on to the host
        // (the phone header closes the field on it).
        clearOnEscape?: boolean
    }>(),
    {
        placeholder: '',
        ariaLabel: undefined,
        resettable: false,
        resetLabel: 'Reset search',
        autofocus: false,
        size: 'default',
        clearOnEscape: false
    }
)

const emit = defineEmits<{
    (e: 'update:modelValue', value: string): void
    (e: 'reset'): void
    (e: 'submit'): void
}>()

const wrapper = ref<HTMLElement | null>(null)

// The reset button leaves as soon as nothing is left to reset, so focus goes
// back to the input first: the clear is then the field's own, like Escape with
// text — the phone header keeps a focused field open when the filter stops
// applying (iOS Safari never focuses a tapped button, so it must be set here).
function onReset(): void {
    wrapper.value?.querySelector('input')?.focus()
    emit('reset')
}

function onEscape(event: KeyboardEvent): void {
    if (!props.clearOnEscape || props.modelValue === '') return
    event.stopPropagation()
    emit('update:modelValue', '')
}
</script>

<template>
    <span
        ref="wrapper"
        class="search-input-wrapper"
        :class="{ 'search-input-wrapper--compact': size === 'compact' }"
    >
        <i class="ms-search search-icon"></i>
        <InputText
            :model-value="modelValue"
            :placeholder="placeholder"
            :aria-label="ariaLabel ?? (placeholder || undefined)"
            class="search-input"
            :class="{ 'has-reset': resettable }"
            :autofocus="autofocus"
            @update:model-value="emit('update:modelValue', $event ?? '')"
            @keydown.enter.prevent="emit('submit')"
            @keydown.esc="onEscape"
        />
        <!-- The positioning lives on this span, not on the Button: PrimeVue's
             ripple directive writes `position: relative` as an INLINE style,
             which no stylesheet rule can beat, so an absolutely-positioned
             Button silently lays out in the flex flow and juts past the
             input's right edge. -->
        <span v-if="resettable" class="reset-search-slot">
            <Button
                class="reset-search"
                icon="ms-close"
                text
                rounded
                v-tooltip.bottom="resetLabel"
                :aria-label="resetLabel"
                @click="onReset"
            />
        </span>
    </span>
</template>

<style scoped>
.search-input-wrapper {
    position: relative;
    display: flex;
    align-items: center;
    width: 100%;
    max-width: 640px;
}

.search-icon {
    position: absolute;
    left: 1.25rem;
    font-size: 1.1rem;
    color: var(--app-text-secondary);
    pointer-events: none;
}

.search-input {
    width: 100%;
    font-size: 1.1rem;
    padding: 0.85rem 1.5rem 0.85rem 3.25rem;
    border-radius: 9999px;
}

/* Keep the term clear of the reset button, which only exists while it can act. */
.search-input.has-reset {
    padding-right: 3.25rem;
}

/* Overlay the button on the input's right edge (see the template comment). */
.reset-search-slot {
    position: absolute;
    right: 0.5rem;
    display: flex;
    align-items: center;
}

.reset-search {
    width: 2.25rem;
    height: 2.25rem;
    color: var(--app-text-secondary);
}

/* Compact: the height of the header's 2.125rem controls; the slot it sits in
   sets the width. */
.search-input-wrapper--compact {
    max-width: none;
}

.search-input-wrapper--compact .search-icon {
    left: 0.75rem;
    font-size: 1rem;
}

.search-input-wrapper--compact .search-input {
    font-size: 0.9rem;
    height: 2.125rem;
    padding: 0 1rem 0 2.25rem;
}

.search-input-wrapper--compact .search-input.has-reset {
    padding-right: 2.25rem;
}

.search-input-wrapper--compact .reset-search-slot {
    right: 0.25rem;
}

.search-input-wrapper--compact .reset-search {
    width: 1.75rem;
    height: 1.75rem;
}
</style>
