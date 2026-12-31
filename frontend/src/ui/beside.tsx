import { Armchair, LogOut, Video, VideoOff } from 'lucide-react'
import { t } from '@/lib/i18n'
import type { Beside } from '@/lib/beside'
import type { Room } from '@/lib/guests'
import { Shot } from './camera'
import { Button, Checkbox, Notice, Panel, toast } from '.'

/** Two hosts, one desk: one keeps a chair free, the other sits there from another place. */
export function BesidePanel({ b, sit, room, offer, live }: { b: Beside | null; sit: () => void; room: Room | null; offer: (on: boolean) => void; live: boolean }) {
  const s = b?.sitting ?? 'off'
  if (s !== 'in') {
    const guest = room?.guests.find((g) => g.beside)
    return (
      <Panel
        title={t('studio_for_two')}
        actions={
          !live &&
          !room?.chair && ( // whoever is live has a desk of their own
            <Button small busy={s === 'connecting'} icon={<Armchair className="size-4" />} onClick={sit}>
              {t('sit_beside_the_host')}
            </Button>
          )
        }
      >
        <div className="grid gap-3">
          {s === 'error' && <Notice tone="lamp">{b!.wrong}</Notice>}
          <p className="max-w-[68ch] text-sm text-muted">{t('studio_for_two_explained')}</p>
          {s === 'off' || s === 'error' ? <Checkbox checked={!!room?.chair} onChange={offer} label={t('keep_a_chair_free_for_another_host')} /> : null}
          {room?.chair && <p className="text-sm font-semibold">{guest ? t('name_sits_beside_you', { name: guest.name }) : t('the_chair_is_free')}</p>}
        </div>
      </Panel>
    )
  }
  const film = (on: boolean) => void b!.film(on).catch((e) => toast(e.name === 'NotAllowedError' ? t('the_browser_isnt_allowed_to_use_the_camera') : t('i_cant_find_a_camera'), 'error'))
  return (
    <Panel
      title={t('you_sit_beside_name', { name: b!.host })}
      actions={
        <div className="flex flex-wrap gap-2">
          <Button small aria-pressed={!!b!.camera} icon={b!.camera ? <VideoOff className="size-4" /> : <Video className="size-4" />} onClick={() => film(!b!.camera)}>
            {b!.camera ? t('turn_off_the_camera') : t('turn_on_the_camera')}
          </Button>
          <Button small icon={<LogOut className="size-4" />} onClick={() => b!.close()}>
            {t('leave')}
          </Button>
        </div>
      }
    >
      <div className="grid gap-3">
        <p className="max-w-[68ch] text-sm text-muted">{b!.heard ? t('this_is_their_desk_what_you_do') : t('waiting_for_the_sound_of_the_desk')}</p>
        {b!.camera && (
          <div className="aspect-video w-full max-w-xs overflow-hidden rounded-panel bg-black">
            <Shot stream={b!.camera} />
          </div>
        )}
      </div>
    </Panel>
  )
}
