import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { api } from '../../api/client'
import { errorText } from '../../lib/errors'
import { missingVolumesKey, volumesKey } from '../../api/requests'
import { volumesEditKey, type VolumesEdit, type VolumesSave } from '../../api/volumes'
import { VolumesSheet } from './VolumesSheet'

/** Loads the volume list of a series for the editor and saves it. Librarians and admins only. */
export function VolumesDialog({ seriesId, title, author, onClose }: { seriesId: number; title: string; author: string; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  // Always fresh: the list changes with every metadata run and scan.
  const q = useQuery({ queryKey: volumesEditKey(seriesId), queryFn: () => api<VolumesEdit>('GET', `/series/${seriesId}/volumes-edit`), gcTime: 0, staleTime: 0 })
  const save = useMutation({
    mutationFn: (body: VolumesSave) => api<VolumesEdit>('PUT', `/series/${seriesId}/volumes`, body),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['series'] })
      void qc.invalidateQueries({ queryKey: ['book'] })
      void qc.invalidateQueries({ queryKey: ['library'] })
      void qc.invalidateQueries({ queryKey: ['libraries'] })
      void qc.invalidateQueries({ queryKey: volumesKey(seriesId) })
      void qc.invalidateQueries({ queryKey: missingVolumesKey })
      onClose()
    },
  })
  return (
    <VolumesSheet
      seriesTitle={title}
      seriesAuthor={author}
      data={q.data}
      loading={q.isPending}
      error={q.isError ? errorText(t, q.error) : undefined}
      saving={save.isPending}
      saveError={save.isError ? errorText(t, save.error) : undefined}
      onClose={onClose}
      onSave={(body) => save.mutate(body)}
    />
  )
}
