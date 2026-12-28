<script setup lang="ts">
import { computed, watch } from 'vue'
import { useRouter } from 'vue-router'
import ContentScaffold from '@/components/layout/ContentScaffold.vue'
import { useMusicFolders } from '@/composables/useSubsonicQueries'
import { useAuth } from '@/composables/useAuth'

// Bare /library: there is no whole-catalog library, so the page hands over to
// the first library in the admin order, at its default view (its bare path). It
// is where the D shortcut and the sidebar's brand link land. With no library it
// stays put and says so, so nothing bounces back here.
const router = useRouter()
const { data: folders, error } = useMusicFolders()
const { isAdmin, managementApi } = useAuth()

watch(
    folders,
    (list) => {
        const first = list?.[0]
        if (!first) return
        void router.replace({ name: 'library-folder', params: { folderId: String(first.id) } })
    },
    { immediate: true }
)

const empty = computed(() => folders.value !== undefined && folders.value.length === 0)
// The library settings are admin-only and live on /api/v0, which a key session
// does not have.
const canManage = computed(() => isAdmin.value && managementApi.value)
</script>

<template>
    <ContentScaffold title="Library">
        <div v-if="error" class="empty-state">
            <i class="ms-warning" style="font-size: 3rem" aria-hidden="true"></i>
            <p class="empty-title">Could not load the libraries</p>
        </div>
        <div v-else-if="empty" class="empty-state">
            <i class="ms-library-music" style="font-size: 3rem" aria-hidden="true"></i>
            <p class="empty-title">No libraries yet</p>
            <p v-if="canManage" class="empty-hint">
                A library is a view over your music. Create one in
                <RouterLink to="/settings/libraries">the library settings</RouterLink>.
            </p>
            <p v-else class="empty-hint">Ask an administrator to create a library.</p>
        </div>
    </ContentScaffold>
</template>

<style scoped>
.empty-state {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    padding: 4rem 1rem;
    gap: 1rem;
    color: var(--app-text-secondary);
    text-align: center;
}
.empty-state p {
    margin: 0;
}
.empty-title {
    font-weight: 600;
    color: var(--app-text-primary);
}
.empty-hint {
    max-width: 28rem;
    line-height: 1.5;
}
</style>
