import { computed, onBeforeUnmount, ref } from 'vue'
import { resolveChromeBrand } from '@/features/home/marketProfile.tk'
import {
  buildCallModelRadarHtml,
  buildCnComplianceBulletinHtml,
  parseObservatoryRows,
} from '@/utils/trustReportPolymorph.tk'

export interface UseTkTrustReportIframeOptions {
  minHeightCss: string
}

function buildSkinSyncStyle(skinId: string): string {
  if (skinId === '04') {
    return `<style id="tk-trust-skin-sync">
:root {
  --bg: #fdfbf7;
  --card: #ffffff;
  --ink: #18152e;
  --muted: #524d70;
  --border: #e5e0f2;
  --accent: #5b3df5;
  --blue-bg: #efeafe;
  --blue-fg: #4a2cd9;
  --slate-bg: #f5f2fc;
  --slate-fg: #464062;
}
body { background: #fdfbf7 !important; color: #18152e !important; }
.brand-dot { background: linear-gradient(135deg, #5b3df5, #8b5cf6) !important; }
.hero, .exec-banner { border-radius: 20px !important; border-color: #e5e0f2 !important; box-shadow: 0 10px 28px rgba(91, 61, 245, 0.05) !important; }
.exec-ok { background: linear-gradient(135deg, #f3efff 0%, #fdfbf7 56%, #ecfdf5 100%) !important; border-color: #dcd3fb !important; border-left-color: #5b3df5 !important; }
.lang-switch { border-color: #e5e0f2 !important; }
.lang-btn.active { background: #5b3df5 !important; color: #ffffff !important; }
</style>`
  }
  if (skinId === '02') {
    return `<style id="tk-trust-skin-sync">
:root {
  --bg: #f6fafb;
  --card: #ffffff;
  --ink: #0f1f26;
  --muted: #4b637a;
  --border: #cfe4e9;
  --accent: #00848b;
  --blue-bg: #e6f6f7;
  --blue-fg: #006f75;
  --slate-bg: #edf5f7;
  --slate-fg: #36505c;
}
body { background: #f6fafb !important; color: #0f1f26 !important; }
.brand-dot { background: linear-gradient(135deg, #00848b, #f96322) !important; }
.hero {
  background: linear-gradient(135deg, #0b2229 0%, #10323c 100%) !important;
  color: #f1f9fa !important;
  border-color: #1a4350 !important;
  border-radius: 14px !important;
  box-shadow: 0 12px 28px rgba(11, 34, 41, 0.16) !important;
}
.hero h1 { color: #ffffff !important; }
.hero .brand-eyebrow { color: #26d4dc !important; }
.hero .subtitle { color: #a7c8d0 !important; }
.meta-pills { display: none !important; }
.exec-banner {
  border-radius: 14px !important;
  border-color: #cfe4e9 !important;
  border-left-color: #00848b !important;
  background: #f1f9fa !important;
  box-shadow: 0 8px 22px rgba(0, 132, 139, 0.05) !important;
}
.exec-grid { grid-template-columns: repeat(2, minmax(0, 1fr)) !important; }
.exec-grid > :nth-child(3) { grid-column: 1 / -1 !important; }
.exec-ok { background: linear-gradient(135deg, #e6f6f7 0%, #f6fafb 58%, #fff4ec 100%) !important; border-color: #bfe2e7 !important; border-left-color: #00848b !important; }
.lang-switch { border-color: #cfe4e9 !important; }
.lang-btn.active { background: #00848b !important; color: #ffffff !important; }
</style>`
  }
  if (skinId === '03') {
    return `<style id="tk-trust-skin-sync">
:root {
  --bg: #f4f7fd;
  --card: #ffffff;
  --ink: #0c1b3a;
  --muted: #475b7c;
  --border: #d7e3f6;
  --accent: #1d4ed8;
  --blue-bg: #e8f0fe;
  --blue-fg: #1e3a8a;
  --slate-bg: #f1f5fd;
  --slate-fg: #334155;
}
body { background: #f4f7fd !important; color: #0c1b3a !important; }
.brand-dot { background: linear-gradient(135deg, #1d4ed8, #f59e0b) !important; border-radius: 6px !important; }
.meta-pills { display: none !important; }
.hero, .exec-banner, .card, .kpi, .section, .model-card, .lang-switch, .exec-method-strip {
  border-radius: 8px !important;
}
.hero {
  background: linear-gradient(120deg, #081b46 0%, #133882 58%, #1d4ed8 100%) !important;
  color: #ffffff !important;
  border: 1px solid #1e3a8a !important;
  border-top: 3px solid #f59e0b !important;
  box-shadow: 0 12px 30px rgba(13, 38, 92, 0.16) !important;
}
.hero h1 { color: #ffffff !important; }
.hero .brand-eyebrow { color: #fbbf24 !important; }
.hero .subtitle { color: #cbd5e1 !important; }
.exec-banner {
  background: #ffffff !important;
  border: 1px solid #d7e3f6 !important;
  border-left: 4px solid #1d4ed8 !important;
  box-shadow: 0 6px 20px rgba(13, 38, 92, 0.05) !important;
}
.exec-grid { grid-template-columns: 1fr !important; gap: 10px !important; }
.exec-grid > * {
  border: 1px solid #d7e3f6 !important;
  border-left: 4px solid #1d4ed8 !important;
  background: #ffffff !important;
  border-radius: 8px !important;
  box-shadow: 0 6px 18px rgba(13, 38, 92, 0.05) !important;
}
.exec-ok {
  background: linear-gradient(135deg, #eff5ff 0%, #ffffff 65%, #fffbeb 100%) !important;
  border-color: #c7d7f4 !important;
  border-left-color: #1d4ed8 !important;
}
.exec-method-strip { background: #f2f6ff !important; border-color: #d7e3f6 !important; }
.lang-switch { border-color: rgba(255,255,255,0.28) !important; background: rgba(255,255,255,0.12) !important; }
.lang-btn.active { background: #f59e0b !important; color: #07193f !important; font-weight: 700 !important; }
</style>`
  }
  return ''
}

function rewriteReportBrand(html: string, brand: string, skinId: string): string {
  let out = html
  if (skinId === '02') {
    out = out
      .replace(/<div class="meta-pills">[\s\S]*?<\/div>/gi, '')
      .replace(/v3-5d-[A-Za-z0-9-]+/g, 'cm-bench-latest')
      .replace(/20261211-anchors[A-Za-z0-9+_-]*/g, 'cm-seed-rolling')
      .replace(/v5-long-horizon-[A-Za-z0-9-]+/g, 'cm-suite-current')
      .replace(/TK-Index/g, 'CM-Score')
      .replace(/\bTK\s+(\d+(?:\.\d+)?)\b/g, 'CM $1')
  } else if (skinId === '03') {
    out = out
      .replace(/<div class="meta-pills">[\s\S]*?<\/div>/gi, '')
      .replace(/v3-5d-[A-Za-z0-9-]+/g, 'ent-audit-current')
      .replace(/20261211-anchors[A-Za-z0-9+_-]*/g, 'ent-baseline-current')
      .replace(/v5-long-horizon-[A-Za-z0-9-]+/g, 'ent-spec-current')
      .replace(/TK-Index/g, '合规指数')
      .replace(/\bTK\s+(\d+(?:\.\d+)?)\b/g, '指数 $1')
      .replace(/0 套壳/g, '0 异常替换')
  }
  if (!brand || brand === 'TokenKey') return out
  return out
    .replace(/TokenKey Observatory/g, `${brand} Observatory`)
    .replace(/TokenKey 独立模型质量与真伪观测站/g, `${brand} 独立模型质量与真伪观测站`)
    .replace(/TokenKey 线上实测/g, `${brand} 线上实测`)
    .replace(/TokenKey Production/g, `${brand} Production`)
    .replace(/TokenKey 20x Samples/g, `${brand} 20x Samples`)
    .replace(/TokenKey 20x 采样点/g, `${brand} 20x 采样点`)
    .replace(/TokenKey/gi, brand)
}

/**
 * Reads the active SPA document's CSP script nonce (if present) and attaches it
 * to executable `<script>` tags inside a same-origin `:srcdoc` trust report HTML
 * document. Because `:srcdoc` iframes inherit the parent document's strict
 * `script-src 'self' 'nonce-...'` CSP, omitting the nonce silently blocks all
 * interactive report scripts (ZH/EN toggle, vendor filters, search, efficiency charts).
 *
 * When the active host sets `data-tk-skin` (`04`/`02`/`03`), also synchronizes
 * the embedded report's CSS variables, corners, brand copy (zero cross-brand
 * leakage), and default language to match the active console facade.
 */
export function prepareTrustReportSrcdoc(html: string): string {
  if (!html || typeof document === 'undefined') return html

  let output = html
  const skinId = (document.documentElement.dataset.tkSkin || '').trim()
  if (skinId) {
    const hostname = typeof window !== 'undefined' ? window.location.hostname : ''
    const brand = resolveChromeBrand(hostname, 'TokenKey')
    let preferredLocale = ''
    try {
      preferredLocale = (window.localStorage.getItem('tokenkey_locale') || '').toLowerCase()
    } catch {
      preferredLocale = ''
    }

    // For 2C (CallModel) and 3C (Enterprise AI Gateway), compile real Observatory rows
    // into 100% distinct zero-correlation UIs (Developer Velocity Radar / Domestic Compliance Bulletin).
    let compiledPolymorphic = false
    if (skinId === '02' || skinId === '03') {
      const parsedRows = parseObservatoryRows(html)
      if (parsedRows.length >= 5) {
        output =
          skinId === '02'
            ? buildCallModelRadarHtml(
                parsedRows,
                brand,
                preferredLocale.startsWith('zh') ? 'zh' : 'en',
              )
            : buildCnComplianceBulletinHtml(parsedRows, brand)
        compiledPolymorphic = true
      }
    }

    if (!compiledPolymorphic) {
      if (brand !== 'TokenKey' || skinId === '02' || skinId === '03') {
        output = rewriteReportBrand(output, brand, skinId)
      }

      const skinStyle = buildSkinSyncStyle(skinId)
      if (skinStyle) {
        output = /<\/head>/i.test(output)
          ? output.replace(/<\/head>/i, `${skinStyle}\n</head>`)
          : `${skinStyle}\n${output}`
      }

      if (preferredLocale.startsWith('en')) {
        const langScript = `<script>(function(){function s(){var b=document.querySelector('.lang-btn[data-lang="en"]');if(b){b.click();}}if(document.readyState==='loading'){document.addEventListener('DOMContentLoaded',s);}else{s();}})();</script>`
        output = /<\/body>/i.test(output)
          ? output.replace(/<\/body>/i, `${langScript}\n</body>`)
          : `${output}\n${langScript}`
      }
    }
  }

  const hostScript = document.querySelector<HTMLScriptElement>('script[nonce]')
  const nonce = (hostScript?.nonce || hostScript?.getAttribute('nonce') || '').trim()
  if (!nonce || !/^[A-Za-z0-9+/=_-]+$/.test(nonce)) return output

  return output.replace(/<script(\b[^>]*)>/gi, (full, attrs: string = '') => {
    if (/\bnonce\s*=/i.test(attrs)) return full
    if (/\btype\s*=\s*["']application\/json["']/i.test(attrs)) return full
    return `<script nonce="${nonce}"${attrs}>`
  })
}

/**
 * Keeps same-origin `:srcdoc` Trust & Eval Report iframes sized seamlessly to
 * their rendered document height while falling back to zoom-compensated
 * viewport flex-fill while loading, in JSDOM tests (`scrollHeight === 0`), or
 * when zoomed out beyond the report's natural content height.
 */
export function useTkTrustReportIframe(options: UseTkTrustReportIframeOptions) {
  const iframeRef = ref<HTMLIFrameElement | null>(null)
  const iframeHeightPx = ref(0)
  let resizeObserver: ResizeObserver | null = null

  function disconnectObserver() {
    if (resizeObserver) {
      try {
        resizeObserver.disconnect()
      } catch {
        // Ignore teardown errors on detached frames or JSDOM mocks.
      }
      resizeObserver = null
    }
  }

  function measureIframeHeight() {
    try {
      const doc = iframeRef.value?.contentDocument
      const docEl = doc?.documentElement
      if (!docEl) return
      const scrollHeight = Math.max(docEl.scrollHeight ?? 0, doc?.body?.scrollHeight ?? 0)
      if (scrollHeight > 0 && Math.abs(scrollHeight - iframeHeightPx.value) > 1) {
        iframeHeightPx.value = scrollHeight
      }
    } catch {
      // Guard against JSDOM or detached iframe contentDocument access.
    }
  }

  function handleIframeLoad() {
    disconnectObserver()
    measureIframeHeight()
    try {
      const docEl = iframeRef.value?.contentDocument?.documentElement
      const frameWin = iframeRef.value?.contentWindow as
        | (Window & { ResizeObserver?: typeof ResizeObserver })
        | null
      const ObserverCtor =
        typeof ResizeObserver !== 'undefined' ? ResizeObserver : frameWin?.ResizeObserver
      if (docEl && ObserverCtor) {
        resizeObserver = new ObserverCtor(() => {
          measureIframeHeight()
        })
        resizeObserver.observe(docEl)
      }
    } catch {
      // ResizeObserver is optional in JSDOM / non-browser test environments.
    }
  }

  function resetIframeHeight() {
    disconnectObserver()
    iframeHeightPx.value = 0
  }

  const iframeStyle = computed<Record<string, string>>(() => {
    const style: Record<string, string> = {
      flex: '1 1 auto',
      minHeight: options.minHeightCss,
    }
    if (iframeHeightPx.value > 0) {
      style.height = `${iframeHeightPx.value}px`
    }
    return style
  })

  onBeforeUnmount(() => {
    disconnectObserver()
  })

  return {
    iframeRef,
    iframeHeightPx,
    iframeStyle,
    handleIframeLoad,
    resetIframeHeight,
  }
}
