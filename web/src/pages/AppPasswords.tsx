import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AnimatePresence, motion } from 'motion/react'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import type { AppPassword } from '../api/account'
import type { Library } from '../api/libraries'
import { PasswordDialog } from '../components/PasswordDialog'
import { CopyIcon, DevicesIcon, EreaderIcon, PlusIcon, TickIcon } from '../components/icons'
import { segStyle } from '../components/seg'
import { Sheet } from '../components/Sheet'

type Kind = AppPassword['kind']
type Created = { app_password: AppPassword; secret: string }

/** Per-device passwords for reading apps (OPDS) and Kobo e-readers. They never work for signing in. */
export default function AppPasswords({ username }: { username: string }) {
  const { t, i18n } = useTranslation()
  const qc = useQueryClient()
  const [adding, setAdding] = useState(false)
  const list = useQuery({ queryKey: ['app-passwords'], queryFn: () => api<AppPassword[]>('GET', '/auth/app-passwords') })
  const refresh = () => qc.invalidateQueries({ queryKey: ['app-passwords'] })
  const revoke = useMutation({ mutationFn: (id: number) => api('DELETE', `/auth/app-passwords/${id}`), onSuccess: refresh })
  const fmt = (s: string) => new Date(s).toLocaleDateString(i18n.language, { dateStyle: 'medium' })

  return (
    <section className="ac-card">
      <div className="ac-card-head">
        <h2>{t('appPasswords.title')}</h2>
        <p>{t('appPasswords.hint')}</p>
      </div>
      <AnimatePresence initial={false}>
        {list.data?.map((p) => (
          <motion.div key={p.id} className="ac-row ic" layout exit={{ opacity: 0, height: 0 }}>
            <span className="ac-ic">{p.kind === 'kobo' ? <EreaderIcon size={20} /> : <DevicesIcon size={20} />}</span>
            <div className="ac-row-text">
              <span className="ac-row-title">
                {p.name}
                <span className="ac-status here">{t(`appPasswords.kind.${p.kind}`)}</span>
              </span>
              <span className="ac-row-hint">
                {t('appPasswords.created', { when: fmt(p.created_at) })} · {p.last_used_at ? t('appPasswords.lastUsed', { when: fmt(p.last_used_at), ip: p.last_ip }) : t('appPasswords.neverUsed')}
              </span>
              <span className="ac-row-hint ap-tail">····{p.hint}</span>
            </div>
            <div className="ac-actions">
              <RevokeLink onConfirm={() => revoke.mutate(p.id)} disabled={revoke.isPending} />
            </div>
          </motion.div>
        ))}
      </AnimatePresence>
      {list.data?.length === 0 && (
        <div className="ac-row">
          <span className="ac-row-hint">{t('appPasswords.empty')}</span>
        </div>
      )}
      <div className="ac-row">
        <span className="ac-row-hint">{t('appPasswords.addHint')}</span>
        <div className="ac-actions">
          <button type="button" className="ac-btn" onClick={() => setAdding(true)}>
            <PlusIcon />
            {t('appPasswords.add')}
          </button>
        </div>
      </div>
      <AddSheet open={adding} username={username} onClose={() => setAdding(false)} onChanged={refresh} />
    </section>
  )
}

/** A link-button that asks again in place for a few seconds instead of opening a browser dialog. */
function RevokeLink({ onConfirm, disabled }: { onConfirm: () => void; disabled?: boolean }) {
  const { t } = useTranslation()
  const [asking, setAsking] = useState(false)
  useEffect(() => {
    if (!asking) return
    const id = window.setTimeout(() => setAsking(false), 4000)
    return () => window.clearTimeout(id)
  }, [asking])
  return (
    <button type="button" className={`ac-link${asking ? ' danger' : ''}`} disabled={disabled} onClick={() => (asking ? onConfirm() : setAsking(true))}>
      {asking ? t('appPasswords.revokeSure') : t('appPasswords.revoke')}
    </button>
  )
}

function AddSheet({ open, username, onClose, onChanged }: { open: boolean; username: string; onClose: () => void; onChanged: () => void }) {
  const { t } = useTranslation()
  const [kind, setKind] = useState<Kind>('opds')
  const [name, setName] = useState('')
  const [picked, setPicked] = useState<number[]>([])
  const [result, setResult] = useState<Created | null>(null)
  const libs = useQuery({ queryKey: ['libraries'], queryFn: () => api<Library[]>('GET', '/libraries'), enabled: open })
  // Kobo only syncs EPUB books, so only book libraries can be picked.
  const bookLibs = libs.data?.filter((l) => l.kind === 'book') ?? []

  const [confirming, setConfirming] = useState(false)
  const create = (pw: string) =>
    api<Created>('POST', '/auth/app-passwords', {
      kind,
      name: name.trim(),
      ...(kind === 'kobo' && picked.length > 0 ? { libraries: picked } : {}),
      current_password: pw,
    })
  const close = () => {
    onClose()
    // Reset after the exit animation so the secret does not vanish before the sheet does.
    window.setTimeout(() => {
      setResult(null)
      setName('')
      setPicked([])
      setKind('opds')
    }, 350)
  }
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (name.trim()) setConfirming(true)
  }
  const kinds: Kind[] = ['opds', 'kobo']
  const toggle = (id: number) => setPicked((p) => (p.includes(id) ? p.filter((x) => x !== id) : [...p, id]))

  return (
    <>
      <Sheet
        open={open}
        className="ap-sheet"
        title={result ? t('appPasswords.resultTitle') : t('appPasswords.addTitle')}
        subtitle={result ? result.app_password.name : undefined}
        onClose={close}
        footer={
          result ? (
            <button type="button" className="btn primary" onClick={close}>
              {t('appPasswords.done')}
            </button>
          ) : (
            <>
              <button type="button" className="btn" onClick={close}>
                {t('actions.cancel')}
              </button>
              <button type="submit" form="ap-form" className="btn primary" disabled={!name.trim()}>
                {t('appPasswords.create')}
              </button>
            </>
          )
        }
      >
        {result ? (
          <Result created={result} username={username} />
        ) : (
          <form id="ap-form" className="form ap-form" onSubmit={submit}>
            <section className="sheet-sec">
              <div className="seg fill" style={segStyle(2, kinds.indexOf(kind))} role="radiogroup" aria-label={t('appPasswords.type')}>
                {kinds.map((k) => (
                  <button key={k} type="button" role="radio" aria-checked={kind === k} className={kind === k ? 'on' : ''} onClick={() => setKind(k)}>
                    {t(`appPasswords.typeLabel.${k}`)}
                  </button>
                ))}
              </div>
              <p className="ap-note">{t(`appPasswords.typeHint.${kind}`)}</p>
            </section>
            <section className="sheet-sec">
              <label>
                {t('appPasswords.name')}
                <input value={name} maxLength={80} autoComplete="off" placeholder={t(`appPasswords.namePlaceholder.${kind}`)} onChange={(e) => setName(e.target.value)} />
              </label>
            </section>
            {kind === 'kobo' && bookLibs.length > 0 && (
              <section className="sheet-sec" aria-labelledby="ap-libs">
                <h3 className="sheet-label" id="ap-libs">
                  {t('appPasswords.libraries')}
                </h3>
                <p className="ap-note">{picked.length === 0 ? t('appPasswords.librariesAll') : t('appPasswords.librariesSome', { count: picked.length })}</p>
                <div className="chips ap-chips">
                  {bookLibs.map((l) => (
                    <button key={l.id} type="button" className={`chip${picked.includes(l.id) ? ' on' : ''}`} aria-pressed={picked.includes(l.id)} onClick={() => toggle(l.id)}>
                      {picked.includes(l.id) && <TickIcon size={13} />}
                      {l.name}
                    </button>
                  ))}
                </div>
              </section>
            )}
          </form>
        )}
      </Sheet>
      <AnimatePresence>
        {confirming && (
          <PasswordDialog
            title={t('appPasswords.addTitle')}
            action={t('appPasswords.create')}
            run={create}
            onClose={() => setConfirming(false)}
            onDone={(r) => {
              setConfirming(false)
              setResult(r)
              onChanged()
            }}
          />
        )}
      </AnimatePresence>
    </>
  )
}

function Result({ created, username }: { created: Created; username: string }) {
  const { t } = useTranslation()
  const { secret, app_password: p } = created
  const origin = window.location.origin
  return (
    <div className="ap-result">
      <p className="ap-warn" role="alert">
        {t('appPasswords.once')}
      </p>
      {p.kind === 'opds' ? (
        <>
          <p className="ap-note">{t('appPasswords.opdsSteps')}</p>
          <CopyField label={t('appPasswords.catalogUrl')} value={`${origin}/opds/v1.2/catalog`} />
          <CopyField label={t('appPasswords.catalogUrl2')} value={`${origin}/opds/v2/catalog`} />
          <CopyField label={t('fields.username')} value={username} />
          <CopyField label={t('appPasswords.password')} value={secret} strong />
        </>
      ) : (
        <>
          <CopyField label={t('appPasswords.koboLine')} value={`api_endpoint=${origin}/kobo/${secret}`} strong />
          <ol className="ap-steps">
            {[1, 2, 3, 4].map((n) => (
              <li key={n}>{t(`appPasswords.koboStep${n}`)}</li>
            ))}
          </ol>
          <p className="ap-note">{t('appPasswords.https')}</p>
        </>
      )}
    </div>
  )
}

function CopyField({ label, value, strong }: { label: string; value: string; strong?: boolean }) {
  const { t } = useTranslation()
  const [copied, setCopied] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  const area = useRef<HTMLTextAreaElement>(null)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 2000)
    } catch {
      // No clipboard access (plain HTTP): select the text so Ctrl+C works.
      const el = input.current ?? area.current
      el?.focus()
      el?.select()
    }
  }
  return (
    <div className="ap-field">
      <span className="ap-label">{label}</span>
      <div className="ap-copy">
        {value.length > 48 ? (
          // Long values wrap instead of being cut off, so the whole line stays visible.
          <textarea ref={area} className={`ap-val wrap${strong ? ' strong' : ''}`} rows={2} readOnly value={value} aria-label={label} onFocus={(e) => e.currentTarget.select()} />
        ) : (
          <input ref={input} className={`ap-val${strong ? ' strong' : ''}`} readOnly value={value} aria-label={label} onFocus={(e) => e.currentTarget.select()} />
        )}
        <button type="button" className="btn" onClick={copy}>
          {copied ? <TickIcon size={16} /> : <CopyIcon />}
          {copied ? t('actions.copied') : t('actions.copy')}
        </button>
      </div>
    </div>
  )
}
