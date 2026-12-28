<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useToast } from 'primevue/usetoast'
import { useUiStore } from '@/store/uiStore'
import { useMusicFolders } from '@/composables/useSubsonicQueries'
import { usePlayer } from '@/composables/usePlayer'
import { useTheme } from '@/composables/useTheme'
import { useAuth } from '@/composables/useAuth'
import UserMenu from '@/components/layout/UserMenu.vue'
import BrandMark from '@/components/common/BrandMark.vue'
import LibraryIcon from '@/components/common/LibraryIcon.vue'
import { LIBRARY_VIEWS, folderViews, openingView } from '@/lib/libraryViews'
import type { LibraryView } from '@/types/libraries'

const route = useRoute()
const router = useRouter()
const uiStore = useUiStore()

interface NavItem {
    label: string
    icon?: string
    // A library's own icon (a Material Symbols name) — rendered by LibraryIcon, not a class
    libraryIcon?: string
    route: string
    routeName: string
    mode?: LibraryView
    folderId?: number
    shortcut?: string
    // The collapsed sidebar's tooltip, when the label alone is ambiguous there.
    tooltip?: string
}

// A library that lists each of its views as an entry of its own, under a header
// with its name.
interface NavSection {
    folderId: number
    label: string
    items: NavItem[]
}

const topItems: NavItem[] = [
    { label: 'Now Playing', icon: 'ms-play-circle', route: '/', routeName: 'home', shortcut: 'now-playing' },
    { label: 'Search', icon: 'ms-search', route: '/search', routeName: 'search', shortcut: 'search' }
]

const { data: musicFolders } = useMusicFolders()

// One stretch of the library nav: a run of back-to-back single-entry libraries,
// or a library that splits its views — a section of its own, headed by its name,
// with an entry per view it offers.
type LibraryBlock =
    | { kind: 'run'; key: string; items: NavItem[] }
    | { kind: 'section'; key: string; label: string; items: NavItem[] }

// The libraries, strictly in the server's (admin) order: there is no
// whole-catalog root to list first. The `D` shortcut opens the first library at
// its default view — its bare path — so that entry alone carries the badge.
const libraryBlocks = computed<LibraryBlock[]>(() => {
    const blocks: LibraryBlock[] = []
    for (const [index, folder] of (musicFolders.value ?? []).entries()) {
        const shortcut = index === 0 ? 'library' : undefined
        if (!folder.splitViews) {
            const item: NavItem = {
                label: folder.name,
                libraryIcon: folder.icon,
                route: `/library/${folder.id}`,
                routeName: 'library',
                folderId: folder.id,
                shortcut
            }
            const last = blocks[blocks.length - 1]
            if (last?.kind === 'run') last.items.push(item)
            else blocks.push({ kind: 'run', key: `run-${folder.id}`, items: [item] })
            continue
        }
        // The view a split library opens on is its bare path, as LibraryView
        // addresses it; the others take a mode segment.
        const views = folderViews(folder)
        const landing = openingView(views, folder.defaultView)
        blocks.push({
            kind: 'section',
            key: `section-${folder.id}`,
            label: folder.name,
            items: LIBRARY_VIEWS.filter((v) => views.includes(v.value)).map((v) => ({
                label: v.label,
                icon: v.icon,
                route: v.value === landing ? `/library/${folder.id}` : `/library/${folder.id}/${v.value}`,
                routeName: 'library',
                mode: v.value,
                folderId: folder.id,
                shortcut: v.value === landing ? shortcut : undefined,
                tooltip: `${folder.name} · ${v.label}`
            }))
        })
    }
    return blocks
})

// The view a split library's bare path opens on, by folder id.
const landingViews = computed(() => {
    const out = new Map<number, LibraryView | undefined>()
    for (const folder of musicFolders.value ?? []) {
        out.set(folder.id, openingView(folderViews(folder), folder.defaultView))
    }
    return out
})

// Past the spacer below the libraries. The wishlist rides on the admin-only
// /api/v0, so it is listed only for an admin with a management session (a key
// session has no /api/v0 at all).
const { isAdmin, managementApi } = useAuth()
const bottomItems = computed<NavItem[]>(() => [
    { label: 'Playlists', icon: 'ms-queue-music', route: '/playlists', routeName: 'playlists', shortcut: 'playlists' },
    { label: 'Genres', icon: 'ms-genres', route: '/genres', routeName: 'genres', shortcut: 'genres' },
    { label: 'Radio', icon: 'ms-radio', route: '/radio', routeName: 'radio', shortcut: 'radio' },
    ...(isAdmin.value && managementApi.value
        ? [{ label: 'Wishlist', icon: 'ms-bookmark-heart', route: '/wishlist', routeName: 'wishlist' }]
        : [])
])

// The mode segment of the current path; undefined on a bare path.
const modeParam = computed<LibraryView | undefined>(() => {
    const raw = route.params.mode
    const m = Array.isArray(raw) ? raw[0] : raw
    return m === 'discover' || m === 'albums' || m === 'artists' || m === 'groupings' ? m : undefined
})

const isActive = (item: NavItem): boolean => {
    if (item.routeName === 'home') return route.name === 'home'
    if (item.routeName === 'library') {
        // Every library resolves to 'library-folder'; bare /library only
        // redirects to the first one, so no entry claims it.
        if (route.name !== 'library-folder' || item.folderId === undefined) return false
        const raw = route.params.folderId
        const currentFolder = Array.isArray(raw) ? raw[0] : raw
        if (item.folderId !== Number(currentFolder)) return false
        // A single library entry covers all its views; a split one only its
        // own, the bare path being the view the library opens on.
        if (item.mode === undefined) return true
        return item.mode === (modeParam.value ?? landingViews.value.get(item.folderId))
    }
    return route.path.startsWith(item.route)
}

const navigateTo = (item: NavItem) => {
    router.push(item.route)
}

const collapsed = computed(() => uiStore.sidebarCollapsed)

// --- Brand: the header doubles as the "take me back" destination --------------
// With something queued the natural home is Now Playing; with nothing queued
// that view has nothing to show, so the library is the useful landing spot.
const { queue } = usePlayer()

const brandLabel = computed(() =>
    queue.value.length > 0 ? 'Aether — go to Now Playing' : 'Aether — go to Library'
)

const goHome = (): void => {
    router.push(queue.value.length > 0 ? '/' : '/library')
}

// --- Easter egg: the diamond mark unlocks the hidden themes -------------------
// Five clicks inside EGG_WINDOW_MS reveal them in User settings and switch
// to the first; every further burst cycles to the next. The burst window means
// idle curiosity (a stray click) never trips it.
const EGG_CLICKS = 5
const EGG_WINDOW_MS = 1500

const toast = useToast()
const { hiddenUnlocked, unlockHiddenThemes, cycleHiddenTheme } = useTheme()

const eggClicks = ref(0)
let eggTimer: ReturnType<typeof setTimeout> | undefined

const resetEgg = (): void => {
    clearTimeout(eggTimer)
    eggTimer = undefined
    eggClicks.value = 0
}

// Deliberately does not stop propagation: the mark still navigates like the rest
// of the brand, so the trigger stays indistinguishable from ordinary header
// clicks. The repeated same-route pushes it causes are no-ops.
const onBrandMarkClick = (): void => {
    clearTimeout(eggTimer)
    eggClicks.value += 1

    if (eggClicks.value < EGG_CLICKS) {
        eggTimer = setTimeout(resetEgg, EGG_WINDOW_MS)
        return
    }

    resetEgg()
    // Read before unlocking so the toast can tell first discovery from a cycle.
    const firstUnlock = !hiddenUnlocked.value
    unlockHiddenThemes()
    const theme = cycleHiddenTheme()
    toast.add({
        severity: 'success',
        summary: firstUnlock ? 'Hidden themes unlocked' : `Theme: ${theme.label}`,
        detail: firstUnlock
            ? `${theme.label} enabled — the rest live in User settings.`
            : undefined,
        life: 4000
    })
}

onBeforeUnmount(resetEgg)
</script>

<template>
    <aside class="sidebar" :class="{ collapsed }">
        <div class="sidebar-header">
            <template v-if="!collapsed">
                <div class="header-content">
                    <!-- The whole brand is the way back: Now Playing when there
                         is a queue, the library when there is not. -->
                    <button
                        class="brand"
                        type="button"
                        :aria-label="brandLabel"
                        @click="goHome"
                    >
                        <!-- The diamond is also the easter-egg trigger. It stays
                             a decorative image inside the button so it is
                             neither separately focusable nor announced —
                             advertising it would stop it being hidden. -->
                        <BrandMark size="1.75rem" @click="onBrandMarkClick" />
                        <span class="logo">A<span class="logo-accent">e</span>ther</span>
                    </button>
                </div>
            </template>
            <button
                class="collapse-btn"
                type="button"
                :aria-label="collapsed ? 'Expand sidebar' : 'Collapse sidebar'"
                v-tooltip.right="collapsed ? 'Expand' : undefined"
                @click="uiStore.toggleSidebar"
            >
                <i :class="collapsed ? 'ms-chevron-right' : 'ms-chevron-left'"></i>
            </button>
        </div>

        <nav class="sidebar-nav">
            <!-- Top: the two primary destinations, each carrying its shortcut badge. -->
            <button
                v-for="item in topItems"
                :key="item.routeName"
                class="nav-item"
                :data-shortcut="item.shortcut"
                :class="{ active: isActive(item) }"
                @click="navigateTo(item)"
                v-tooltip.right="collapsed ? item.label : undefined"
            >
                <i :class="item.icon"></i>
                <span v-if="!collapsed" class="nav-label">{{ item.label }}</span>
            </button>

            <!-- The libraries, in the server's order: each run of single-entry
                 libraries, and each library that splits its views (a header
                 with its name, then an entry per view it offers), set apart by
                 a spacer. Collapsed, the spacer alone sets a section apart and
                 the tooltips name the library. -->
            <template v-for="block in libraryBlocks" :key="block.key">
                <div class="nav-separator"></div>
                <div v-if="block.kind === 'section' && !collapsed" class="nav-section-label">
                    {{ block.label }}
                </div>
                <button
                    v-for="item in block.items"
                    :key="item.route"
                    class="nav-item"
                    :data-shortcut="item.shortcut"
                    :class="{ active: isActive(item) }"
                    @click="navigateTo(item)"
                    v-tooltip.right="collapsed ? (item.tooltip ?? item.label) : undefined"
                >
                    <LibraryIcon v-if="item.libraryIcon" :name="item.libraryIcon" />
                    <i v-else :class="item.icon"></i>
                    <span v-if="!collapsed" class="nav-label">{{ item.label }}</span>
                </button>
            </template>

            <div class="nav-separator"></div>

            <button
                v-for="item in bottomItems"
                :key="item.routeName"
                class="nav-item"
                :data-shortcut="item.shortcut"
                :class="{ active: isActive(item) }"
                @click="navigateTo(item)"
                v-tooltip.right="collapsed ? item.label : undefined"
            >
                <i :class="item.icon"></i>
                <span v-if="!collapsed" class="nav-label">{{ item.label }}</span>
            </button>
        </nav>

        <!-- The identity chip: opens the account popup (user settings, theme,
             settings, log out). Replaces the old footer Settings nav entry. -->
        <div class="sidebar-footer-nav">
            <UserMenu :collapsed="collapsed" />
        </div>
    </aside>
</template>

<style scoped>
.sidebar {
    width: var(--app-sidebar-width);
    height: 100%;
    background-color: var(--app-nav-bg);
    /* Depth: a deeper tone at the top easing into an accent-tinted glow at the
       bottom, layered over the base nav colour (accent adapts to the theme). */
    background-image: linear-gradient(
        180deg,
        rgba(0, 0, 0, 0.14) 0%,
        transparent 62%,
        color-mix(in srgb, var(--app-accent) 10%, transparent) 100%
    );
    display: flex;
    flex-direction: column;
    transition: width 0.3s ease;
    flex-shrink: 0;
    overflow: hidden;
}

.sidebar.collapsed {
    width: var(--app-sidebar-collapsed-width);
}

.sidebar-nav {
    display: flex;
    flex-direction: column;
    padding: 1.5rem 0 0.75rem;
    gap: 0.25rem;
    flex: 1;
    overflow-y: auto;
}

.nav-item {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 0.55rem 1rem;
    border: none;
    border-radius: 0;
    background: none;
    cursor: pointer;
    color: var(--app-nav-text-dim);
    font-size: 0.85rem;
    font-weight: 600;
    transition: background-color 0.2s, color 0.2s;
    white-space: nowrap;
    text-align: left;
    width: 100%;
}

.sidebar.collapsed .nav-item {
    justify-content: center;
    padding: 0.55rem;
}

.nav-item:hover {
    background-color: rgba(255, 255, 255, 0.06);
    color: var(--app-nav-text);
}

.nav-item.active {
    background-color: var(--app-accent-soft);
    color: var(--app-accent);
    box-shadow: inset -4px 0 0 var(--app-accent);
}

.nav-item.active:hover {
    background-color: var(--app-accent-soft-hover);
}

.nav-item i {
    font-size: 1.1rem;
    flex-shrink: 0;
}

.nav-section-label {
    padding: 0.75rem 1rem 0.25rem;
    font-size: 0.7rem;
    font-weight: 700;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--app-nav-text-dim);
    /* A split library's header carries its name, which can be long. */
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    /* overflow:hidden drops the flex item's automatic min-height to 0, so a nav
       taller than the window (it scrolls) squeezed the label to a sliver. */
    flex-shrink: 0;
}

.sidebar-header {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 1.25rem 0.5rem 0.75rem 1rem;
    min-height: 3rem;
    box-sizing: border-box;
    flex-shrink: 0;
}

.sidebar.collapsed .sidebar-header {
    justify-content: center;
    padding: 0.5rem;
}

.collapse-btn {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 2rem;
    height: 2rem;
    border: none;
    background: transparent;
    color: var(--app-nav-text-dim);
    cursor: pointer;
    border-radius: 50%;
    flex-shrink: 0;
    transition: background-color 0.15s, color 0.15s;
}

.collapse-btn:hover {
    background-color: rgba(255, 255, 255, 0.06);
    color: var(--app-nav-text);
}

.header-content {
    flex: 1;
    min-width: 0;
}

.brand {
    display: flex;
    align-items: center;
    gap: 0.625rem;
    padding: 0;
    border: none;
    background: none;
    font: inherit;
    color: inherit;
    cursor: pointer;
}

.logo {
    font-size: 1.5rem;
    font-weight: 800;
    letter-spacing: 0.02em;
    color: var(--app-nav-brand);
    margin: 0;
    white-space: nowrap;
}

.logo-accent {
    color: var(--app-nav-brand-alt);
}

.sidebar-footer-nav {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    flex-shrink: 0;
    padding: 0.5rem 0;
    border-top: 1px solid rgba(255, 255, 255, 0.08);
}

.nav-separator {
    margin: 0.75rem 0 0.25rem;
}
</style>
