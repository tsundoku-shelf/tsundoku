import {
  browserSupportsWebAuthn,
  browserSupportsWebAuthnAutofill,
  startAuthentication,
  startRegistration,
  type PublicKeyCredentialCreationOptionsJSON,
  type PublicKeyCredentialRequestOptionsJSON,
} from '@simplewebauthn/browser'
import { api } from './client'
import type { LoginResult } from './account'

/** Passkeys need a secure context: HTTPS, or http://localhost. */
export function passkeysAvailable() {
  return window.isSecureContext && browserSupportsWebAuthn()
}

/** Sign in with a passkey alone. With autofill, the browser offers passkeys in the username field. */
export async function passkeyLogin(remember: boolean, autofill = false) {
  const optionsJSON = await api<PublicKeyCredentialRequestOptionsJSON>('POST', '/auth/passkey/begin', { remember })
  const credential = await startAuthentication({ optionsJSON, useBrowserAutofill: autofill })
  return api<LoginResult>('POST', '/auth/passkey/finish', credential)
}

export async function autofillSupported() {
  return passkeysAvailable() && (await browserSupportsWebAuthnAutofill())
}

/** Confirm a password sign-in with a passkey as second factor. */
export async function passkeySecondFactor() {
  const optionsJSON = await api<PublicKeyCredentialRequestOptionsJSON>('POST', '/auth/login/mfa/passkey/begin')
  const credential = await startAuthentication({ optionsJSON })
  return api<LoginResult>('POST', '/auth/login/mfa/passkey/finish', credential)
}

/** Register a new passkey for the signed-in user. Returns recovery codes if it is the first factor. */
export async function registerPasskey(name: string, currentPassword: string) {
  const optionsJSON = await api<PublicKeyCredentialCreationOptionsJSON>('POST', '/auth/passkeys/begin', {
    name,
    current_password: currentPassword,
  })
  const credential = await startRegistration({ optionsJSON })
  return api<{ recovery_codes: string[] | null }>('POST', '/auth/passkeys/finish', credential)
}

/** A cancelled or timed-out browser dialog is not an error worth showing. */
export function isCancelled(err: unknown) {
  return err instanceof Error && (err.name === 'NotAllowedError' || err.name === 'AbortError')
}
