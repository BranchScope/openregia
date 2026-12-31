import { ExternalLink } from 'lucide-react'
import type { ReactNode } from 'react'
import { rich, t } from '@/lib/i18n'
import type { StorageLocation } from '@/lib/types'
import { Button, Dialog, btn } from '@/ui'

const b = (x: string) => <strong>{x}</strong>
const Row = ({ name, children }: { name: string; children: ReactNode }) => (
  <div className="grid gap-x-4 border-t border-line/60 py-2 first:border-0 sm:grid-cols-[12rem_1fr]">
    <dt className="font-semibold">{name}</dt>
    <dd className="min-w-0 break-words text-muted">{children}</dd>
  </div>
)
const Code = ({ children }: { children: string }) => <code className="rounded bg-sunken px-1.5 py-0.5 text-note break-all text-ink select-all">{children}</code>
const Step = ({ title, children }: { title: string; children: ReactNode }) => (
  <li className="marker:text-lg marker:font-bold">
    <div className="grid gap-3 pb-1">
      <h3 className="text-lg leading-snug font-bold">{title}</h3>
      {children}
    </div>
  </li>
)

/** Step by step, from the site of who rents the space to the first track on it. The names of Hetzner's page stay as they are there. */
export function StorageGuide({ onClose, fill }: { onClose: () => void; fill: (l: Partial<StorageLocation>) => void }) {
  return (
    <Dialog
      open
      size="lg"
      title={t('guide_hetzner_storage_box')}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>{t('close')}</Button>
          <Button
            variant="primary"
            onClick={() =>
              fill({
                name: 'Storage Box',
                type: 'media',
                adapter: 'sftp',
                path: 'openregia/music',
                sftp_port: 22,
                quota_bytes: 0,
              })
            }
          >
            {t('fill_in_the_form_for_me')}
          </Button>
        </>
      }
    >
      <div className="grid gap-6">
        <p className="max-w-[65ch]">{t('your_music_lives_there')}</p>
        <ol className="grid list-decimal gap-6 pl-7 text-sm">
          <Step title={t('create_the_box')}>
            <p>{rich('in_a_project_choose_storage_boxes', { b })}</p>
            <a href="https://console.hetzner.com/projects" target="_blank" rel="noreferrer" className={btn('soft') + ' justify-self-start'}>
              <ExternalLink className="size-4" />
              {t('open_the_page_of_hetzner')}
            </a>
            <dl>
              <Row name="Location">{t('the_place_nearest_to_your_server')}</Row>
              <Row name="Type">{t('the_smallest_is_enough_to_begin')}</Row>
              <Row name="Access">{t('a_long_password_just_for_this')}</Row>
              <Row name="Additional settings">{rich('external_reachability_if_elsewhere', { b })}</Row>
              <Row name="Name">{t('any_name_you_like')}</Row>
            </dl>
          </Step>
          <Step title={t('write_it_here')}>
            <p>{t('the_button_below_fills_in_the_rest')}</p>
            <dl>
              <Row name={t('where')}>{t('another_computer_over_sftp')}</Row>
              <Row name={t('folder_in_the_storage')}>
                <Code>openregia/music</Code>
              </Row>
              <Row name={t('port')}>
                <Code>22</Code>
              </Row>
              <Row name={t('server')}>
                {rich('you_find_it_on_the_page_of_the_box', {
                  example: <Code>u123456.your-storagebox.de</Code>,
                })}
              </Row>
              <Row name={t('user')}>
                {rich('you_find_it_on_the_page_of_the_box', {
                  example: <Code>u123456</Code>,
                })}
              </Row>
              <Row name={t('password_or_private_key')}>{t('the_password_you_chose')}</Row>
            </dl>
          </Step>
          <Step title={t('try_it')}>
            <p>
              {rich('press_test_and_create', {
                b,
                button: t('test_and_create'),
              })}
            </p>
          </Step>
          <Step title={t('move_the_music_you_have')}>
            <p>
              {rich('next_to_the_storage_in_use', {
                b,
                button: t('move_to_another_storage'),
              })}
            </p>
          </Step>
        </ol>
        <div className="grid gap-2 rounded-panel bg-sunken p-4 text-sm">
          <h3 className="font-bold">{t('if_it_does_not_connect')}</h3>
          <p>{rich('three_things_to_look_at', { b })}</p>
        </div>
        <p className="text-sm text-muted">
          {rich('for_backups_do_it_again', { b, kind: t('backup') })} {t('the_same_with_another_provider')}
        </p>
      </div>
    </Dialog>
  )
}
