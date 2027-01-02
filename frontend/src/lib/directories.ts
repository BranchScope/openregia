import type { TextId } from './i18n'
import { textId } from './text-id'

/** What a directory may ask of a station. */
export type Ask = 'name' | 'stream' | 'site' | 'city' | 'country' | 'language' | 'genre' | 'slogan' | 'about' | 'socials' | 'logo_url'

export interface Directory {
  id: string
  name: string
  url: string
  what: TextId
  asks: Ask[]
  /** The sizes of the logo. clear: with nothing behind it. */
  logos: string[]
  clear?: boolean
  notes: TextId[]
}

/** How each answer is called. */
export const ASKED: Record<Ask, TextId> = { name: textId('ask_name'), stream: textId('ask_stream'), site: textId('ask_site'), city: textId('ask_city'), country: textId('ask_country'), language: textId('ask_language'), genre: textId('ask_genre'), slogan: textId('ask_slogan'), about: textId('ask_description'), socials: textId('ask_socials'), logo_url: textId('ask_logo_url') }

/** What each one asked when we looked, on SEEN. */
export const SEEN = '2027-01-02'
export const DIRECTORIES: Directory[] = [
  { id: 'radio_browser', name: 'Radio Browser', url: 'https://www.radio-browser.info/add', what: textId('radio_browser_what'), asks: ['name', 'stream', 'site', 'logo_url', 'country', 'language', 'genre'], logos: [], notes: [textId('radio_browser_note')] },
  { id: 'tunein', name: 'TuneIn', url: 'https://broadcaster-help.tunein.com/support/tickets/new', what: textId('tunein_what'), asks: ['name', 'stream', 'site', 'city', 'country', 'genre'], logos: ['1200x1200', '1024x300'], notes: [textId('tunein_note'), textId('tunein_note_license')] },
  { id: 'radio_garden', name: 'Radio Garden', url: 'https://docs.google.com/forms/d/e/1FAIpQLSd5z1wp9WaUUVoCWpGQIssoCuvHrnfu-ndO1QZts1iR2eVksw/viewform', what: textId('radio_garden_what'), asks: ['name', 'stream', 'site', 'city', 'country'], logos: [], notes: [textId('radio_garden_note'), textId('radio_garden_note_rights')] },
  { id: 'streema', name: 'Streema, Simple Radio', url: 'https://streema.com/request?type=request', what: textId('streema_what'), asks: ['name', 'city', 'country', 'stream', 'site', 'slogan', 'about', 'language', 'genre', 'socials'], logos: ['600x600'], notes: [textId('streema_note')] },
  { id: 'mytuner', name: 'myTuner', url: 'https://mytuner-radio.com/broadcasters/new-broadcaster/', what: textId('mytuner_what'), asks: ['name', 'stream', 'site', 'city', 'country'], logos: ['600x600'], notes: [textId('mytuner_note')] },
  { id: 'radio_net', name: 'radio.net', url: 'https://radio.zendesk.com/hc/en-us', what: textId('radio_net_what'), asks: ['name', 'stream', 'site', 'city', 'country', 'language', 'genre', 'about'], logos: ['600x600'], notes: [textId('their_page_could_not_be_read')] },
  { id: 'iheart', name: 'iHeartRadio', url: 'https://help.iheart.com', what: textId('iheart_what'), asks: ['name', 'stream', 'site', 'city', 'country', 'genre', 'about'], logos: ['1200x1200'], clear: true, notes: [textId('their_page_could_not_be_read')] },
]

/** ISO 3166-1. */
export const COUNTRIES =
  'AD AE AF AG AI AL AM AO AQ AR AS AT AU AW AX AZ BA BB BD BE BF BG BH BI BJ BL BM BN BO BQ BR BS BT BV BW BY BZ CA CC CD CF CG CH CI CK CL CM CN CO CR CU CV CW CX CY CZ DE DJ DK DM DO DZ EC EE EG EH ER ES ET FI FJ FK FM FO FR GA GB GD GE GF GG GH GI GL GM GN GP GQ GR GS GT GU GW GY HK HM HN HR HT HU ID IE IL IM IN IO IQ IR IS IT JE JM JO JP KE KG KH KI KM KN KP KR KW KY KZ LA LB LC LI LK LR LS LT LU LV LY MA MC MD ME MF MG MH MK ML MM MN MO MP MQ MR MS MT MU MV MW MX MY MZ NA NC NE NF NG NI NL NO NP NR NU NZ OM PA PE PF PG PH PK PL PM PN PR PS PT PW PY QA RE RO RS RU RW SA SB SC SD SE SG SH SI SJ SK SL SM SN SO SR SS ST SV SX SY SZ TC TD TF TG TH TJ TK TL TM TN TO TR TT TV TW TZ UA UG UM US UY UZ VA VC VE VG VI VN VU WF WS YE YT ZA ZM ZW'.split(
    ' ',
  )
export const LANGUAGES = 'af am ar az be bg bn bs ca cs cy da de el en eo es et eu fa fi fil fr fur ga gl gu he hi hr hu hy id is it ja ka kk km kn ko ku ky lb lld lo lt lv mk ml mn mr ms mt my nap nb ne nl nn oc pa pl ps pt rm ro ru sc scn sd si sk sl so sq sr sv sw ta te tg th tk tl tr uk ur uz vec vi xh yi yo zh zu'.split(' ')

const english = { region: new Intl.DisplayNames(['en'], { type: 'region' }), language: new Intl.DisplayNames(['en'], { type: 'language' }) }
/** The forms are in English, and so is what goes in them. */
export const inEnglish = (kind: 'region' | 'language', code: string) => english[kind].of(code) ?? code
