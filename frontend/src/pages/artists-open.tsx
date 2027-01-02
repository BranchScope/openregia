import { useQuery, useQueryClient } from '@tanstack/react-query'
import { FileMusic, Send, Upload } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import type { DragEvent } from 'react'
import { Link, useParams } from 'react-router'
import { api } from '@/lib/api'
import type { ArtistsPublic, Sent } from '@/lib/artists'
import { ago, clock } from '@/lib/format'
import { t } from '@/lib/i18n'
import { remember } from '@/lib/radio'
import { uploadFile } from '@/lib/upload'
import { readable } from '@/public/color'
import { Button, Checkbox, CopyText, Empty, ErrorBox, Field, FilePick, Fold, Input, Loading, Meter, Overlays, Panel, Tag, Textarea, confirm, toast, useAction, useForm, useTitle } from '@/ui'
import { Preferences } from '@/ui/preferences'

const STATE = { checking: t('not_sent_yet'), bad: t('not_sent_yet'), draft: t('not_sent_yet'), waiting: t('the_station_has_not_answered_yet'), yes: t('the_station_said_yes'), no: t('the_station_said_no') }
const EMPTY = { title: '', artist: '', owner: '', email: '', isrc: '', link: '', note: '', agree: false }

const slot = (short: string) => `openregia-artist-${short}`
const codesOf = (short: string) => remember.read(slot(short), '').split(',').filter(Boolean)
const keep = (short: string, codes: string[]) => remember.write(slot(short), [...new Set(codes)].slice(-30).join(','))

const wait = (ms: number) => new Promise((r) => setTimeout(r, ms))

/** The page where who makes music sends a track to the station. What they sent is kept by this browser, or by a link of theirs. */
export function ArtistsOpenPage() {
  const { station: short = '' } = useParams()
  const base = `/public/${short}/artists`
  const qc = useQueryClient()
  const q = useQuery({ queryKey: ['artists', short], retry: false, queryFn: () => api.get<ArtistsPublic>(base) })
  const [codes, setCodes] = useState(() => {
    const given = location.hash.slice(1)
    if (!/^[\w-]{10,64}$/.test(given)) return codesOf(short)
    keep(short, [...codesOf(short), given])
    history.replaceState(history.state, '', location.pathname) // it is not left in the address
    return codesOf(short)
  })
  const sent = useQuery({ queryKey: ['artists', short, 'mine', codes.join()], enabled: !!codes.length, refetchInterval: 60_000, queryFn: () => api.post<Sent[]>(base + '/mine', { codes }) })
  const save = (l: string[]) => (keep(short, l), setCodes(codesOf(short)))
  const d = q.data
  useTitle(d ? t('send_your_music_to_station', { station: d.station }) : '')
  if (q.error && !d) return <main className="mx-auto max-w-xl p-5">{(q.error as { status?: number }).status === 404 ? <Empty title={t('the_station_takes_no_tracks_now')} /> : <ErrorBox error={q.error} retry={q.refetch} />}</main>
  if (!d) return <Loading rows={12} />
  return (
    <main className="mx-auto grid max-w-2xl content-start gap-5 px-4 py-6 sm:px-6 sm:py-8">
      <style>{`:root{--c-brand:${readable(d.branding.accent, '#000000', '#ffffff')}}.dark{--c-brand:${readable(d.branding.accent, '#ffffff', '#15262a')}}`}</style>
      <header className="flex items-center gap-4">
        {d.branding.logo && <img src={d.branding.logo} alt="" className="size-14 rounded-ctl object-contain" />}
        <div className="min-w-0">
          <h1 className="wide text-[1.625rem] leading-tight font-extrabold wrap-anywhere">{t('send_your_music_to_station', { station: d.station })}</h1>
          <Link to={`/${short}`} className="text-muted underline underline-offset-4">
            {t('back_to_the_station')}
          </Link>
        </div>
      </header>
      {d.on ? (
        <>
          {d.words && <p className="max-w-[70ch] leading-relaxed whitespace-pre-line wrap-anywhere">{d.words}</p>}
          <SendForm
            d={d}
            base={base}
            onSent={(code) => save([...codes, code])}
            onRefused={() => void qc.invalidateQueries({ queryKey: ['artists', short] })}
          />
        </>
      ) : (
        <Empty title={t('the_station_takes_no_tracks_now')}>{t('come_back_another_day')}</Empty>
      )}
      {!!codes.length && <Mine short={short} base={base} d={d} rows={sent.data ?? []} error={sent.error} onGone={(code) => save(codes.filter((x) => x !== code))} />}
      <Preferences className="border-t border-line pt-3 text-muted" />
      <Overlays />
    </main>
  )
}

function SendForm({ d, base, onSent, onRefused }: { d: ArtistsPublic; base: string; onSent: (code: string) => void; onRefused: () => void }) {
  const f = useForm(EMPTY)
  const { busy, run } = useAction()
  const [file, setFile] = useState<{ name: string; part: number; state: 'sending' | 'checking' | 'ready'; length: number } | null>(null)
  const [problem, setProblem] = useState('')
  const [done, setDone] = useState('')
  const [over, setOver] = useState(false)
  const ready = useRef<Promise<string> | null>(null)
  const thanks = useRef<HTMLHeadingElement>(null)
  const mb = Math.round(d.most_bytes! / 1048576)
  useEffect(() => void (done && thanks.current?.focus()), [done])

  const arrive = async (x: File) => {
    const r = await uploadFile(x, base + '/file', {}, (part) => setFile((o) => o && { ...o, part }))
    if (!r?.code) throw new Error(t('upload_failed')) // an empty file
    setFile((o) => o && { ...o, state: 'checking' })
    f.setV((o) => ({ ...o, title: o.title || r.title }))
    for (;;) {
      const [now] = await api.post<Sent[]>(base + '/mine', { codes: [r.code] })
      if (!now || now.state === 'bad') throw new Error(now?.problem || t('send_the_track_again'))
      if (now.state !== 'checking') {
        setFile((o) => o && { ...o, state: 'ready', length: now.length })
        return r.code as string
      }
      await wait(1500)
    }
  }
  const pick = ([x]: File[]) => {
    if (!x || (file && file.state !== 'ready')) return
    setProblem('')
    if (x.size > d.most_bytes!) return setProblem(t('the_file_is_larger_than_n_mb', { n: mb }))
    setFile({ name: x.name, part: 0, state: 'sending', length: 0 })
    ready.current = arrive(x)
    ready.current.catch((e: Error) => {
      ready.current = null
      setFile(null)
      setProblem(e.message)
    })
  }
  const drop = { onDragOver: (e: DragEvent) => (e.preventDefault(), setOver(true)), onDragLeave: () => setOver(false), onDrop: (e: DragEvent) => (e.preventDefault(), setOver(false), pick([...e.dataTransfer.files])) }

  if (done)
    return (
      <Panel>
        <div className="grid gap-4">
          <h2 ref={thanks} tabIndex={-1} className="text-xl leading-tight font-bold outline-none">
            {t('the_station_has_your_track')}
          </h2>
          <p className="max-w-[65ch] leading-relaxed">{d.by_mail ? t('the_answer_arrives_by_email_and_here') : t('the_answer_arrives_here')}</p>
          <CopyText label={t('copy_your_link')} text={`${location.origin}${location.pathname}#${done}`} />
          <p className="text-note text-muted">{t('your_link_opens_what_you_sent')}</p>
          <div>
            <Button onClick={() => (setDone(''), setFile(null), f.setV((o) => ({ ...o, title: '', isrc: '', link: '', note: '', agree: false })))}>{t('send_another_track')}</Button>
          </div>
        </div>
      </Panel>
    )
  return (
    <form
      className="grid gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        if (!ready.current) return setProblem(t('first_choose_the_file'))
        void run('send', async () => {
          const code = await ready.current!.catch(() => '')
          if (!code) return // what went wrong is written next to the file
          await api.post(base + '/send', { ...f.v, code, read: d.terms!.read }).catch((x) => {
            onRefused() // the words may have changed
            throw x
          })
          onSent(code)
          setDone(code)
        })
      }}
    >
      <Panel title={t('your_track')}>
        <div {...drop} className={`grid justify-items-start gap-3 rounded-ctl border-2 border-dashed p-4 ${over ? 'border-brand bg-brand-soft' : 'border-line'}`}>
          {file && (
            <p className="flex max-w-full items-center gap-2 text-sm">
              <FileMusic className="size-4 shrink-0" />
              <span className="min-w-0 font-semibold wrap-anywhere">{file.name}</span>
              {!!file.length && <span className="num text-muted">{clock(file.length)}</span>}
            </p>
          )}
          {(!file || file.state === 'ready') && (
            <FilePick accept=".wav,.flac,.mp3,audio/wav,audio/flac,audio/mpeg" onFiles={pick}>
              <Upload className="size-4" />
              {file ? t('choose_another_file') : t('choose_the_file')}
            </FilePick>
          )}
          {file?.state === 'sending' && (
            <div className="w-full">
              <Meter progress value={file.part} max={1} label={t('uploading')} />
            </div>
          )}
          <p role="status" className="text-sm text-muted">
            {!file ? t('wav_flac_or_mp3_up_to', { mb, minutes: d.most_minutes! }) : { sending: t('uploading'), checking: t('the_file_is_being_checked'), ready: t('the_file_is_fine') }[file.state]}
          </p>
        </div>
        {problem && (
          <p role="alert" className="mt-3 text-sm font-semibold text-lamp">
            {problem}
          </p>
        )}
        <div className="mt-5 grid gap-4 sm:grid-cols-2">
          <Field label={t('title')}>
            <Input required maxLength={150} {...f.text('title')} />
          </Field>
          <Field label={t('artist')}>
            <Input required maxLength={150} autoComplete="nickname" {...f.text('artist')} />
          </Field>
          <Field label={t('who_owns_the_rights')} help={t('who_owns_the_rights_help')}>
            <Input required maxLength={200} {...f.text('owner')} />
          </Field>
          <Field label={t('your_email')} help={t('your_email_only_for_the_answer')}>
            <Input required type="email" maxLength={200} autoComplete="email" {...f.text('email')} />
          </Field>
        </div>
        <div className="mt-4">
          <Fold title={t('more_if_you_want')}>
            <div className="grid gap-4">
              <Field label={t('a_few_words_about_the_track')}>
                <Textarea rows={3} maxLength={2000} {...f.text('note')} />
              </Field>
              <Field label={t('a_link_to_know_you')} help={t('a_link_to_know_you_help')}>
                <Input type="url" maxLength={300} placeholder="https://" {...f.text('link')} />
              </Field>
              <Field label="ISRC" help={t('isrc_help')}>
                <Input maxLength={20} placeholder="AA-BBB-26-00001" {...f.text('isrc')} />
              </Field>
            </div>
          </Fold>
        </div>
      </Panel>
      <Panel title={t('what_you_state')}>
        <div className="grid gap-4">
          <p className="max-w-[70ch] leading-relaxed whitespace-pre-line wrap-anywhere">{d.terms!.text}</p>
          <Checkbox checked={f.v.agree} onChange={(v) => f.set('agree', v)} label={t('i_state_it')} />
          <p className="text-note leading-relaxed text-muted">
            {t('what_is_kept_of_an_artist', { days: d.kept_days!, heard: d.heard_days! })}{' '}
            {d.branding.notice && (
              <Link className="underline underline-offset-4" to={location.pathname.replace(/\/[^/]*$/, '/privacy')}>
                Privacy
              </Link>
            )}
          </p>
          <div>
            <Button type="submit" variant="primary" busy={busy === 'send'} icon={<Send className="size-4" />}>
              {t('send_it_to_the_station')}
            </Button>
          </div>
        </div>
      </Panel>
    </form>
  )
}

function Mine({ short, base, d, rows, error, onGone }: { short: string; base: string; d: ArtistsPublic; rows: Sent[]; error: unknown; onGone: (code: string) => void }) {
  const { busy, run } = useAction()
  const l = rows.filter((x) => x.sent_at)
  if (error) return <ErrorBox error={error} />
  if (!l.length) return null
  return (
    <Panel title={t('what_you_sent')} flush>
      <ul>
        {l.map((x) => (
          <li key={x.code} className="grid gap-2 border-b border-line/60 px-5 py-4 last:border-0">
            <p className="flex flex-wrap items-center gap-2 text-note text-muted">
              <Tag tone={x.state === 'yes' ? 'ok' : x.state === 'waiting' ? 'amber' : 'neutral'}>{STATE[x.state]}</Tag>
              {ago(x.answered_at ?? x.sent_at!)}
            </p>
            <p className="wrap-anywhere">
              <strong>{x.title}</strong>, {x.artist} <span className="num text-muted">{clock(x.length)}</span>
            </p>
            {x.answer && (
              <p className="border-l-4 border-brand pl-3 text-sm whitespace-pre-line wrap-anywhere">
                <span className="font-semibold">{d.station}: </span>
                {x.answer}
              </p>
            )}
            {x.state !== 'yes' && (
              <div>
                <Button
                  small
                  busy={busy === x.code}
                  onClick={async () => {
                    if (!(await confirm({ title: t('take_back_name_question', { name: x.title }), body: t('take_back_a_track_help'), action: x.state === 'waiting' ? t('take_it_back') : t('delete'), danger: true }))) return
                    if (await run(x.code, () => api.post(base + '/take-back', { code: x.code }))) {
                      onGone(x.code)
                      toast(t('it_is_gone'))
                    }
                  }}
                >
                  {x.state === 'waiting' ? t('take_it_back') : t('delete')}
                </Button>
              </div>
            )}
          </li>
        ))}
      </ul>
      <p className="px-5 pb-4 text-note text-muted">{t('this_list_is_in_this_browser', { address: `${location.host}/${short}` })}</p>
    </Panel>
  )
}
