import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import SearchField from '@/components/common/SearchField.vue'

const mountField = (props: Record<string, unknown> = {}, attachTo?: HTMLElement) =>
    mount(SearchField, {
        props: { modelValue: '', ...props },
        attachTo,
        global: { plugins: [PrimeVue], directives: { tooltip: {} } }
    })

describe('SearchField', () => {
    it('emits each edit as update:modelValue', async () => {
        const w = mountField()
        await w.find('input').setValue('bjo')
        expect(w.emitted('update:modelValue')?.at(-1)).toEqual(['bjo'])
    })

    it('emits submit on Enter', async () => {
        const w = mountField({ modelValue: 'x' })
        await w.find('input').trigger('keydown', { key: 'Enter' })
        expect(w.emitted('submit')).toHaveLength(1)
    })

    it('shows the reset button only while resettable, and emits reset', async () => {
        expect(mountField().find('.reset-search').exists()).toBe(false)
        const w = mountField({ modelValue: 'x', resettable: true, resetLabel: 'Clear filter' })
        const btn = w.find('.reset-search')
        expect(btn.attributes('aria-label')).toBe('Clear filter')
        await btn.trigger('click')
        expect(w.emitted('reset')).toHaveLength(1)
    })

    it('names the input by its aria-label, falling back to the placeholder', () => {
        expect(mountField({ placeholder: 'Filter artists' }).find('input').attributes('aria-label')).toBe(
            'Filter artists'
        )
        expect(
            mountField({ placeholder: 'Filter', ariaLabel: 'Filter artists' })
                .find('input')
                .attributes('aria-label')
        ).toBe('Filter artists')
    })

    it('has a compact size for a header', () => {
        expect(mountField().find('.search-input-wrapper').classes()).not.toContain(
            'search-input-wrapper--compact'
        )
        expect(mountField({ size: 'compact' }).find('.search-input-wrapper').classes()).toContain(
            'search-input-wrapper--compact'
        )
    })

    describe('clearOnEscape', () => {
        it('clears the text on Escape and keeps the key from the host', async () => {
            const host = document.createElement('div')
            document.body.appendChild(host)
            let reachedHost = 0
            host.addEventListener('keydown', () => reachedHost++)
            const w = mountField({ modelValue: 'bjo', clearOnEscape: true }, host)
            await w.find('input').trigger('keydown', { key: 'Escape' })
            expect(w.emitted('update:modelValue')?.at(-1)).toEqual([''])
            expect(reachedHost).toBe(0)
            w.unmount()
            host.remove()
        })

        // An empty field has nothing to clear: the key goes on to the host,
        // which may close the field (the phone header does).
        it('lets Escape through on an empty field', async () => {
            const host = document.createElement('div')
            document.body.appendChild(host)
            let reachedHost = 0
            host.addEventListener('keydown', () => reachedHost++)
            const w = mountField({ modelValue: '', clearOnEscape: true }, host)
            await w.find('input').trigger('keydown', { key: 'Escape' })
            expect(w.emitted('update:modelValue')).toBeUndefined()
            expect(reachedHost).toBe(1)
            w.unmount()
            host.remove()
        })

        it('leaves Escape alone unless asked', async () => {
            const w = mountField({ modelValue: 'bjo' })
            await w.find('input').trigger('keydown', { key: 'Escape' })
            expect(w.emitted('update:modelValue')).toBeUndefined()
        })
    })
})
