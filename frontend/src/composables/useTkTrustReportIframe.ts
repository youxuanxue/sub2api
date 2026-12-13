import { computed, onBeforeUnmount, ref } from 'vue'

export interface UseTkTrustReportIframeOptions {
  minHeightCss: string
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
