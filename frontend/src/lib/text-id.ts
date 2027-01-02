import type { TextId } from './i18n'

/** The id of a text in a list, when t() is called somewhere else: scripts/locales.mjs finds it by this name. */
export const textId = <T extends TextId>(id: T) => id
