/**
 * Client-side 5-skin preview renderer & catalog model hydration helpers for
 * Admin Model Launch Email Studio (mirrors backend/internal/service/model_launch_email_tk.go).
 */

import type { PublicCatalogModel } from '@/api/pricing'
import type {
  ModelLaunchCardItem,
  ModelLaunchEmailDraft,
  ModelLaunchEmailSkin
} from '@/api/admin/tk/modelLaunchEmails'

export const DEFAULT_MODEL_LAUNCH_SKINS: ModelLaunchEmailSkin[] = [
  {
    id: '00',
    code: 'current_teal',
    name_zh: '00 · 现网清爽青绿（过渡默认）',
    name_en: '00 · Current Site Teal',
    benchmark_note: 'TokenKey / CallModel 现网同色系（#14B8A6 清透青绿 + 纯白卡片）',
    canvas_bg: '#F3F8F7',
    card_bg: '#FFFFFF',
    border: '#D7EAE6',
    ink: '#0F172A',
    sub_ink: '#475569',
    muted: '#64748B',
    primary: '#0D9488',
    primary_ink: '#FFFFFF',
    accent: '#0284C7',
    pill_bg: '#CCFBF1',
    pill_text: '#0F766E',
    price_card_bg: '#F0FDFA',
    code_bg: '#F8FAFC',
    banner_bg: '#E6FAF6'
  },
  {
    id: '01',
    code: 'aurora_coral',
    name_zh: '01 · 晨曦策展厅（暖乳白 × 朱砂珊瑚橙）',
    name_en: '01 · Aurora Atelier (Cream × Coral)',
    benchmark_note: 'Anthropic Claude / Airbnb Editorial 买手店暖乳白画册风',
    canvas_bg: '#FAF7F2',
    card_bg: '#FFFFFF',
    border: '#EFE6DA',
    ink: '#1C1917',
    sub_ink: '#57534E',
    muted: '#78716C',
    primary: '#FF5232',
    primary_ink: '#FFFFFF',
    accent: '#0D9488',
    pill_bg: '#FFF1EE',
    pill_text: '#C83218',
    price_card_bg: '#FFFDF9',
    code_bg: '#FAF6F0',
    banner_bg: '#FFF4EE'
  },
  {
    id: '02',
    code: 'sky_robin',
    name_zh: '02 · 晴空领航台（清透白 × 知更鸟青）',
    name_en: '02 · Sky Navigator (White × Robin Teal)',
    benchmark_note: 'Deel / Otta / 现代云原生 SaaS 清爽门户名片风',
    canvas_bg: '#F0F7F9',
    card_bg: '#FFFFFF',
    border: '#DCECEF',
    ink: '#0F1E2E',
    sub_ink: '#4B637A',
    muted: '#647D94',
    primary: '#00969E',
    primary_ink: '#FFFFFF',
    accent: '#FF6B35',
    pill_bg: '#E6F7F8',
    pill_text: '#00767D',
    price_card_bg: '#F7FCFD',
    code_bg: '#F4F9FB',
    banner_bg: '#E8F6F8'
  },
  {
    id: '04',
    code: 'daylight_iris',
    name_zh: '04 · 日光浮岛集（日光奶霜 × 电光鸢尾紫）',
    name_en: '04 · Daylight Bento (Milk × Iris Violet)',
    benchmark_note: 'Stripe / Linear Light / Cloudwise 浅色高对比 Bento 参数卡风',
    canvas_bg: '#F8F7FC',
    card_bg: '#FFFFFF',
    border: '#E5E0F5',
    ink: '#18152E',
    sub_ink: '#524D70',
    muted: '#6E688F',
    primary: '#5B3DF5',
    primary_ink: '#FFFFFF',
    accent: '#E11D48',
    pill_bg: '#EFEAFE',
    pill_text: '#4A2CD9',
    price_card_bg: '#FBFAFF',
    code_bg: '#F5F4FB',
    banner_bg: '#F1EDFE'
  },
  {
    id: '05',
    code: 'riviera_sapphire',
    name_zh: '05 · 蔚蓝礼宾台（珍珠白 × 宝石蓝活力橘）',
    name_en: '05 · Riviera Concierge (Pearl × Sapphire)',
    benchmark_note: 'Ramp / Together AI Light 金融级旗舰礼宾与活力价格撞色风',
    canvas_bg: '#F2F6FC',
    card_bg: '#FFFFFF',
    border: '#DCE5F4',
    ink: '#0F1B33',
    sub_ink: '#475878',
    muted: '#64748B',
    primary: '#1D4ED8',
    primary_ink: '#FFFFFF',
    accent: '#EA580C',
    pill_bg: '#E8F0FE',
    pill_text: '#1E40AF',
    price_card_bg: '#F8FAFF',
    code_bg: '#F4F7FC',
    banner_bg: '#EAF1FE'
  }
]

export function escapeEmailHtml(raw: string): string {
  return String(raw ?? '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

export function formatUsdPer1M(per1k?: number): string {
  if (typeof per1k !== 'number' || !Number.isFinite(per1k) || per1k < 0) return '—'
  const per1m = per1k * 1000
  if (per1m === 0) return '$0.00'
  if (per1m < 0.1) return `$${per1m.toFixed(3).replace(/0+$/, '').replace(/\.$/, '.00')}`
  return `$${per1m.toFixed(2)}`
}

export function formatCompactTokens(tokens?: number, suffix = ''): string {
  if (typeof tokens !== 'number' || !Number.isFinite(tokens) || tokens <= 0) return ''
  if (tokens >= 1_000_000) {
    const m = tokens / 1_000_000
    const label = Number.isInteger(m) ? `${m}M` : `${m.toFixed(1)}M`
    return suffix ? `${label} ${suffix}` : label
  }
  const k = Math.round(tokens / 1000)
  return suffix ? `${k}K ${suffix}` : `${k}K`
}

const VENDOR_LABELS: Record<string, string> = {
  openai: 'OpenAI',
  anthropic: 'Anthropic',
  google: 'Google DeepMind',
  gemini: 'Google DeepMind',
  minimax: 'MiniMax',
  deepseek: 'DeepSeek',
  qwen: 'Qwen',
  alibaba: 'Qwen',
  xai: 'xAI',
  grok: 'xAI',
  zhipu: 'Zhipu GLM',
  moonshot: 'Moonshot Kimi',
  kimi: 'Moonshot Kimi'
}

export function prettifyModelDisplayName(modelId: string): string {
  const id = (modelId || '').trim()
  if (!id) return ''
  const lower = id.toLowerCase()
  if (lower === 'minimax-m4') return 'MiniMax-M4'
  if (lower === 'gpt-6.3-astra') return 'GPT-6.3-Astra'
  return id
    .split('-')
    .map((part) => {
      if (/^(gpt|glm|o\d|m\d+)$/i.test(part)) return part.toUpperCase()
      return part.charAt(0).toUpperCase() + part.slice(1)
    })
    .join('-')
}

/**
 * Auto-hydrates a rich ModelLaunchCardItem from a live `/api/v1/public/pricing` catalog entry.
 */
export function hydrateModelCardFromCatalog(
  model: PublicCatalogModel,
  locale: 'zh' | 'en' = 'zh'
): ModelLaunchCardItem {
  const input1k = model.pricing?.input_per_1k_tokens ?? 0
  const output1k = model.pricing?.output_per_1k_tokens ?? 0
  const cache1k = model.pricing?.cache_read_per_1k

  let cacheSavings = ''
  if (typeof cache1k === 'number' && input1k > 0 && cache1k < input1k) {
    const pct = Math.round((1 - cache1k / input1k) * 100)
    if (pct > 0) {
      cacheSavings = locale === 'en' ? `Save ${pct}%` : `缓存省 ${pct}%`
    }
  }

  const vendorKey = (model.vendor || '').toLowerCase()
  const vendor = VENDOR_LABELS[vendorKey] || model.vendor || 'Flagship'
  const displayName = prettifyModelDisplayName(model.model_id)
  const caps = Array.isArray(model.capabilities) ? model.capabilities : []
  const tags: string[] = [locale === 'en' ? '1:1 Full-Power' : '1:1 原厂满血']
  if (caps.includes('reasoning') || caps.includes('thinking')) {
    tags.push(locale === 'en' ? 'Deep Reasoning' : '深度思考推理')
  }
  if (caps.includes('vision') || caps.includes('multimodal')) {
    tags.push(locale === 'en' ? 'Multimodal' : '多模态理解')
  }
  if (caps.includes('tools') || caps.includes('function_calling')) {
    tags.push(locale === 'en' ? 'Tool Calling' : 'Agent 工具调用')
  }

  return {
    model_id: model.model_id,
    display_name: displayName,
    vendor,
    badge: locale === 'en' ? 'NEW · Live Now' : 'NEW · 满血新上线',
    summary:
      locale === 'en'
        ? `${displayName} is now available on the 1:1 full-power gateway with your existing API key and base URL.`
        : `${displayName} 现已通过 1:1 满血直连通道上线，沿用现有 Base URL 与 API Key 即可零改造调用。`,
    input_per_1m: formatUsdPer1M(input1k),
    output_per_1m: formatUsdPer1M(output1k),
    cache_read_per_1m: typeof cache1k === 'number' ? formatUsdPer1M(cache1k) : '',
    cache_savings_label: cacheSavings,
    context_window_label: formatCompactTokens(model.context_window, 'Context'),
    max_output_label: formatCompactTokens(model.max_output_tokens, 'Max Output'),
    tags: tags.slice(0, 3)
  }
}

export function resolveBrandNameClient(
  brandChoice: string,
  configuredSiteName: string,
  origin: string
): string {
  const b = (brandChoice || '').trim().toLowerCase()
  if (b === 'tokenkey') return 'TokenKey'
  if (b === 'callmodel') return 'CallModel'
  const lowerOrigin = (origin || '').toLowerCase()
  if (lowerOrigin.includes('galaxywaveai') || lowerOrigin.includes('callmodel')) return 'CallModel'
  if (lowerOrigin.includes('tokenkey')) return 'TokenKey'
  return (configuredSiteName || '').trim() || 'TokenKey'
}

export function renderModelLaunchEmailPreviewClient(
  draft: ModelLaunchEmailDraft,
  skins: ModelLaunchEmailSkin[],
  siteName: string,
  origin: string
): { subject: string; html: string; byteLength: number } {
  const list = skins.length > 0 ? skins : DEFAULT_MODEL_LAUNCH_SKINS
  const skin =
    list.find((s) => s.id === draft.skin_id || s.code === draft.skin_id) || list[0]
  const isEn = draft.locale === 'en'
  const brandName = resolveBrandNameClient(draft.brand, siteName, origin)
  const models = (draft.models || []).slice(0, 3)
  const joinedNames =
    models.map((m) => (m.display_name || m.model_id || '').trim()).filter(Boolean).join(' & ') ||
    'New Flagship Model'

  let subject = (draft.subject || '').trim()
  if (!subject) {
    subject = isEn
      ? `[${brandName}] ${joinedNames} is now live on the gateway`
      : `[${brandName}] ${joinedNames} 现已上线：1:1 满血直连即刻可用`
  } else if (!subject.startsWith('[')) {
    subject = `[${brandName}] ${subject}`
  }

  const eyebrow =
    (draft.eyebrow || '').trim() ||
    (isEn ? 'NEW MODEL RELEASE · LIVE IN CONSOLE' : 'NEW MODEL RELEASE · 新模型已上线')
  const headline =
    (draft.headline || '').trim() ||
    (isEn ? `${joinedNames} has landed.` : `${joinedNames} 现已满血登陆工作台。`)
  const intro =
    (draft.intro || '').trim() ||
    (isEn
      ? 'Available immediately with your existing API key and endpoint — zero SDK changes required.'
      : '现已通过 1:1 满血通道正式开放，沿用您现有的 Base URL 与 API Key，改一行模型名即可零配置调用。')
  const ctaLabel =
    (draft.cta_label || '').trim() ||
    (isEn ? 'Open Model Marketplace →' : '前往模型广场与工作台体验 →')
  const rawCta = (draft.cta_url || '').trim()
  const ctaUrl =
    /^https?:\/\//i.test(rawCta) ? rawCta : `${origin || 'https://tokenkey.dev'}/models`
  const tagline = isEn ? '1:1 Verified Full-Power AI Gateway' : '1:1 满血旗舰模型直通工作台'

  const metrics = (draft.metrics || []).filter((m) => (m.value || '').trim()).slice(0, 4)
  const metricsHtml =
    metrics.length > 0
      ? `<tr><td style="padding:10px 28px 12px 28px;">
          <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="background-color:${skin.price_card_bg};border:1px solid ${skin.border};border-radius:14px;"><tr>
            ${metrics
              .map(
                (m, idx) => `<td width="${Math.floor(100 / metrics.length)}%" align="center" valign="top" style="padding:14px 8px;${
                  idx < metrics.length - 1 ? `border-right:1px solid ${skin.border};` : ''
                }">
                  <div style="font-size:19px;font-weight:800;color:${skin.primary};line-height:1.2;">${escapeEmailHtml(m.value)}</div>
                  <div style="margin-top:4px;font-size:11px;font-weight:700;color:${skin.ink};">${escapeEmailHtml(m.label)}</div>
                  ${m.sub ? `<div style="margin-top:2px;font-size:10px;color:${skin.muted};">${escapeEmailHtml(m.sub)}</div>` : ''}
                </td>`
              )
              .join('')}
          </tr></table>
        </td></tr>`
      : ''

  const lblInput = isEn ? 'Input / 1M tokens' : '输入价格 / 1M'
  const lblOutput = isEn ? 'Output / 1M tokens' : '输出价格 / 1M'
  const lblCache = isEn ? 'Cache Read / 1M' : '缓存读取 / 1M'
  const lblModelID = isEn ? 'Model ID' : '调用模型 ID'

  const modelsHtml = models
    .map((m) => {
      const disp = (m.display_name || m.model_id || '').trim()
      const specs = [m.context_window_label, m.max_output_label].map((s) => (s || '').trim()).filter(Boolean)
      const tags = (m.tags || []).map((t) => (t || '').trim()).filter(Boolean).slice(0, 4)
      return `<tr><td style="padding:10px 28px;">
        <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="background-color:${skin.card_bg};border:1.5px solid ${skin.border};border-radius:16px;padding:18px 20px;">
          <tr><td>
            <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0"><tr>
              <td>
                <span style="font-size:18px;font-weight:800;color:${skin.ink};">${escapeEmailHtml(disp)}</span>
                ${m.vendor ? `<span style="margin-left:8px;font-size:12px;font-weight:600;color:${skin.muted};">· ${escapeEmailHtml(m.vendor)}</span>` : ''}
              </td>
              ${m.badge ? `<td align="right"><span style="display:inline-block;background-color:${skin.pill_bg};color:${skin.pill_text};font-size:11px;font-weight:700;padding:4px 10px;border-radius:999px;">${escapeEmailHtml(m.badge)}</span></td>` : ''}
            </tr></table>
            ${m.summary ? `<p style="margin:10px 0 12px 0;font-size:13px;line-height:1.65;color:${skin.sub_ink};">${escapeEmailHtml(m.summary)}</p>` : ''}
            <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="background-color:${skin.price_card_bg};border:1px solid ${skin.border};border-radius:12px;margin-bottom:12px;"><tr>
              <td width="33%" style="padding:11px 12px;border-right:1px solid ${skin.border};">
                <div style="font-size:11px;color:${skin.muted};">${lblInput}</div>
                <div style="margin-top:3px;font-size:16px;font-weight:800;color:${skin.ink};">${escapeEmailHtml(m.input_per_1m || '—')}</div>
              </td>
              <td width="33%" style="padding:11px 12px;border-right:1px solid ${skin.border};">
                <div style="font-size:11px;color:${skin.muted};">${lblOutput}</div>
                <div style="margin-top:3px;font-size:16px;font-weight:800;color:${skin.ink};">${escapeEmailHtml(m.output_per_1m || '—')}</div>
              </td>
              <td width="34%" style="padding:11px 12px;">
                <div style="font-size:11px;color:${skin.muted};">${lblCache}</div>
                <div style="margin-top:3px;font-size:16px;font-weight:800;color:${skin.accent};">${escapeEmailHtml(m.cache_read_per_1m || '—')}${
                  m.cache_savings_label
                    ? ` <span style="font-size:11px;font-weight:700;">(${escapeEmailHtml(m.cache_savings_label)})</span>`
                    : ''
                }</div>
              </td>
            </tr></table>
            <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0"><tr>
              <td style="font-size:12px;color:${skin.sub_ink};">
                <span style="color:${skin.muted};">${lblModelID}: </span>
                <code style="background-color:${skin.code_bg};border:1px solid ${skin.border};border-radius:6px;padding:3px 8px;font-family:'SFMono-Regular',Consolas,Menlo,monospace;font-size:12px;font-weight:700;color:${skin.primary};">${escapeEmailHtml(m.model_id)}</code>
              </td>
              ${specs.length ? `<td align="right" style="font-size:11px;font-weight:600;color:${skin.muted};">${escapeEmailHtml(specs.join(' · '))}</td>` : ''}
            </tr></table>
            ${
              tags.length
                ? `<div style="margin-top:10px;">${tags
                    .map(
                      (t) =>
                        `<span style="display:inline-block;margin:2px 6px 2px 0;padding:3px 9px;background-color:${skin.code_bg};border:1px solid ${skin.border};border-radius:999px;font-size:11px;color:${skin.sub_ink};">${escapeEmailHtml(t)}</span>`
                    )
                    .join('')}</div>`
                : ''
            }
          </td></tr>
        </table>
      </td></tr>`
    })
    .join('')

  const quickstartHtml = (draft.quickstart_note || '').trim()
    ? `<tr><td style="padding:8px 28px 6px 28px;">
        <div style="background-color:${skin.code_bg};border:1px solid ${skin.border};border-radius:12px;padding:12px 15px;font-size:12px;line-height:1.65;color:${skin.sub_ink};">
          <strong style="color:${skin.ink};">⚡ ${isEn ? '10-Second Zero-Code Switch:' : '10 秒零改造接入：'}</strong> ${escapeEmailHtml(draft.quickstart_note)}
        </div>
      </td></tr>`
    : ''

  const footerText = isEn
    ? `You are receiving this product update because you hold an active account on ${escapeEmailHtml(brandName)}. <a href="#unsubscribe-preview" style="color:${skin.sub_ink};text-decoration:underline;">Unsubscribe from model release updates</a>.`
    : `您收到此邮件是因为您在 ${escapeEmailHtml(brandName)} 拥有有效开发者账户（仅重要旗舰模型上新时发送）。 如不希望继续接收新模型上线通知，可随时 <a href="#unsubscribe-preview" style="color:${skin.sub_ink};text-decoration:underline;">一键退订此类产品通知</a>。`

  const html = `<!doctype html><html lang="${isEn ? 'en' : 'zh-CN'}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="color-scheme" content="light only"><title>${escapeEmailHtml(subject)}</title></head><body style="margin:0;padding:0;background-color:${skin.canvas_bg};color:${skin.ink};font-family:-apple-system,BlinkMacSystemFont,'Segoe UI','PingFang SC','Hiragino Sans GB','Microsoft YaHei',sans-serif;-webkit-font-smoothing:antialiased;">
  <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="background-color:${skin.canvas_bg};padding:24px 12px;"><tr><td align="center">
    <table role="presentation" width="600" cellpadding="0" cellspacing="0" border="0" style="width:100%;max-width:600px;background-color:${skin.card_bg};border:1px solid ${skin.border};border-radius:20px;overflow:hidden;box-shadow:0 10px 30px rgba(15,23,42,0.05);">
      <tr><td style="background-color:${skin.banner_bg};border-bottom:1px solid ${skin.border};padding:18px 28px;">
        <table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0"><tr>
          <td style="font-size:17px;font-weight:800;letter-spacing:-0.02em;color:${skin.ink};"><span style="display:inline-block;width:10px;height:10px;border-radius:99px;background-color:${skin.primary};margin-right:8px;vertical-align:middle;"></span>${escapeEmailHtml(brandName)}</td>
          <td align="right" style="font-size:12px;font-weight:600;color:${skin.pill_text};">${escapeEmailHtml(tagline)}</td>
        </tr></table>
      </td></tr>
      <tr><td style="padding:28px 28px 12px 28px;">
        <div style="display:inline-block;background-color:${skin.pill_bg};color:${skin.pill_text};font-size:11px;font-weight:700;letter-spacing:0.06em;padding:5px 11px;border-radius:999px;text-transform:uppercase;">${escapeEmailHtml(eyebrow)}</div>
        <h1 style="margin:14px 0 10px 0;font-size:26px;line-height:1.28;font-weight:800;letter-spacing:-0.02em;color:${skin.ink};">${escapeEmailHtml(headline)}</h1>
        <p style="margin:0;font-size:14px;line-height:1.7;color:${skin.sub_ink};">${escapeEmailHtml(intro)}</p>
      </td></tr>
      ${metricsHtml}
      ${modelsHtml}
      ${quickstartHtml}
      <tr><td align="center" style="padding:18px 28px 24px 28px;">
        <a href="${escapeEmailHtml(ctaUrl)}" target="_blank" rel="noopener" style="display:inline-block;background-color:${skin.primary};color:${skin.primary_ink};text-decoration:none;font-size:14px;font-weight:700;padding:13px 28px;border-radius:999px;">${escapeEmailHtml(ctaLabel)}</a>
      </td></tr>
      <tr><td style="background-color:${skin.code_bg};border-top:1px solid ${skin.border};padding:16px 28px;font-size:11px;line-height:1.6;color:${skin.muted};text-align:center;">${footerText}</td></tr>
    </table>
  </td></tr></table></body></html>`

  const byteLength = new TextEncoder().encode(html).length
  return { subject, html, byteLength }
}
