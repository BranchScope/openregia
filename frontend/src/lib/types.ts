export interface User {
  id: number
  email: string
  name: string
  locale: string
  theme: 'system' | 'light' | 'dark'
  two_factor: boolean
  is_admin: boolean
  created_at: string
  roles: Role[] | null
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
  stations: { id: number; uuid: string; name: string; short_name: string; is_enabled: boolean; accent: string; permissions: string[] }[]
}
export interface Status {
  setup_done: boolean
  setup_code: boolean // the first account can only be created with the code printed by the installer
  name: string
  version: string
  public_home: boolean
  standby: boolean // this is a server that waits for the main one to stop
  main_station: number // 0 = none
  home_station: string // short address of the main station, if it is the home page
  mail: boolean
  custom_css: string
  needs_2fa: boolean
}

export interface Broadcast {
  crossfade_type: 'none' | 'normal' | 'smart'
  crossfade_seconds: number
  queue_length: number
  duplicate_window: number
  dj_buffer: number
  listen_buffer: number
  dj_timeout: number
  record_streams: boolean
  live_message: string
  processing: 'none' | 'soft' | 'radio' | 'voice' | 'stereotool'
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
  custom_top: string
  custom_before_fade: string
  custom_before_live: string
  custom_before_output: string
  custom_bottom: string
  recordings_keep_days: number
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
export type BlockKind = 'schedule' | 'about' | 'history' | 'requests' | 'messages' | 'podcasts' | 'ondemand' | 'others' | 'text' | 'picture' | 'link'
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
  enable_hls: boolean
  enable_votes: boolean
  enable_messages: boolean
  history_items: number
  max_listeners: number
  broadcast: Broadcast
  branding: Branding
  recommend: Recommend
  access: { banned_ips: string[] | null; allowed_ips: string[] | null; banned_countries: string[] | null; banned_agents: string[] | null }
  media_storage_id: number
  recordings_storage_id: number
  podcasts_storage_id: number
  fallback_path: string
  needs_restart: boolean
  is_running: boolean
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
  media_id?: number
  votes: number
  play?: string // past tracks only: the id to play it again, if the station allows it
}
export interface NowPlaying {
  station: { id: number; name: string; short_name: string; description: string; genre: string; url: string; timezone: string }
  online: boolean
  listen_url: string
  hls_url: string
  video_url?: string
  public_url: string
  mounts: { id: number; name: string; url: string; format: string; bitrate: number; is_default: boolean; listeners: number; kind: string }[]
  listeners: { total: number; unique: number }
  live: { active: boolean; streamer: string; since: string | null; art: string }
  now: Song | null
  next: Song | null
  history: Song[]
  time: string
}
export interface LiveVideo {
  id: number
  name: string
  platform: string
  address: string
  key: string
  shape: 'horizontal' | 'vertical'
  quality: string
  is_enabled: boolean
  status: 'off' | 'connecting' | 'on_air' | 'error'
  error: string
  since: string | null
}
export interface BotAccount {
  id: number
  kind: 'telegram' | 'discord'
  token: string
  api_id: number
  api_hash: string
  is_enabled: boolean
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
  volume: number
  is_enabled: boolean
  status: 'off' | 'connecting' | 'on_air' | 'error'
  error: string
  since: string | null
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
  /** The best quality it takes, 1080 when missing. */
  top?: string
  /** The most it takes, in kbit/s: the picture (no limit when missing) and the sound (160 when missing). */
  max?: number
  sound?: number
  /** It cuts the video in seconds, so it gets the light version. */
  seconds?: boolean
}
/** kbit/s. light is for Telegram, the public page and the calls: 0 when it is not there. */
export interface VideoQuality {
  id: string
  video: number
  light: number
  audio: number
}
export interface VideoInfo {
  settings: { still: boolean; no_clips: boolean; hide_next: boolean; page: boolean; page_quality: string; lyrics: boolean; lyrics_online: boolean }
  platforms: VideoPlatform[]
  qualities: VideoQuality[]
  late: number
}
export interface OnAir {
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
export interface LiveView {
  streamer_id: number
  name: string
  client: string
  title: string
  started_at: string
  bytes: number
  kbps: number
  recording: boolean
}
export interface Overview {
  station: Station
  status: { running: boolean; wanted: boolean; started_at: string | null; restarts: number; last_error: string }
  nowplaying: NowPlaying
  on_air: OnAir | null
  live: LiveView | null
  listeners: number
  unique: number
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
  artist: string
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
  loudness: number | null
  true_peak: number | null
  auto_cue_in: number | null
  auto_cue_out: number | null
  analyzed: boolean
  custom_fields: Record<string, string> | null
  playlists: PlaylistRef[]
  plays?: number
  last_played?: string | null
  loudness_target?: number
  loudness_enabled?: boolean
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
}
export interface CalItem {
  kind: 'playlist' | 'streamer'
  id: number
  item_id: number
  title: string
  color: string
  start: string
  end: string
  point: boolean
  enabled: boolean
  loop_once: boolean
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
  password?: string
}
export interface LiveSession {
  id: number
  streamer_id: number
  started_at: string
  ended_at: string | null
  recording_path: string
  recording_size: number
  client: string
  streamer?: Streamer
}
export interface Mount {
  id: number
  name: string
  display_name: string
  is_default: boolean
  is_visible: boolean
  format: string
  bitrate: number
  relay_url: string
  custom_url: string
  intro_path: string
  max_listener_hours: number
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
  created_at: string
  played_at: string | null
  media: Media | null
}
export interface StudioMessage {
  id: number
  name: string
  text: string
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
