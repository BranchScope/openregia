import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, Smartphone, Trash2, Upload } from 'lucide-react'
import { useEffect, useState } from 'react'
import { rich, t } from '@/lib/i18n'
import { api, here } from '@/lib/api'
import { useStation } from '@/lib/station'
import { Button, CopyText, ErrorBox, Field, FilePick, Input, Loading, Notice, Page, Section, Sections, Switch, btn, confirm, useAction, useForm } from '@/ui'
import { PhoneLink } from '@/ui/qr'

interface StationApp {
  is_enabled: boolean
  name: string
  package: string
  color: string
  play_url: string
  apple_url: string
  version: number
}
interface Data {
  app: StationApp
  there: boolean
  address: string
  /** The address begins with https. */
  safe: boolean
  page: string
  fingerprint: string
}

const out = (href: string) => (x: string) => (
  <a href={href} target="_blank" rel="noreferrer" className="font-semibold underline underline-offset-4">
    {x}
  </a>
)

export function AppPage() {
  const s = useStation()
  const q = useQuery({ queryKey: [s.id, 'app'], queryFn: () => api.get<Data>(s.base + '/app') })
  return (
    <Page title={t('phone_app')} intro={t('phone_app_intro')}>
      {q.error && <ErrorBox error={q.error} retry={() => void q.refetch()} />}
      {q.data ? <Maker key={String(q.data.there)} d={q.data} /> : !q.error && <Loading />}
    </Page>
  )
}

function Maker({ d }: { d: Data }) {
  const s = useStation()
  const qc = useQueryClient()
  const { busy, run } = useAction()
  const f = useForm(d.app)
  const [icon, setIcon] = useState(0)
  const st = s.overview?.station
  const own = st?.branding.app_icon
  const again = () => Promise.all([qc.invalidateQueries({ queryKey: [s.id, 'app'] }), qc.invalidateQueries({ queryKey: [s.id, 'overview'] })]).then(() => setIcon(Date.now()))
  useEffect(() => f.setV((v) => ({ ...v, version: d.app.version })), [d.app.version]) // eslint-disable-line
  const save = async () => {
    if (d.there && f.v.package.trim() !== d.app.package && !(await confirm({ title: t('make_another_app'), body: t('with_another_id_it_is_another_app'), action: t('make_another_app'), danger: true }))) return
    await run('save', () => api.put(s.base + '/app', f.v).then(again), d.there ? t('saved') : t('the_app_is_ready'))
  }
  const drop = async () => {
    if (await confirm({ title: t('delete_the_app'), body: t('without_its_key_the_app_cannot_be_updated'), action: t('delete'), danger: true })) void run('delete', () => api.del(s.base + '/app').then(again))
  }
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        void save()
      }}
    >
      {!d.safe && <Notice tone="amber">{d.address ? t('the_app_opens_an_address_without_https', { address: d.address }) : t('first_write_the_public_address_for_the_app')}</Notice>}
      <Sections>
        <Section title={t('how_it_looks')} intro={t('the_app_opens_the_page_of_the_station')}>
          <div className="flex flex-wrap items-center gap-5">
            <img src={here(`/api${s.base}/app/icon?v=${icon || 'first'}-${d.app.version}-${own ?? ''}`)} alt={t('icon_of_the_app')} className="size-20 rounded-[22%]" />
            <div className="grid flex-1 basis-56 gap-1.5">
              <p className="text-sm font-semibold">{t('icon_of_the_app')}</p>
              <p className="text-note leading-snug text-muted">{own ? t('a_square_picture_fills_the_icon') : t('without_one_it_is_the_logo')}</p>
              <div className="flex flex-wrap gap-2">
                <FilePick className={btn('soft', true)} accept="image/*" onFiles={(x) => void run('up', () => api.upload(s.base + '/branding/app_icon', x[0]).then(again), t('image_updated'))}>
                  <Upload className="size-4" />
                  {busy === 'up' ? t('uploading') : own ? t('change_replace_the_image') : t('upload')}
                </FilePick>
                {own && (
                  <Button small variant="danger" onClick={() => void run('icon', () => api.del(s.base + '/branding/app_icon').then(again))}>
                    {t('remove')}
                  </Button>
                )}
              </div>
            </div>
          </div>
          <Field label={t('name_under_the_icon')}>
            <Input {...f.text('name')} maxLength={30} required />
          </Field>
          <Field label={t('id_of_the_app')} help={t('id_of_the_app_help')}>
            <Input {...f.text('package')} maxLength={100} required spellCheck={false} autoCapitalize="none" />
          </Field>
          {d.there && <Switch {...f.flag('is_enabled')} label={t('people_find_it_on_the_public_page')} />}
          <div className="flex flex-wrap items-center gap-3">
            <Button type="submit" variant="primary" busy={busy === 'save'} icon={d.there ? undefined : <Smartphone className="size-4" />}>
              {d.there ? t('save') : t('make_the_app')}
            </Button>
            {d.there && (
              <Button variant="danger" icon={<Trash2 className="size-4" />} onClick={() => void drop()}>
                {t('delete_the_app')}
              </Button>
            )}
          </div>
        </Section>
        {d.there && (
          <>
            <Section title="Android" intro={t('android_intro')}>
              <div className="flex flex-wrap items-start gap-8">
                <PhoneLink url={d.page} label={t('open_it_on_the_phone')} />
                <div className="grid flex-1 basis-64 gap-4 text-sm">
                  <p className="num font-semibold">{t('version_number', { version: d.app.version })}</p>
                  <p className="leading-relaxed text-muted">{t('a_new_version_by_itself')}</p>
                  <a className={btn('soft') + ' justify-self-start'} href={`/api${s.base}/app/android.aab`} download>
                    <Download className="size-4" /> {t('file_for_google_play')}
                  </a>
                  <p className="leading-relaxed text-muted">{rich('google_wants_to_know_who_makes_apps', { a: out('https://developer.android.com/developer-verification') })}</p>
                  <div className="grid gap-1">
                    <span className="font-semibold">{t('id_of_the_app')}</span>
                    <CopyText text={d.app.package} />
                  </div>
                  <div className="grid gap-1">
                    <span className="font-semibold">{t('fingerprint_of_the_key')}</span>
                    <CopyText text={d.fingerprint} />
                  </div>
                </div>
              </div>
            </Section>
            <Section title="iPhone" intro={t('iphone_intro')}>
              <a className={btn('soft') + ' justify-self-start'} href={`/api${s.base}/app/iphone.zip`} download>
                <Download className="size-4" /> {t('project_for_the_iphone')}
              </a>
            </Section>
            <Section title={t('in_the_stores')} intro={t('in_the_stores_intro')}>
              <Field label="Google Play">
                <Input {...f.text('play_url')} type="url" placeholder="https://play.google.com/store/apps/details?id=…" />
              </Field>
              <Field label="App Store">
                <Input {...f.text('apple_url')} type="url" placeholder="https://apps.apple.com/app/…" />
              </Field>
              <Button type="submit" variant="primary" className="justify-self-start" busy={busy === 'save'}>
                {t('save')}
              </Button>
            </Section>
          </>
        )}
      </Sections>
    </form>
  )
}
