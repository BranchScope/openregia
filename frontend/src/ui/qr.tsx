import { useQuery } from '@tanstack/react-query'
import { t } from '@/lib/i18n'
import { api } from '@/lib/api'
import { CopyText } from '.'

/** A link to open on the phone: the square to point the camera at, and the address to copy. */
export function PhoneLink({ url, label }: { url: string; label: string }) {
  const q = useQuery({ queryKey: ['qr', url], staleTime: Infinity, queryFn: () => api.post<{ image: string }>('/qr', { text: url }) })
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] justify-items-center gap-3 text-center">
      {q.data ? <img src={q.data.image} alt={t('qr_code_of_the_link')} className="size-48 rounded-ctl bg-white p-2" /> : <span className="size-48 rounded-ctl bg-sunken" />}
      <p className="text-sm text-muted">{label}</p>
      <div className="max-w-full">
        <CopyText text={url} />
      </div>
    </div>
  )
}
