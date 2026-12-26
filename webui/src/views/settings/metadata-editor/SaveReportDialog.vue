<script setup lang="ts">
import { computed } from 'vue'
import Dialog from 'primevue/dialog'
import Button from 'primevue/button'
import { hasWriteProblem, type SaveReport } from '@/lib/saveReport'

// SaveReportDialog is the prominent answer to a save that wrote less than it
// was asked to. It has no auto-close: it stays until the user closes it, because
// a failed write is exactly what must not be missed.
const props = defineProps<{ report: SaveReport | null }>()
const emit = defineEmits<{ close: [] }>()

const visible = computed(() => props.report !== null && hasWriteProblem(props.report))

function plural(n: number, one: string, many: string): string {
    return `${n} ${n === 1 ? one : many}`
}
</script>

<template>
    <Dialog
        :visible="visible"
        header="Some changes were not saved"
        modal
        :style="{ width: 'min(92vw, 40rem)' }"
        @update:visible="(v: boolean) => !v && emit('close')"
    >
        <div v-if="report" class="save-report" data-test="save-report">
            <p v-if="report.attempted > 0" class="summary" data-test="save-report-summary">
                Saved {{ report.saved }} of {{ plural(report.attempted, 'track', 'tracks') }}.
            </p>

            <section v-if="report.failed.length" data-test="save-report-failed">
                <p>These files could not be written:</p>
                <ul class="scroll-list">
                    <li v-for="f in report.failed" :key="f.path">
                        {{ f.path }} — {{ f.error || 'unknown error' }}
                    </li>
                </ul>
            </section>

            <section v-if="report.unknown.length" data-test="save-report-unknown">
                <p>
                    The connection failed while saving these files. They may or may not have been
                    written; they are still staged — save again to retry:
                </p>
                <ul class="scroll-list">
                    <li v-for="p in report.unknown" :key="p">{{ p }}</li>
                </ul>
                <p v-if="report.transportError" class="transport-error">
                    {{ report.transportError }}
                </p>
            </section>

            <section v-if="report.notSent > 0" data-test="save-report-not-sent">
                <p>
                    {{ plural(report.notSent, 'track was', 'tracks were') }} not attempted because
                    the save stopped; {{ report.notSent === 1 ? 'it is' : 'they are' }} still
                    staged.
                </p>
            </section>

            <p v-if="report.albumMaySplit" data-test="save-report-split">
                Some files of this album were renamed and some were not, so the library may now
                show it as two albums. Save the whole album again once every file is writable.
            </p>

            <section v-if="report.pictureErrors.length" data-test="save-report-pictures">
                <p>Pictures:</p>
                <ul class="scroll-list">
                    <li v-for="(e, i) in report.pictureErrors" :key="i">{{ e }}</li>
                </ul>
            </section>

            <p v-if="report.skippedTagTracks > 0" data-test="save-report-skipped">
                Tag edits for {{ plural(report.skippedTagTracks, 'track', 'tracks') }} were not
                attempted because a picture save failed. They are still staged.
            </p>

            <p v-if="report.indexUnconfirmed > 0" data-test="save-report-index">
                The library index did not confirm the update for
                {{ plural(report.indexUnconfirmed, 'item', 'items') }}; a full scan will fix it.
            </p>
        </div>

        <template #footer>
            <Button label="Close" data-test="save-report-close" @click="emit('close')" />
        </template>
    </Dialog>
</template>

<style scoped>
.save-report {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
}

.save-report p {
    margin: 0;
}

.summary {
    font-weight: 600;
}

.scroll-list {
    margin: 0.25rem 0 0;
    padding-left: 1.25rem;
    max-height: 12rem;
    overflow-y: auto;
    overflow-wrap: anywhere;
}

.transport-error {
    margin-top: 0.25rem;
    color: var(--app-text-secondary);
}
</style>
