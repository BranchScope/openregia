import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowLeft } from 'lucide-react'
import { api } from '@/lib/api'
import { t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import { Button, ErrorBox, Field, Input, LinkButton, Loading, NumberInput, Page, Panel, Switch, Textarea, useAction, useForm } from '@/ui'
import { PrivateLink } from './month'
import { NumbersPaper } from './numbers-paper'
import type { Numbers } from './numbers-paper'

interface Data {
  show: string[]
  least: number
  words: string
  contact: string
  link: string
  station: string
  branding: { logo: string }
  page: Numbers
}
const PARTS: [string, string, string?][] = [
  ['hours', t('hours_listened')],
  ['people', t('how_many_people')],
  ['times', t('at_what_time')],
  ['places', t('where_they_listen'), t('only_with_the_full_statistics')],
  ['devices', t('what_they_listen_with')],
  ['podcasts', t('podcasts'), t('how_many_hear_them_is_not_known_here')],
]

/** The page to send to who may become a sponsor. */
export function NumbersSetup() {
  const s = useStation()
  const key = [s.id, 'numbers']
  const qc = useQueryClient()
  const q = useQuery({ queryKey: key, queryFn: () => api.get<Data>(s.base + '/numbers') })
  const d = q.data
  const set = (x: Data) => qc.setQueryData(key, x)
  return (
    <Page
      title={t('the_page_for_new_sponsors')}
      intro={t('the_numbers_of_the_station_behind_a_link')}
      actions={
        <LinkButton to={s.link('sponsors')} icon={<ArrowLeft className="size-4" />}>
          {t('sponsors')}
        </LinkButton>
      }
    >
      {q.error && <ErrorBox error={q.error} retry={q.refetch} />}
      {!d ? (
        !q.error && <Loading rows={8} />
      ) : (
        <>
          <Setup d={d} set={set} />
          <section aria-label={t('how_they_see_it')} className="grid gap-3">
            <h2 className="text-lg font-bold">{t('how_they_see_it')}</h2>
            <NumbersPaper n={d.page} station={d.station} logo={d.branding.logo} words={d.words} contact={d.contact} />
          </section>
        </>
      )}
    </Page>
  )
}

function Setup({ d, set }: { d: Data; set: (x: Data) => void }) {
  const s = useStation()
  const f = useForm({ show: d.show, least: d.least, words: d.words, contact: d.contact })
  const { run, busy } = useAction()
  const link = (on: boolean) => run('link', () => (on ? api.post<Data>(s.base + '/numbers/link') : api.del<Data>(s.base + '/numbers/link')).then(set))
  return (
    <div className="grid items-start gap-5 lg:grid-cols-2">
      <Panel title={t('what_they_see')}>
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            void run('save', () => api.put<Data>(s.base + '/numbers', f.v).then(set), t('saved'))
          }}
        >
          <div className="grid gap-3">
            {PARTS.map(([k, label, help]) => (
              <Switch key={k} checked={f.v.show.includes(k)} onChange={(on) => f.set('show', on ? [...f.v.show, k] : f.v.show.filter((x) => x !== k))} label={label} help={help} />
            ))}
          </div>
          {f.v.show.includes('places') && (
            <Field label={t('name_a_place_from')} help={t('with_fewer_it_could_tell_who_they_are')}>
              <NumberInput required min={3} max={10000} unit={t('people_unit')} value={f.v.least} onValue={(v) => f.set('least', v ?? 10)} />
            </Field>
          )}
          <Field label={t('your_station_in_a_few_words')} help={t('what_you_do_and_who_listens')}>
            <Textarea rows={4} maxLength={1500} {...f.text('words')} />
          </Field>
          <Field label={t('who_to_write_to')} help={t('an_email_a_phone_or_a_link')}>
            <Input maxLength={200} {...f.text('contact')} />
          </Field>
          <div>
            <Button type="submit" variant="primary" busy={busy === 'save'}>
              {t('save')}
            </Button>
          </div>
        </form>
      </Panel>
      <Panel title={t('the_link_to_send')}>
        <PrivateLink help={t('who_has_the_link_sees_these_numbers')} url={d.link} onMake={() => link(true)} onClose={() => link(false)} />
        <p className="mt-3 text-note text-muted">{t('it_always_says_how_many_listens')}</p>
      </Panel>
    </div>
  )
}
