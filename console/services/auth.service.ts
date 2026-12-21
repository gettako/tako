import {
  ApiError,
  apiDelete,
  apiGet,
  apiPost,
  apiPut,
  apiRequest,
  setAuthToken,
  type ApiCurrentUser,
  type ApiLoginResponse,
  type ApiPasskey,
  type ApiSession,
  type ApiTwoFactorSetupResponse,
} from "@/lib/api"
import {
  creationOptionsFromJson,
  credentialToJson,
  requestOptionsFromJson,
  type CreationJson,
  type RequestJson,
} from "@/lib/webauthn"
import { persistSetting } from "@/services/settings.service"
import {
  USER_ROLE,
  type CurrentUserProfile,
  type UserPasskey,
  type UserRole,
  type UserSession,
} from "@/types/platform"

export const DEFAULT_USER: CurrentUserProfile = {
  id: "",
  name: "",
  handle: "",
  email: "",
  role: "member",
  title: "",
  bio: "",
  timezone: "UTC",
  defaultLanding: "dashboard",
  twoFactorEnabled: false,
  createdAt: "",
  lastLoginAt: "",
}

export function mapCurrentUser(
  user: ApiCurrentUser,
  extra: Partial<CurrentUserProfile> = {}
): CurrentUserProfile {
  const cleanExtra = Object.fromEntries(
    Object.entries(extra).filter(
      ([, value]) => value !== undefined && value !== ""
    )
  ) as Partial<CurrentUserProfile>

  return {
    ...DEFAULT_USER,
    ...cleanExtra,
    id: user.id,
    name: user.name,
    handle: cleanExtra.handle || user.email.split("@")[0] || "",
    email: user.email,
    role:
      user.role === USER_ROLE.OWNER ||
      user.role === USER_ROLE.ADMIN ||
      user.role === USER_ROLE.MEMBER
        ? user.role
        : USER_ROLE.MEMBER,
    avatarUrl: user.avatarUrl,
    twoFactorEnabled: user.twoFactorEnabled,
    createdAt: user.createdAt || "",
    lastLoginAt: user.createdAt || "",
  }
}

export async function loadProfileExtra(): Promise<Record<string, unknown>> {
  try {
    const raw = await apiGet<Record<string, unknown>>("/settings")
    const extra =
      raw?.user_profile_extra && typeof raw.user_profile_extra === "object"
        ? (raw.user_profile_extra as Record<string, unknown>)
        : {}
    return extra
  } catch {
    return {}
  }
}

export async function getCurrentUser(): Promise<CurrentUserProfile> {
  const data = await apiGet<{ authenticated: boolean; user: ApiCurrentUser }>(
    "/auth/me"
  )
  const extra = await loadProfileExtra()
  return mapCurrentUser(data.user, {
    handle: (extra.handle as string) || undefined,
    title: (extra.title as string) || undefined,
    bio: (extra.bio as string) || undefined,
    timezone: (extra.timezone as string) || undefined,
    defaultLanding:
      (extra.defaultLanding as CurrentUserProfile["defaultLanding"]) ||
      undefined,
    gpgKeyId: (extra.gpgKeyId as string) || undefined,
  })
}

export async function updateCurrentUser(
  updates: Partial<CurrentUserProfile>,
  current?: CurrentUserProfile
): Promise<void> {
  if (
    updates.name !== undefined ||
    updates.email !== undefined ||
    updates.avatarUrl !== undefined
  ) {
    await apiPut("/auth/profile", {
      name: updates.name ?? current?.name ?? "",
      email: updates.email ?? current?.email ?? "",
      avatarUrl: updates.avatarUrl ?? current?.avatarUrl ?? "",
    })
  }

  if (updates.twoFactorEnabled !== undefined) {
    await apiPut("/auth/2fa", { enabled: updates.twoFactorEnabled })
  }

  const extra = {
    handle: updates.handle ?? current?.handle,
    title: updates.title ?? current?.title,
    bio: updates.bio ?? current?.bio,
    timezone: updates.timezone ?? current?.timezone,
    defaultLanding: updates.defaultLanding ?? current?.defaultLanding,
    gpgKeyId: updates.gpgKeyId ?? current?.gpgKeyId,
  }
  await persistSetting("user_profile_extra", extra)
}

export async function updatePassword(
  currentPassword: string,
  newPassword: string
): Promise<void> {
  await apiPut("/auth/password", { currentPassword, newPassword })
}

export interface UpdateTwoFactorInput {
  enabled: boolean
  code?: string
  password?: string
}

export async function setupTwoFactor(): Promise<ApiTwoFactorSetupResponse> {
  return apiPost<ApiTwoFactorSetupResponse>("/auth/2fa/setup", {})
}

export async function updateTwoFactor(
  input: UpdateTwoFactorInput
): Promise<void> {
  const payload: Record<string, unknown> = { enabled: input.enabled }
  if (input.code?.trim()) {
    payload.code = input.code.trim()
  }
  if (input.password) {
    payload.password = input.password
  }
  await apiPut("/auth/2fa", payload)
}

export async function login(
  email: string,
  password: string,
  totpCode?: string
): Promise<ApiLoginResponse> {
  const payload: Record<string, string> = { email, password }
  if (totpCode?.trim()) {
    payload.totpCode = totpCode.trim()
  }
  const res = await apiPost<ApiLoginResponse>("/auth/login", payload)
  if (res?.token && !res?.requiresTwoFactor) {
    setAuthToken(res.token)
  }
  return res
}

export async function logout(): Promise<void> {
  try {
    await apiPost("/auth/logout")
  } catch {
    // Ignore network failures during sign-out
  }
  setAuthToken(null)
}

export async function getSessions(): Promise<UserSession[]> {
  const data = await apiGet<ApiSession[]>("/auth/sessions")
  return data.map((session) => ({
    id: session.id,
    device: session.device || "Browser Session",
    browser: session.userAgent || "Unknown client",
    ipAddress: session.ipAddress,
    location: session.location || "Unknown location",
    lastActive: session.lastActive || "Just now",
    isCurrent: session.current,
  }))
}

export async function revokeSession(id: string): Promise<void> {
  await apiDelete(`/auth/sessions/${encodeURIComponent(id)}`)
}

export async function revokeAllOtherSessions(): Promise<void> {
  await apiPost("/auth/sessions/revoke-others")
}

export function formatSessionError(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 404) {
      return "Session not found or already revoked. Your active session list has been refreshed."
    }
    if (error.status === 403) {
      return "You do not have permission to revoke this session."
    }
    if (error.status === 401) {
      return "Your session has expired. Please sign in again."
    }
    if (error.status >= 500) {
      return "Server error while updating sessions. Please try again."
    }
    return error.message || `Session request failed (HTTP ${error.status}).`
  }
  if (error instanceof Error && error.message) {
    return error.message
  }
  return "Failed to update sessions. Please try again."
}

export async function getPasskeys(): Promise<UserPasskey[]> {
  const data = await apiGet<ApiPasskey[]>("/auth/passkeys")
  return data.map((passkey) => ({
    id: passkey.id,
    name: passkey.name,
    createdAt: passkey.createdAt,
    lastUsedAt: passkey.lastUsedAt || "Never",
  }))
}

interface PasskeyOptions<T> {
  sessionId: string
  options: { publicKey: T }
}

function getPasskeyRegisterOptions() {
  return apiPost<PasskeyOptions<CreationJson>>("/auth/passkeys/options", {})
}

/** Runs the browser prompt for a new passkey and stores it. Which authenticator answers is up to the browser. */
export async function registerPasskey(name: string): Promise<void> {
  const { sessionId, options } = await getPasskeyRegisterOptions()
  const credential = (await navigator.credentials.create({
    publicKey: creationOptionsFromJson(options.publicKey),
  })) as PublicKeyCredential | null
  if (!credential) throw new Error("No passkey was created.")
  await apiPost("/auth/passkeys", {
    sessionId,
    name,
    credential: credentialToJson(credential),
  })
}

function getPasskeyLoginOptions() {
  return apiPost<PasskeyOptions<RequestJson>>("/auth/passkey/login/options", {})
}

/** Asks the browser for a passkey, then trades the signed answer for a session. */
export async function loginWithPasskey(): Promise<{ token: string }> {
  const { sessionId, options } = await getPasskeyLoginOptions()
  const credential = (await navigator.credentials.get({
    publicKey: requestOptionsFromJson(options.publicKey),
  })) as PublicKeyCredential | null
  if (!credential) throw new Error("No passkey was selected.")
  const res = await apiPost<{ token: string }>("/auth/passkey/login", {
    sessionId,
    credential: credentialToJson(credential),
  })
  if (res?.token) {
    setAuthToken(res.token)
  }
  return res
}

export async function removePasskey(id: string): Promise<void> {
  await apiDelete(`/auth/passkeys/${id}`)
}

/** Uploads the avatar (a 256x256 JPEG) and returns the URL it is served from. */
export async function uploadAvatar(image: Blob): Promise<string> {
  const res = await apiRequest<{ avatarUrl: string }>("/auth/avatar", {
    method: "PUT",
    headers: { "Content-Type": image.type || "image/jpeg" },
    body: image,
  })
  return res.avatarUrl
}

export async function removeAvatar(): Promise<void> {
  await apiDelete("/auth/avatar")
}
