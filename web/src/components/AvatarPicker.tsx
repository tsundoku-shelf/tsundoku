import { useMutation, useQueryClient } from '@tanstack/react-query'
import { motion, useReducedMotion } from 'motion/react'
import { useEffect, useRef, useState, type DragEvent } from 'react'
import { createPortal } from 'react-dom'
import { useTranslation } from 'react-i18next'
import { api, apiForm } from '../api/client'
import type { User } from '../api/account'
import { errorText } from '../lib/errors'
import { Avatar } from './Avatar'
import { MOTIFS } from './avatarData'
import { UploadIcon } from './icons'
import '../pages/account.css'
import '../pages/auth.css'
import { useModal } from './useModal'

const MAX_BYTES = 5 << 20
const TYPES = ['image/png', 'image/jpeg', 'image/webp']

/**
 * Choose a picture: initials, a motif of the collection or an own image. A dialog on wide screens,
 * a sheet from the bottom on phones. Nothing is saved before "Apply".
 */
export function AvatarPicker({ user, onClose }: { user: User; onClose: () => void }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const reduce = useReducedMotion()
  const root = useRef<HTMLDivElement>(null)
  const input = useRef<HTMLInputElement>(null)
  const [draft, setDraft] = useState(user.avatar)
  const [file, setFile] = useState<File | null>(null)
  const [preview, setPreview] = useState<string | null>(null)
  const [over, setOver] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)
  const phone = typeof window !== 'undefined' && window.matchMedia('(max-width: 720px)').matches
  useModal(root, onClose)

  useEffect(() => () => {
    if (preview) URL.revokeObjectURL(preview)
  }, [preview])

  const save = useMutation({
    mutationFn: async () => {
      if (file) {
        const form = new FormData()
        form.append('file', file)
        return apiForm<{ user: User }>('POST', '/auth/me/avatar', form)
      }
      if (draft === user.avatar) return null
      return api<{ user: User }>('PATCH', '/auth/me', { avatar: draft })
    },
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['auth'] })
      qc.invalidateQueries({ queryKey: ['users'] })
      onClose()
    },
  })

  const take = (f: File | undefined) => {
    if (!f) return
    if (!TYPES.includes(f.type)) return setProblem(t('avatar.errorType'))
    if (f.size > MAX_BYTES) return setProblem(t('avatar.errorSize'))
    setProblem(null)
    setFile(f)
    setPreview(URL.createObjectURL(f))
    setDraft('upload')
  }
  const choose = (value: string) => {
    setDraft(value)
    setFile(null)
    setPreview(null)
    setProblem(null)
  }
  const onDrop = (e: DragEvent) => {
    e.preventDefault()
    setOver(false)
    take(e.dataTransfer.files[0])
  }

  const hasUpload = user.avatar === 'upload'
  const choices = [
    { id: '', label: t('avatar.initials') },
    ...MOTIFS.map((m) => ({ id: m.id, label: t(`avatar.motifs.${m.id}`) })),
  ]

  return createPortal(
    <motion.div
      className="ac-dim"
      initial={{ opacity: 0 }}
      animate={{ opacity: 1 }}
      exit={{ opacity: 0 }}
      transition={{ duration: 0.18 }}
      onMouseDown={(e) => e.target === e.currentTarget && onClose()}
    >
      <motion.div
        ref={root}
        className="ac-dialog ac"
        role="dialog"
        aria-modal="true"
        aria-labelledby="av-title"
        tabIndex={-1}
        initial={reduce ? false : phone ? { y: '100%' } : { opacity: 0, y: 10, scale: 0.97 }}
        animate={{ opacity: 1, y: 0, scale: 1 }}
        transition={{ type: 'spring', stiffness: 320, damping: 30 }}
      >
        <div className="av-top">
          <Avatar user={user} size={76} value={draft} src={draft === 'upload' ? (preview ?? undefined) : undefined} />
          <div>
            <h2 id="av-title">{t('avatar.title')}</h2>
            <p>{t('avatar.subtitle')}</p>
          </div>
        </div>
        <div className="av-grid" role="group" aria-label={t('avatar.title')}>
          {choices.map((c) => (
            <button key={c.id || 'initials'} type="button" className="av-pick" aria-label={c.label} title={c.label} aria-pressed={draft === c.id} onClick={() => choose(c.id)}>
              <Avatar user={user} size={64} value={c.id} src="" />
            </button>
          ))}
          {hasUpload && (
            <button type="button" className="av-pick" aria-label={t('avatar.current')} title={t('avatar.current')} aria-pressed={draft === 'upload' && !file} onClick={() => choose('upload')}>
              <Avatar user={user} size={64} value="upload" />
            </button>
          )}
        </div>
        <div
          className={`av-drop${over ? ' over' : ''}`}
          onDragOver={(e) => {
            e.preventDefault()
            setOver(true)
          }}
          onDragLeave={() => setOver(false)}
          onDrop={onDrop}
        >
          <UploadIcon />
          <b>{t('avatar.uploadTitle')}</b>
          <span>{t('avatar.uploadText')}</span>
          <button type="button" className="ac-btn" onClick={() => input.current?.click()}>
            {t('avatar.chooseFile')}
          </button>
          <input ref={input} type="file" hidden accept={TYPES.join(',')} onChange={(e) => {
            take(e.target.files?.[0])
            e.target.value = ''
          }} />
          {file && <span className="av-file">{file.name}</span>}
        </div>
        {(problem || save.isError) && (
          <p className="error" role="alert">
            {problem ?? errorText(t, save.error)}
          </p>
        )}
        <div className="ac-dialog-foot">
          <button type="button" className="ac-btn" onClick={onClose}>
            {t('actions.cancel')}
          </button>
          <button type="button" className="ac-btn primary" disabled={save.isPending} onClick={() => save.mutate()}>
            {t('avatar.apply')}
          </button>
        </div>
      </motion.div>
    </motion.div>,
    document.body,
  )
}
