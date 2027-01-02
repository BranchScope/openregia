import { textId } from './text-id'

/**
 * Which piece of the guides speaks of each page: the file in docs/ and the English title of the section. The build stops if one of
 * them is not there any more (../../guide.ts). A page that is not here opens the list of the guides.
 */
export const GUIDE: Record<string, string> = {
  '~': 'control-panel#The first page',
  '~/my-panel': 'control-panel#Your control panel',
  '~/board': "studio#The team's board",
  '~/music': 'control-panel#Music',
  '~/music/find': 'find-music#Looking for a song',
  '~/music/care': 'control-panel#Tidy up the library',
  '~/music/doubles': 'playlists#The same recording twice',
  '~/music/xray': 'playlists#Files with something wrong',
  '~/music/missing': 'playlists#Details that are missing',
  '~/music/singing': 'studio#Talk up to the vocals',
  '~/playlists': 'playlists',
  '~/playlists/from': 'playlists#Bringing them from another program',
  '~/playlists/:id': 'playlists',
  '~/schedule': 'clock',
  '~/schedule/clock': 'clock#The clock',
  '~/schedule/rehearsal': 'clock#The dress rehearsal',
  '~/schedule/test': 'clock#The test channel',
  '~/schedule/rotation': 'clock#The rotation of a big station',
  '~/schedule/energy': 'clock#The energy of the day',
  '~/schedule/transitions': 'clock#The transitions, heard in advance',
  '~/queue': 'control-panel#The queue',
  '~/announcements': 'between-the-songs#Announcements',
  '~/jingles': 'between-the-songs#Jingle factory',
  '~/chart': 'listeners#Weekly chart',
  '~/auditions': 'listeners#Listening test',
  '~/sponsors': 'between-the-songs#Sponsors',
  '~/ad-sales': 'sponsors#Ad breaks to sell',
  '~/numbers': 'sponsors#The page for new sponsors',
  '~/studio': 'studio',
  '~/practice': 'studio#The practice studio',
  '~/practice/:id': 'studio#The practice studio',
  '~/prepared': 'going-live#A show recorded in pieces',
  '~/prepared/:id': 'going-live#A show recorded in pieces',
  '~/rundowns': 'going-live#The rundown and the prompter',
  '~/rundowns/:id': 'going-live#The rundown and the prompter',
  '~/djs': 'control-panel#DJs',
  '~/inbox': 'listeners#Song requests',
  '~/room': "listeners#The listeners' room",
  '~/quizzes': 'listeners#Quizzes and prizes',
  '~/matches': 'live-sports',
  '~/goals': 'goals',
  '~/supporters': 'goals#Gifts that arrive by themselves',
  '~/languages': 'languages',
  '~/listeners': 'statistics#How it works',
  '~/stats': 'statistics',
  '~/stats/hearts': 'statistics#Hearts',
  '~/stats/month': 'statistics#The month on one page',
  '~/stats/podcasts': 'statistics#Podcasts, counted properly',
  '~/stats/forecast': 'statistics#How many on Saturday night?',
  '~/stats/moments': 'statistics#The curve of a show and of an episode',
  '~/stats/experiments': 'statistics#Does it keep more people?',
  '~/history': 'reports#What counts as played',
  '~/royalties': 'reports',
  '~/on-air': 'reports#A recording of everything that goes on air',
  '~/shows': 'shows#Shows',
  '~/events': 'shows#Events',
  '~/podcasts': 'control-panel#Podcasts',
  '~/podcasts/:id': 'control-panel#Podcasts',
  '~/found': 'listeners#Get found',
  '~/status-page': 'upkeep#A page that says how the station is doing',
  '~/places': 'speakers#A shop, a bar, a waiting room',
  '~/letter': 'shows#The weekly letter',
  '~/consent': 'shows#Guests of a live show',
  '~/privacy': 'privacy',
  '~/privacy/people': 'privacy#Somebody asks for their data',
  '~/audio': 'sound',
  '~/audio/ear': 'sound#The sound of the station, set by ear',
  '~/audio/live': 'sound#Live shows',
  '~/integrations': 'notifications',
  '~/integrations/live': 'live-video',
  '~/integrations/calls': 'calls',
  '~/integrations/alexa': 'speakers#Alexa',
  '~/integrations/automations': 'automations',
  '~/public-page': 'themes',
  '~/settings': 'control-panel#Settings of the station',
  '~/settings/file': 'backups#The settings in a file',
  '~/logs': 'control-panel#The log of the audio',
  '~/checkup': 'upkeep#Check-up',
  '/stations': 'control-panel',
  '/stations/azuracast': 'azuracast#Moving your stations here',
  '/system': 'control-panel#The server',
  '/system/users': 'control-panel#Users and roles',
  '/system/storage': 'storage',
  '/system/sources': 'find-music#The sources',
  '/system/backups': 'backups',
  '/system/standby': 'standby-server',
  '/system/fields': 'control-panel#The server',
  '/system/status': 'upkeep#What the server is doing',
  '/system/updates': 'upkeep#Updates',
  '/system/activity': 'undo#Later',
  '/account': 'control-panel#Your account',
  '/account/security': 'control-panel#Your account',
  '/account/keys': 'control-panel#Your account',
  '/account/api': 'control-panel#Your account',
}
/** The order in which they are listed: from the first things one does to those of the server. */
export const SHELVES: [title: 'guide_begin' | 'programming' | 'live_shows' | 'audience' | 'guide_sound_and_places' | 'system', files: string[]][] = [
  [textId('guide_begin'), ['control-panel', 'undo', 'azuracast']],
  [textId('programming'), ['playlists', 'find-music', 'clock', 'between-the-songs', 'sponsors']],
  [textId('live_shows'), ['going-live', 'studio', 'cameras', 'live-video', 'live-sports', 'calls', 'languages', 'goals']],
  [textId('audience'), ['listeners', 'shows', 'statistics', 'reports', 'notifications', 'privacy', 'themes']],
  [textId('guide_sound_and_places'), ['sound', 'speakers', 'two-networks', 'automations', 'remote-control']],
  [textId('system'), ['upkeep', 'backups', 'storage', 'encryption', 'standby-server']],
]

/** A guide, as it is made while building. */
export interface Part {
  /** The English title, as it is in an address. Empty for the beginning. */
  id: string
  level: number
  title: string
  html: string
}
export interface Book {
  id: string
  parts: Part[]
}
