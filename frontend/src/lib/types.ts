import type { PanelPrefs } from './panel'
import type { Ease } from './ease'
import type { Safety } from './safety'
export interface User {
  id: number
  email: string
  name: string
  locale: string
  theme: 'system' | 'light' | 'dark'
  ease: Ease | null // null: never chosen, the browser decides
  two_factor: boolean
  is_admin: boolean
  /** How they want their control panel. See lib/panel.ts. */
  panel?: PanelPrefs
  created_at: string
  roles: Role[] | null
  /** The roles that have a beginning or an end, by id. */
  access?: Record<number, Span>
}
/** When somebody may come in. Empty: since ever, or for ever. */
export interface Span {
  from?: string | null
  until?: string | null
}
export interface Role {
  id: number
  name: string
  is_super: boolean
  global: string[] | null
  stations: { station_id: number; actions: string[] }[] | null
  user_count: number
}
export interface Me {
  user: User
  global: string[]
  stations: { id: number; uuid: string; name: string; short_name: string; is_enabled: boolean; accent: string; room: boolean; permissions: string[] }[]
  locked: boolean // some secrets of the server need a key that is not there
  small: boolean // a server with little memory: see ui/cost.tsx
  until: string | null // when everything they may do here ends
  waiting: Record<number, number> // what waits for their yes, by station. 0 is the server
}
export interface Status {
  setup_done: boolean
  setup_code: boolean // the first account can only be created with the code printed by the installer
  name: string
  version: string
  update: string // a newer version is out. Only for administrators
  public_home: boolean
  standby: boolean // this is a server that waits for the main one to stop
  main_station: number // 0 = none
  home_station: string // short address of the main station, if it is the home page
  mail: boolean
  custom_css: string
  needs_2fa: boolean
}

/** A sound set by ear: model/ear.go says what the numbers are. */
export interface Ear { eq: number[]; squeeze: number[]; speed: number; louder: number; even: boolean }
export interface Broadcast {
  crossfade_type: 'none' | 'normal' | 'smart'
  crossfade_seconds: number
  queue_length: number
  duplicate_window: number
  dj_buffer: number
  listen_buffer: number
  encode_on_demand: boolean
  sleep_minutes: number
  dj_timeout: number
  after_live?: '' | 'next'
  cue_points?: '' | 'music'
  safety_seconds: number; safety_jingle: number // model/station.go
  record_streams: boolean; record_voices: boolean; clean_recordings?: '' | 'copy' | 'use'
  live_message: string
  sample_rate?: number // 48000, or nothing for 44100
  processing: 'none' | 'soft' | 'radio' | 'voice' | 'ear' | 'stereotool'
  ear?: Ear
  hls_sound?: '' | 'plain' | 'ear'
  hls_ear?: Ear
  stereo_tool_library: string
  stereo_tool_preset: string
  stereo_tool_key: string
  loudness_enabled: boolean
  loudness_target: number
  auto_cue: boolean
  silence_seconds: number
  silence_skip: boolean
  write_tags: boolean
  hls_segment: number
  hls_segments: number
  low_delay: boolean
  aside: boolean
  custom_top: string
  custom_before_fade: string
  custom_before_live: string
  custom_before_output: string
  custom_bottom: string
  recordings_keep_days: number
  votes_weight: number
  ads_gap: number
}
export interface Branding {
  accent: string
  default_art: string
  background: string
  logo: string
  public_css: string
  public_js: string
  tagline: string
  contacts: string
  privacy: string
  instagram: string
  facebook: string
  whatsapp: string
  offline_message: string
  theme: string
  themes: Theme[] | null
}
export type Look = 'classic' | 'dial' | 'poster' | 'cassette' | 'sky' | 'sleeve'
export type FontId = 'archivo' | 'saira' | 'anybody' | 'shantell' | 'forum' | 'hanken'
export type BlockKind = 'schedule' | 'about' | 'history' | 'requests' | 'chart' | 'messages' | 'podcasts' | 'shows' | 'events' | 'ondemand' | 'others' | 'text' | 'picture' | 'link'
export interface Block {
  id: string
  kind: BlockKind
  half: boolean
  title: string
  text: string
  image: string
  link: string
}
/** A look of the public page made by the station, starting from an official one. */
export interface Theme {
  id: string
  name: string
  look: Look
  accent: string
  page: string
  font: FontId | ''
  corners: '' | 'square' | 'soft' | 'round'
  blocks: Block[]
}
export interface Recommended {
  station_id: number
  text: string
  when: 'always' | 'on_air' | 'live'
  slots: Slot[]
}
export interface Recommend {
  enabled: boolean
  title: string
  place: 'bottom' | 'top' | ''
  style: 'cards' | 'list' | 'banner' | ''
  show_song: boolean
  main_link: boolean
  stations: Recommended[] | null
}
export interface Station {
  id: number
  uuid: string
  name: string
  short_name: string
  description: string
  genre: string
  url: string
  timezone: string
  is_enabled: boolean
  enable_public_page: boolean
  enable_requests: boolean
  request_delay: number
  request_threshold: number
  enable_streamers: boolean
  disconnect_ban: number
  enable_on_demand: boolean
  enable_on_demand_download: boolean
  back_minutes: number
  enable_together: boolean
  enable_hls: boolean
  enable_votes: boolean
  enable_hearts: boolean
  enable_messages: boolean
  enable_voice_messages: boolean
  transcribe_messages: boolean
  next_vote: NextVote
  meanwhile: Meanwhile
  audition: { enabled: boolean }
  chart: ChartConfig
  dedications: boolean
  hide_days: boolean
  host: Host
  pronunciations: Pronunciation[] | null
  history_items: number
  max_listeners: number
  broadcast: Broadcast
  branding: Branding
  recommend: Recommend
  access: { banned_ips: string[] | null; allowed_ips: string[] | null; banned_countries: string[] | null; banned_agents: string[] | null; only_sites: boolean; sites: string[] | null; no_directories: boolean; invite: { text: string; voice: string; media_id: number | null } }
  media_storage_id: number
  recordings_storage_id: number
  podcasts_storage_id: number
  fallback_path: string
  needs_restart: boolean
  is_running: boolean
  asks_guests: boolean
  privacy_news: number
  artists: number
}

export interface Song {
  song_id: string
  title: string
  artist: string
  album: string
  text: string
  art: string
  started_at?: string
  duration: number
  playlist?: string
  is_request: boolean
  /** What whoever asked for it wrote, when everybody may read it. */
  dedication?: { from: string; text: string }
  media_id?: number
  votes: number
  play?: string // past tracks only: the id to play it again, if the station allows it
}
/** The listeners choose the next track. */
/** What people find while OpenRegia is away and the program cannot go on. */
export interface Meanwhile {
  play: '' | 'emergency' | 'track' | 'playlist' | 'off'
  media_id: number
  playlist_id: number
  words: string
}
interface NextVote {
  enabled: boolean
  playlist_id: number
  every: number
  choices: number
  chat: boolean
  video: boolean
}
/** The synthetic voice that talks between the tracks. */
export interface Host {
  enabled: boolean
  voice: string
  speed: number
  every: number
  days: number[] | null
  start_time: number
  end_time: number
  before: boolean
  after: boolean
  requests: boolean
  station: boolean
  clock: boolean
  lines: string[] | null
  over: number
  vocals: boolean
}
export interface Ballot {
  id: string
  choices: { title: string; artist: string; art: string; votes: number }[]
  ends: string
  total: number
  winner: number
  open: boolean
}
/** What the station needs money for. The amounts are in cents. */
/** An address where an interpreter talks over the station. */
export interface Language {
  id: number
  name: string
  mount: string
  lower: number
  is_enabled: boolean
  key: string
  here: string
  listeners: number
  url: string
}
export interface Goal {
  id: number
  title: string
  target: number
  currency: string
  before: number
  link: string
  page: boolean
  video: '' | 'always' | 'sometimes'
  thanks: boolean
  amounts: boolean
  ask: boolean
  is_enabled: boolean
  got: number
  gifts: number
  others: number
}
export interface Gift {
  id: number
  goal_id: number
  service: string
  name: string
  text: string
  amount: number
  currency: string
  counts: number
  shown: boolean
  created_at: string
}
export interface PublicGoal {
  id: number
  title: string
  target: number
  got: number
  currency: string
  link: string
  names: string[]
}
export interface Thanks {
  name: string
  amount: number
  currency: string
}
/** What the listeners know about a quiz. */
export interface PublicQuiz {
  id: number
  question: string
  choices: string[]
  prize: string
  mode: 'first' | 'draw'
  contact: boolean
  open: boolean
  closes_at: string | null
  answer: string
  winner: string
  asked: number
}
export interface QuizAnswer {
  id: number
  name: string
  contact: string
  text: string
  right: boolean
  place: string
  created_at: string
}
export interface Quiz {
  id: number
  question: string
  choices: string[]
  answers: string[]
  prize: string
  mode: 'first' | 'draw'
  minutes: number
  contact: boolean
  chat: boolean
  video: boolean
  status: 'draft' | 'open' | 'closed'
  opened_at: string | null
  closes_at: string | null
  closed_at: string | null
  total: number
  right: number
  winner: QuizAnswer | null
}
export interface ChartRow {
  place: number
  was: number
  weeks: number
  song_id: string
  title: string
  artist: string
  art: string
  score: number
  votes: number
  requests: number
  plays: number
}
export interface ChartConfig {
  enabled: boolean
  air: boolean
  size: number
  day: number
  time: number
  votes: number
  requests: number
  plays: number
  voice: string
  speed: number
}
export interface SmartRules {
  enabled: boolean
  any: boolean
  rules: { field: string; op: string; value: string }[] | null
  limit: number
  sort: string
}
export interface AutoStep {
  do: string
  id: number
  text: string
  next: boolean
  wait: number
}
/** When something happens, do something. */
export interface Automation {
  id: number
  name: string
  is_enabled: boolean
  when: string
  listeners: number
  clock: number
  days: number[] | null
  pause: number
  then: AutoStep[]
  last_run: string | null
  last_error: string
}
/** A shift of a DJ as it will be, with who takes whose place. */
export interface Turn {
  start: string
  end: string
  dj: number
  name: string
  for: string
  asking: number
  note: string
}
/** What goes out of a station right now: see backend/internal/core/transmission.go. */
export interface Transmission {
  running: boolean
  since: string | null
  source: {
    kind: '' | 'track' | 'jingle' | 'live' | 'relay'
    title: string
    artist: string
    file: { codec: string; kbps: number; rate: number; channels: number; bits: number; lossless: boolean } | null
    loudness: number | null
    peak: number | null
    gain: number
    live: { name: string; client: string; kbps: number } | null
  }
  station: { rate: number; processing: string; level: boolean; target: number; crossfade: number; custom: boolean }
  audio: { kind: 'mount' | 'hls' | 'relay'; name: string; format: string; bitrate: number; rate: number; online: boolean; asleep: boolean; kbps: number; out: number; listeners: number }[]
  hls: { listeners: number; out: number }
  video: {
    device: boolean
    watchers: number
    late: number
    outputs: { name: string; page: boolean; calls: boolean; status: string; error: string; since: string; w: number; h: number; fps: number; codec: string; picture: number; sound: number; sounds?: number[] | null; kbps: number; peak: number; times: number; by: string }[]
  }
  server: { cpu: number; cores: number; memory: number; total: number; in: number; out: number }
}
export interface NowPlaying {
  station: { id: number; name: string; short_name: string; description: string; genre: string; url: string; timezone: string }
  online: boolean
  listen_url: string
  hls_url: string
  low_delay?: boolean
  aside?: number // seconds a phone can stay behind, to have something to play in a tunnel
  sample_rate?: number // of the sound, when it is not 44100
  /** When people can watch the station: the address of a video, or it is drawn right here. */
  video_url?: string
  video_on_device?: boolean
  public_url: string
  mounts: { id: number; name: string; url: string; format: string; bitrate: number; is_default: boolean; listeners: number; kind: string }[]
  /** Where one hears an interpreter over the program. */
  languages?: { name: string; url: string; here: boolean }[]
  listeners: { total: number; unique: number }
  live: { active: boolean; streamer: string; since: string | null; art: string }
  now: Song | null
  next: Song | null
  history: Song[]
  /** How far back whoever listens can go. */
  back?: { url: string; minutes: number; since: string }
  time: string
}
export type NewerCodec = 'hevc' | 'av1'
export interface LiveVideo {
  id: number
  name: string
  platform: string
  address: string
  key: string
  shape: 'horizontal' | 'vertical'
  quality: string
  /** Pictures a second: 50, 60, auto. Empty is 30. */
  frames?: string
  /** Only a computer makes the ones that are not empty, which is H.264. */
  codec?: '' | NewerCodec
  /** With the one video of the station: empty, as usual for the platform. */
  together: '' | 'yes' | 'no'
  is_enabled: boolean
  /** Only to ask the platform how many people are watching. */
  channel: string
  app_id: string
  app_secret: string
  status: 'off' | 'connecting' | 'on_air' | 'error'
  error: string
  /** Why H.264 goes out in place of the codec of this live. */
  instead: '' | 'computer' | 'platform'
  since: string | null
  viewers: number | null
  /** Why the viewers are not known. */
  uncounted: string
}
export interface BotAccount {
  id: number
  kind: 'telegram' | 'discord'
  token: string
  api_id: number
  api_hash: string
  is_enabled: boolean
  open: boolean
  signed_in: boolean
  state: { status: 'off' | 'connecting' | 'waiting' | 'ready' | 'error'; error: string; name: string; user: string; need: '' | 'phone' | 'code' | 'password' | 'wait'; invite: string; places: { id: string; title: string; kind: string }[] }
}
export interface BotCall {
  id: number
  account_id: number
  place: string
  title: string
  video: boolean
  quality: string
  frames?: string
  sound: '' | 'best' | 'balanced' | 'light' // nothing is best
  volume: number
  is_enabled: boolean
  asked: boolean
  status: 'off' | 'connecting' | 'on_air' | 'error'
  error: string
  since: string | null
  viewers: number | null
}
export interface VideoPlatform {
  type: string
  name: string
  address: string
  shape: LiveVideo['shape']
  quality: string
  help: string[]
  link: string
  new_key: boolean
  /** What it takes, best first, in kbit/s. quick is the one with 50 or 60 pictures a second, if it takes them. */
  qualities: { id: string; video: number; audio: number; quick?: number }[]
  /** What it takes besides H.264. */
  codecs?: NewerCodec[]
  /** Only horizontal. */
  wide?: boolean
  /** It has rules of its own, and usually stays out of the shared video. */
  seconds?: boolean
  /** What it takes to know how many people watch: missing when the platform does not tell. */
  counts?: 'account' | 'app' | 'key'
  /** Where to get the keys for it. */
  keys?: string
}
/** kbit/s. light is for the public page and the calls. */
export interface VideoQuality {
  id: string
  video: number
  light: number
  audio: number
}
export interface ServerCard {
  seen: boolean
  on: boolean
  works: boolean
  card: string
  newer: NewerCodec[]
  makes: string[]
  failed_at: string | null
  why: string
}
export interface VideoInfo {
  card: ServerCard
  /** What the platforms get when they share one video. */
  shared: { quality: string; shape: 'horizontal' | 'vertical'; codec: '' | NewerCodec; video: number; audio: number; lives: number[]; frames: string }[] | null
  settings: { still: boolean; no_clips: boolean; hide_next: boolean; hide_address: boolean; layouts?: Record<string, Piece[]> | null; page: boolean; page_server: boolean; page_quality: string; page_frames?: string; keep_shows: boolean; show_quality: string; show_frames?: string; one_video: boolean; lyrics: boolean; lyrics_online: boolean }
  platforms: VideoPlatform[]
  qualities: VideoQuality[]
  late: number
}
interface OnAir {
  title: string
  artist: string
  album: string
  media_id: number | null
  playlist_id: number | null
  playlist: string
  started_at: string
  duration: number
  is_jingle: boolean
  is_live: boolean
}
interface LiveView {
  streamer_id: number
  name: string
  client: string
  title: string
  started_at: string
  bytes: number
  kbps: number
  recording: boolean
  safety?: Safety
}
/** A time when the host of a show was not there, and what went on air. */
export interface PlanRun {
  id: number
  host: string
  show: string
  session_id: number // the live that was cut off. 0: nobody came
  start: string
  end: string
  started_at: string
  ended_at: string | null
  how: '' | 'host' | 'time' | 'over' | 'stopped' | 'failed'
  what: '' | 'playlist' | 'rerun' | 'prepared'
  title: string
  of: string | null
}
export interface Overview {
  station: Station
  status: { running: boolean; wanted: boolean; started_at: string | null; restarts: number; last_error: string; asleep: boolean }
  nowplaying: NowPlaying
  on_air: OnAir | null
  live: LiveView | null
  listeners: number
  unique: number
  elsewhere: Elsewhere[]
  seasons: { id: number; name: string; color: string; to: string; parts: ('playlists' | 'clocks' | 'djs' | 'theme')[] }[]
  plan_b: PlanRun | null
}
/** The listeners' room, as everybody sees it. */
export interface RoomLine {
  id: number
  nick: string
  text: string
  staff: boolean
  at: string
}
export interface RoomRules {
  free: boolean
  links: boolean
  paused: boolean
  slow: number // seconds
  keep: number // hours
  welcome: string
}
export interface RoomNews {
  add?: RoomLine[]
  gone?: number[]
  empty?: boolean
  rules?: RoomRules
  off?: boolean
}
/** And as who keeps order does. */
export interface RoomDesk extends Omit<RoomRules, 'links' | 'welcome'> {
  enabled: boolean
  waiting: DeskLine[]
  count: number
  lines: DeskLine[]
  people: { id: number; nick: string; muted_until: string | null; banned_until: string | null }[]
}
export interface DeskLine extends RoomLine {
  person: number
  again: boolean // from the connection of somebody who was banned
}
/** A live or a call in progress on another platform. */
export interface Elsewhere {
  kind: 'live' | 'call'
  platform: string
  name: string
  viewers: number | null
  why?: string
}
export interface HealthCheck {
  level: 'error' | 'warning' | 'info' | 'ok'
  title: string
  detail: string
  link: string
  link_text: string
}
export interface QueueItem {
  id: number
  media_id: number | null
  playlist_id: number | null
  request_id: number | null
  title: string
  artist: string
  album: string
  duration: number
  manual: boolean
  is_jingle: boolean
  sent: boolean
  play_at: string
  source: string
  log: string[] | null
  block: string
}

export interface PlaylistRef {
  id: number
  name: string
}
export interface Media {
  id: number
  unique_id: string
  song_id: string
  path: string
  title: string
  /** As people read it, and one by one. */
  artist: string
  artists: string[] | null
  album: string
  genre: string
  lyrics: string
  isrc: string
  year: string
  label: string
  composer: string
  length: number
  size: number
  uploaded_at: string
  art_updated_at: number
  amplify: number | null
  cue_in: number | null
  cue_out: number | null
  fade_in: number | null
  fade_out: number | null
  start_next: number | null
  vocals: number | null // where the singing starts, by hand; -1 when nobody sings
  loudness: number | null
  true_peak: number | null
  auto_cue_in: number | null
  auto_cue_out: number | null
  bpm: number
  key: string
  analyzed: boolean
  custom_fields: Record<string, string> | null
  playlists: PlaylistRef[]
  faults?: string[]
  plays?: number
  last_played?: string | null
  loudness_target?: number
  loudness_enabled?: boolean
}
/** Where somebody starts to sing in a track, who said so, and where the track starts on air. */
export interface RunUp {
  at: number | null
  from: '' | 'hand' | 'lyrics' | 'sound'
  start: number
}
export interface Folder {
  path: string
  name: string
  songs: number
  length: number
  playlists: PlaylistRef[]
}
export interface Browse {
  dir: string
  files: Media[]
  dirs: Folder[]
  total: number
  length: number
  used: number
  quota: number
  pending: number
}
export interface Slot {
  id?: number
  start_time: number
  end_time: number
  start_date: string
  end_date: string
  days: number[] | null
  loop_once: boolean
}
export interface Playlist {
  id: number
  name: string
  description: string
  color: string
  is_enabled: boolean
  type: 'default' | 'per_songs' | 'per_minutes' | 'per_hour' | 'advanced'
  source: 'songs' | 'remote' | 'group'
  order: 'shuffle' | 'random' | 'sequential'
  weight: number
  per_songs: number
  per_minutes: number
  per_hour_minute: number
  is_jingle: boolean
  avoid_duplicates: boolean
  interrupt: boolean
  include_in_requests: boolean
  include_in_on_demand: boolean
  remote_url: string
  remote_type: 'stream' | 'playlist'
  remote_buffer: number
  members: { playlist_id: number; count: number }[]
  schedule: Slot[]
  folders: { id: number; path: string }[]
  mix: boolean
  smart: SmartRules
  num_songs: number
  total_length: number
}
export interface PlaylistSong {
  id: number
  media_id: number
  unique_id: string
  title: string
  artist: string
  album: string
  path: string
  length: number
  art_updated_at: number
  pending: boolean
  from_folder: boolean
  from_rules: boolean
  bpm: number
  key: string
}
export interface CalItem {
  kind: 'playlist' | 'streamer' | 'shared' | 'event' | 'break'
  id: number
  item_id: number
  title: string
  color: string
  start: string
  end: string
  point: boolean
  enabled: boolean
  loop_once: boolean
  /** The show with a page of its own, on the public schedule. */
  show?: number
  /** The special period that gives it these times. */
  season?: number
  /** Of a show on a break: when it starts again. */
  back?: string
}
/** A night, a concert or a special show, with a page of its own. */
export interface Event {
  id: number
  title: string
  text: string
  starts_at: string
  ends_at: string
  place: string
  address: string
  tickets: string
  on_air: boolean
  /** Who is live: it becomes one of their shifts. */
  streamer_id: number | null
  counted: boolean
  /** Minutes before the start. 0: no reminder. */
  remind: number
  canceled: boolean
  is_enabled: boolean
  art: string
  art_updated_at: number
  going: number
  followers: number
}
/** A show of this radio that another one broadcasts too. */
export interface GivenShow {
  id: number
  show_id: number
  name: string
  link: string
  partner: string
  page: string
  listeners: number
  on_air: boolean
  seen_at: string | null
}
/** A show of another radio that goes on air here. */
export interface TakenShow {
  id: number
  name: string
  text: string
  from: string
  page: string
  times: { start: string; end: string }[]
  is_enabled: boolean
  error: string
  on_air: boolean
}
/** A show as the control panel sees it. */
/** A run of episodes of a show, with their own numbers. */
export interface ShowSeason {
  number: number
  from: string
  /** Empty: nobody knows yet. */
  to: string
  first: number
}
/** A show that is not on air for a while. */
export interface ShowBreak {
  /** null: it has never begun. */
  from: string | null
  /** null: to be decided. */
  back: string | null
  timed: boolean
  season: number
}
export interface ShowPage {
  seasons: ShowSeason[]
  break_playlist: number
  break: ShowBreak | null
  created_at: string
  announce: number
  art_updated_at: number
  id: number
  name: string
  text: string
  hosts: string[]
  playlists: number[]
  streamers: number[]
  podcast_id: number | null
  auto_publish: boolean
  alerts: boolean
  is_enabled: boolean
  art: string
  next: string | null
  followers: number
}
/** What a recording can become, that the guests are asked about. */
export type Use = 'replay' | 'podcast' | 'clips'
/** What a guest said no to. Waiting: nobody has asked them yet. */
export interface Said {
  id: number
  name: string
  no: Use[]
  waiting: boolean
}
export interface ShowRecording {
  season: number
  number: number
  id: number
  start: string
  end: string | null
  host: string
  size: number
  episode: number | null
}
/** What was said in a recording. */
export interface SpokenPhrase {
  from: number
  to: number
  text: string
  music: boolean
  words: { from: number; to: number; text: string }[]
}
export interface Transcript {
  language: string
  length: number
  phrases: SpokenPhrase[]
  best: { from: number; to: number }[]
}
export interface TranscriptState {
  state: { status: 'none' | 'waiting' | 'downloading' | 'listening' | 'paused' | 'ready' | 'error'; progress: number; error: string }
  transcript: Transcript | null
  able: boolean
  fast: number
  precise: number
  prefer_precise: boolean
  recording: { id: number; start: string; end: string | null; host: string; here: boolean; clean: boolean }
}
/** The copy of a recording without the pieces taken out. */
export interface RecordingEdit {
  state: { status: 'none' | 'waiting' | 'working' | 'error'; progress: number; error: string }
  cuts: [number, number][]
  ready: boolean
  size: number
  length: number
  episode: number | null
  clean: boolean
}
/** The copy of a recording with a better sound. */
export interface Cleaned {
  state: { status: 'none' | 'waiting' | 'working' | 'ready' | 'error'; progress: number; paused: boolean; error: string }
  ready: boolean
  way: '' | 'voices' | 'mix'
  size: number
  used: boolean
  voices: boolean
  episode: number | null
}
/** A short video for social media. */
export interface Clip {
  id: number
  title: string
  from: number
  to: number
  shape: 'tall' | 'wide'
  status: 'waiting' | 'working' | 'ready' | 'error'
  progress: number
  error: string
  size: number
}
/** A sponsor: its recordings play a number of times a day. */
export interface Campaign {
  id: number
  name: string
  sector: string
  start_date: string
  end_date: string
  days: number[] | null
  start_time: number
  end_time: number
  per_day: number
  spots: number[]
  notes: string
  is_enabled: boolean
  today: number
  total: number
  files: { id: number; title: string; length: number }[]
  versions: CampaignVersion[] | null
}
export interface CampaignVersion {
  name: string
  places: Place[] | null
  km: number
  countries: string[] | null
  spots: number[]
  files?: { id: number; title: string; length: number }[]
}
export interface CampaignReport {
  total: number
  heard: number
  areas: { name: string; heard: number }[] | null
  days: { day: string; plays: number; listeners: number }[]
  plays: { at: string; title: string; seconds: number; listeners: number }[]
}
export interface Announcement {
  id: number
  name: string
  minute: number
  days: number[] | null
  start_time: number
  end_time: number
  voice: string
  speed: number
  text: string
  city: string
  lat: number
  lon: number
  cities: Place[] | null
  feeds: string[] | null
  news_count: number
  news_more: boolean
  intro_id: number | null
  bed_id: number | null
  is_enabled: boolean
}
/** Ten people who all speak every language, and share the same files. */
export interface NaturalVoices {
  langs: string[]
  size: number
  license: string
  ready: boolean
  progress: number | null
  fits: boolean
}
export interface Pronunciation {
  word: string
  say: string
}
export interface Voice {
  key: string
  lang: string
  name: string
  size: number
  license: string
  ready: boolean
}
export interface Place {
  name: string
  full: string
  lat: number
  lon: number
}
export interface Streamer {
  id: number
  username: string
  display_name: string
  comments: string
  is_active: boolean
  enforce_schedule: boolean
  blocked_until: string | null
  art_updated_at: number
  schedule: Slot[] | null
  remind_minutes: number
  starts_at: string | null
  ends_at: string | null
  password?: string
}
export interface LiveSession {
  id: number
  streamer_id: number
  started_at: string
  ended_at: string | null
  recording_path: string
  recording_size: number
  video_path: string
  video_size: number
  voices_path: string
  voices_size: number
  clean_path: string
  clean_state: '' | 'waiting' | 'working' | 'error'
  clean_used: boolean
  client: string
  host: string
  episode_id: number | null
  podcast_id?: number
  streamer?: Streamer
  /** The results of the matches told in it. */
  matches?: string[]
}
export interface Mount {
  id: number
  name: string
  display_name: string
  is_default: boolean
  is_visible: boolean
  only_supporters: boolean
  format: string
  bitrate: number
  relay_url: string
  custom_url: string
  intro_path: string
  max_listener_hours: number
  sound?: '' | 'plain' | 'ear'
  ear?: Ear
}
export interface HlsStream {
  id: number
  name: string
  format: string
  bitrate: number
}
export interface Relay {
  id: number
  display_name: string
  type: string
  url: string
  mount: string
  admin_user: string
  admin_password: string
  is_visible: boolean
  enable_autodj: boolean
  source_host: string
  source_port: number
  source_mount: string
  source_user: string
  source_password: string
  format: string
  bitrate: number
  is_public: boolean
  listeners_total: number
  listeners_unique: number
  last_error: string
}
export interface WebhookType {
  type: string
  name: string
  description: string
  fields: { key: string; label: string; type: string; required: boolean; default?: string; help?: string }[]
  triggers: string[] | null
}
export interface Webhook {
  id: number
  name: string
  type: string
  is_enabled: boolean
  triggers: string[] | null
  config: Record<string, string> | null
  last_sent: string | null
  last_error: string
}
export interface Podcast {
  id: number
  title: string
  link: string
  description: string
  language: string
  author: string
  email: string
  categories: string[] | null
  explicit: boolean
  is_enabled: boolean
  source: 'manual' | 'playlist'
  playlist_id: number | null
  auto_publish: boolean
  allow_download: boolean
  art_updated_at: number
  episodes: number
}
/** A part of an episode, from a second on. */
export interface Chapter {
  at: number
  title: string
}
export interface Episode {
  id: number
  title: string
  link: string
  description: string
  season: number
  number: number
  explicit: boolean
  publish_at: string | null
  created_at: string
  media_path: string
  media_name: string
  media_id: number | null
  size: number
  length: number
  art_updated_at: number
  is_published: boolean
  chapters: Chapter[] | null
}
export interface Listener {
  id: number
  mount: string
  kind: string
  ip: string
  user_agent: string
  client: string
  os: string
  device: string
  country: string
  region: string
  city: string
  started_at: string
  ended_at: string | null
  seconds: number
}
export interface SongRequest {
  id: number
  name: string
  message: string
  /** Whether everybody can read the message. Null: nobody decided yet. */
  approved: boolean | null
  /** Somebody of the station said yes to the track: only then it joins the queue. */
  accepted: boolean
  created_at: string
  played_at: string | null
  media: Media | null
}
export interface StudioMessage {
  id: number
  name: string
  text: string
  /** Seconds, when it is a voice. */
  length: number
  /** Its words are being written. */
  writing: boolean
  aired_at: string | null
  marked: boolean
  is_read: boolean
  created_at: string
}
export interface StorageLocation {
  id: number
  type: 'media' | 'recordings' | 'podcasts' | 'backup'
  name: string
  adapter: 'local' | 's3' | 'sftp'
  path: string
  quota_bytes: number
  used_bytes: number
  bin_bytes: number
  s3_endpoint: string
  s3_region: string
  s3_bucket: string
  s3_access_key: string
  s3_path_style: boolean
  sftp_host: string
  sftp_port: number
  sftp_user: string
  sftp_host_key: string
  stations: number
  move_to: number
  mirror_id: number
  mirror_at: string | null
  mirror_error: string
  transfer?: { files: number; total: number; bytes: number; size: number; error: string }
}
export interface CustomField {
  id: number
  name: string
  short_name: string
  auto_tag: string
}

/** One of the things in the live video, on a picture of 1280 x 720 points, or 720 x 1280. */
export interface Piece {
  id: 'cover' | 'logo' | 'station' | 'tagline' | 'address' | 'song' | 'progress' | 'next' | 'lyrics' | 'bars' | 'note'
  x: number
  y: number
  w: number
  h: number
  size?: number
  align?: string
  text?: string
}
export interface MusicSource {
  id: number
  kind: 'youtube' | 'jamendo' | 'subsonic' | 'helping'
  name: string
  address: string
  user: string
  /** Only the code for the computer that helps: the others never leave the server. */
  password: string
  is_enabled: boolean
  /** Another computer takes the songs. */
  away: boolean
  seen: string | null
}
export interface FoundSong {
  id: string
  title: string
  artists: string[] | null
  album: string
  seconds: number
  cover: string
  explicit: boolean
  kind?: string
  kbps?: number
  license?: string
  /** It is in the library already. */
  media_id?: number
}
export interface FoundList {
  kind: string
  name: string
  cover: string
  /** There are more, but the page does not show them. */
  cut: boolean
  songs: FoundSong[]
}
export interface SongMatch {
  found: FoundSong[]
  sure: boolean
  error?: string
}
export interface Fetch {
  id: number
  title: string
  artists: string[] | null
  status: 'waiting' | 'taking' | 'ready' | 'error'
  error: string
  media_id: number | null
}

/** A moment of the hour. With count 0 it goes on until the next one that does. */
export interface ClockSlot {
  at: number
  do: 'playlist' | 'announcement' | 'rotation'
  playlist_id: number
  announce_id: number
  count: number
  sharp: boolean
}
export interface RadioClock {
  id: number
  name: string
  color: string
  slots: ClockSlot[]
  /** Hours of the week: 0 is Monday at midnight. */
  hours: number[]
  is_enabled: boolean
}
/** Programming that begins on a date and goes away by itself. */
export interface Season {
  id: number
  name: string
  color: string
  start_date: string
  start_time: number
  end_date: string
  end_time: number
  is_enabled: boolean
  quiet: boolean
  theme: string
  playlists: { playlist_id: number; on: boolean; own: boolean; times: Slot[] }[]
  clocks: { clock_id: number; on: boolean }[]
  djs: { streamer_id: number; on: boolean; times: Slot[] }[]
  state: 'draft' | 'coming' | 'on' | 'over'
  from: string
  to: string
}
export interface Rehearsed {
  at: string
  seconds: number
  kind: 'track' | 'jingle' | 'announcement' | 'sponsor' | 'host' | 'relay' | 'live' | 'shared' | 'silence'
  title: string
  artist: string
  playlist: string
  media_id: number
  cut: boolean
  log: string[] | null
}
export interface Rehearsal {
  from: string
  to: string
  items: Rehearsed[]
  remarks: { at: string; kind: string; count: number; text: string }[]
}
export interface RundownItem {
  /** So that two people can change the same rundown. */
  id: string
  kind: 'talk' | 'track' | 'guest' | 'jingle' | 'break'
  title: string
  text: string
  seconds: number
  media_id: number
  took: number
}
export interface Rundown {
  id: number
  name: string
  show_id: number | null
  starts_at: string | null
  items: RundownItem[]
  key: string
  started_at: string | null
  since: string | null
  index: number
}

/** A computer that draws and encodes the live videos in place of the server. */
/** Who listens to a station from outside. Without an address it is a computer that listens to this one. */
export interface Eye {
  id: number
  name: string
  address: string
  minutes: number
  telegram: boolean
  emails: string[] | null
  is_enabled: boolean
  system: string
  seen_at: string | null
  until: string | null
  deaf: boolean
  error: string
  what: string
  since: string | null
  told: boolean
}
export interface Computer {
  id: number
  name: string
  upload: number
  is_enabled: boolean
  system: string
  card: string
  codec: string
  seen_at: string | null
  online: boolean
  works: number
  up: number
  down: number
  makes: string[]
  /** What it can make besides H.264. */
  newer: NewerCodec[] | null
}
/** How often the new music plays. What is past the last group is a classic. */
export interface RotationGroup {
  name: string
  weeks: number
  per_day: number
}
export interface Rotation {
  enabled: boolean
  style: string
  groups: RotationGroup[]
  from: string | null
}
export interface Measured {
  done: number
  total: number
  left: number
}
export interface RotationReport {
  groups: { tracks: number; played: number }[]
  classics: number
  total: number
  slower: number
  tracks: { media_id: number; title: string; artist: string; group: number; until: string; played: number; by_hand: boolean }[]
  measured: Measured
}
/** How calm or charged the music should be, hour by hour, from Monday. */
export interface EnergyState {
  enabled: boolean
  days: number[][]
  saved: boolean
  measured: Measured
  samples: { media_id: number; title: string; artist: string; energy: number }[][]
}
export interface PlayedEnergy {
  at: string
  seconds: number
  energy: number
  title: string
  artist: string
}
/** A track that goes into the next one. */
export interface JointSide {
  media_id: number
  title: string
  artist: string
  jingle: boolean
  length: number
  in: number
  out: number
}
export interface Joint {
  at: string
  from: JointSide
  to: JointSide
  long: number
  how: 'usual' | 'smart' | 'beat' | 'hand' | 'apart'
  fixed: boolean
  times: number
}
export interface FixedJoint {
  id: number
  from_id: number
  to_id: number
  out: number
  in: number
  long: number
  from_title: string
  from_artist: string
  to_title: string
  to_artist: string
}

// ---------------------------------------------------------------- posters

export type PosterShape = 'square' | 'portrait' | 'story' | 'screen' | 'wide'
export type PosterStyle = 'split' | 'full' | 'words'
export interface PosterSays {
  title: string
  line: string
  when: string
  style: PosterStyle
  logo: boolean
}
/** A poster draws itself: what it says and, in usual, what it would say without corrections. */
export interface Placard extends PosterSays {
  key: string
  kind: 'show' | 'episode' | 'event' | 'guest'
  usual: PosterSays
  own: { id: number; show_id: number | null; art_updated_at: number } | null
  starts: string | null
  url: string
  caption: string
  photo: boolean
  version: string
  canceled: boolean
}

// ---------------------------------------------------------------- posts

export type Platform = 'youtube' | 'telegram' | 'mastodon'
export type Visibility = '' | 'public' | 'unlisted' | 'private'
export interface SocialAccount {
  id: number
  kind: Platform
  name: string
  place: string
  link: string
  client_id: string
  visibility: Visibility
  error: string
}
export type PartState = '' | 'waiting' | 'making' | 'sending' | 'sent' | 'error' | 'unsure'
export interface PostPart {
  id: number
  account_id: number
  kind: Platform
  name: string
  on: boolean
  title: string
  text: string
  visibility: Visibility
  with: 'video' | 'sound' | 'picture'
  state: PartState
  progress: number
  error: string
  url: string
  next_at: string | null
  sent_at: string | null
}
export interface Post {
  id: number
  about: string
  title: string
  lang: string
  shape: PosterShape
  state: 'draft' | 'ready' | 'done'
  at: string | null
  by: string
  approved_by: string
  approved_at: string | null
  created_at: string
  parts: PostPart[]
}
export interface PostView extends Post {
  subject: { title: string; line: string; url: string; length: number; until: string | null; music: boolean; guests: string[] | null } | null
  doubts: ('music' | 'guests')[]
  ways: Record<number, PostPart['with'][]>
  limits: Record<number, { text: number; link: number; error: string }>
  gone: string
}
