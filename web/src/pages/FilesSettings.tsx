import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '../api/client'
import type { AuthorOrder, MediaKind, NamingPreview, TemplateError } from '../api/libraries'
import { Select } from '../components/Select'
import { segStyle } from '../components/seg'
import { insertion, toCanonical, toLocal, tokensFor, type FilesDraft, type TokenId } from './naming'
import './conversion.css'

const KEEP = ['0', '7', '30', '-1']

export function FilesSettings({ kind, libraryId, value: f, onChange }: { kind: MediaKind; libraryId?: number; value: FilesDraft; onChange: (patch: Partial<FilesDraft>) => void }) {
  const { t } = useTranslation()
  const label = (id: TokenId) => t(`libraries.tokens.${id}`)
  const last = useRef<'with' | 'without'>('with')
  const refWith = useRef<HTMLInputElement>(null)
  const refWithout = useRef<HTMLInputElement>(null)
  const [preview, setPreview] = useState<NamingPreview | null>(null)
  const [failed, setFailed] = useState(false)

  // Live preview: the server names real books of the library with what is typed, shortly after typing stops.
  useEffect(() => {
    if ((f.naming !== 'custom' && kind !== 'book') || libraryId === undefined) return
    let stale = false
    const timer = window.setTimeout(() => {
      api<NamingPreview>('POST', `/libraries/${libraryId}/naming/preview`, {
        naming_template: f.naming === 'custom' ? toCanonical(f.withSeries, (id) => t(`libraries.tokens.${id}`)) : '',
        naming_template_noseries: f.naming === 'custom' ? toCanonical(f.noSeries, (id) => t(`libraries.tokens.${id}`)) : '',
        naming_author: f.author,
      }).then(
        (p) => {
          if (stale) return
          setPreview(p)
          setFailed(false)
        },
        () => !stale && setFailed(true),
      )
    }, 350)
    return () => {
      stale = true
      window.clearTimeout(timer)
    }
  }, [f.naming, f.withSeries, f.noSeries, f.author, kind, libraryId, t])

  const insert = (id: TokenId) => {
    const withField = last.current === 'with'
    const el = (withField ? refWith : refWithout).current
    if (!el) return
    const tok = toLocal(insertion(id), label)
    const s = el.selectionStart ?? el.value.length
    const e = el.selectionEnd ?? s
    onChange(withField ? { withSeries: el.value.slice(0, s) + tok + el.value.slice(e) } : { noSeries: el.value.slice(0, s) + tok + el.value.slice(e) })
    requestAnimationFrame(() => {
      el.focus()
      el.setSelectionRange(s + tok.length, s + tok.length)
    })
  }

  const errText = (e?: TemplateError) => (e ? t(`libraries.tplErr.${e.code}`, { token: e.token, defaultValue: e.message }) : '')
  const ex = preview?.examples ?? []

  const previewBlock = (
    <div className="cv-preview" aria-live="polite">
      <span className="cv-preview-head">{t('libraries.naming.preview')}</span>
      {libraryId === undefined && <span className="cv-pv-note">{t('libraries.naming.previewNew')}</span>}
      {libraryId !== undefined && failed && <span className="cv-pv-note">{t('libraries.naming.previewFailed')}</span>}
      {libraryId !== undefined && !preview && !failed && <span className="cv-pv-note">{t('libraries.browse.loading')}</span>}
      {ex.map((e, i) => {
        const cut = e.path.lastIndexOf('/')
        return (
          <div key={i} className="cv-pv">
            <span className="cv-pv-path">
              {e.path === '' ? <span className="cv-dim">{t('libraries.naming.noName')}</span> : null}
              {cut >= 0 && <span className="cv-dim">{e.path.slice(0, cut + 1)}</span>}
              {e.path.slice(cut + 1)}
            </span>
            <span className="cv-pv-tag">{t(`libraries.naming.case.${e.case}`, { n: e.number })}</span>
          </div>
        )
      })}
      {ex.some((e) => e.sample) && <span className="cv-pv-note">{t('libraries.naming.samples')}</span>}
    </div>
  )

  return (
    <>
      <div className="toggle">
        <span className="row-text">
          <span className="row-title" id="cv-pdf">
            {t(`libraries.convertPdf.${kind === 'book' ? 'book' : 'other'}`)}
          </span>
          <span className="row-hint">{t(`libraries.convertPdfHint.${kind === 'book' ? 'book' : 'other'}`)}</span>
        </span>
        <button type="button" className="switch" role="switch" aria-checked={f.convertPdf} aria-labelledby="cv-pdf" onClick={() => onChange({ convertPdf: !f.convertPdf })} />
      </div>

      <div className="cv-field">
        <span className="row-title" id="cv-keep">
          {t('libraries.keep.title')}
        </span>
        <Select size="form" value={f.keep} onChange={(keep) => onChange({ keep })} options={(KEEP.includes(f.keep) ? KEEP : [...KEEP, f.keep]).map((v) => ({ value: v, label: KEEP.includes(v) ? t(`libraries.keep.v${v === '-1' ? 'Forever' : v}`) : t('libraries.keep.vDays', { count: Number(v) }) }))} aria-labelledby="cv-keep" />
        <span className="row-hint">{t('libraries.keep.hint')}</span>
      </div>

      <div className="cv-field">
        <span className="row-title" id="cv-naming">
          {t('libraries.naming.title')}
        </span>
        <div className="seg" style={segStyle(2, f.naming === 'std' ? 0 : 1)} role="group" aria-labelledby="cv-naming">
          <button type="button" aria-pressed={f.naming === 'std'} onClick={() => onChange({ naming: 'std' })}>
            {t('libraries.naming.std')}
          </button>
          <button type="button" aria-pressed={f.naming === 'custom'} onClick={() => onChange({ naming: 'custom' })}>
            {t('libraries.naming.custom')}
          </button>
        </div>
        {f.naming === 'std' && <span className="row-hint">{t(`libraries.naming.stdHint.${kind}`)}</span>}
      </div>

      {f.naming === 'std' && kind === 'book' && previewBlock}

      {f.naming === 'custom' && (
        <div className="cv-tpl">
          <label className="cv-tpl-field">
            <span className="row-title">{t('libraries.naming.withSeries')}</span>
            <input ref={refWith} className="cv-mono" value={f.withSeries} spellCheck={false} autoComplete="off" aria-invalid={!!preview?.errors.naming_template} onFocus={() => (last.current = 'with')} onChange={(e) => onChange({ withSeries: e.target.value })} />
            {preview?.errors.naming_template && <span className="cv-err">{errText(preview.errors.naming_template)}</span>}
          </label>
          <label className="cv-tpl-field">
            <span className="row-title">{t('libraries.naming.noSeries')}</span>
            <input ref={refWithout} className="cv-mono" value={f.noSeries} spellCheck={false} autoComplete="off" aria-invalid={!!preview?.errors.naming_template_noseries} onFocus={() => (last.current = 'without')} onChange={(e) => onChange({ noSeries: e.target.value })} />
            {preview?.errors.naming_template_noseries && <span className="cv-err">{errText(preview.errors.naming_template_noseries)}</span>}
          </label>
          <div className="cv-tokens">
            <span className="row-hint">{t('libraries.naming.insert')}</span>
            <div className="chips">
              {tokensFor(kind).map((id) => (
                <button key={id} type="button" className="chip cv-token" onClick={() => insert(id)}>
                  {label(id)}
                </button>
              ))}
            </div>
          </div>
          {previewBlock}
        </div>
      )}
    </>
  )
}

/** How the library writes author names: in its lists and, when managed, in file and folder names. Every library has it. */
export function AuthorOrderField({ value, onChange }: { value: AuthorOrder; onChange: (v: AuthorOrder) => void }) {
  const { t } = useTranslation()
  return (
    <div className="cv-field">
      <span className="row-title" id="cv-author">
        {t('libraries.naming.author.title')}
      </span>
      <div className="seg" style={segStyle(2, value === 'natural' ? 0 : 1)} role="group" aria-labelledby="cv-author">
        <button type="button" aria-pressed={value === 'natural'} onClick={() => onChange('natural')}>
          {t('libraries.naming.author.natural')}
        </button>
        <button type="button" aria-pressed={value === 'sorted'} onClick={() => onChange('sorted')}>
          {t('libraries.naming.author.sorted')}
        </button>
      </div>
      <span className="row-hint">{t('libraries.naming.author.hint')}</span>
    </div>
  )
}
