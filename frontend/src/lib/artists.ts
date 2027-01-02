/** A track that an artist sent to the station. */
export interface Submission {
  id: number
  state: 'waiting' | 'yes' | 'no'
  created_at: string
  sent_at: string
  title: string
  artist: string
  owner: string
  email: string
  isrc: string
  link: string
  note: string
  terms: string
  locale: string
  kind: 'wav' | 'flac' | 'mp3'
  kbps: number
  rate: number
  bits: number
  length: number
  blocked: boolean
  answer: string
  answered_at: string | null
  answered_by: string
  mailed_at: string | null
  media_id: number
  there: boolean
}
export interface SubmitSettings {
  on: boolean
  words: string
  terms: Record<string, string> | null
  most_mb: number
  playlist_id: number
  quiet: boolean
}
export interface Artists {
  settings: SubmitSettings
  usual: Record<string, string>
  url: string
  page_on: boolean
  mail_ready: boolean
  waiting: Submission[]
  answered: Submission[]
  heard_days: number
  kept_days: number
  most_mb: number
}
/** What who sent a track sees of it. */
export interface Sent {
  state: 'checking' | 'bad' | 'draft' | 'waiting' | 'yes' | 'no'
  problem?: string
  title: string
  artist: string
  length: number
  sent_at: string | null
  answer: string
  answered_at: string | null
  code: string
}
export interface ArtistsPublic {
  station: string
  branding: { accent: string; logo: string; notice: boolean }
  on: boolean
  words?: string
  terms?: { text: string; read: string }
  most_bytes?: number
  most_minutes?: number
  by_mail?: boolean
  kept_days?: number
  heard_days?: number
}
