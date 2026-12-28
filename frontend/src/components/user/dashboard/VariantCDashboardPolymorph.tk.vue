<template>
  <!-- ===================================================================== -->
  <!-- 2C — CALLMODEL DEVELOPER API CLOUD WORKBENCH (8:4 ASYMMETRIC IDE)     -->
  <!-- Zero 8-card KPI boxes · Zero Donut pie chart                          -->
  <!-- ===================================================================== -->
  <div v-if="skinId === '02'" class="space-y-4">
    <!-- Top Horizontal Telemetry Beam (5-cell single strip) -->
    <section
      class="grid grid-cols-2 divide-y divide-[#e2f0f3] overflow-hidden rounded-xl border border-[#c7e3e8] bg-white lg:grid-cols-5 lg:divide-x lg:divide-y-0"
    >
      <div class="flex flex-col justify-between gap-1.5 px-4 py-3">
        <div class="flex items-center justify-between gap-2">
          <span class="font-mono text-[10px] font-bold uppercase tracking-wider text-[#4b637a]">Available Credit</span>
          <router-link
            to="/purchase"
            class="rounded-md bg-[#d94e14] px-2 py-0.5 text-[10px] font-bold text-white transition-colors hover:bg-[#c2410c]"
          >
            + Add Credits
          </router-link>
        </div>
        <div class="font-mono text-2xl font-bold tabular-nums tracking-tight text-[#006f75]">
          ${{ formatBalance(balance) }}
        </div>
        <div class="text-[11px] text-[#5e7884]">Never-expiring balance</div>
      </div>

      <div class="flex flex-col justify-between gap-1 px-4 py-3">
        <span class="font-mono text-[10px] font-bold uppercase tracking-wider text-[#4b637a]">24h / Cumulative Spend</span>
        <div class="font-mono text-2xl font-bold tabular-nums text-[#0f1f26]">
          ${{ formatCost(stats.today_actual_cost) }}
        </div>
        <div class="font-mono text-[11px] text-[#5e7884]">Total ${{ formatCost(stats.total_actual_cost) }}</div>
      </div>

      <div class="flex flex-col justify-between gap-1 px-4 py-3">
        <span class="font-mono text-[10px] font-bold uppercase tracking-wider text-[#4b637a]">Requests &amp; Volume</span>
        <div class="font-mono text-2xl font-bold tabular-nums text-[#0f1f26]">
          {{ formatNumber(stats.today_requests) }} <span class="text-xs font-medium text-[#5e7884]">reqs</span>
        </div>
        <div class="font-mono text-[11px] text-[#5e7884]">
          {{ formatTokens(stats.today_tokens) }} today · {{ formatTokens(stats.total_tokens) }} total
        </div>
      </div>

      <div class="flex flex-col justify-between gap-1 px-4 py-3">
        <span class="font-mono text-[10px] font-bold uppercase tracking-wider text-[#4b637a]">Throughput</span>
        <div class="flex items-baseline gap-1.5 font-mono text-2xl font-bold tabular-nums text-[#0f1f26]">
          <span>{{ formatTokens(stats.rpm) }}</span>
          <span class="text-xs font-semibold text-[#00848b]">RPM</span>
        </div>
        <div class="font-mono text-[11px] text-[#5e7884]">{{ formatTokens(stats.tpm) }} TPM live</div>
      </div>

      <div class="col-span-2 flex flex-col justify-between gap-1 px-4 py-3 lg:col-span-1">
        <span class="font-mono text-[10px] font-bold uppercase tracking-wider text-[#4b637a]">Gateway P50</span>
        <div class="font-mono text-2xl font-bold tabular-nums text-[#0f1f26]">
          {{ formatDuration(stats.average_gateway_latency_ms || 0) }}
        </div>
        <div class="font-mono text-[11px] text-[#059669]">
          {{ stats.active_api_keys }}/{{ stats.total_api_keys }} active keys
        </div>
      </div>
    </section>

    <!-- Asymmetric 8:4 Split -->
    <div class="grid grid-cols-1 gap-4 lg:grid-cols-12">
      <!-- Left 8 Cols: Trend + Horizontal Model Share Bars + Request Stream -->
      <div class="min-w-0 space-y-4 lg:col-span-8">
        <div class="rounded-xl border border-[#c7e3e8] bg-white p-4">
          <div class="mb-3 flex flex-wrap items-center justify-between gap-2 border-b border-[#e8f2f5] pb-2.5">
            <div>
              <h2 class="font-mono text-xs font-bold uppercase tracking-[0.08em] text-[#0b2229]">
                Token Throughput &amp; Model Share (7D)
              </h2>
              <p class="text-[11px] text-[#5e7884]">Actual billed usage across active API endpoints</p>
            </div>
            <button
              type="button"
              class="rounded-lg border border-[#cfe4e9] bg-[#f4fafb] px-2.5 py-1 text-[11px] font-semibold text-[#006f75] transition-colors hover:bg-[#e6f6f7]"
              :disabled="loadingCharts"
              @click="$emit('refresh')"
            >
              Refresh
            </button>
          </div>

          <TokenUsageTrend :trend-data="trend" :loading="loadingCharts" title="Daily Token Stream" />

          <!-- Horizontal Meter Leaderboard (Replaces Donut Chart!) -->
          <div class="mt-4 border-t border-[#e8f2f5] pt-3">
            <div class="mb-2 flex items-center justify-between font-mono text-[10px] font-bold uppercase tracking-wider text-[#5e7884]">
              <span>Model Breakdown</span>
              <span>Share · Reqs · Tokens · Actual</span>
            </div>
            <div v-if="models.length === 0" class="py-4 text-center text-xs text-[#5e7884]">
              No model activity in selected window.
            </div>
            <div v-else class="max-h-64 space-y-2 overflow-y-auto pr-1">
              <div
                v-for="(m, idx) in models"
                :key="m.model"
                class="grid grid-cols-1 items-center gap-2 rounded-lg bg-[#f6fbfc] px-3 py-2 sm:grid-cols-12"
              >
                <div class="min-w-0 truncate font-mono text-xs font-bold text-[#0f1f26] sm:col-span-4" :title="m.model">
                  {{ m.model }}
                </div>
                <div class="flex items-center gap-2 sm:col-span-4">
                  <div class="h-2 flex-1 overflow-hidden rounded-full bg-[#dff0f3]">
                    <div
                      class="h-full rounded-full transition-all"
                      :style="`width:${modelSharePct(m.total_tokens)}%;background:${idx === 0 ? '#00848b' : idx === 1 ? '#d94e14' : '#0ea5b7'};`"
                    />
                  </div>
                  <span class="w-10 text-right font-mono text-[11px] font-semibold text-[#4b637a]">
                    {{ modelSharePct(m.total_tokens) }}%
                  </span>
                </div>
                <div class="flex items-center justify-between gap-3 font-mono text-[11px] tabular-nums sm:col-span-4 sm:justify-end">
                  <span class="text-[#4b637a]">{{ formatNumber(m.requests) }}r</span>
                  <span class="text-[#0f1f26]">{{ formatTokens(m.total_tokens) }}</span>
                  <span class="font-bold text-[#006f75]">${{ formatCost(m.actual_cost) }}</span>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- Panel B: Live API Request Stream -->
        <div class="overflow-hidden rounded-xl border border-[#c7e3e8] bg-white">
          <div class="flex items-center justify-between border-b border-[#e8f2f5] px-4 py-2.5">
            <h2 class="font-mono text-xs font-bold uppercase tracking-[0.08em] text-[#0b2229]">
              Live API Request Stream
            </h2>
            <router-link to="/usage" class="font-mono text-[11px] font-bold text-[#00848b] hover:underline">
              Logs →
            </router-link>
          </div>
          <div v-if="loadingUsage" class="flex items-center justify-center py-8">
            <LoadingSpinner size="md" />
          </div>
          <div v-else-if="recentUsage.length === 0" class="px-4 py-6 text-center text-xs text-[#5e7884]">
            No recent requests recorded.
          </div>
          <div v-else class="overflow-x-auto">
            <table class="w-full text-left text-xs">
              <thead>
                <tr class="border-b border-[#e8f2f5] bg-[#f6fbfc] font-mono text-[10px] uppercase tracking-wider text-[#5e7884]">
                  <th class="px-4 py-2">Model</th>
                  <th class="px-3 py-2 text-right">Tokens</th>
                  <th class="px-3 py-2 text-right">Latency</th>
                  <th class="px-3 py-2 text-right">Actual Cost</th>
                  <th class="px-4 py-2 text-right">Time</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-[#eef5f7] font-mono">
                <tr v-for="log in recentUsage" :key="log.id" class="hover:bg-[#f8fcfd]">
                  <td class="px-4 py-2 font-semibold text-[#0f1f26]">{{ log.model }}</td>
                  <td class="px-3 py-2 text-right tabular-nums text-[#4b637a]">
                    {{ formatNumber(log.input_tokens + log.output_tokens) }}
                  </td>
                  <td class="px-3 py-2 text-right tabular-nums text-[#4b637a]">
                    {{ log.duration_ms ? formatDuration(log.duration_ms) : '-' }}
                  </td>
                  <td class="px-3 py-2 text-right font-bold tabular-nums text-[#006f75]">
                    ${{ formatCost(log.actual_cost) }}
                  </td>
                  <td class="px-4 py-2 text-right text-[11px] text-[#5e7884]">
                    {{ formatDateTime(log.created_at) }}
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>

      <!-- Right 4 Cols: Dark SDK Quickstart Terminal + Upstream Routing Clusters -->
      <div class="min-w-0 space-y-4 lg:col-span-4">
        <!-- Panel C: Dark #0b1e26 SDK Quickstart Terminal -->
        <div class="overflow-hidden rounded-xl border border-[#173a46] bg-[#0b1e26] text-[#e6f7f8] shadow-lg">
          <div class="flex items-center justify-between border-b border-[#19404d] px-3.5 py-2.5">
            <div class="flex min-w-0 items-center gap-2">
              <span class="flex gap-1">
                <span class="h-2.5 w-2.5 rounded-full bg-[#ff5f56]" />
                <span class="h-2.5 w-2.5 rounded-full bg-[#ffbd2e]" />
                <span class="h-2.5 w-2.5 rounded-full bg-[#27c93f]" />
              </span>
              <span class="truncate font-mono text-[11px] font-semibold text-[#7ee8ee]">{{ baseUrl }}/v1</span>
            </div>
            <button
              type="button"
              class="shrink-0 rounded border border-[#245666] px-2 py-0.5 font-mono text-[10px] font-bold text-[#a9e4e8] transition-colors hover:bg-[#153a46]"
              @click="copyText(`${baseUrl}/v1`, 'url')"
            >
              {{ copied === 'url' ? 'Copied' : 'Copy' }}
            </button>
          </div>

          <div class="flex items-center gap-1 border-b border-[#173a46] bg-[#08171d] px-2.5 py-1.5">
            <button
              v-for="tab in cmTabs"
              :key="tab.id"
              type="button"
              class="rounded-md px-2.5 py-1 font-mono text-[11px] font-semibold transition-colors"
              :class="activeTab === tab.id ? 'bg-[#00848b] text-white' : 'text-[#89adb8] hover:text-white'"
              @click="activeTab = tab.id"
            >
              {{ tab.label }}
            </button>
          </div>

          <div class="p-3.5">
            <pre class="overflow-x-auto whitespace-pre-wrap break-all font-mono text-[11.5px] leading-relaxed text-[#d7f3f5]">{{ activeSnippet }}</pre>
            <div class="mt-3 flex items-center justify-between gap-2 border-t border-[#173a46] pt-3">
              <button
                type="button"
                class="rounded-lg bg-[#d94e14] px-3 py-1.5 font-mono text-[11px] font-bold text-white transition-colors hover:bg-[#c2410c]"
                @click="copyText(activeSnippet, 'cmd')"
              >
                {{ copied === 'cmd' ? 'Copied!' : 'Copy Snippet' }}
              </button>
              <router-link to="/keys" class="font-mono text-[11px] font-semibold text-[#5ef0f6] hover:underline">
                API Keys →
              </router-link>
            </div>
          </div>
        </div>

        <!-- Panel D: Upstream Routing Clusters -->
        <div class="rounded-xl border border-[#c7e3e8] bg-white p-4">
          <div class="mb-3 flex items-center justify-between border-b border-[#e8f2f5] pb-2">
            <h2 class="font-mono text-xs font-bold uppercase tracking-[0.08em] text-[#0b2229]">
              Upstream Routing Clusters
            </h2>
            <span class="font-mono text-[10px] font-semibold text-[#059669]">{{ clusters.length }} ONLINE</span>
          </div>
          <div v-if="clusters.length === 0" class="py-4 text-center text-xs text-[#5e7884]">
            No routing cluster metrics yet.
          </div>
          <div v-else class="space-y-2.5">
            <div
              v-for="c in clusters"
              :key="c.platform"
              class="rounded-lg border border-[#dcecef] bg-[#f7fbfc] p-3"
            >
              <div class="flex items-center justify-between gap-2">
                <div class="flex items-center gap-2">
                  <span class="h-2 w-2 rounded-full bg-[#10b981]" />
                  <span class="text-xs font-bold text-[#0f1f26]">{{ getPublicPlatformLabel(c.platform) }}</span>
                </div>
                <span class="rounded bg-[#ecfdf5] px-1.5 py-0.5 font-mono text-[9.5px] font-bold text-[#047857]">
                  ONLINE
                </span>
              </div>
              <div class="mt-2 grid grid-cols-3 gap-2 font-mono text-[11px] tabular-nums">
                <div>
                  <div class="text-[9.5px] uppercase text-[#5e7884]">Reqs</div>
                  <div class="font-semibold text-[#0f1f26]">{{ formatNumber(c.total_requests) }}</div>
                </div>
                <div>
                  <div class="text-[9.5px] uppercase text-[#5e7884]">Tokens</div>
                  <div class="font-semibold text-[#0f1f26]">{{ formatTokens(c.total_tokens) }}</div>
                </div>
                <div class="text-right">
                  <div class="text-[9.5px] uppercase text-[#5e7884]">Actual</div>
                  <div class="font-bold text-[#006f75]">${{ formatCost(c.total_actual_cost) }}</div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>

  <!-- ===================================================================== -->
  <!-- 3C — RIVIERA SAPPHIRE ENTERPRISE ACCOUNTING & SPECIFICATION DESK      -->
  <!-- Pure #ffffff cards · Deep Sapphire headers · Gold § markers           -->
  <!-- ===================================================================== -->
  <div v-else class="space-y-4">
    <!-- Section § 01: 6-Column Sapphire-Bordered Accounting Matrix -->
    <section class="overflow-hidden rounded-lg border border-[#d7e3f6] bg-white shadow-[0_8px_24px_rgba(13,38,92,0.05)]">
      <div
        class="flex flex-wrap items-center justify-between gap-2 border-t-[3px] border-t-[#f59e0b] px-4 py-2.5"
        style="background: linear-gradient(110deg, #091e4a 0%, #163d8f 100%);"
      >
        <div class="flex items-center gap-2.5">
          <span class="rounded bg-[#fbbf24]/20 px-1.5 py-0.5 font-mono text-[11px] font-bold text-[#fbbf24]">§ 01</span>
          <h2 class="text-sm font-bold text-white" style="color: #ffffff;">
            算力账户与实时调度总账
          </h2>
        </div>
        <button
          type="button"
          class="rounded-md border border-white/30 bg-white/10 px-2.5 py-0.5 text-[11px] font-medium text-white transition hover:bg-white/20"
          :disabled="loadingCharts"
          @click="$emit('refresh')"
        >
          刷新台账
        </button>
      </div>
      <div class="grid grid-cols-2 divide-x divide-y divide-[#e2eaf8] bg-white lg:grid-cols-6 lg:divide-y-0">
        <div class="p-3.5">
          <div class="text-[11px] font-medium text-[#475b7c]">账户可用余额</div>
          <div class="mt-1 font-mono text-lg font-bold tabular-nums text-[#1d4ed8]">${{ formatBalance(balance) }}</div>
          <div class="mt-0.5 text-[10.5px] text-[#64748b]">当前可结算额度</div>
        </div>
        <div class="p-3.5">
          <div class="text-[11px] font-medium text-[#475b7c]">生效访问凭证</div>
          <div class="mt-1 font-mono text-lg font-bold tabular-nums text-[#0c1b3a]">
            {{ stats.active_api_keys }} / {{ stats.total_api_keys }}
          </div>
          <div class="mt-0.5 text-[10.5px] text-[#059669]">启用中凭证</div>
        </div>
        <div class="p-3.5">
          <div class="text-[11px] font-medium text-[#475b7c]">今日调度请求</div>
          <div class="mt-1 font-mono text-lg font-bold tabular-nums text-[#0c1b3a]">{{ formatNumber(stats.today_requests) }}</div>
          <div class="mt-0.5 font-mono text-[10.5px] text-[#64748b]">累计 {{ formatNumber(stats.total_requests) }}</div>
        </div>
        <div class="p-3.5">
          <div class="text-[11px] font-medium text-[#475b7c]">今日核算金额</div>
          <div class="mt-1 font-mono text-lg font-bold tabular-nums text-[#0c1b3a]">${{ formatCost(stats.today_actual_cost) }}</div>
          <div class="mt-0.5 font-mono text-[10.5px] text-[#64748b]">累计 ${{ formatCost(stats.total_actual_cost) }}</div>
        </div>
        <div class="p-3.5">
          <div class="text-[11px] font-medium text-[#475b7c]">实时吞吐指标</div>
          <div class="mt-1 font-mono text-lg font-bold tabular-nums text-[#0c1b3a]">{{ formatTokens(stats.rpm) }} <span class="text-xs font-normal text-[#475b7c]">RPM</span></div>
          <div class="mt-0.5 font-mono text-[10.5px] text-[#64748b]">{{ formatTokens(stats.tpm) }} TPM</div>
        </div>
        <div class="p-3.5">
          <div class="text-[11px] font-medium text-[#475b7c]">网关鉴权时延</div>
          <div class="mt-1 font-mono text-lg font-bold tabular-nums text-[#0c1b3a]">{{ formatDuration(stats.average_gateway_latency_ms || 0) }}</div>
          <div class="mt-0.5 text-[10.5px] text-[#059669]">运行状态：正常</div>
        </div>
      </div>
    </section>

    <!-- Section § 02 / § 03 Split -->
    <div class="grid grid-cols-1 gap-4 lg:grid-cols-12">
      <!-- Left 5 Cols: § 02 统一网关接入规范与通道台账 -->
      <section class="min-w-0 space-y-4 lg:col-span-5">
        <div class="overflow-hidden rounded-lg border border-[#d7e3f6] bg-white shadow-[0_8px_24px_rgba(13,38,92,0.05)]">
          <div
            class="flex items-center justify-between px-4 py-2.5"
            style="background: linear-gradient(110deg, #091e4a 0%, #163d8f 100%);"
          >
            <div class="flex items-center gap-2">
              <span class="rounded bg-[#fbbf24]/20 px-1.5 py-0.5 font-mono text-[11px] font-bold text-[#fbbf24]">§ 02</span>
              <h2 class="text-sm font-bold text-white" style="color: #ffffff;">
                统一网关接入规范与通道台账
              </h2>
            </div>
            <router-link to="/keys" class="text-[11px] font-semibold text-amber-300 hover:underline">管理凭证 →</router-link>
          </div>

          <table class="w-full border-collapse text-xs">
            <tbody>
              <tr class="border-b border-[#e2eaf8]">
                <th class="w-28 border-r border-[#e2eaf8] bg-[#f2f6ff] px-3 py-2 text-left font-medium text-[#334155]">网关服务端点</th>
                <td class="px-3 py-2">
                  <div class="flex items-center justify-between gap-2">
                    <span class="min-w-0 truncate font-mono font-semibold text-[#0c1b3a]">{{ baseUrl }}/v1</span>
                    <button
                      type="button"
                      class="shrink-0 rounded border border-[#c7d7f4] bg-[#eff5ff] px-2 py-0.5 text-[10.5px] font-semibold text-[#1d4ed8] transition hover:bg-[#1d4ed8] hover:text-white"
                      @click="copyText(`${baseUrl}/v1`, 'url')"
                    >
                      {{ copied === 'url' ? '已复制' : '复制' }}
                    </button>
                  </div>
                </td>
              </tr>
              <tr class="border-b border-[#e2eaf8]">
                <th class="border-r border-[#e2eaf8] bg-[#f2f6ff] px-3 py-2 text-left font-medium text-[#334155]">兼容协议标准</th>
                <td class="px-3 py-2 text-[#0c1b3a]">OpenAI / Anthropic 标准接口</td>
              </tr>
              <tr>
                <th class="border-r border-[#e2eaf8] bg-[#f2f6ff] px-3 py-2 text-left font-medium text-[#334155]">鉴权方式</th>
                <td class="px-3 py-2 font-mono text-[11px] text-[#334155]">Bearer 访问凭证 / 租户级隔离</td>
              </tr>
            </tbody>
          </table>

          <div class="border-t border-[#e2eaf8] bg-[#f6f9ff] p-3">
            <div class="mb-2 flex items-center justify-between gap-2">
              <div class="flex items-center overflow-hidden rounded-md border border-[#c7d7f4] bg-white">
                <button
                  v-for="tab in govTabs"
                  :key="tab.id"
                  type="button"
                  class="px-2.5 py-1 text-[11px] font-semibold transition-colors"
                  :class="activeTab === tab.id ? 'bg-[#1d4ed8] text-white' : 'text-[#334155] hover:bg-[#eff5ff]'"
                  @click="activeTab = tab.id"
                >
                  {{ tab.label }}
                </button>
              </div>
              <button
                type="button"
                class="rounded-md bg-[#0b2254] px-2.5 py-1 text-[11px] font-semibold text-white transition hover:bg-[#1d4ed8]"
                @click="copyText(activeSnippet, 'cmd')"
              >
                {{ copied === 'cmd' ? '已复制' : '复制示例' }}
              </button>
            </div>
            <pre class="overflow-x-auto whitespace-pre-wrap break-all rounded-md border border-[#d7e3f6] bg-white p-2.5 font-mono text-[11px] leading-relaxed text-[#0c1b3a]">{{ activeSnippet }}</pre>
          </div>

          <!-- Compact 算力通道分项核算 -->
          <div class="border-t border-[#d7e3f6]">
            <div class="border-b border-[#e2eaf8] bg-[#f2f6ff] px-3 py-1.5 text-[11px] font-bold text-[#0c1b3a]">
              算力通道分项核算
            </div>
            <table class="w-full border-collapse text-[11.5px]">
              <thead>
                <tr class="border-b border-[#e2eaf8] bg-[#f8faff] text-left text-[#475b7c]">
                  <th class="border-r border-[#e2eaf8] px-3 py-1.5 font-medium">通道名称</th>
                  <th class="border-r border-[#e2eaf8] px-2.5 py-1.5 text-right font-medium">请求量</th>
                  <th class="border-r border-[#e2eaf8] px-2.5 py-1.5 text-right font-medium">Token</th>
                  <th class="px-3 py-1.5 text-right font-medium">累计核算</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="c in clusters" :key="c.platform" class="border-b border-[#e8effa] last:border-b-0">
                  <td class="border-r border-[#e8effa] px-3 py-1.5 font-semibold text-[#0c1b3a]">{{ getPublicPlatformLabel(c.platform) }}</td>
                  <td class="border-r border-[#e8effa] px-2.5 py-1.5 text-right font-mono tabular-nums text-[#334155]">{{ formatNumber(c.total_requests) }}</td>
                  <td class="border-r border-[#e8effa] px-2.5 py-1.5 text-right font-mono tabular-nums text-[#334155]">{{ formatTokens(c.total_tokens) }}</td>
                  <td class="px-3 py-1.5 text-right font-mono font-bold tabular-nums text-[#1d4ed8]">${{ formatCost(c.total_actual_cost) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </section>

      <!-- Right 7 Cols: § 03 模型调用明细核算表与 7 日负荷走势 -->
      <section class="min-w-0 space-y-4 lg:col-span-7">
        <div class="overflow-hidden rounded-lg border border-[#d7e3f6] bg-white shadow-[0_8px_24px_rgba(13,38,92,0.05)]">
          <div
            class="flex items-center justify-between px-4 py-2.5"
            style="background: linear-gradient(110deg, #091e4a 0%, #163d8f 100%);"
          >
            <div class="flex items-center gap-2">
              <span class="rounded bg-[#fbbf24]/20 px-1.5 py-0.5 font-mono text-[11px] font-bold text-[#fbbf24]">§ 03</span>
              <h2 class="text-sm font-bold text-white" style="color: #ffffff;">
                模型调用明细核算表与 7 日负荷走势
              </h2>
            </div>
            <router-link to="/usage" class="text-[11px] font-semibold text-amber-300 hover:underline">查看完整流水 →</router-link>
          </div>

          <div class="max-h-72 overflow-auto">
            <table class="w-full border-collapse text-xs">
              <thead class="sticky top-0 z-10 bg-[#f2f6ff]">
                <tr class="border-b border-[#d7e3f6] bg-[#f2f6ff] text-[#334155]">
                  <th class="w-12 border-r border-[#e2eaf8] px-2 py-2 text-center font-semibold">序号</th>
                  <th class="border-r border-[#e2eaf8] px-3 py-2 text-left font-semibold">模型标识</th>
                  <th class="border-r border-[#e2eaf8] px-2.5 py-2 text-right font-semibold">调用次数</th>
                  <th class="border-r border-[#e2eaf8] px-2.5 py-2 text-right font-semibold">Token 总量</th>
                  <th class="w-32 border-r border-[#e2eaf8] px-2.5 py-2 text-left font-semibold">消耗占比</th>
                  <th class="px-3 py-2 text-right font-semibold">核算金额</th>
                </tr>
              </thead>
              <tbody>
                <tr v-if="models.length === 0">
                  <td colspan="6" class="px-4 py-6 text-center text-[#64748b]">当前周期暂无模型调用核算记录</td>
                </tr>
                <tr v-for="(m, idx) in models" :key="m.model" class="border-b border-[#e8effa] even:bg-[#f8faff]">
                  <td class="border-r border-[#e8effa] px-2 py-2 text-center font-mono text-[11px] font-semibold text-[#1d4ed8]">
                    {{ String(idx + 1).padStart(2, '0') }}
                  </td>
                  <td class="border-r border-[#e8effa] px-3 py-2 font-mono font-semibold text-[#0c1b3a]">{{ m.model }}</td>
                  <td class="border-r border-[#e8effa] px-2.5 py-2 text-right font-mono tabular-nums text-[#334155]">{{ formatNumber(m.requests) }}</td>
                  <td class="border-r border-[#e8effa] px-2.5 py-2 text-right font-mono tabular-nums text-[#334155]">{{ formatTokens(m.total_tokens) }}</td>
                  <td class="border-r border-[#e8effa] px-2.5 py-2">
                    <div class="flex items-center gap-1.5">
                      <div class="h-2 flex-1 overflow-hidden rounded-full bg-[#e8f0fe]">
                        <div class="h-full rounded-full" :style="`width:${modelSharePct(m.total_tokens)}%; background: linear-gradient(90deg, #1d4ed8, #0ea5e9);`" />
                      </div>
                      <span class="w-9 text-right font-mono text-[10.5px] text-[#334155]">{{ modelSharePct(m.total_tokens) }}%</span>
                    </div>
                  </td>
                  <td class="px-3 py-2 text-right font-mono font-bold tabular-nums text-[#1d4ed8]">${{ formatCost(m.actual_cost) }}</td>
                </tr>
              </tbody>
            </table>
          </div>

          <div class="p-3">
            <TokenUsageTrend :trend-data="trend" :loading="loadingCharts" title="近 7 日算力负荷走势" />
          </div>
        </div>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import type { UserDashboardStats } from '@/api/usage'
import type { ModelStat, TrendDataPoint, UsageLog } from '@/types'
import { useAppStore } from '@/stores'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import TokenUsageTrend from '@/components/charts/TokenUsageTrend.vue'
import { resolveFacadeApiBaseUrl, resolveFacadeSkinId } from '@/features/home/marketProfile.tk'
import { getPublicPlatformLabel, normalizePlatformDashboardStats } from '@/utils/publicPlatforms'
import { formatDateTime } from '@/utils/format'

const props = defineProps<{
  stats: UserDashboardStats
  balance: number
  trend: TrendDataPoint[]
  models: ModelStat[]
  recentUsage: UsageLog[]
  loadingCharts: boolean
  loadingUsage: boolean
}>()

defineEmits<{
  refresh: []
}>()

const appStore = useAppStore()
const hostname = typeof window !== 'undefined' ? window.location.hostname : ''
const skinId = computed(() => resolveFacadeSkinId(hostname))
const baseUrl = computed(() =>
  resolveFacadeApiBaseUrl(hostname, appStore.cachedPublicSettings?.api_base_url || appStore.apiBaseUrl).replace(/\/+$/, ''),
)

const cmTabs = [
  { id: 'claude', label: 'Claude Code' },
  { id: 'python', label: 'Python SDK' },
  { id: 'curl', label: 'cURL' },
] as const
const govTabs = [
  { id: 'claude', label: 'Claude CLI' },
  { id: 'python', label: 'Python' },
  { id: 'curl', label: 'cURL' },
] as const
const activeTab = ref<'claude' | 'python' | 'curl'>('claude')
const copied = ref('')

const activeSnippet = computed(() => {
  if (activeTab.value === 'python') {
    return `from openai import OpenAI\n\nclient = OpenAI(\n    base_url="${baseUrl.value}/v1",\n    api_key="YOUR_API_KEY",\n)`
  }
  if (activeTab.value === 'curl') {
    return `curl ${baseUrl.value}/v1/chat/completions \\\n  -H "Authorization: Bearer YOUR_API_KEY" \\\n  -H "Content-Type: application/json" \\\n  -d '{"model":"claude-sonnet-4-5","messages":[{"role":"user","content":"ping"}]}'`
  }
  return `export ANTHROPIC_BASE_URL="${baseUrl.value}"\nexport ANTHROPIC_AUTH_TOKEN="YOUR_API_KEY"\nclaude`
})

const totalModelTokens = computed(() =>
  props.models.reduce((acc, m) => acc + (m.total_tokens || 0), 0),
)

const clusters = computed(() => normalizePlatformDashboardStats(props.stats.by_platform))

function modelSharePct(tokens: number): number {
  if (totalModelTokens.value <= 0) return 0
  return Math.max(2, Math.round((tokens / totalModelTokens.value) * 100))
}

function formatBalance(b: number): string {
  return new Intl.NumberFormat('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 }).format(b)
}
function formatNumber(n: number): string {
  return (n || 0).toLocaleString()
}
function formatCost(c: number): string {
  return (Number.isFinite(c) ? c : 0).toFixed(2)
}
function formatTokens(t: number): string {
  if (t >= 1_000_000) return `${(t / 1_000_000).toFixed(1)}M`
  if (t >= 1000) return `${(t / 1000).toFixed(1)}K`
  return String(t || 0)
}
function formatDuration(ms: number): string {
  return ms >= 1000 ? `${(ms / 1000).toFixed(2)}s` : `${ms.toFixed(0)}ms`
}

async function copyText(text: string, tag: string) {
  try {
    await navigator.clipboard.writeText(text)
    copied.value = tag
    setTimeout(() => { if (copied.value === tag) copied.value = '' }, 1600)
  } catch {
    // ignore headless clipboard errors
  }
}
</script>
