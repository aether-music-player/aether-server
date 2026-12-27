import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import SaveReportDialog from '@/views/settings/metadata-editor/SaveReportDialog.vue'
import { emptyReport, type SaveReport } from '@/lib/saveReport'

const stubs = {
    // Render dialog content inline so the body and footer are queryable.
    Dialog: {
        props: ['visible', 'header'],
        template: '<div v-if="visible" class="dlg"><h2>{{ header }}</h2><slot /><slot name="footer" /></div>'
    },
    Button: {
        props: ['label'],
        inheritAttrs: false,
        template:
            '<button :data-test="$attrs[\'data-test\']" @click="$emit(\'click\')">{{ label }}</button>'
    }
}

function mountDialog(report: SaveReport | null) {
    return mount(SaveReportDialog, { props: { report }, global: { stubs } })
}

const rep = (over: Partial<SaveReport>): SaveReport => ({ ...emptyReport(), ...over })

describe('SaveReportDialog', () => {
    it('is hidden for a null report', () => {
        expect(mountDialog(null).find('[data-test="save-report"]').exists()).toBe(false)
    })

    it('is hidden for a report with only an unconfirmed index', () => {
        const w = mountDialog(rep({ attempted: 3, saved: 3, indexUnconfirmed: 2 }))
        expect(w.find('[data-test="save-report"]').exists()).toBe(false)
    })

    it('shows the header and the saved count', () => {
        const w = mountDialog(rep({ attempted: 5, saved: 3, failed: [{ path: 'a.mp3', error: 'x' }] }))
        expect(w.text()).toContain('Some changes were not saved')
        expect(w.text()).toContain('Saved 3 of 5 tracks.')
    })

    it('uses the singular for one attempted track', () => {
        const w = mountDialog(rep({ attempted: 1, saved: 0, failed: [{ path: 'a.mp3', error: 'x' }] }))
        expect(w.find('[data-test="save-report-summary"]').text()).toBe('Saved 0 of 1 track.')
    })

    it('says how many tracks the stopped save never sent', () => {
        const w = mountDialog(rep({ attempted: 200, saved: 100, unknown: ['a.mp3'], notSent: 100 }))
        expect(w.find('[data-test="save-report-not-sent"]').text()).toBe(
            '100 tracks were not attempted because the save stopped; they are still staged.'
        )
        const one = mountDialog(rep({ attempted: 1, unknown: ['a.mp3'], notSent: 1 }))
        expect(one.find('[data-test="save-report-not-sent"]').text()).toBe(
            '1 track was not attempted because the save stopped; it is still staged.'
        )
        const none = mountDialog(rep({ attempted: 1, unknown: ['a.mp3'] }))
        expect(none.find('[data-test="save-report-not-sent"]').exists()).toBe(false)
    })

    it('opens for unsent tracks alone', () => {
        const w = mountDialog(rep({ notSent: 3 }))
        expect(w.find('[data-test="save-report-not-sent"]').exists()).toBe(true)
    })

    it('omits the saved count when nothing was attempted', () => {
        const w = mountDialog(rep({ pictureErrors: ['cover failed'] }))
        expect(w.text()).not.toContain('Saved ')
    })

    it('lists failed files with their reasons and an unknown error for an empty one', () => {
        const w = mountDialog(
            rep({
                attempted: 2,
                failed: [
                    { path: 'a.mp3', error: 'permission denied' },
                    { path: 'b.mp3', error: '' }
                ]
            })
        )
        const failed = w.find('[data-test="save-report-failed"]')
        expect(failed.text()).toContain('These files could not be written:')
        expect(failed.text()).toContain('a.mp3 — permission denied')
        expect(failed.text()).toContain('b.mp3 — unknown error')
    })

    it('lists unknown paths with the connection sentence and the transport error', () => {
        const w = mountDialog(
            rep({ attempted: 2, unknown: ['a.mp3', 'b.mp3'], transportError: 'network down' })
        )
        const unknown = w.find('[data-test="save-report-unknown"]')
        expect(unknown.text()).toContain(
            'The connection failed while saving these files. They may or may not have been written; they are still staged — save again to retry:'
        )
        expect(unknown.text()).toContain('a.mp3')
        expect(unknown.text()).toContain('b.mp3')
        expect(unknown.text()).toContain('network down')
    })

    it('shows the split sentence only when flagged', () => {
        const base = rep({ failed: [{ path: 'a.mp3', error: 'x' }] })
        expect(mountDialog(base).find('[data-test="save-report-split"]').exists()).toBe(false)
        const w = mountDialog({ ...base, albumMaySplit: true })
        expect(w.find('[data-test="save-report-split"]').text()).toBe(
            'Some files of this album were renamed and some were not, so the library may now show it as two albums. Save the whole album again once every file is writable.'
        )
    })

    it('lists picture errors', () => {
        const w = mountDialog(rep({ pictureErrors: ['Cover of X failed', 'Artist image failed'] }))
        const pics = w.find('[data-test="save-report-pictures"]')
        expect(pics.text()).toContain('Pictures:')
        expect(pics.text()).toContain('Cover of X failed')
        expect(pics.text()).toContain('Artist image failed')
    })

    it('says how many tag edits were skipped', () => {
        const w = mountDialog(rep({ pictureErrors: ['x'], skippedTagTracks: 4 }))
        expect(w.text()).toContain(
            'Tag edits for 4 tracks were not attempted because a picture save failed. They are still staged.'
        )
    })

    it('uses the singular for one skipped track', () => {
        const w = mountDialog(rep({ pictureErrors: ['x'], skippedTagTracks: 1 }))
        expect(w.text()).toContain('Tag edits for 1 track were not attempted')
    })

    it('shows the index line whenever it opens and the count is above 0', () => {
        const w = mountDialog(rep({ pictureErrors: ['x'], indexUnconfirmed: 2 }))
        expect(w.text()).toContain(
            'The library index did not confirm the update for 2 items; a full scan will fix it.'
        )
        const none = mountDialog(rep({ pictureErrors: ['x'] }))
        expect(none.text()).not.toContain('library index')
    })

    it('emits close from the Close button', async () => {
        const w = mountDialog(rep({ pictureErrors: ['x'] }))
        await w.find('[data-test="save-report-close"]').trigger('click')
        expect(w.emitted('close')).toHaveLength(1)
    })
})
