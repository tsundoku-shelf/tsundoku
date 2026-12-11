// Scroll reveal and the copy button on the landing page.
const els = document.querySelectorAll<HTMLElement>('.reveal')
const reduce = matchMedia('(prefers-reduced-motion: reduce)').matches
if (reduce || !('IntersectionObserver' in window)) {
  els.forEach((el) => el.classList.add('in'))
} else {
  document.documentElement.classList.add('js-reveal')
  const io = new IntersectionObserver(
    (entries) => {
      for (const e of entries) {
        if (e.isIntersecting) {
          e.target.classList.add('in')
          io.unobserve(e.target)
        }
      }
    },
    { rootMargin: '0px 0px -8% 0px', threshold: 0.08 },
  )
  els.forEach((el) => io.observe(el))
}

document.querySelectorAll<HTMLButtonElement>('button.copy').forEach((btn) => {
  btn.addEventListener('click', async () => {
    const code = btn.parentElement?.querySelector('code')?.textContent ?? ''
    try {
      await navigator.clipboard.writeText(code)
    } catch {
      const r = document.createRange()
      const node = btn.parentElement?.querySelector('code')
      if (node) {
        r.selectNodeContents(node)
        const s = getSelection()
        s?.removeAllRanges()
        s?.addRange(r)
        document.execCommand('copy')
        s?.removeAllRanges()
      }
    }
    btn.textContent = btn.dataset.copiedLabel ?? 'Copied'
    btn.classList.add('done')
    setTimeout(() => {
      btn.textContent = btn.dataset.copyLabel ?? 'Copy'
      btn.classList.remove('done')
    }, 1800)
  })
})
