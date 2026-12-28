import { afterEach, describe, expect, it, vi } from 'vitest'
import { prepareTrustReportSrcdoc } from '../useTkTrustReportIframe'

const SAMPLE_REPORT = `<!DOCTYPE html>
<html>
<head><title>TokenKey Model Quality Report</title></head>
<body>
  <span class="brand-name">TokenKey Observatory</span>
  <span data-zh="TokenKey 独立模型质量与真伪观测站" data-en="TokenKey Independent Quality">TokenKey 独立模型质量与真伪观测站</span>
  <span data-zh="TokenKey 线上实测">TokenKey 线上实测</span>
  <div class="meta-pills"><span>Run: v3-5d-20261211-104738</span><span>Seed: 20261211-anchors</span></div>
  <div>V4 物理与工程六赛道 / TK-Index</div>
  <div>TK 1454.6 · 0 套壳</div>
  <button type="button" class="lang-btn" data-lang="en">EN</button>
  <script>console.log('ok')</script>
</body>
</html>`

describe('prepareTrustReportSrcdoc skin & brand alignment', () => {
  const originalLocation = window.location

  afterEach(() => {
    delete document.documentElement.dataset.tkSkin
    document.head.querySelectorAll('script[nonce]').forEach((el) => el.remove())
    window.localStorage.removeItem('tokenkey_locale')
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: originalLocation,
    })
    vi.restoreAllMocks()
  })

  it('leaves srcdoc completely untouched when data-tk-skin is not set', () => {
    expect(prepareTrustReportSrcdoc(SAMPLE_REPORT)).toBe(SAMPLE_REPORT)
  })

  it('rewrites brand copy, injects skin 02 CSS, and auto-clicks EN when locale is en on app.callmodel.io', () => {
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: { ...originalLocation, hostname: 'app.callmodel.io' },
    })
    document.documentElement.dataset.tkSkin = '02'
    window.localStorage.setItem('tokenkey_locale', 'en')

    const s = document.createElement('script')
    s.setAttribute('nonce', 'test-nonce-123')
    document.head.appendChild(s)

    const out = prepareTrustReportSrcdoc(SAMPLE_REPORT)
    expect(out).toContain('id="tk-trust-skin-sync"')
    expect(out).toContain('#0b2229')
    expect(out).toContain('CallModel Observatory')
    expect(out).toContain('CallModel 独立模型质量与真伪观测站')
    expect(out).toContain('CM-Score')
    expect(out).toContain('CM 1454.6')
    expect(out).not.toMatch(/tokenkey/i)
    expect(out).not.toMatch(/TK-Index|\bTK\s+1454\.6/)
    expect(out).not.toContain('v3-5d-20261211')
    expect(out).toContain('.lang-btn[data-lang="en"]')
    expect(out).toContain('<script nonce="test-nonce-123">')
  })

  it('rewrites brand copy to Enterprise AI Gateway and injects Riviera Sapphire 03 CSS on api.galaxywaveai.com', () => {
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: { ...originalLocation, hostname: 'api.galaxywaveai.com' },
    })
    document.documentElement.dataset.tkSkin = '03'
    window.localStorage.setItem('tokenkey_locale', 'zh')

    const out = prepareTrustReportSrcdoc(SAMPLE_REPORT)
    expect(out).toContain('id="tk-trust-skin-sync"')
    expect(out).toContain('#f4f7fd')
    expect(out).toContain('#1d4ed8')
    expect(out).toContain('#081b46')
    expect(out).toContain('Enterprise AI Gateway Observatory')
    expect(out).toContain('合规指数')
    expect(out).toContain('指数 1454.6')
    expect(out).toContain('0 异常替换')
    expect(out).not.toMatch(/tokenkey/i)
    expect(out).not.toMatch(/TK-Index|\bTK\s+1454\.6/)
    expect(out).not.toContain('v3-5d-20261211')
    expect(out).not.toContain('.lang-btn[data-lang="en"]')
  })

  const REAL_ROWS_SAMPLE = `<!DOCTYPE html><html><head><title>TokenKey Observatory</title></head><body>
    <section id="sec-overview"><table><tbody>
      <tr data-vendor="Anthropic"><td class="col-model"><span class="model-name">claude-fable-5-2</span><span class="proto-tag">Messages</span></td><td><strong>89.8%</strong><span class="pill">TK-Index 1454.6</span><span class="chip chip-ok">AR:95%</span><span class="chip chip-ok">OP:100%</span><span class="chip chip-ok">SE:100%</span></td><td><span class="lm-tok">786.4K</span><span class="lm-cost">$31.58</span><span class="lm-time">99.0m</span></td><td><span>TTFT 124.22s</span><span>166.6 tok/s</span></td><td><span class="badge badge-emerald">✓ 加密验真</span></td></tr>
      <tr data-vendor="OpenAI"><td class="col-model"><span class="model-name">gpt-6.3-astra</span><span class="proto-tag">Responses</span></td><td><strong>88.4%</strong><span class="pill">TK-Index 1431.6</span><span class="chip chip-ok">AR:90%</span><span class="chip chip-ok">OP:92%</span><span class="chip chip-ok">SE:95%</span></td><td><span class="lm-tok">540.0K</span><span class="lm-cost">$18.20</span><span class="lm-time">62.0m</span></td><td><span>TTFT 18.40s</span><span>112.4 tok/s</span></td><td><span class="badge badge-emerald">✓ 加密验真</span></td></tr>
      <tr data-vendor="Google"><td class="col-model"><span class="model-name">gemini-4-carbon</span><span class="proto-tag">Gemini</span></td><td><strong>88.2%</strong><span class="pill">TK-Index 1428.5</span><span class="chip chip-ok">AR:95%</span><span class="chip chip-ok">OP:88%</span><span class="chip chip-ok">SE:90%</span></td><td><span class="lm-tok">480.0K</span><span class="lm-cost">$9.60</span><span class="lm-time">45.0m</span></td><td><span>TTFT 22.10s</span><span>98.2 tok/s</span></td><td><span class="badge badge-emerald">✓ 思考完整</span></td></tr>
      <tr data-vendor="Domestic"><td class="col-model"><span class="model-name">qwen4-max</span><span class="proto-tag">Chat</span></td><td><strong>73.9%</strong><span class="pill">TK-Index 1197.0</span><span class="chip chip-ok">AR:90%</span><span class="chip chip-ok">OP:100%</span><span class="chip chip-ok">SE:90%</span></td><td><span class="lm-tok">537.8K</span><span class="lm-cost">$2.43</span><span class="lm-time">57.7m</span></td><td><span>TTFT 1.36s</span><span>82.4 tok/s</span></td><td><span class="badge badge-emerald">✓ 思考完整</span></td></tr>
      <tr data-vendor="Domestic"><td class="col-model"><span class="model-name">deepseek-v4.1-flash-1214</span><span class="proto-tag">Chat</span></td><td><strong>72.3%</strong><span class="pill">TK-Index 1171.3</span><span class="chip chip-ok">AR:88%</span><span class="chip chip-ok">OP:85%</span><span class="chip chip-ok">SE:82%</span></td><td><span class="lm-tok">412.0K</span><span class="lm-cost">$1.10</span><span class="lm-time">28.0m</span></td><td><span>TTFT 0.94s</span><span>142.8 tok/s</span></td><td><span class="badge badge-emerald">✓ 思考完整</span></td></tr>
      <tr data-vendor="Image"><td class="col-model"><span class="model-name">gpt-image-2</span><span class="proto-tag">Images</span></td><td><strong>100.0%</strong></td><td></td><td></td><td></td></tr>
    </tbody></table></section>
  </body></html>`

  it('compiles 2C (02) into a zero-correlation CallModel Developer Velocity Radar with nonce and no TK fingerprints', () => {
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: { ...originalLocation, hostname: 'app.callmodel.io' },
    })
    document.documentElement.dataset.tkSkin = '02'
    window.localStorage.setItem('tokenkey_locale', 'en')

    const s = document.createElement('script')
    s.setAttribute('nonce', 'radar-nonce-99')
    document.head.appendChild(s)

    const out = prepareTrustReportSrcdoc(REAL_ROWS_SAMPLE)
    expect(out).toContain('data-cm-radar="true"')
    expect(out).toContain('Live Routing Velocity')
    expect(out).toContain('166.6')
    expect(out).toContain('0.94s')
    expect(out).toContain('<script nonce="radar-nonce-99">')
    expect(out).not.toMatch(/onclick=/i)
    expect(out).not.toContain('1454.6')
    expect(out).not.toContain('20x JSD')
    expect(out).not.toContain('5-Dimension')
    expect(out).not.toContain('TK-Index')
    expect(out).not.toMatch(/tokenkey/i)
  })

  it('compiles 3C (03) into a domestic-only Enterprise Compliance Bulletin excluding Claude/GPT/Gemini', () => {
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: { ...originalLocation, hostname: 'api.galaxywaveai.com' },
    })
    document.documentElement.dataset.tkSkin = '03'
    window.localStorage.setItem('tokenkey_locale', 'zh')

    const out = prepareTrustReportSrcdoc(REAL_ROWS_SAMPLE)
    expect(out).toContain('data-gw-audit="true"')
    expect(out).toContain('GW-SLA-2026Q4')
    expect(out).toContain('qwen4-max')
    expect(out).toContain('deepseek-v4.1-flash-1214')
    expect(out).not.toMatch(/onclick=/i)
    expect(out).not.toContain('claude-fable-5-2')
    expect(out).not.toContain('gpt-6.3-astra')
    expect(out).not.toContain('gemini-4-carbon')
    expect(out).not.toContain('1454.6')
    expect(out).not.toContain('20x JSD')
    expect(out).not.toMatch(/tokenkey/i)
  })
})
