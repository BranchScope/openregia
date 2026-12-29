import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, RefreshCw, Trash2, Upload } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { ReactNode } from 'react'
import { LANGUAGES, locale, rich, t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { useMe, useStation } from '@/lib/station'
import type { Broadcast, Branding, Station, StorageLocation } from '@/lib/types'
import { Art, Button, Checkbox, Choice, CopyText, Field, FilePick, Input, Loading, Notice, NumberInput, Page, Panel, Section, Segmented, Select, Switch, Textarea, btn, toast, useAction, useForm } from '@/ui'
import { slug } from './stations'

/** Bar that only appears when there are changes to save. */
export function SaveBar({ dirty, onSave, onReset, note }: { dirty: boolean; onSave: () => Promise<unknown>; onReset: () => void; note?: ReactNode }) {
  const { run, busy } = useAction()
  useEffect(() => {
    if (!dirty) return
    const f = (e: BeforeUnloadEvent) => e.preventDefault()
    addEventListener('beforeunload', f)
    return () => removeEventListener('beforeunload', f)
  }, [dirty])
  if (!dirty) return null
  return (
    <div className="sticky bottom-3 z-10 flex flex-wrap items-center gap-3 rounded-panel bg-rail px-5 py-3 text-rail-ink shadow-2xl">
      <span className="mr-auto text-sm font-semibold">{t('You have unsaved changes')}{note && <span className="font-normal text-rail-muted">. {note}</span>}</span>
      <button type="button" className="min-h-10 rounded-ctl px-4 text-sm font-semibold hover:bg-white/10" onClick={onReset}>
        {t('Cancel')}
      </button>
      <Button variant="primary" busy={!!busy} onClick={() => run('save', onSave)}>
        {t('Save')}
      </Button>
    </div>
  )
}

function useStationForm() {
  const s = useStation()
  const qc = useQueryClient()
  const q = useQuery({ queryKey: [s.id, 'station'], queryFn: () => api.get<Station>(s.base), staleTime: 0, refetchOnWindowFocus: false })
  const f = useForm<Station>({} as Station)
  const saved = useRef('')
  useEffect(() => {
    if (q.data) {
      f.setV(q.data)
      saved.current = JSON.stringify(q.data)
    }
  }, [q.data]) // eslint-disable-line
  const ready = !!f.v.id
  const save = async () => {
    const r = await api.put<Station>(s.base, f.v)
    qc.setQueryData([s.id, 'station'], r)
    toast(t('Settings saved'))
    for (const k of ['overview', 'health', 'mounts']) void qc.invalidateQueries({ queryKey: [s.id, k] })
    void qc.invalidateQueries({ queryKey: ['me'] })
  }
  const sub = <K extends 'broadcast' | 'branding' | 'access'>(k: K) => {
    const o = (f.v[k] ?? {}) as Station[K]
    const set = <F extends keyof Station[K]>(n: F, x: Station[K][F]) => f.set(k, { ...o, [n]: x })
    return {
      v: o,
      set,
      text: (n: keyof Station[K]) => ({ value: (o[n] as any) ?? '', onChange: (e: { target: { value: string } }) => set(n, e.target.value as any) }),
      num: (n: keyof Station[K]) => ({ value: o[n] as any, onValue: (x: number | null) => set(n, (x ?? 0) as any) }),
      flag: (n: keyof Station[K]) => ({ checked: !!o[n], onChange: (x: boolean) => set(n, x as any) }),
    }
  }
  return { ...f, ready, sub, refresh: q.refetch, bar: <SaveBar dirty={ready && JSON.stringify(f.v) !== saved.current} onSave={save} onReset={() => q.data && f.setV(q.data)} /> }
}

const zones: string[] = (() => {
  try {
    return (Intl as any).supportedValuesOf('timeZone')
  } catch {
    return ['Europe/Rome', 'UTC']
  }
})()
const lines = (l: string[] | null) => (l ?? []).join('\n')
const unlines = (s: string) => s.split(/[\n,]+/).map((x) => x.trim())

export function SettingsPage() {
  const f = useStationForm()
  const admin = useMe().data?.global.includes('stations')
  const a = f.sub('access')
  const store = useQuery({ queryKey: ['storage'], enabled: !!admin, queryFn: () => api.get<StorageLocation[]>('/storage').catch(() => [] as StorageLocation[]) })
  if (!f.ready) return <Loading rows={10} />
  const list = (k: 'banned_ips' | 'allowed_ips' | 'banned_countries' | 'banned_agents') => ({ value: lines(a.v[k]), onChange: (e: { target: { value: string } }) => a.set(k, unlines(e.target.value)) })
  return (
    <Page title={t('Settings')} intro={f.v.name}>
      <Section title={t('The station')} intro={t('The name and description appear on the public page, in apps and in link previews.')}>
        <Field label={t('Name')}>
          <Input required {...f.text('name')} />
        </Field>
        <Field label={t('Description')}>
          <Textarea {...f.text('description')} />
        </Field>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('Genre')}>
            <Input {...f.text('genre')} />
          </Field>
          <Field label={t('Website')}>
            <Input type="url" placeholder="https://" {...f.text('url')} />
          </Field>
          <Field label={t('Time zone')} help={t('Used for the schedule, reports and history.')}>
            <Select {...f.text('timezone')}>
              {[...new Set([f.v.timezone, ...zones])].map((z) => (
                <option key={z}>{z}</option>
              ))}
            </Select>
          </Field>
          <Field label={t('Recent tracks to show')} help={t('On the public page and in the API.')}>
            <NumberInput {...f.num('history_items')} />
          </Field>
        </div>
      </Section>
      <Section title={t('What listeners can do')}>
        <Switch {...f.flag('enable_public_page')} label={t('Public page')} help={t('The player, the schedule and everything else below.')} />
        <Switch {...f.flag('enable_requests')} label={t('Request a track')} />
        {f.v.enable_requests && (
          <div className="grid gap-4 border-l-2 border-line pl-5 sm:grid-cols-2">
            <Field label={t('Minimum wait')} help={t('Time between the request and the track going on air.')}>
              <NumberInput unit="min" {...f.num('request_delay')} />
            </Field>
            <Field label={t("Don't repeat within")} help={t('Rejects a track that played recently.')}>
              <NumberInput unit="min" {...f.num('request_threshold')} />
            </Field>
          </div>
        )}
        <Switch {...f.flag('enable_votes')} label={t('Vote for the track on air')} help={t('Like or dislike, once per track. The results are in the reports.')} />
        <Switch {...f.flag('enable_messages')} label={t('Write to the studio')} help={t('Messages appear in the studio and in Messages and requests.')} />
      </Section>
      <Section title={t('Listening again and downloads')} intro={t('Off to begin with: playing a chosen track, or downloading it, usually needs a different license from streaming the radio. Turn these on only if yours covers them.')}>
        <Switch {...f.flag('enable_on_demand')} label={t('Play button next to the tracks')} help={t("On the recent tracks and in a searchable list, for the playlists that allow it. When it's off the recent tracks are still listed, just without the button.")} />
        {f.v.enable_on_demand && (
          <div className="border-l-2 border-line pl-5">
            <Switch {...f.flag('enable_on_demand_download')} label={t('Download button too')} />
          </div>
        )}
      </Section>
      <Section title={t('Station features')}>
        <Switch {...f.flag('enable_streamers')} label={t('DJ live shows')} />
        <Switch {...f.flag('enable_hls')} label="HLS" help={t('Adaptive streaming, recommended for phones.')} />
        <Field label={t('After disconnecting a DJ, block them for')} className="max-w-64">
          <NumberInput unit="s" {...f.num('disconnect_ban')} />
        </Field>
      </Section>
      <Section title={t('Who can listen')} intro={t('Leave empty for no limits. One entry per line.')}>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('Blocked IP addresses')} help={t('Ranges work too: 203.0.113.0/24')}>
            <Textarea {...list('banned_ips')} />
          </Field>
          <Field label={t('Only these IP addresses')} help={t('If filled in, everyone else is kept out.')}>
            <Textarea {...list('allowed_ips')} />
          </Field>
          <Field label={t('Blocked countries')} help={t('Two-letter codes, for example US.')}>
            <Textarea {...list('banned_countries')} />
          </Field>
          <Field label={t('Blocked programs')} help={t('Part of the name (user agent).')}>
            <Textarea {...list('banned_agents')} />
          </Field>
        </div>
      </Section>
      {admin && (
        <Section title={t('Administration')} intro={t('Only visible to people who manage every station.')}>
          <Switch {...f.flag('is_enabled')} label={t('Station enabled')} help={t("When disabled it doesn't broadcast and doesn't turn itself back on.")} />
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('Short address')} help={t('If you change it, links already shared stop working.')}>
              <Input value={f.v.short_name} onChange={(e) => f.set('short_name', slug(e.target.value) + (e.target.value.endsWith('-') ? '-' : ''))} />
            </Field>
            <Field label={t('Maximum listeners')} help={t('0 = no limit.')}>
              <NumberInput {...f.num('max_listeners')} />
            </Field>
            {(['media', 'recordings', 'podcasts'] as const).map((kind) => (
              <Field key={kind} label={{ media: t('Music storage'), recordings: t('Recordings storage'), podcasts: t('Podcast storage') }[kind]}>
                <Select value={f.v[`${kind}_storage_id`]} onChange={(e) => f.set(`${kind}_storage_id`, Number(e.target.value))}>
                  {store.data
                    ?.filter((x) => x.type === kind)
                    .map((x) => (
                      <option key={x.id} value={x.id}>
                        {x.name}
                      </option>
                    ))}
                </Select>
              </Field>
            ))}
          </div>
        </Section>
      )}
      {f.bar}
    </Page>
  )
}

// ---------------------------------------------------------------- audio

export function AudioPage() {
  const s = useStation()
  const f = useStationForm()
  const { run, busy } = useAction()
  const admin = useMe().data?.global.includes('stations')
  const b = f.sub('broadcast')
  if (!f.ready) return <Loading rows={10} />
  const v = b.v as Broadcast
  return (
    <Page title={t('Audio')} intro={t('How transitions, volume and live shows sound. The initial values suit almost every station.')}>
      <Section title={t('Between tracks')}>
        <Choice
          value={v.crossfade_type}
          onChange={(x) => b.set('crossfade_type', x)}
          options={[
            { value: 'normal', label: t('Crossfade'), help: t('The end of a track overlaps the beginning of the next.') },
            { value: 'smart', label: t('Smart crossfade'), help: t('Looks at the volume of the two tracks and decides whether and how much to overlap them.') },
            { value: 'none', label: t('One after the other'), help: t('Good for classical music, opera and live albums.') },
          ]}
        />
        {v.crossfade_type !== 'none' && (
          <Field label={t('Length: {seconds} seconds', { seconds: v.crossfade_seconds.toLocaleString(locale) })}>
            <input type="range" min={0.5} max={12} step={0.5} value={v.crossfade_seconds} onChange={(e) => b.set('crossfade_seconds', Number(e.target.value))} className="w-full max-w-sm accent-(--c-brand)" />
          </Field>
        )}
        <Switch {...b.flag('auto_cue')} label={t('Trim silence at the beginning and end')} help={t('Tracks join at the right point even if the file has empty seconds.')} />
      </Section>
      <Section title={t('Volume')} intro={t('Tracks come from different sources: without correction some shout and others whisper.')}>
        <Switch {...b.flag('loudness_enabled')} label={t('Bring all tracks to the same volume')} help={t("Measures perceived loudness (EBU R128) and corrects it on air. Your files aren't touched.")} />
        {v.loudness_enabled && (
          <Field label={t('Target')} help={t('From -16 to -14 for streaming. A number closer to zero sounds louder but less dynamic.')} className="max-w-64">
            <NumberInput unit="LUFS" {...b.num('loudness_target')} />
          </Field>
        )}
        <Choice
          value={v.processing}
          onChange={(x) => b.set('processing', x)}
          options={[
            { value: 'none', label: t('No processing'), help: t('The sound stays as it is in the files.') },
            { value: 'soft', label: t('Light|sound processing'), help: t('A gentle compressor that lifts the quieter passages.') },
            { value: 'radio', label: t('FM radio'), help: t('A dense, upfront sound, like commercial stations.') },
            { value: 'voice', label: t('Speech'), help: t('Puts the voice in front: news, interviews, talk.') },
            { value: 'stereotool', label: 'Stereo Tool', help: t("Thimeo's professional processor: you need its library and a license."), disabled: !admin },
          ]}
        />
        {v.processing === 'stereotool' && admin && (
          <div className="grid gap-4 border-l-2 border-line pl-5">
            <Field label={t('Library path')} help={t('The Stereo Tool .so file inside the data volume.')}>
              <Input {...b.text('stereo_tool_library')} placeholder="/var/openregia/stereotool/libStereoTool.so" />
            </Field>
            <Field label={t('Preset path (.sts)')}>
              <Input {...b.text('stereo_tool_preset')} />
            </Field>
            <Field label={t('License key')}>
              <Input type="password" autoComplete="off" {...b.text('stereo_tool_key')} />
            </Field>
          </div>
        )}
      </Section>
      <Section title={t('Silence and emergencies')}>
        <Field label={t('Alert me after a silence of')} help={t('0 = never. The alert appears in the overview and in integrations.')} className="max-w-64">
          <NumberInput unit="s" {...b.num('silence_seconds')} />
        </Field>
        <Switch {...b.flag('silence_skip')} label={t('Also skip to the next track')} />
        <Fallback path={f.v.fallback_path} done={() => void f.refresh()} />
      </Section>
      <Section title={t('Programming')}>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('Tracks prepared in advance')} help={t('How many you see in the queue.')}>
            <NumberInput {...b.num('queue_length')} />
          </Field>
          <Field label={t('Avoid repeats within')} help={t('Same title or artist, when the playlist allows it.')}>
            <NumberInput unit="min" {...b.num('duplicate_window')} />
          </Field>
        </div>
        <Switch {...b.flag('write_tags')} label={t('Also write changes into the files')} help={t('Titles, artists and covers you fix here stay in the file.')} />
      </Section>
      <Section title={t('Live shows')}>
        <Switch {...b.flag('record_streams')} label={t('Record all live shows')} />
        {v.record_streams && (
          <Field label={t('Keep recordings for')} help={t('0 = forever.')} className="max-w-64">
            <NumberInput unit={t('days')} {...b.num('recordings_keep_days')} />
          </Field>
        )}
        <Field label={t('If the DJ disappears, wait')} help={t('Then the programming starts again.')} className="max-w-64">
          <NumberInput unit="s" {...b.num('dj_timeout')} />
        </Field>
        <Field label={t("Title when the DJ doesn't send one")}>
          <Input {...b.text('live_message')} />
        </Field>
      </Section>
      <Section title={t('Delay')} intro={t("A little audio in reserve covers network gaps, but it's also the time between what you do and what people hear. If the voice or the music breaks up, raise these values.")}>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label={t('Reserve for listeners')} help={t('Applies to anyone who connects from now on. Inside OpenRegia you always listen with the shortest delay.')}>
            <NumberInput unit="s" min={0.5} max={10} step={0.5} {...b.num('listen_buffer')} />
          </Field>
          <Field label={t('Reserve for DJs')} help={t('Only matters during live shows.')}>
            <NumberInput unit="s" min={0.5} max={30} step={0.5} {...b.num('dj_buffer')} />
          </Field>
        </div>
      </Section>
      {f.v.enable_hls && (
        <Section title="HLS" intro={t('Short segments reduce the delay, long ones cope better with slow networks.')}>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={t('Segment length')}>
              <NumberInput unit="s" {...b.num('hls_segment')} />
            </Field>
            <Field label={t('Segments in the list')}>
              <NumberInput {...b.num('hls_segments')} />
            </Field>
          </div>
        </Section>
      )}
      {admin && (
        <Section
          title={t('Liquidsoap code')}
          intro={
            <>
              {rich('For those who know <a>Liquidsoap</a>: blocks added to the generated configuration. If a block has an error, the station carries on with the previous version and tells you.', {
                a: (x) => (
                  <a className="underline" href="https://www.liquidsoap.info/doc-2.4.0/" target="_blank" rel="noreferrer">
                    {x}
                  </a>
                ),
              })}
            </>
          }
        >
          {(
            [
              ['custom_top', t('At the beginning')],
              ['custom_before_fade', t('Before the crossfades')],
              ['custom_before_live', t('Before live shows')],
              ['custom_before_output', t('Before the output')],
              ['custom_bottom', t('At the end|code position')],
            ] as const
          ).map(([k, l]) => (
            <Field key={k} label={l}>
              <Textarea rows={v[k] ? 5 : 2} spellCheck={false} className="font-[ui-monospace,Consolas,monospace] text-[13px]" {...b.text(k)} />
            </Field>
          ))}
          <Button className="justify-self-start" busy={busy === 'check'} onClick={() => run('check', () => api.post(s.base + '/check'), t('The saved configuration is valid'))}>
            {t('Check the saved configuration')}
          </Button>
        </Section>
      )}
      {f.bar}
    </Page>
  )
}

function Fallback({ path, done }: { path: string; done: () => void }) {
  const s = useStation()
  const { run, busy } = useAction()
  return (
    <div className="grid gap-2">
      <p className="text-sm font-semibold">{t('Emergency track')}</p>
      <p className="text-[13px] leading-snug text-muted">{t("It plays when there's nothing else to broadcast.")} {path ? t('You uploaded your own.') : t('A short signal generated by OpenRegia is used now.')}</p>
      <div className="flex flex-wrap gap-2">
        <FilePick accept="audio/*" onFiles={(x) => void run('up', () => api.upload(s.base + '/fallback', x[0]).then(done), t('Emergency track uploaded'))}>
          <Upload className="size-4" />
          {busy === 'up' ? t('Uploading…') : path ? t('Replace') : t('Upload a file')}
        </FilePick>
        {path && (
          <Button variant="danger" icon={<Trash2 className="size-4" />} onClick={() => void run('delete', () => api.del(s.base + '/fallback').then(done))}>
            {t('Remove')}
          </Button>
        )}
      </div>
    </div>
  )
}

// ---------------------------------------------------------------- branding

export function BrandingPage() {
  const f = useStationForm()
  const b = f.sub('branding')
  const admin = useMe().data?.global.includes('stations')
  if (!f.ready) return <Loading rows={10} />
  const v = b.v as Branding
  const short = f.v.short_name
  return (
    <Page
      title={t('Public page')}
      intro={t('The look of what listeners see, and the code to put the station on your own site.')}
      actions={
        f.v.enable_public_page && (
          <a className={btn('soft')} href={`/${short}`} target="_blank" rel="noreferrer">
            <ExternalLink className="size-4" />
          {t('Open the page')}
        </a>
        )
      }
    >
      {!f.v.enable_public_page && <Notice tone="amber">{t('The public page is off: turn it on in the station settings.')}</Notice>}
      <Section title={t('Images')} intro={t('They are applied as soon as you upload them.')}>
        <BrandImage kind="logo" title={t('Logo')} help={t('Square, ideally with a transparent background.')} short={short} v={v} done={() => void f.refresh()} />
        <BrandImage kind="default_art" title={t('Default cover')} help={t("For tracks without a cover. If missing, one is drawn with the station's initials and color.")} short={short} v={v} done={() => void f.refresh()} />
        <BrandImage kind="background" title={t('Background')} help={t('A landscape photo, of the studio or of your world.')} short={short} v={v} done={() => void f.refresh()} />
      </Section>
      <Section title={t('Color and text')}>
        <Field label={t('Main color')}>
          <input type="color" className="h-11 w-28 rounded-ctl border border-line bg-surface p-1" value={v.accent || '#e4572e'} onChange={(e) => b.set('accent', e.target.value)} />
        </Field>
        <Field label={t('Tagline')}>
          <Input {...b.text('tagline')} />
        </Field>
        <Field label={t('Message when the station is off')}>
          <Input placeholder={t('Back on air at 8')} {...b.text('offline_message')} />
        </Field>
        <Field label={t('Contacts')} help={t('Email, phone, address: shown at the bottom of the page.')}>
          <Textarea {...b.text('contacts')} />
        </Field>
        <Field label={t('Privacy notice')} help={t('Some text, or an https:// address')}>
          <Textarea {...b.text('privacy')} />
        </Field>
      </Section>
      <Section title={t('Social media')}>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Instagram">
            <Input type="url" placeholder="https://instagram.com/…" {...b.text('instagram')} />
          </Field>
          <Field label="Facebook">
            <Input type="url" placeholder="https://facebook.com/…" {...b.text('facebook')} />
          </Field>
          <Field label="WhatsApp" help={t('The number with its country code, for example +39 333 1234567.')}>
            <Input {...b.text('whatsapp')} />
          </Field>
        </div>
      </Section>
      <Embed short={short} />
      <Section title={t('Advanced customization')}>
        <Field label={t('Extra CSS')}>
          <Textarea rows={5} spellCheck={false} className="font-[ui-monospace,Consolas,monospace] text-[13px]" {...b.text('public_css')} />
        </Field>
        {admin && (
          <Field label={t('Extra JavaScript')} help={t("It runs in every listener's browser: only paste code you trust.")}>
            <Textarea rows={4} spellCheck={false} className="font-[ui-monospace,Consolas,monospace] text-[13px]" {...b.text('public_js')} />
          </Field>
        )}
      </Section>
      {f.bar}
    </Page>
  )
}

function BrandImage({ kind, title, help, short, v, done }: { kind: 'logo' | 'default_art' | 'background'; title: string; help: string; short: string; v: Branding; done: () => void }) {
  const s = useStation()
  const { run, busy } = useAction()
  const has = v[kind]
  const src = kind === 'default_art' ? `/api/public/${short}/art/default?v=${has || v.accent}` : has ? `/api/public/${short}/branding/${kind}?v=${has}` : undefined
  return (
    <div className="flex flex-wrap items-center gap-5">
      <Art src={src} className={kind === 'background' ? 'h-20 w-36 rounded-ctl' : 'size-20 rounded-ctl'} />
      <div className="grid flex-1 basis-56 gap-1.5">
        <p className="text-sm font-semibold">{title}</p>
        <p className="text-[13px] leading-snug text-muted">{help}</p>
        <div className="flex flex-wrap gap-2">
          <FilePick className={btn('soft', true)} accept="image/*" onFiles={(x) => void run('up', () => api.upload(`${s.base}/branding/${kind}`, x[0]).then(done), t('Image updated'))}>
            <Upload className="size-4" />
            {busy === 'up' ? t('Uploading…') : has ? t('Change|replace the image') : t('Upload')}
          </FilePick>
          {has && (
            <Button small variant="danger" onClick={() => void run('delete', () => api.del(`${s.base}/branding/${kind}`).then(done))}>
              {t('Remove')}
            </Button>
          )}
        </div>
      </div>
    </div>
  )
}

function Embed({ short }: { short: string }) {
  const [kind, setKind] = useState<'player' | 'bar' | 'requests' | 'schedule' | 'history'>('player')
  const [theme, setTheme] = useState('')
  const [auto, setAuto] = useState(false)
  const [lang, setLang] = useState('')
  const h = { player: 170, bar: 84, requests: 560, schedule: 560, history: 420 }[kind]
  const url = `${location.origin}/${short}/embed?type=${kind}${theme ? `&theme=${theme}` : ''}${lang ? `&lang=${lang}` : ''}${auto ? '&autoplay=1' : ''}`
  const code = `<iframe src="${url}" title="Radio" width="100%" height="${h}" style="border:0" allow="autoplay"></iframe>`
  return (
    <Section title={t('On your site')} intro={t('Copy the code into the page where you want the player.')}>
      <Segmented
        label={t('What to embed')}
        value={kind}
        onChange={setKind}
        options={[
          { value: 'player', label: t('Player') },
          { value: 'bar', label: t('Bar') },
          { value: 'requests', label: t('Requests') },
          { value: 'schedule', label: t('Schedule') },
          { value: 'history', label: t('Latest tracks') },
        ]}
      />
      <div className="flex flex-wrap items-center gap-5">
        <Select aria-label={t('Theme')} className="w-auto!" value={theme} onChange={(e) => setTheme(e.target.value)}>
          <option value="">{t('Automatic theme')}</option>
          <option value="light">{t('Light|theme')}</option>
          <option value="dark">{t('Dark')}</option>
        </Select>
        <Select aria-label={t('Language')} className="w-auto!" value={lang} onChange={(e) => setLang(e.target.value)}>
          <option value="">{t("Listener's language")}</option>
          {LANGUAGES.map((l) => (
            <option key={l.code} value={l.code}>
              {l.name}
            </option>
          ))}
        </Select>
        {(kind === 'player' || kind === 'bar') && <Checkbox checked={auto} onChange={setAuto} label={t('Try to start automatically (many browsers prevent it)')} />}
      </div>
      <CopyText text={code} label={t('Copy the code')} />
      <iframe key={url} src={url} title={t('Preview')} className="w-full rounded-ctl border border-line" style={{ height: h }} />
    </Section>
  )
}

// ---------------------------------------------------------------- log

export function LogPage() {
  const s = useStation()
  const admin = useMe().data?.global.includes('stations')
  const [tab, setTab] = useState<'log' | 'config'>('log')
  const q = useQuery({ queryKey: [s.id, 'log', tab], queryFn: () => api.get<{ text: string }>(`${s.base}/${tab === 'log' ? 'logs' : 'config'}`), refetchInterval: tab === 'log' ? 10_000 : false })
  return (
    <Page
      wide
      title={t('Log')}
      intro={t('What the audio engine has done. Useful when something is wrong and to ask for help: passwords are already hidden.')}
      actions={
        <Button icon={<RefreshCw className="size-4" />} onClick={() => q.refetch()}>
          {t('Refresh')}
        </Button>
      }
    >
      {admin && (
        <Segmented
          label={t('What to show')}
          value={tab}
          onChange={setTab}
          options={[
            { value: 'log', label: t('Log') },
            { value: 'config', label: t('Generated configuration') },
          ]}
        />
      )}
      <Panel flush>{q.data ? <LogText text={q.data.text} follow={tab === 'log'} /> : <Loading />}</Panel>
    </Page>
  )
}
export function LogText({ text, follow }: { text: string; follow?: boolean }) {
  const ref = useRef<HTMLPreElement>(null)
  useEffect(() => {
    const e = ref.current
    if (follow && e && e.scrollHeight - e.scrollTop - e.clientHeight < 400) e.scrollTop = e.scrollHeight
  }, [text, follow])
  useEffect(() => {
    if (follow && ref.current) ref.current.scrollTop = ref.current.scrollHeight
  }, [follow])
  return (
    <pre ref={ref} className="max-h-[70dvh] overflow-auto px-5 py-4 font-[ui-monospace,Consolas,monospace] text-[12.5px] leading-relaxed whitespace-pre-wrap">
      {text || t('Nothing yet.')}
    </pre>
  )
}
