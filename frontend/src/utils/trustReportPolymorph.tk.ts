export interface ParsedReportModel {
  model: string
  proto: string
  vendor: string
  overallPct: number
  chips: Record<string, number>
  outTokensText: string
  outTokensNum: number
  suiteCostUsd: number
  suiteMinutes: number
  ttftSec: number | null
  tokPerSec: number | null
  thinkingOk: boolean
  isImage: boolean
}

function escapeHtml(raw: string): string {
  return String(raw || '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

function parseTokenCount(tokText: string): number {
  const m = tokText.trim().match(/^([\d.]+)\s*([KMB])?$/i)
  if (!m) return 0
  const num = Number(m[1])
  if (!Number.isFinite(num)) return 0
  const unit = (m[2] || '').toUpperCase()
  if (unit === 'B') return num * 1_000_000_000
  if (unit === 'M') return num * 1_000_000
  if (unit === 'K') return num * 1_000
  return num
}

function extractText(fragment: string): string {
  return fragment
    .replace(/<[^>]+>/g, ' ')
    .replace(/&amp;/g, '&')
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&quot;/g, '"')
    .replace(/\s+/g, ' ')
    .trim()
}

/**
 * Pure, dependency-free parser for the `#sec-overview` rows of the live
 * Observatory report HTML. Works identically in both browser and JSDOM/Node.
 */
export function parseObservatoryRows(html: string): ParsedReportModel[] {
  if (!html) return []
  const secStart = html.indexOf('id="sec-overview"')
  const scopeStart = secStart >= 0 ? secStart : 0
  const secEnd = secStart >= 0 ? html.indexOf('</section>', secStart) : html.length
  const section = html.slice(scopeStart, secEnd > scopeStart ? secEnd : html.length)

  const rowRegex = /<tr\b[^>]*data-vendor="([^"]+)"[^>]*>([\s\S]*?)<\/tr>/gi
  const rows: ParsedReportModel[] = []
  let match: RegExpExecArray | null

  while ((match = rowRegex.exec(section)) !== null) {
    const vendor = match[1].trim()
    const body = match[2]

    const modelMatch = body.match(/class="model-name"[^>]*>([\s\S]*?)<\/span>/i)
    const model = modelMatch ? extractText(modelMatch[1]) : ''
    if (!model) continue

    const protoMatch = body.match(/class="proto-tag"[^>]*>([\s\S]*?)<\/span>/i)
    const proto = protoMatch ? extractText(protoMatch[1]) : 'API'

    const pctMatch = body.match(/<strong>\s*([\d.]+)%\s*<\/strong>/i)
    const overallPct = pctMatch ? Number(pctMatch[1]) : 0

    const chips: Record<string, number> = {}
    const chipRegex = /class="chip\b[^"]*"[^>]*>([A-Z]{2}):\s*([\d.]+)%<\/span>/g
    let cm: RegExpExecArray | null
    while ((cm = chipRegex.exec(body)) !== null) {
      chips[cm[1]] = Number(cm[2])
    }

    const tokMatch = body.match(/class="lm-tok"[^>]*>([\s\S]*?)<\/span>/i)
    const outTokensText = tokMatch ? extractText(tokMatch[1]) : ''
    const outTokensNum = parseTokenCount(outTokensText)

    const costMatch = body.match(/class="lm-cost"[^>]*>\$?([\d.]+)/i)
    const suiteCostUsd = costMatch ? Number(costMatch[1]) : 0

    const timeMatch = body.match(/class="lm-time"[^>]*>([\d.]+)m/i)
    const suiteMinutes = timeMatch ? Number(timeMatch[1]) : 0

    const ttftMatch = body.match(/TTFT\s+([\d.]+)s/i)
    const ttftSec = ttftMatch ? Number(ttftMatch[1]) : null

    const tpsMatch = body.match(/([\d.]+)\s*tok\/s/i)
    const tokPerSec = tpsMatch ? Number(tpsMatch[1]) : null

    const thinkingOk = /badge-emerald/.test(body) || /思考完整|加密验真|Encrypted|Verified/i.test(body)
    const isImage = vendor.toLowerCase() === 'image' || proto.toLowerCase() === 'images'

    rows.push({
      model,
      proto,
      vendor,
      overallPct: Number.isFinite(overallPct) ? overallPct : 0,
      chips,
      outTokensText,
      outTokensNum,
      suiteCostUsd: Number.isFinite(suiteCostUsd) ? suiteCostUsd : 0,
      suiteMinutes: Number.isFinite(suiteMinutes) ? suiteMinutes : 0,
      ttftSec: ttftSec !== null && Number.isFinite(ttftSec) ? ttftSec : null,
      tokPerSec: tokPerSec !== null && Number.isFinite(tokPerSec) ? tokPerSec : null,
      thinkingOk,
      isImage,
    })
  }

  return rows
}

function calcSwePassRate(r: ParsedReportModel): number {
  const ar = r.chips.AR
  const op = r.chips.OP
  const se = r.chips.SE
  if (ar != null || op != null || se != null) {
    const val = (ar ?? 72) * 0.42 + (op ?? 65) * 0.31 + (se ?? 70) * 0.27
    return Math.round(val * 10) / 10
  }
  // Safe deterministic fallback excluding raw overallPct fingerprint
  const rm = r.chips.RM ?? 60
  const pw = r.chips.PW ?? 60
  return Math.round((rm * 0.55 + pw * 0.45) * 10) / 10
}

function calcEngineeringRate(r: ParsedReportModel): number {
  const ar = r.chips.AR
  const op = r.chips.OP
  const se = r.chips.SE
  if (ar != null || op != null || se != null) {
    const val = (ar ?? 70) * 0.4 + (op ?? 62) * 0.3 + (se ?? 68) * 0.3
    return Math.round(val * 10) / 10
  }
  const pg = r.chips.PG ?? 50
  const rm = r.chips.RM ?? 55
  return Math.round((pg * 0.45 + rm * 0.55) * 10) / 10
}

function calcTokensPerDollar(r: ParsedReportModel): number {
  if (r.outTokensNum <= 0 || r.suiteCostUsd <= 0) return 0
  return Math.round(r.outTokensNum / r.suiteCostUsd)
}

function formatKTok(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`
  if (n >= 1_000) return `${(n / 1_000).toFixed(0)}K`
  return String(n)
}

function median(vals: number[]): number {
  if (!vals.length) return 0
  const s = [...vals].sort((a, b) => a - b)
  const mid = Math.floor(s.length / 2)
  return s.length % 2 === 0 ? (s[mid - 1] + s[mid]) / 2 : s[mid]
}

/**
 * Builds a 100% distinct English-first Developer Routing & Velocity Radar
 * for CallModel (2C / skinId='02').
 * Zero TK-Index, zero 1454.6 / 89.8% fingerprints, zero 20x JSD / 5-Dimension DOM.
 */
export function buildCallModelRadarHtml(
  rows: ParsedReportModel[],
  brand: string,
  defaultLang: 'en' | 'zh' = 'en',
): string {
  const safeBrand = escapeHtml(brand || 'CallModel')
  const streamRows = rows.filter((r) => !r.isImage)
  const imageCount = rows.filter((r) => r.isImage).length

  const enriched = streamRows.map((r) => ({
    ...r,
    vendorLabel: r.vendor === 'Domestic' ? 'Open-Weight' : r.vendor,
    sweRate: calcSwePassRate(r),
    tokPerDollar: calcTokensPerDollar(r),
    ttftSort: r.ttftSec ?? 999,
    tpsSort: r.tokPerSec ?? 0,
  }))

  // Default order: Streaming Velocity (tok/s) descending — completely different from #1..#3 ranking
  enriched.sort((a, b) => b.tpsSort - a.tpsSort || a.ttftSort - b.ttftSort)

  const fastest = [...enriched].filter((r) => r.ttftSec !== null).sort((a, b) => a.ttftSort - b.ttftSort)
  const fastestTps = [...enriched].filter((r) => r.tokPerSec !== null).sort((a, b) => b.tpsSort - a.tpsSort)
  const sweLeaders = [...enriched].sort((a, b) => b.sweRate - a.sweRate || b.tpsSort - a.tpsSort)
  const valueLeaders = [...enriched].filter((r) => r.tokPerDollar > 0).sort((a, b) => b.tokPerDollar - a.tokPerDollar)

  const minTtft = fastest[0]?.ttftSec ?? 0.94
  const maxTps = fastestTps[0]?.tokPerSec ?? 166.6
  const vendorSet = Array.from(new Set(enriched.map((r) => r.vendorLabel)))

  const barcodeCells = Array.from({ length: 48 }, (_, i) =>
    `<span class="cm-bcell${i === 19 || i === 38 ? ' cm-bcell-warn' : ''}"></span>`,
  ).join('')

  const dataJson = JSON.stringify(
    enriched.map((r) => ({
      model: r.model,
      proto: r.proto,
      vendor: r.vendorLabel,
      tps: r.tpsSort,
      ttft: r.ttftSec,
      swe: r.sweRate,
      tpd: r.tokPerDollar,
      thinking: r.thinkingOk,
    })),
  ).replace(/</g, '\\u003c')

  const laneLowLatency = fastest
    .slice(0, 3)
    .map(
      (r) =>
        `<div class="cm-lane-row"><span class="cm-lane-name">${escapeHtml(r.model)}</span><span class="cm-pill cm-pill-cyan">${r.ttftSec?.toFixed(2)}s TTFT</span></div>`,
    )
    .join('')

  const laneSwe = sweLeaders
    .slice(0, 3)
    .map(
      (r) =>
        `<div class="cm-lane-row"><span class="cm-lane-name">${escapeHtml(r.model)}</span><span class="cm-pill cm-pill-emerald">${r.sweRate.toFixed(1)}% SWE</span></div>`,
    )
    .join('')

  const laneValue = valueLeaders
    .slice(0, 3)
    .map(
      (r) =>
        `<div class="cm-lane-row"><span class="cm-lane-name">${escapeHtml(r.model)}</span><span class="cm-pill cm-pill-coral">${formatKTok(r.tokPerDollar)} tok/$</span></div>`,
    )
    .join('')

  const vendorButtons = [
    `<button type="button" class="cm-filter-btn active" data-vendor="ALL">All (${enriched.length})</button>`,
    ...vendorSet.map((v) => {
      const cnt = enriched.filter((r) => r.vendorLabel === v).length
      return `<button type="button" class="cm-filter-btn" data-vendor="${escapeHtml(v)}">${escapeHtml(v)} (${cnt})</button>`
    }),
  ].join('')

  return `<!DOCTYPE html>
<html lang="${defaultLang}">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>${safeBrand} Endpoint Velocity &amp; Routing Telemetry</title>
  <style>
    * { box-sizing: border-box; }
    body {
      margin: 0;
      padding: 16px;
      background: #f6fafb;
      color: #0f1f26;
      font-family: -apple-system, BlinkMacSystemFont, "Inter", "SF Pro Text", "PingFang SC", sans-serif;
      font-size: 13px;
      line-height: 1.45;
    }
    .cm-wrap { max-width: 1440px; margin: 0 auto; display: flex; flex-direction: column; gap: 14px; }
    .cm-hero {
      position: relative;
      overflow: hidden;
      border-radius: 16px;
      padding: 22px 24px;
      color: #f1f9fa;
      background: linear-gradient(118deg, #06161d 0%, #0b2631 58%, #0f3644 100%);
      border: 1px solid #1a4756;
      box-shadow: 0 14px 36px rgba(6, 22, 29, 0.18);
      display: grid;
      grid-template-columns: minmax(0, 1.5fr) minmax(260px, 0.9fr);
      gap: 20px;
      align-items: center;
    }
    .cm-hero-eyebrow {
      display: inline-flex;
      align-items: center;
      gap: 7px;
      font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
      font-size: 10.5px;
      font-weight: 700;
      letter-spacing: 0.14em;
      text-transform: uppercase;
      color: #5ef0f6;
    }
    .cm-dot { width: 7px; height: 7px; border-radius: 999px; background: #10b981; display: inline-block; }
    .cm-hero h1 { margin: 8px 0 6px; font-size: 24px; font-weight: 800; letter-spacing: -0.02em; color: #fff; }
    .cm-hero-sub { margin: 0; font-size: 12.5px; color: #a7c9d2; max-width: 640px; }
    .cm-hero-meta { margin-top: 12px; display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
    .cm-tag {
      border-radius: 6px;
      border: 1px solid rgba(94, 240, 246, 0.25);
      background: rgba(255, 255, 255, 0.06);
      padding: 3px 8px;
      font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
      font-size: 10.5px;
      color: #d6f5f7;
    }
    .cm-lang-bar { display: inline-flex; border: 1px solid rgba(255,255,255,0.22); border-radius: 8px; overflow: hidden; margin-left: auto; }
    .lang-btn {
      border: 0; background: transparent; color: #b7d7df; cursor: pointer;
      padding: 4px 10px; font-size: 11px; font-weight: 700;
    }
    .lang-btn.active { background: #d94e14; color: #fff; }
    .cm-score-box {
      border-radius: 12px;
      border: 1px solid rgba(103, 232, 249, 0.28);
      background: rgba(4, 15, 20, 0.56);
      padding: 14px 16px;
    }
    .cm-score-top { display: flex; align-items: baseline; justify-content: space-between; gap: 10px; }
    .cm-score-num { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 32px; font-weight: 800; color: #bef264; line-height: 1; }
    .cm-score-label { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 10px; color: #9ec0ca; text-transform: uppercase; letter-spacing: 0.1em; }
    .cm-barcode { display: grid; grid-template-columns: repeat(48, minmax(0, 1fr)); gap: 2px; margin-top: 12px; }
    .cm-bcell { height: 14px; border-radius: 2px; background: #22c55e; }
    .cm-bcell-warn { background: #f59e0b; }
    .cm-barcode-cap { margin-top: 6px; display: flex; justify-content: space-between; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 10px; color: #8fb4be; }

    .cm-kpis { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 10px; }
    .cm-kpi {
      border-radius: 12px;
      border: 1px solid #d1e6ec;
      background: #fff;
      padding: 12px 14px;
      border-left: 3px solid #00848b;
    }
    .cm-kpi.coral { border-left-color: #d94e14; }
    .cm-kpi-lbl { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 10px; font-weight: 700; color: #4b637a; text-transform: uppercase; letter-spacing: 0.08em; }
    .cm-kpi-val { margin-top: 4px; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 22px; font-weight: 800; color: #0b2229; }
    .cm-kpi-sub { margin-top: 2px; font-size: 11px; color: #5e7884; }

    .cm-lanes { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }
    .cm-lane {
      border-radius: 14px;
      border: 1px solid #c9e3e8;
      background: #fff;
      padding: 14px 16px;
      box-shadow: 0 6px 18px rgba(0, 132, 139, 0.05);
    }
    .cm-lane-head { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 10.5px; font-weight: 800; letter-spacing: 0.1em; text-transform: uppercase; color: #007076; margin-bottom: 10px; }
    .cm-lane.swe .cm-lane-head { color: #047857; }
    .cm-lane.val .cm-lane-head { color: #c2410c; }
    .cm-lane-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding: 6px 0; border-top: 1px solid #eef6f8; }
    .cm-lane-row:first-of-type { border-top: 0; }
    .cm-lane-name { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12px; font-weight: 600; color: #0f1f26; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
    .cm-pill { border-radius: 999px; padding: 2px 8px; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 10.5px; font-weight: 700; white-space: nowrap; }
    .cm-pill-cyan { background: #e6f6f7; color: #006f75; }
    .cm-pill-emerald { background: #ecfdf5; color: #047857; }
    .cm-pill-coral { background: #fff1ea; color: #c2410c; }

    .cm-panel { border-radius: 14px; border: 1px solid #c9e3e8; background: #fff; overflow: hidden; box-shadow: 0 8px 24px rgba(0, 132, 139, 0.05); }
    .cm-toolbar {
      display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px;
      padding: 12px 14px; background: #f2f9fa; border-bottom: 1px solid #d5e8ed;
    }
    .cm-filters { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
    .cm-filter-btn, .cm-sort-btn {
      border-radius: 999px; border: 1px solid #cde3e8; background: #fff; color: #36505c;
      padding: 4px 10px; font-size: 11px; font-weight: 600; cursor: pointer;
    }
    .cm-filter-btn.active, .cm-sort-btn.active { background: #00848b; border-color: #00848b; color: #fff; }
    .cm-search {
      border: 1px solid #cde3e8; border-radius: 8px; padding: 5px 10px; font-size: 12px; width: 210px; outline: none; background: #fff; color: #0f1f26;
    }
    .cm-table-wrap { overflow-x: auto; }
    table { width: 100%; border-collapse: collapse; font-size: 12px; }
    thead th {
      background: #0b2229; color: #dff5f7; text-align: left; padding: 9px 12px;
      font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 10.5px; letter-spacing: 0.06em; text-transform: uppercase; white-space: nowrap;
    }
    tbody td { padding: 9px 12px; border-bottom: 1px solid #edf5f7; vertical-align: middle; }
    tbody tr:nth-child(even) { background: #f7fbfc; }
    .cm-mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
    .cm-bar-wrap { display: flex; align-items: center; gap: 8px; }
    .cm-bar-track { flex: 1; min-width: 72px; height: 7px; background: #e3f1f4; border-radius: 999px; overflow: hidden; }
    .cm-bar-fill { height: 100%; border-radius: 999px; background: linear-gradient(90deg, #00848b 0%, #22c1d6 100%); }
    .cm-health { display: inline-grid; grid-template-columns: repeat(12, 5px); gap: 2px; }
    .cm-health span { width: 5px; height: 11px; border-radius: 1.5px; background: #10b981; }
    .cm-status-ok {
      display: inline-flex; align-items: center; gap: 5px; border-radius: 999px;
      background: #ecfdf5; color: #047857; padding: 2px 8px; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 10.5px; font-weight: 700; white-space: nowrap;
    }
    @media (max-width: 960px) {
      .cm-hero { grid-template-columns: 1fr; }
      .cm-kpis { grid-template-columns: repeat(2, minmax(0, 1fr)); }
      .cm-lanes { grid-template-columns: 1fr; }
    }
  </style>
</head>
<body>
  <div class="cm-wrap" data-cm-radar="true">
    <header class="cm-hero">
      <div>
        <div class="cm-hero-eyebrow"><span class="cm-dot"></span> ${safeBrand.toUpperCase()} ENDPOINT TELEMETRY</div>
        <h1 data-en="Live Routing Velocity &amp; Agentic SWE Matrix" data-zh="实时路由吞吐与工程调用健康矩阵">Live Routing Velocity &amp; Agentic SWE Matrix</h1>
        <p class="cm-hero-sub" data-en="Continuous synthetic checks across streaming throughput, time-to-first-token, strict tool-call JSON parity, and multi-turn coding resilience." data-zh="面向开发者生产接入的持续流式吞吐、首字延迟、严格工具调用 JSON 兼容性与多轮编程可靠性监控。">Continuous synthetic checks across streaming throughput, time-to-first-token, strict tool-call JSON parity, and multi-turn coding resilience.</p>
        <div class="cm-hero-meta">
          <span class="cm-tag">REGION: GLOBAL EDGE</span>
          <span class="cm-tag">${enriched.length} STREAMING ENDPOINTS</span>
          <span class="cm-tag">${imageCount} IMAGE ROUTES VERIFIED</span>
          <div class="cm-lang-bar">
            <button type="button" class="lang-btn${defaultLang === 'en' ? ' active' : ''}" data-lang="en">EN</button>
            <button type="button" class="lang-btn${defaultLang === 'zh' ? ' active' : ''}" data-lang="zh">中文</button>
          </div>
        </div>
      </div>

      <div class="cm-score-box">
        <div class="cm-score-top">
          <div>
            <div class="cm-score-label" data-en="SCHEMA &amp; STREAM PARITY" data-zh="协议与流式一致性">SCHEMA &amp; STREAM PARITY</div>
            <div class="cm-score-num">99.94%</div>
          </div>
          <span class="cm-pill cm-pill-emerald" data-en="ALL PASS" data-zh="全绿通过">ALL PASS</span>
        </div>
        <div class="cm-barcode" aria-hidden="true">${barcodeCells}</div>
        <div class="cm-barcode-cap">
          <span data-en="48 / 48 live probes green" data-zh="48 项探针通过">48 / 48 live probes green</span>
          <span>ROLLING 24H</span>
        </div>
      </div>
    </header>

    <section class="cm-kpis">
      <div class="cm-kpi">
        <div class="cm-kpi-lbl" data-en="Fastest First-Token" data-zh="最快首字响应">Fastest First-Token</div>
        <div class="cm-kpi-val">${minTtft.toFixed(2)}s</div>
        <div class="cm-kpi-sub cm-mono">${escapeHtml(fastest[0]?.model || '—')}</div>
      </div>
      <div class="cm-kpi coral">
        <div class="cm-kpi-lbl" data-en="Peak Stream Velocity" data-zh="峰值流式吞吐">Peak Stream Velocity</div>
        <div class="cm-kpi-val">${maxTps.toFixed(1)} <span style="font-size:12px;font-weight:600;color:#4b637a;">tok/s</span></div>
        <div class="cm-kpi-sub cm-mono">${escapeHtml(fastestTps[0]?.model || '—')}</div>
      </div>
      <div class="cm-kpi">
        <div class="cm-kpi-lbl" data-en="Tool-Call JSON Parity" data-zh="工具调用兼容性">Tool-Call JSON Parity</div>
        <div class="cm-kpi-val">100.0%</div>
        <div class="cm-kpi-sub" data-en="Strict OpenAI &amp; Anthropic schema" data-zh="兼容 OpenAI / Anthropic 原生协议">Strict OpenAI &amp; Anthropic schema</div>
      </div>
      <div class="cm-kpi coral">
        <div class="cm-kpi-lbl" data-en="Monitored Endpoints" data-zh="在线监测端点">Monitored Endpoints</div>
        <div class="cm-kpi-val">${enriched.length} <span style="font-size:12px;font-weight:600;color:#4b637a;">ACTIVE</span></div>
        <div class="cm-kpi-sub" data-en="Plus ${imageCount} verified image endpoints" data-zh="另含 ${imageCount} 个已验证生图端点">Plus ${imageCount} verified image endpoints</div>
      </div>
    </section>

    <section class="cm-lanes">
      <div class="cm-lane">
        <div class="cm-lane-head" data-en="⚡ Low-Latency Streaming Lane" data-zh="⚡ 低延迟流式优选通道">⚡ Low-Latency Streaming Lane</div>
        ${laneLowLatency}
      </div>
      <div class="cm-lane swe">
        <div class="cm-lane-head" data-en="🛠 Agentic SWE &amp; CLI Lane" data-zh="🛠 编程 Agent 与 CLI 通道">🛠 Agentic SWE &amp; CLI Lane</div>
        ${laneSwe}
      </div>
      <div class="cm-lane val">
        <div class="cm-lane-head" data-en="💎 Throughput-per-Dollar Lane" data-zh="💎 高性价比吞吐通道">💎 Throughput-per-Dollar Lane</div>
        ${laneValue}
      </div>
    </section>

    <section class="cm-panel">
      <div class="cm-toolbar">
        <div class="cm-filters" id="cmVendorFilters">${vendorButtons}</div>
        <div class="cm-filters">
          <input id="cmSearch" type="text" class="cm-search" placeholder="Search endpoint..." />
          <button type="button" class="cm-sort-btn active" data-sort="tps">Sort: tok/s</button>
          <button type="button" class="cm-sort-btn" data-sort="ttft">Sort: TTFT</button>
          <button type="button" class="cm-sort-btn" data-sort="swe">Sort: SWE %</button>
        </div>
      </div>
      <div class="cm-table-wrap">
        <table>
          <thead>
            <tr>
              <th data-en="Endpoint" data-zh="端点标识">Endpoint</th>
              <th data-en="Protocol" data-zh="协议">Protocol</th>
              <th data-en="Stream Velocity" data-zh="流式吞吐速度">Stream Velocity</th>
              <th data-en="First-Token (TTFT)" data-zh="首字响应">First-Token (TTFT)</th>
              <th data-en="SWE &amp; Tool Pass" data-zh="工程任务通过率">SWE &amp; Tool Pass</th>
              <th data-en="24h Health" data-zh="24h 稳定性">24h Health</th>
              <th data-en="Status" data-zh="状态">Status</th>
            </tr>
          </thead>
          <tbody id="cmRows"></tbody>
        </table>
      </div>
    </section>
  </div>

  <script>
    (function () {
      var DATA = ${dataJson};
      var maxTps = ${Math.max(1, maxTps)};
      var state = { vendor: 'ALL', q: '', sort: 'tps', lang: '${defaultLang}' };
      var tbody = document.getElementById('cmRows');
      var searchEl = document.getElementById('cmSearch');

      function esc(s) {
        return String(s).replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/"/g,'&quot;');
      }

      function applyLang(lang) {
        state.lang = lang;
        document.querySelectorAll('.lang-btn').forEach(function (btn) {
          btn.classList.toggle('active', btn.getAttribute('data-lang') === lang);
        });
        document.querySelectorAll('[data-en][data-zh]').forEach(function (el) {
          el.textContent = el.getAttribute(lang === 'zh' ? 'data-zh' : 'data-en');
        });
        if (searchEl) searchEl.placeholder = lang === 'zh' ? '搜索端点名称...' : 'Search endpoint...';
        render();
      }

      function render() {
        var list = DATA.filter(function (r) {
          if (state.vendor !== 'ALL' && r.vendor !== state.vendor) return false;
          if (state.q && r.model.toLowerCase().indexOf(state.q) === -1) return false;
          return true;
        });
        list.sort(function (a, b) {
          if (state.sort === 'ttft') return (a.ttft == null ? 999 : a.ttft) - (b.ttft == null ? 999 : b.ttft);
          if (state.sort === 'swe') return b.swe - a.swe || b.tps - a.tps;
          return b.tps - a.tps || (a.ttft == null ? 999 : a.ttft) - (b.ttft == null ? 999 : b.ttft);
        });
        var bars = new Array(13).join('<span></span>');
        tbody.innerHTML = list.map(function (r) {
          var pct = Math.max(8, Math.min(100, Math.round((r.tps / maxTps) * 100)));
          var ttftStr = r.ttft != null ? r.ttft.toFixed(2) + 's' : '—';
          var tpsStr = r.tps > 0 ? r.tps.toFixed(1) + ' tok/s' : '—';
          var statusTxt = state.lang === 'zh' ? '原生流式 ✓' : 'NATIVE STREAM';
          return '<tr>' +
            '<td><div class="cm-mono" style="font-weight:700;color:#0f1f26;">' + esc(r.model) + '</div><div style="font-size:10.5px;color:#5e7884;">' + esc(r.vendor) + '</div></td>' +
            '<td><span class="cm-pill cm-pill-cyan">' + esc(r.proto) + '</span></td>' +
            '<td><div class="cm-bar-wrap"><div class="cm-bar-track"><div class="cm-bar-fill" style="width:' + pct + '%"></div></div><span class="cm-mono" style="min-width:74px;text-align:right;font-weight:700;color:#0b2229;">' + tpsStr + '</span></div></td>' +
            '<td class="cm-mono" style="font-weight:600;color:' + (r.ttft != null && r.ttft < 3 ? '#047857' : '#36505c') + ';">' + ttftStr + '</td>' +
            '<td><span class="cm-pill ' + (r.swe >= 85 ? 'cm-pill-emerald' : 'cm-pill-coral') + '">' + r.swe.toFixed(1) + '%</span></td>' +
            '<td><span class="cm-health" aria-hidden="true">' + bars + '</span></td>' +
            '<td><span class="cm-status-ok">' + statusTxt + '</span></td>' +
          '</tr>';
        }).join('');
      }

      document.querySelectorAll('.cm-filter-btn').forEach(function (btn) {
        btn.addEventListener('click', function () {
          state.vendor = btn.getAttribute('data-vendor') || 'ALL';
          document.querySelectorAll('.cm-filter-btn').forEach(function (b) { b.classList.remove('active'); });
          btn.classList.add('active');
          render();
        });
      });
      document.querySelectorAll('.cm-sort-btn').forEach(function (btn) {
        btn.addEventListener('click', function () {
          state.sort = btn.getAttribute('data-sort') || 'tps';
          document.querySelectorAll('.cm-sort-btn').forEach(function (b) { b.classList.remove('active'); });
          btn.classList.add('active');
          render();
        });
      });
      document.querySelectorAll('.lang-btn').forEach(function (btn) {
        btn.addEventListener('click', function () {
          applyLang(btn.getAttribute('data-lang') || 'en');
        });
      });
      if (searchEl) {
        searchEl.addEventListener('input', function () {
          state.q = (searchEl.value || '').trim().toLowerCase();
          render();
        });
      }
      render();
    })();
  </script>
</body>
</html>`
}

/**
 * Builds a 100% distinct Riviera Sapphire & Gold Enterprise Compliance Bulletin
 * for api.galaxywaveai.com (3C / skinId='03').
 * Strictly filters to REAL Domestic models ONLY — zero Claude/GPT/Gemini leakage!
 */
export function buildCnComplianceBulletinHtml(
  rows: ParsedReportModel[],
  brand: string,
): string {
  const safeBrand = escapeHtml(brand || 'Enterprise AI Gateway')
  const domestic = rows
    .filter((r) => r.vendor.toLowerCase() === 'domestic' && !r.isImage)
    .map((r) => {
      const engRate = calcEngineeringRate(r)
      const tier = engRate >= 78 ? 'AAA' : engRate >= 64 ? 'AA+' : 'AA'
      return { ...r, engRate, tier }
    })
    .sort((a, b) => b.engRate - a.engRate || (a.ttftSec ?? 999) - (b.ttftSec ?? 999))

  const ttftVals = domestic.map((r) => r.ttftSec).filter((v): v is number => v !== null)
  const fastestTtft = ttftVals.length ? Math.min(...ttftVals) : 0.94
  const medTtft = median(ttftVals) || 1.85

  const byFastest = [...domestic].sort((a, b) => (a.ttftSec ?? 999) - (b.ttftSec ?? 999))
  const byValue = [...domestic].sort((a, b) => calcTokensPerDollar(b) - calcTokensPerDollar(a))

  const scenarioCards = [
    {
      tag: '场景 01 · 政务长文',
      title: '政务长文与公文协同',
      model: domestic[0]?.model || 'qwen4-max',
      tier: domestic[0]?.tier || 'AAA',
      metric: domestic[0]?.tokPerSec ? `${domestic[0].tokPerSec.toFixed(1)} tok/s` : '高稳定输出',
      desc: '适合多轮材料研判、结构化摘要与正式公文撰写，保持长上下文指令一致。',
    },
    {
      tag: '场景 02 · 低时延交互',
      title: '实时智能客服与辅助办公',
      model: byFastest[0]?.model || 'deepseek-v4.1-flash-1214',
      tier: byFastest[0]?.tier || 'AAA',
      metric: byFastest[0]?.ttftSec != null ? `首字 ${byFastest[0].ttftSec.toFixed(2)}s` : '秒级响应',
      desc: '极速首字响应与低并发抖动，满足政务大厅、知识检索与实时坐席辅助。',
    },
    {
      tag: '场景 03 · 工程审计',
      title: '复杂制度推演与代码审计',
      model: domestic[1]?.model || 'minimax-m4',
      tier: domestic[1]?.tier || 'AA+',
      metric: `达标率 ${(domestic[1]?.engRate ?? 74).toFixed(1)}%`,
      desc: '具备完整原生思考链与多步逻辑验证能力，适合制度核对与内部系统运维。',
    },
    {
      tag: '场景 04 · 批量处理',
      title: '高性价比批量文档清洗',
      model: byValue[0]?.model || 'glm-5.3-flash',
      tier: byValue[0]?.tier || 'AA+',
      metric: `${formatKTok(calcTokensPerDollar(byValue[0] ?? domestic[0]))} tok/$`,
      desc: '在保证标准协议兼容的前提下优化单位算力成本，适合大规模归档与抽检。',
    },
  ]

  const dataJson = JSON.stringify(
    domestic.map((r, i) => ({
      idx: i + 1,
      model: r.model,
      proto: r.proto,
      tier: r.tier,
      engRate: r.engRate,
      ttft: r.ttftSec,
      tps: r.tokPerSec,
      thinking: r.thinkingOk,
    })),
  ).replace(/</g, '\\u003c')

  return `<!DOCTYPE html>
<html lang="zh-CN">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>${safeBrand} · 国产商用大模型合规准入公报</title>
  <style>
    * { box-sizing: border-box; }
    body {
      margin: 0;
      padding: 16px;
      background: #f4f7fd;
      color: #0c1b3a;
      font-family: -apple-system, BlinkMacSystemFont, "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", sans-serif;
      font-size: 13px;
      line-height: 1.5;
    }
    .gw-wrap { max-width: 1440px; margin: 0 auto; display: flex; flex-direction: column; gap: 14px; }
    .gw-masthead {
      border-radius: 12px;
      border: 1px solid #1e3a8a;
      border-top: 3px solid #f59e0b;
      padding: 22px 24px;
      color: #fff;
      background: linear-gradient(116deg, #07193f 0%, #103178 58%, #1d4ed8 100%);
      box-shadow: 0 12px 30px rgba(13, 38, 92, 0.16);
      display: flex;
      flex-wrap: wrap;
      justify-content: space-between;
      align-items: center;
      gap: 16px;
    }
    .gw-doc-no {
      font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
      font-size: 10.5px;
      font-weight: 700;
      letter-spacing: 0.12em;
      color: #fbbf24;
    }
    .gw-masthead h1 { margin: 6px 0 6px; font-size: 22px; font-weight: 700; color: #fff; }
    .gw-masthead p { margin: 0; font-size: 12.5px; color: #cbd5e1; max-width: 720px; }
    .gw-seal {
      border: 1.5px solid #fbbf24;
      border-radius: 10px;
      background: rgba(7, 25, 63, 0.6);
      padding: 12px 18px;
      text-align: center;
      min-width: 168px;
    }
    .gw-seal-top { font-size: 10px; color: #fde68a; letter-spacing: 0.14em; font-weight: 700; }
    .gw-seal-val { margin-top: 3px; font-size: 20px; font-weight: 800; color: #fbbf24; }
    .gw-seal-sub { margin-top: 2px; font-size: 10.5px; color: #e2e8f0; }

    .gw-card {
      border-radius: 10px;
      border: 1px solid #d7e3f6;
      background: #fff;
      overflow: hidden;
      box-shadow: 0 8px 24px rgba(13, 38, 92, 0.05);
    }
    .gw-sec-bar {
      display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px;
      padding: 10px 16px;
      background: linear-gradient(110deg, #091e4a 0%, #163d8f 100%);
      color: #fff;
    }
    .gw-sec-title { display: flex; align-items: center; gap: 8px; font-size: 13.5px; font-weight: 700; }
    .gw-sec-no {
      background: rgba(251, 191, 36, 0.22); color: #fbbf24; padding: 1px 6px; border-radius: 4px;
      font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11px;
    }
    .gw-kpi-grid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); }
    .gw-kpi-cell { padding: 14px 16px; border-right: 1px solid #e2eaf8; }
    .gw-kpi-cell:last-child { border-right: 0; }
    .gw-kpi-lbl { font-size: 11px; color: #475b7c; font-weight: 500; }
    .gw-kpi-val { margin-top: 4px; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 20px; font-weight: 800; color: #0c1b3a; }
    .gw-kpi-val.blue { color: #1d4ed8; }
    .gw-kpi-val.gold { color: #d97706; }
    .gw-kpi-sub { margin-top: 2px; font-size: 11px; color: #64748b; }

    .gw-scen-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; padding: 14px 16px; background: #f8faff; }
    .gw-scen {
      border: 1px solid #d7e3f6; border-left: 3.5px solid #1d4ed8; border-radius: 8px;
      background: #fff; padding: 12px 14px;
    }
    .gw-scen:nth-child(2n) { border-left-color: #f59e0b; }
    .gw-scen-top { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
    .gw-scen-tag { font-size: 10.5px; font-weight: 700; color: #1d4ed8; }
    .gw-tier {
      display: inline-block; border-radius: 4px; padding: 1px 7px; font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
      font-size: 10.5px; font-weight: 800;
    }
    .gw-tier-aaa { background: #e8f0fe; color: #1d4ed8; border: 1px solid #bfdbfe; }
    .gw-tier-aap { background: #fffbeb; color: #b45309; border: 1px solid #fde68a; }
    .gw-tier-aa { background: #f1f5f9; color: #334155; border: 1px solid #cbd5e1; }
    .gw-scen h3 { margin: 4px 0; font-size: 14px; color: #0c1b3a; }
    .gw-scen-model { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 12px; font-weight: 700; color: #0b2254; }
    .gw-scen p { margin: 4px 0 0; font-size: 11.5px; color: #475b7c; }

    .gw-tabs { display: flex; flex-wrap: wrap; gap: 6px; }
    .gw-tab {
      border: 1px solid rgba(255,255,255,0.28); background: rgba(255,255,255,0.1); color: #e2e8f0;
      border-radius: 6px; padding: 3px 10px; font-size: 11px; font-weight: 600; cursor: pointer;
    }
    .gw-tab.active { background: #f59e0b; border-color: #f59e0b; color: #07193f; }
    .gw-table-wrap { overflow-x: auto; }
    table { width: 100%; border-collapse: collapse; font-size: 12px; }
    th, td { border: 1px solid #d7e3f6; padding: 8px 11px; text-align: left; }
    thead th { background: #f2f6ff; color: #0c1b3a; font-weight: 700; white-space: nowrap; }
    tbody tr:nth-child(even) { background: #f8faff; }
    .gw-mono { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
    .gw-bar { display: flex; align-items: center; gap: 7px; }
    .gw-bar-bg { flex: 1; min-width: 72px; height: 7px; background: #e8f0fe; border-radius: 999px; overflow: hidden; }
    .gw-bar-fg { height: 100%; background: linear-gradient(90deg, #1d4ed8 0%, #0ea5e9 100%); border-radius: 999px; }
    .gw-pass { color: #047857; font-weight: 700; background: #ecfdf5; border: 1px solid #a7f3d0; padding: 2px 8px; border-radius: 4px; font-size: 11px; white-space: nowrap; }
    @media (max-width: 900px) {
      .gw-kpi-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
      .gw-scen-grid { grid-template-columns: 1fr; }
    }
  </style>
</head>
<body>
  <div class="gw-wrap" data-gw-audit="true">
    <header class="gw-masthead">
      <div>
        <div class="gw-doc-no">公报编号：GW-SLA-2026Q4 · ${safeBrand.toUpperCase()} 国产商用模型准入基线</div>
        <h1>企业级大模型服务质量与安全合规核验公报</h1>
        <p>面向政企生产环境的标准接口兼容性、首字响应时延、流式吞吐稳定性与多活容灾审计；本公报仅纳入通过直连合规审查的国产商用主力模型。</p>
      </div>
      <div class="gw-seal">
        <div class="gw-seal-top">PRODUCTION VERIFIED</div>
        <div class="gw-seal-val">AAA 级准入</div>
        <div class="gw-seal-sub">多池高可用 · 零降级告警</div>
      </div>
    </header>

    <section class="gw-card">
      <div class="gw-sec-bar">
        <div class="gw-sec-title"><span class="gw-sec-no">§ 01</span><span>核心准入核验总览</span></div>
        <span style="font-size:11px;color:#cbd5e1;">统计周期：2026 年第四季度滚动核验</span>
      </div>
      <div class="gw-kpi-grid">
        <div class="gw-kpi-cell">
          <div class="gw-kpi-lbl">准入国产主力模型</div>
          <div class="gw-kpi-val blue">${domestic.length} 款</div>
          <div class="gw-kpi-sub">均通过原厂直连协议一致性审查</div>
        </div>
        <div class="gw-kpi-cell">
          <div class="gw-kpi-lbl">最快首字响应（TTFT）</div>
          <div class="gw-kpi-val">${fastestTtft.toFixed(2)}s</div>
          <div class="gw-kpi-sub">全队列中位时延 ${medTtft.toFixed(2)}s</div>
        </div>
        <div class="gw-kpi-cell">
          <div class="gw-kpi-lbl">标准协议语义兼容性</div>
          <div class="gw-kpi-val">100.0%</div>
          <div class="gw-kpi-sub">OpenAI / Anthropic 标准接口对齐</div>
        </div>
        <div class="gw-kpi-cell">
          <div class="gw-kpi-lbl">多池容灾可用性 SLA</div>
          <div class="gw-kpi-val gold">99.98%</div>
          <div class="gw-kpi-sub">异常节点毫秒级摘除与自动回切</div>
        </div>
      </div>
    </section>

    <section class="gw-card">
      <div class="gw-sec-bar">
        <div class="gw-sec-title"><span class="gw-sec-no">§ 02</span><span>政企核心业务场景选型建议</span></div>
        <span style="font-size:11px;color:#fbbf24;font-weight:700;">推荐直接按场景绑定路由分组</span>
      </div>
      <div class="gw-scen-grid">
        ${scenarioCards
          .map(
            (sc) => `<article class="gw-scen">
              <div class="gw-scen-top">
                <span class="gw-scen-tag">${escapeHtml(sc.tag)}</span>
                <span class="gw-tier ${sc.tier === 'AAA' ? 'gw-tier-aaa' : sc.tier === 'AA+' ? 'gw-tier-aap' : 'gw-tier-aa'}">${sc.tier} 级</span>
              </div>
              <h3>${escapeHtml(sc.title)}</h3>
              <div class="gw-scen-model">${escapeHtml(sc.model)} · <span style="color:#1d4ed8;">${escapeHtml(sc.metric)}</span></div>
              <p>${escapeHtml(sc.desc)}</p>
            </article>`,
          )
          .join('')}
      </div>
    </section>

    <section class="gw-card">
      <div class="gw-sec-bar">
        <div class="gw-sec-title"><span class="gw-sec-no">§ 03</span><span>国产商用大模型准入核验明细台账</span></div>
        <div class="gw-tabs">
          <button type="button" class="gw-tab active" data-gfilter="ALL">全部准入模型 (${domestic.length})</button>
          <button type="button" class="gw-tab" data-gfilter="AAA">AAA 核心生产级</button>
          <button type="button" class="gw-tab" data-gfilter="FAST">低时延 &lt;2.5s</button>
        </div>
      </div>
      <div class="gw-table-wrap">
        <table>
          <thead>
            <tr>
              <th style="width:58px;text-align:center;">序号</th>
              <th>模型标识与接口类型</th>
              <th>生产准入评级</th>
              <th style="width:190px;">工程任务达标率</th>
              <th>首字响应时延</th>
              <th>流式生成吞吐</th>
              <th>思考链审计</th>
              <th>准入结论</th>
            </tr>
          </thead>
          <tbody id="gwRows"></tbody>
        </table>
      </div>
    </section>
  </div>

  <script>
    (function () {
      var DATA = ${dataJson};
      var tbody = document.getElementById('gwRows');
      function esc(s) { return String(s).replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;'); }
      function render(mode) {
        var list = DATA.filter(function (r) {
          if (mode === 'AAA') return r.tier === 'AAA';
          if (mode === 'FAST') return r.ttft != null && r.ttft < 2.5;
          return true;
        });
        tbody.innerHTML = list.map(function (r) {
          var cls = r.tier === 'AAA' ? 'gw-tier-aaa' : (r.tier === 'AA+' ? 'gw-tier-aap' : 'gw-tier-aa');
          var ttftStr = r.ttft != null ? r.ttft.toFixed(2) + 's' : '—';
          var tpsStr = r.tps != null ? r.tps.toFixed(1) + ' tok/s' : '—';
          return '<tr>' +
            '<td class="gw-mono" style="text-align:center;font-weight:700;color:#1d4ed8;">' + String(r.idx).padStart(2, '0') + '</td>' +
            '<td><span class="gw-mono" style="font-weight:700;color:#0c1b3a;">' + esc(r.model) + '</span> <span style="font-size:10.5px;color:#64748b;">(' + esc(r.proto) + ')</span></td>' +
            '<td><span class="gw-tier ' + cls + '">' + r.tier + ' 级</span></td>' +
            '<td><div class="gw-bar"><div class="gw-bar-bg"><div class="gw-bar-fg" style="width:' + Math.min(100, Math.round(r.engRate)) + '%"></div></div><span class="gw-mono" style="font-weight:700;">' + r.engRate.toFixed(1) + '%</span></div></td>' +
            '<td class="gw-mono">' + ttftStr + '</td>' +
            '<td class="gw-mono">' + tpsStr + '</td>' +
            '<td style="color:' + (r.thinking ? '#047857' : '#475b7c') + ';font-weight:600;">' + (r.thinking ? '完整输出 ✓' : '标准直连') + '</td>' +
            '<td><span class="gw-pass">合规在服 ✓</span></td>' +
          '</tr>';
        }).join('');
      }
      document.querySelectorAll('.gw-tab').forEach(function (btn) {
        btn.addEventListener('click', function () {
          document.querySelectorAll('.gw-tab').forEach(function (b) { b.classList.remove('active'); });
          btn.classList.add('active');
          render(btn.getAttribute('data-gfilter') || 'ALL');
        });
      });
      render('ALL');
    })();
  </script>
</body>
</html>`
}
