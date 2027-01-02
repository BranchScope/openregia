import { useQueryClient } from '@tanstack/react-query'
import { Send } from 'lucide-react'
import { useNavigate } from 'react-router'
import { api } from '@/lib/api'
import { t } from '@/lib/i18n'
import { useStation } from '@/lib/station'
import type { Platform, PostPart, PostView } from '@/lib/types'
import { Button, Tag, useAction } from '.'

export const PLATFORM: Record<Platform, string> = { youtube: 'YouTube', telegram: 'Telegram', mastodon: 'Mastodon' }

/** Prepares a post about something and opens it. Nothing leaves from here: there the words are read, and somebody says yes. */
export function usePublish() {
  const s = useStation()
  const nav = useNavigate()
  const qc = useQueryClient()
  const { busy, run } = useAction()
  return {
    busy: !!busy,
    publish: (about: string) =>
      void run('publish', async () => {
        const p = await api.post<PostView>(s.base + '/posts', { about })
        qc.setQueryData([s.id, 'posts', p.id], p)
        nav(s.link('social/posts/' + p.id))
      }),
  }
}

export function PublishButton({ about, small, primary }: { about: string; small?: boolean; primary?: boolean }) {
  const { busy, publish } = usePublish()
  return (
    <Button small={small} variant={primary ? 'primary' : 'soft'} busy={busy} icon={<Send className="size-4" />} onClick={() => publish(about)}>
      {t('publish_on_social')}
    </Button>
  )
}

export function PartTag({ x }: { x: PostPart }) {
  switch (x.state) {
    case 'sent':
      return <Tag tone="ok">{t('post_is_there')}</Tag>
    case 'error':
      return <Tag tone="lamp">{t('post_did_not_leave')}</Tag>
    case 'unsure':
      return <Tag tone="amber">{t('post_unsure')}</Tag>
    case 'making':
      return <Tag tone="brand">{t('post_making')}</Tag>
    case 'sending':
      return <Tag tone="brand">{t('post_sending')}</Tag>
    case 'waiting':
      return <Tag>{x.error ? t('post_tries_again') : t('post_waiting')}</Tag>
  }
  return null
}
