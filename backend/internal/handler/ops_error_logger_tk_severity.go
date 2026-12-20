package handler

// classifyOpsErrorSeverity determines ops_error_logs.severity while keeping full
// error log persistence and observability metrics intact:
//   - Recovered terminal 2xx/3xx requests (status < 400) never page as P1/P2 -> P3.
//   - Client-owned errors (errorOwner == "client", including self-configured API
//     key quota/concurrency/RPM 429s and client-induced upstream 400/429/502s)
//     never page as P1 -> P3.
//   - Genuine terminal platform/provider faults (5xx, empty-pool routing 429,
//     provider upstream 429, upstream 400 bridge errors) retain classifyOpsSeverity
//     unchanged (P1 for 5xx/429, P2 for 400).
func classifyOpsErrorSeverity(errType string, status int, errorOwner string) string {
	if status < 400 || errorOwner == "client" {
		return "P3"
	}
	return classifyOpsSeverity(errType, status)
}
