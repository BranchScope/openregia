import { useMutation } from '@tanstack/react-query'
import { Download, FileText } from 'lucide-react'
import { useState } from 'react'
import { api } from '@/lib/api'
import { bytes } from '@/lib/format'
import { t } from '@/lib/i18n'
import { Button, ErrorBox, Notice, Page, Panel, Textarea } from '@/ui'

/** One file to ask for help. It is made when asked, and nothing leaves from here: what is on the page is what is downloaded. */
export function HelpPage() {
  const [text, setText] = useState('')
  const q = useMutation({ mutationFn: () => api.get<{ text: string; name: string }>('/system/help'), onSuccess: (x) => setText(x.text) })
  const save = () => {
    const a = document.createElement('a')
    a.href = URL.createObjectURL(new Blob([text], { type: 'text/plain' }))
    a.download = q.data!.name
    a.click()
    setTimeout(() => URL.revokeObjectURL(a.href), 1000)
  }
  return (
    <Page title={t('help_file')} intro={t('help_file_intro')}>
      {q.error && <ErrorBox error={q.error} />}
      {!q.data ? (
        <div className="grid max-w-[68ch] gap-4">
          <p>{t('help_file_what')}</p>
          <p>{t('help_file_not')}</p>
          <Button variant="primary" className="justify-self-start" busy={q.isPending} icon={<FileText className="size-4" />} onClick={() => q.mutate()}>
            {t('help_file_make')}
          </Button>
        </div>
      ) : (
        <Panel
          title={t('help_file_read')}
          actions={
            <Button variant="primary" icon={<Download className="size-4" />} onClick={save}>
              {t('help_file_download', { size: bytes(new Blob([text]).size) })}
            </Button>
          }
        >
          <div className="grid gap-3">
            <Notice>{t('help_file_read_intro')}</Notice>
            <Textarea
              aria-label={t('help_file')}
              spellCheck={false}
              wrap="soft"
              className="h-[65dvh] font-[ui-monospace,Consolas,monospace] text-[0.78125rem] leading-relaxed"
              value={text}
              onChange={(e) => setText(e.target.value)}
            />
          </div>
        </Panel>
      )}
    </Page>
  )
}
