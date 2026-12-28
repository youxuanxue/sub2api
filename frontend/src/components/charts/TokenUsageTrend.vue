<template>
  <div
    class="card overflow-hidden p-4"
    :class="
      skinId === '02'
        ? 'border-[#16424f]'
        : skinId === '03'
          ? 'tk-vc3-chart-cell'
          : skinId === '04'
            ? 'rounded-[24px] border border-[#e6defc] bg-gradient-to-b from-[#fcfbff] to-white shadow-[0_10px_26px_rgba(91,61,245,0.055)]'
            : ''
    "
  >
    <div
      :class="
        skinId === '02'
          ? '-mx-4 -mt-4 mb-4 flex items-center justify-between gap-2 border-b border-[#16424f] bg-[#0b2229] px-4 py-2.5 text-cyan-50'
          : 'mb-4 flex items-center justify-between gap-2'
      "
    >
      <h3 :class="skinId === '02' ? 'font-mono text-xs font-bold uppercase tracking-[0.06em] text-cyan-50' : skinId === '03' ? 'text-sm font-semibold text-[#0b2254]' : 'text-sm font-semibold text-gray-900 dark:text-white'">
        <span v-if="skinId === '03'" class="mr-1.5 font-mono text-[#b45309]">§</span>{{ title || t('admin.dashboard.tokenUsageTrend') }}
      </h3>
      <span
        v-if="skinId === '02'"
        class="rounded border border-cyan-400/40 bg-cyan-500/15 px-2 py-0.5 font-mono text-[9.5px] font-bold uppercase tracking-[0.1em] text-cyan-200"
      >
        7D HISTOGRAM
      </span>
      <span
        v-else-if="skinId === '03'"
        class="rounded border border-[#c7d7f4] bg-[#eff5ff] px-2 py-0.5 font-mono text-[9.5px] font-bold uppercase tracking-[0.08em] text-[#1d4ed8]"
      >
        算力吞吐核算曲线
      </span>
      <span
        v-else-if="skinId === '04'"
        class="rounded-full bg-[#efeafe] px-2 py-0.5 font-mono text-[9.5px] font-bold uppercase tracking-[0.1em] text-[#5b3df5]"
      >
        LIVE WAVE
      </span>
    </div>
    <div v-if="loading" class="flex h-48 items-center justify-center">
      <LoadingSpinner />
    </div>
    <div v-else-if="trendData.length > 0 && skinId === '02' && barChartData" class="h-52">
      <Bar :data="barChartData" :options="barOptions" />
    </div>
    <div v-else-if="trendData.length > 0 && chartData" :class="skinId === '04' ? 'h-52' : 'h-48'">
      <Line :data="chartData" :options="lineOptions" />
    </div>
    <div
      v-else
      class="flex h-48 items-center justify-center text-sm text-gray-500 dark:text-gray-400"
    >
      {{ t('admin.dashboard.noDataAvailable') }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Chart as ChartJS,
  CategoryScale,
  LinearScale,
  PointElement,
  LineElement,
  BarElement,
  BarController,
  LineController,
  Title,
  Tooltip,
  Legend,
  Filler
} from 'chart.js'
import { Line, Bar } from 'vue-chartjs'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import type { TrendDataPoint } from '@/types'

ChartJS.register(
  CategoryScale,
  LinearScale,
  PointElement,
  LineElement,
  BarElement,
  BarController,
  LineController,
  Title,
  Tooltip,
  Legend,
  Filler
)

const { t } = useI18n()

const props = defineProps<{
  trendData: TrendDataPoint[]
  loading?: boolean
  /** Override panel title (e.g. scoped to selected API key / model / group). */
  title?: string
}>()

const isDarkMode = computed(() => {
  return document.documentElement.classList.contains('dark')
})

const skinId = computed(() =>
  typeof document !== 'undefined' ? (document.documentElement.dataset.tkSkin || '').trim() : ''
)

const chartStyle = computed(() => {
  if (skinId.value === '04') {
    return { tension: 0.44, borderWidth: 2.4, pointStyle: 'circle' as const, pointRadius: 2.5, stepped: false as const }
  }
  if (skinId.value === '02') {
    return { tension: 0.12, borderWidth: 2, pointStyle: 'rectRot' as const, pointRadius: 3.5, stepped: false as const }
  }
  if (skinId.value === '03') {
    return { tension: 0, borderWidth: 2.2, pointStyle: 'rect' as const, pointRadius: 3, stepped: 'middle' as const }
  }
  return { tension: 0.3, borderWidth: 2, pointStyle: 'circle' as const, pointRadius: 3, stepped: false as const }
})

const chartColors = computed(() => {
  if (!isDarkMode.value && skinId.value === '04') {
    return {
      text: '#464062',
      grid: '#efeaf8',
      input: '#5b3df5',
      output: '#10b981',
      cacheCreation: '#f59e0b',
      cacheRead: '#ec4899',
      cacheHitRate: '#7c3aed'
    }
  }
  if (!isDarkMode.value && skinId.value === '02') {
    return {
      text: '#36505c',
      grid: '#ddeef2',
      input: '#00848b',
      output: '#22c1d6',
      cacheCreation: '#5eead4',
      cacheRead: '#0284c7',
      cacheHitRate: '#f96322'
    }
  }
  if (!isDarkMode.value && skinId.value === '03') {
    return {
      text: '#334155',
      grid: '#e1ebfa',
      input: '#1d4ed8',
      output: '#0ea5e9',
      cacheCreation: '#f59e0b',
      cacheRead: '#0d265c',
      cacheHitRate: '#d97706'
    }
  }
  return {
    text: isDarkMode.value ? '#e5e7eb' : '#374151',
    grid: isDarkMode.value ? '#374151' : '#e5e7eb',
    input: '#3b82f6',
    output: '#10b981',
    cacheCreation: '#f59e0b',
    cacheRead: '#06b6d4',
    cacheHitRate: '#8b5cf6'
  }
})

const chartData = computed(() => {
  if (!props.trendData?.length) return null

  const t = chartStyle.value.tension
  const bw = chartStyle.value.borderWidth
  const ps = chartStyle.value.pointStyle
  const pr = chartStyle.value.pointRadius
  const st = chartStyle.value.stepped

  return {
    labels: props.trendData.map((d) => d.date),
    datasets: [
      {
        label: 'Input',
        data: props.trendData.map((d) => d.input_tokens),
        borderColor: chartColors.value.input,
        backgroundColor: `${chartColors.value.input}20`,
        borderWidth: bw,
        pointStyle: ps,
        pointRadius: pr,
        fill: true,
        tension: t,
        ...(st ? { stepped: st } : {})
      },
      {
        label: 'Output',
        data: props.trendData.map((d) => d.output_tokens),
        borderColor: chartColors.value.output,
        backgroundColor: `${chartColors.value.output}20`,
        borderWidth: bw,
        pointStyle: ps,
        pointRadius: pr,
        fill: true,
        tension: t,
        ...(st ? { stepped: st } : {})
      },
      {
        label: 'Cache Creation',
        data: props.trendData.map((d) => d.cache_creation_tokens),
        borderColor: chartColors.value.cacheCreation,
        backgroundColor: `${chartColors.value.cacheCreation}20`,
        borderWidth: bw,
        pointStyle: ps,
        pointRadius: pr,
        fill: true,
        tension: t,
        ...(st ? { stepped: st } : {})
      },
      {
        label: 'Cache Read',
        data: props.trendData.map((d) => d.cache_read_tokens),
        borderColor: chartColors.value.cacheRead,
        backgroundColor: `${chartColors.value.cacheRead}20`,
        borderWidth: bw,
        pointStyle: ps,
        pointRadius: pr,
        fill: true,
        tension: t,
        ...(st ? { stepped: st } : {})
      },
      {
        label: 'Cache Hit Rate',
        data: props.trendData.map((d) => {
          const totalPromptTokens = d.input_tokens + d.cache_read_tokens + d.cache_creation_tokens
          return totalPromptTokens > 0 ? (d.cache_read_tokens / totalPromptTokens) * 100 : 0
        }),
        borderColor: chartColors.value.cacheHitRate,
        backgroundColor: `${chartColors.value.cacheHitRate}20`,
        borderWidth: bw,
        pointStyle: ps,
        pointRadius: pr,
        borderDash: [5, 5],
        fill: false,
        tension: t,
        ...(st ? { stepped: st } : {}),
        yAxisID: 'yPercent'
      }
    ]
  }
})

const barChartData = computed<any>(() => {
  if (!props.trendData?.length) return null
  return {
    labels: props.trendData.map((d) => d.date),
    datasets: [
      {
        label: 'Input',
        data: props.trendData.map((d) => d.input_tokens),
        backgroundColor: '#00848b',
        borderRadius: 2,
        barPercentage: 0.62,
        stack: 'tokens'
      },
      {
        label: 'Output',
        data: props.trendData.map((d) => d.output_tokens),
        backgroundColor: '#22c1d6',
        borderRadius: 2,
        barPercentage: 0.62,
        stack: 'tokens'
      },
      {
        label: 'Cache Creation',
        data: props.trendData.map((d) => d.cache_creation_tokens),
        backgroundColor: '#5eead4',
        borderRadius: 2,
        barPercentage: 0.62,
        stack: 'tokens'
      },
      {
        label: 'Cache Read',
        data: props.trendData.map((d) => d.cache_read_tokens),
        backgroundColor: '#0284c7',
        borderRadius: 2,
        barPercentage: 0.62,
        stack: 'tokens'
      },
      {
        type: 'line' as const,
        label: 'Cache Hit Rate',
        data: props.trendData.map((d) => {
          const totalPromptTokens = d.input_tokens + d.cache_read_tokens + d.cache_creation_tokens
          return totalPromptTokens > 0 ? (d.cache_read_tokens / totalPromptTokens) * 100 : 0
        }),
        borderColor: '#f96322',
        backgroundColor: '#f96322',
        borderWidth: 2,
        borderDash: [4, 3],
        pointRadius: 3,
        pointStyle: 'rectRot' as const,
        fill: false,
        tension: 0.15,
        yAxisID: 'yPercent'
      }
    ]
  }
})

const barOptions = computed<any>(() => ({
  responsive: true,
  maintainAspectRatio: false,
  interaction: { intersect: false, mode: 'index' as const },
  plugins: {
    legend: {
      position: 'top' as const,
      labels: {
        color: chartColors.value.text,
        usePointStyle: true,
        padding: 12,
        font: { size: 10.5 }
      }
    },
    tooltip: {
      callbacks: {
        label: (context: any) => {
          if (context.dataset.yAxisID === 'yPercent') {
            return `${context.dataset.label}: ${Number(context.raw).toFixed(1)}%`
          }
          return `${context.dataset.label}: ${formatTokens(Number(context.raw))}`
        },
        footer: (tooltipItems: any) => {
          const dataIndex = tooltipItems[0]?.dataIndex
          if (dataIndex !== undefined && props.trendData[dataIndex]) {
            const data = props.trendData[dataIndex]
            return `Actual: $${formatCost(data.actual_cost)} | Standard: $${formatCost(data.cost)}`
          }
          return ''
        }
      }
    }
  },
  scales: {
    x: {
      stacked: true,
      grid: { display: false },
      ticks: { color: chartColors.value.text, font: { size: 10 } }
    },
    y: {
      stacked: true,
      grid: { color: chartColors.value.grid },
      ticks: {
        color: chartColors.value.text,
        font: { size: 10 },
        callback: (value: string | number) => formatTokens(Number(value))
      }
    },
    yPercent: {
      position: 'right' as const,
      min: 0,
      max: 100,
      grid: { drawOnChartArea: false },
      ticks: {
        color: '#f96322',
        font: { size: 10 },
        callback: (value: string | number) => `${value}%`
      }
    }
  }
}))

const lineOptions = computed(() => ({
  responsive: true,
  maintainAspectRatio: false,
  interaction: {
    intersect: false,
    mode: 'index' as const
  },
  plugins: {
    legend: {
      position: 'top' as const,
      labels: {
        color: chartColors.value.text,
        usePointStyle: true,
        pointStyle: chartStyle.value.pointStyle,
        padding: 15,
        font: {
          size: 11
        }
      }
    },
    tooltip: {
      callbacks: {
        label: (context: any) => {
          if (context.dataset.yAxisID === 'yPercent') {
            return `${context.dataset.label}: ${context.raw.toFixed(1)}%`
          }
          return `${context.dataset.label}: ${formatTokens(context.raw)}`
        },
        footer: (tooltipItems: any) => {
          const dataIndex = tooltipItems[0]?.dataIndex
          if (dataIndex !== undefined && props.trendData[dataIndex]) {
            const data = props.trendData[dataIndex]
            return `Actual: $${formatCost(data.actual_cost)} | Standard: $${formatCost(data.cost)}`
          }
          return ''
        }
      }
    }
  },
  scales: {
    x: {
      grid: {
        color: chartColors.value.grid
      },
      ticks: {
        color: chartColors.value.text,
        font: {
          size: 10
        }
      }
    },
    y: {
      grid: {
        color: chartColors.value.grid
      },
      ticks: {
        color: chartColors.value.text,
        font: {
          size: 10
        },
        callback: (value: string | number) => formatTokens(Number(value))
      }
    },
    yPercent: {
      position: 'right' as const,
      min: 0,
      max: 100,
      grid: {
        drawOnChartArea: false
      },
      ticks: {
        color: chartColors.value.cacheHitRate,
        font: {
          size: 10
        },
        callback: (value: string | number) => `${value}%`
      }
    }
  }
}))

const formatTokens = (value: number): string => {
  if (value >= 1_000_000_000) {
    return `${(value / 1_000_000_000).toFixed(2)}B`
  } else if (value >= 1_000_000) {
    return `${(value / 1_000_000).toFixed(2)}M`
  } else if (value >= 1_000) {
    return `${(value / 1_000).toFixed(2)}K`
  }
  return value.toLocaleString()
}

const formatCost = (value: number): string => {
  if (value >= 1000) {
    return (value / 1000).toFixed(2) + 'K'
  } else if (value >= 1) {
    return value.toFixed(2)
  } else if (value >= 0.01) {
    return value.toFixed(3)
  }
  return value.toFixed(4)
}
</script>
