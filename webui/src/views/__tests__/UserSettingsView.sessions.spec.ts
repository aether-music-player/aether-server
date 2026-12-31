import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { reactive, ref, type Ref } from 'vue'
import PrimeVue from 'primevue/config'
import ConfirmationService from 'primevue/confirmationservice'
import { VueQueryPlugin, QueryClient } from '@tanstack/vue-query'
import type { MeUser } from '@/types/users'

// "Sign out other devices" on the Account tab: shown where the endpoint exists
// (a signed-in native cookie session), posted with this device's spa token id
// so it stays signed in, and refreshing "Your Aether apps" afterwards. The real
// useTokens composables run here, over mocked API modules.

const route = reactive({
    params: { tab: 'account' } as Record<string, string>,
    query: {} as Record<string, string>
})
vi.mock('vue-router', () => ({
    useRoute: () => route,
    useRouter: () => ({ replace: vi.fn() })
}))

const currentUser: Ref<MeUser | null> = ref(null)
const authRequired = ref(false)
vi.mock('@/composables/useAuth', () => ({
    useAuth: () => ({
        currentUser,
        authRequired,
        managementApi: ref(true),
        logout: { mutate: vi.fn() }
    })
}))

vi.mock('@/lib/subsonicSession', () => ({ spaTokenId: ref<string | null>('spa-1') }))

const confirmRequire = vi.fn((opts: { accept: () => void }) => opts.accept())
vi.mock('primevue/useconfirm', () => ({
    useConfirm: () => ({ require: confirmRequire })
}))

const toastAdd = vi.fn()
vi.mock('primevue/usetoast', () => ({
    useToast: () => ({ add: toastAdd })
}))

const logoutOtherDevices = vi.fn()
vi.mock('@/lib/api/Auth', () => ({
    changePassword: vi.fn(),
    logoutOtherDevices: (...args: unknown[]) => logoutOtherDevices(...args)
}))

vi.mock('@/lib/api/Tokens', () => ({
    listTokens: vi.fn().mockResolvedValue([]),
    createToken: vi.fn(),
    revokeToken: vi.fn()
}))

import UserSettingsView from '@/views/UserSettingsView.vue'
import { tokenQueryKeys } from '@/composables/useTokens'

let qc: QueryClient

const mountView = () =>
    mount(UserSettingsView, {
        global: {
            plugins: [PrimeVue, ConfirmationService, [VueQueryPlugin, { queryClient: qc }]],
            directives: { tooltip: {} },
            stubs: { teleport: true }
        },
        attachTo: document.body
    })

const signOutButton = (w: ReturnType<typeof mountView>) =>
    w.findAll('#panel-account button').find((b) => b.text() === 'Sign out other devices')

beforeEach(() => {
    qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    currentUser.value = { login: 'bob', role: 'user' }
    authRequired.value = true
    logoutOtherDevices.mockReset()
    confirmRequire.mockClear()
    toastAdd.mockClear()
})

describe('UserSettingsView sign out other devices', () => {
    it('offers the button on the Account tab of a signed-in native user', () => {
        const w = mountView()
        expect(signOutButton(w)).toBeDefined()
    })

    it('has no button where there is no native session (proxy-header, key session, none)', () => {
        authRequired.value = false
        const w = mountView()
        expect(signOutButton(w)).toBeUndefined()
        expect(w.text()).not.toContain('Sign out other devices')
    })

    it('has no button when nobody is signed in', () => {
        currentUser.value = null
        const w = mountView()
        expect(w.text()).not.toContain('Sign out other devices')
    })

    it('asks first, then posts with this device’s spa token id and refreshes the token list', async () => {
        logoutOtherDevices.mockResolvedValue({ sessionsEnded: 2, tokensRevoked: 3 })
        const invalidate = vi.spyOn(qc, 'invalidateQueries')
        const w = mountView()

        await signOutButton(w)!.trigger('click')
        await flushPromises()

        expect(confirmRequire).toHaveBeenCalledTimes(1)
        expect(logoutOtherDevices).toHaveBeenCalledWith('spa-1')
        expect(invalidate).toHaveBeenCalledWith({ queryKey: tokenQueryKeys.all })
        expect(toastAdd).toHaveBeenCalledWith(
            expect.objectContaining({
                severity: 'success',
                summary: 'Signed out 2 other sessions'
            })
        )
    })

    it('says "session" for a single one', async () => {
        logoutOtherDevices.mockResolvedValue({ sessionsEnded: 1, tokensRevoked: 1 })
        const w = mountView()

        await signOutButton(w)!.trigger('click')
        await flushPromises()

        expect(toastAdd).toHaveBeenCalledWith(
            expect.objectContaining({ summary: 'Signed out 1 other session' })
        )
    })

    it('says no other device was signed in when no session ended', async () => {
        logoutOtherDevices.mockResolvedValue({ sessionsEnded: 0, tokensRevoked: 1 })
        const w = mountView()

        await signOutButton(w)!.trigger('click')
        await flushPromises()

        expect(toastAdd).toHaveBeenCalledWith(
            expect.objectContaining({ summary: 'No other devices were signed in' })
        )
    })

    it('shows the server error when it fails', async () => {
        logoutOtherDevices.mockRejectedValue({
            response: {
                status: 500,
                data: { detail: 'some devices may still be signed in' }
            }
        })
        const w = mountView()

        await signOutButton(w)!.trigger('click')
        await flushPromises()

        expect(toastAdd).toHaveBeenCalledWith(
            expect.objectContaining({
                severity: 'error',
                detail: 'some devices may still be signed in'
            })
        )
    })

    it('warns on the password form that a change signs out everywhere and removes app passwords', () => {
        const w = mountView()
        expect(w.find('.change-password-form').text()).toContain(
            'Changing your password signs you out everywhere and removes your app passwords and API keys.'
        )
    })
})
