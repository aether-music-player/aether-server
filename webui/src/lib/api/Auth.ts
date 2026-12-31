import { apiClient } from '@/lib/api/client'
import type { LoginResponse, LogoutOthersResponse } from '@/types/users'

/**
 * POST /api/v0/auth/login — verifies credentials and sets the session cookie.
 * sessionRenew is the "remember me" bit: it opts the session into rolling
 * expiry renewal (activity keeps it alive) instead of a fixed window.
 * Every credential failure is a uniform 401.
 */
export async function login(
    username: string,
    password: string,
    sessionRenew: boolean
): Promise<LoginResponse> {
    const { data } = await apiClient.post<LoginResponse>('/auth/login', {
        username,
        password,
        sessionRenew
    })
    return data
}

// Logging out is best effort — the local session is purged whatever the server
// answers — and the desktop app's server switch waits for it before moving on.
// Bounded, so a server that silently drops packets cannot hold that wait, or the
// window behind it, for the minutes the system takes to give up on the connection.
const LOGOUT_TIMEOUT_MS = 10_000

/**
 * POST /api/v0/auth/logout — clears the session cookie; when the SPA's spa
 * token id is passed the server best-effort revokes it too.
 */
export async function logout(spaTokenId?: string): Promise<void> {
    await apiClient.post('/auth/logout', spaTokenId ? { tokenId: spaTokenId } : undefined, {
        timeout: LOGOUT_TIMEOUT_MS
    })
}

/**
 * POST /api/v0/auth/logout-others — ends every other session of the signed-in
 * user and revokes their Aether app (spa) tokens, keeping this one: the session
 * making the call and the spa token whose id is passed. Without an id every spa
 * token of the user is revoked. Third-party app passwords and API keys stay.
 * Always posts a JSON object (`{}` without an id), never an empty body.
 */
export async function logoutOtherDevices(spaTokenId?: string): Promise<LogoutOthersResponse> {
    const { data } = await apiClient.post<LogoutOthersResponse>(
        '/auth/logout-others',
        spaTokenId ? { tokenId: spaTokenId } : {}
    )
    return data
}

/**
 * PUT /api/v0/auth/password — changes the signed-in user's own password after
 * re-verifying the current one (native mode only). The server ends every
 * session of the user, this one included, and deletes all their app passwords
 * and API keys, so the caller signs in again. Answers 204; a wrong current
 * password is 403, throttled attempts 429. A 500 can mean the password did
 * change but some sessions or keys could not be removed.
 */
export async function changePassword(
    currentPassword: string,
    newPassword: string
): Promise<void> {
    await apiClient.put('/auth/password', { currentPassword, newPassword })
}
