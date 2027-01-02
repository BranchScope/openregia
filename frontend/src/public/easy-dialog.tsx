import { t } from '@/lib/i18n'
import { TYPEFACES, USUAL, applyEase, typefaces, useEase } from '@/lib/ease'
import type { Ease } from '@/lib/ease'
import { keepForAccount } from '@/lib/prefs'
import { Button, Dialog, Segmented, Switch } from '@/ui'

/** The choices themselves: they are seen right away. save: where else they are kept. */
export function EaseFields({ save }: { save: (x: Ease) => void }) {
  const x = useEase()
  const faces = typefaces()
  const set = (y: Partial<Ease>) => {
    const next = { ...x, ...y }
    applyEase(next)
    save(next)
  }
  return (
    <>
      <div className="grid justify-items-start gap-1.5">
        <span className="text-sm font-semibold">{t('size_of_the_text')}</span>
        <Segmented
          label={t('size_of_the_text')}
          value={String(x.text)}
          onChange={(v) => set({ text: Number(v) as Ease['text'] })}
          options={[
            { value: '100', label: t('text_usual') },
            { value: '125', label: t('text_large') },
            { value: '150', label: t('text_very_large') },
          ]}
        />
      </div>
      {!!faces.length && (
        <div className="grid justify-items-start gap-1.5">
          <span className="text-sm font-semibold">{t('typeface_to_read')}</span>
          <Segmented label={t('typeface_to_read')} value={x.font} onChange={(font) => set({ font })} options={[{ value: '', label: t('text_usual') }, ...faces.map((k) => ({ value: k as Ease['font'], label: TYPEFACES[k].name }))]} />
          <p className="text-note leading-snug text-muted">{t('typeface_to_read_help')}</p>
        </div>
      )}
      <Switch label={t('strong_contrast')} help={t('strong_contrast_help')} checked={x.contrast} onChange={(contrast) => set({ contrast })} />
      <Switch label={t('less_movement')} help={t('less_movement_help')} checked={x.still} onChange={(still) => set({ still })} />
    </>
  )
}

export function EaseDialog({ onClose }: { onClose: () => void }) {
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('easy_to_read')}
      size="sm"
      footer={
        <>
          <Button
            onClick={() => {
              applyEase(USUAL)
              keepForAccount({ ease: USUAL })
            }}
          >
            {t('as_it_was_before')}
          </Button>
          <Button variant="primary" onClick={onClose}>
            {t('done')}
          </Button>
        </>
      }
    >
      <div className="grid gap-5">
        <EaseFields save={(ease) => keepForAccount({ ease })} />
        <p className="text-sm text-muted">{t('this_browser_remembers_it')}</p>
      </div>
    </Dialog>
  )
}
