import { t } from '@/lib/i18n'
import { api } from './api'

export const passkeySupported = () => typeof PublicKeyCredential !== 'undefined' && 'parseRequestOptionsFromJSON' in PublicKeyCredential && window.isSecureContext && !/^[\d.]+$|:/.test(location.hostname) // they belong to a name, not to an IP address

const PK = () => PublicKeyCredential as any
const send = (path: string, id: string, c: any, extra = '') => api.upload(`${path}?id=${encodeURIComponent(id)}${extra}`, JSON.stringify(c.toJSON()))

export async function passkeyLogin() {
  const { id, options } = await api.post('/auth/passkey/begin')
  const cred = await navigator.credentials.get({ publicKey: PK().parseRequestOptionsFromJSON(options.publicKey) })
  if (!cred) throw new Error(t('sign_in_canceled'))
  await send('/auth/passkey/finish', id, cred)
}
export async function passkeyCreate(name: string) {
  const { id, options } = await api.post('/me/passkeys/begin')
  const cred = await navigator.credentials.create({ publicKey: PK().parseCreationOptionsFromJSON(options.publicKey) })
  if (!cred) throw new Error(t('registration_canceled'))
  await send('/me/passkeys/finish', id, cred, `&name=${encodeURIComponent(name)}`)
}
export const passkeyError = (e: any) => (e?.name === 'NotAllowedError' ? t('canceled_or_timed_out') : (e?.message ?? t('passkey_not_available')))
