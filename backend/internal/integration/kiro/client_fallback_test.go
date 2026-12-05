package kiro

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"io"
	"net/http"
	"strings"
	"testing"
)

func terminalEventStreamForTest(stopReason string) []byte {
	const (
		headerName = ":event-type"
		eventType  = "metadataEvent"
	)
	payload := []byte(`{"stopReason":"` + stopReason + `"}`)
	var headers bytes.Buffer
	_ = headers.WriteByte(byte(len(headerName)))
	_, _ = headers.WriteString(headerName)
	_ = headers.WriteByte(7)
	var valueLen [2]byte
	binary.BigEndian.PutUint16(valueLen[:], uint16(len(eventType)))
	_, _ = headers.Write(valueLen[:])
	_, _ = headers.WriteString(eventType)

	var frame bytes.Buffer
	var u32 [4]byte
	totalLen := 12 + headers.Len() + len(payload) + 4
	binary.BigEndian.PutUint32(u32[:], uint32(totalLen))
	_, _ = frame.Write(u32[:])
	binary.BigEndian.PutUint32(u32[:], uint32(headers.Len()))
	_, _ = frame.Write(u32[:])
	_, _ = frame.Write([]byte{0, 0, 0, 0})
	_, _ = frame.Write(headers.Bytes())
	_, _ = frame.Write(payload)
	_, _ = frame.Write([]byte{0, 0, 0, 0})
	b := frame.Bytes()
	binary.BigEndian.PutUint32(b[8:12], crc32.ChecksumIEEE(b[:8]))
	binary.BigEndian.PutUint32(b[len(b)-4:], crc32.ChecksumIEEE(b[:len(b)-4]))
	return b
}

// recordingDoer returns 403 for the runtime.kiro.dev gateway and 200 (empty event
// stream) for any legacy amazonaws host, recording every host it is asked to hit.
type recordingDoer struct{ seen []string }

func (d *recordingDoer) Do(req *http.Request) (*http.Response, error) {
	d.seen = append(d.seen, req.URL.Host)
	if strings.Contains(req.URL.Host, "kiro.dev") {
		return &http.Response{
			StatusCode: 403,
			Body:       io.NopCloser(strings.NewReader(`{"__type":"AccessDeniedException"}`)),
			Header:     http.Header{},
		}, nil
	}
	return &http.Response{
		StatusCode: 200,
		Body:       io.NopCloser(bytes.NewReader(terminalEventStreamForTest("END_TURN"))),
		Header:     http.Header{},
	}, nil
}

type readFailureThenSuccessDoer struct {
	seenContextValue any
	calls            int
}

type requestMarkerContextKey struct{}

func (d *readFailureThenSuccessDoer) Do(req *http.Request) (*http.Response, error) {
	d.calls++
	d.seenContextValue = req.Context().Value(requestMarkerContextKey{})
	body := []byte(nil)
	if d.calls == 1 {
		body = []byte{0, 0, 0, 20}
	} else {
		body = terminalEventStreamForTest("END_TURN")
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(bytes.NewReader(body)),
		Header:     http.Header{},
	}, nil
}

func TestCallKiroAPI_ResponseReadFailureFallsThroughWhenConsumerCanReset(t *testing.T) {
	doer := &readFailureThenSuccessDoer{}
	account := &Account{AccessToken: "tok", ProfileArn: "arn:aws:codewhisperer:us-east-1:1:profile/x"}
	resetCalls := 0
	callback := &KiroStreamCallback{ResetForRetry: func() bool {
		resetCalls++
		return true
	}}
	ctx := context.WithValue(context.Background(), requestMarkerContextKey{}, "customer-request")

	if err := CallKiroAPIWithDoerContext(ctx, doer, account, &KiroPayload{}, callback); err != nil {
		t.Fatalf("read failure should fall through to the next endpoint: %v", err)
	}
	if doer.calls != 2 || resetCalls != 1 {
		t.Fatalf("calls=%d resetCalls=%d, want 2 and 1", doer.calls, resetCalls)
	}
	if doer.seenContextValue != "customer-request" {
		t.Fatalf("upstream request did not inherit caller context: %v", doer.seenContextValue)
	}
}

func TestCallKiroAPI_ResponseReadFailureDoesNotReplayCommittedConsumer(t *testing.T) {
	doer := &readFailureThenSuccessDoer{}
	account := &Account{AccessToken: "tok", ProfileArn: "arn:aws:codewhisperer:us-east-1:1:profile/x"}
	callback := &KiroStreamCallback{ResetForRetry: func() bool { return false }}

	err := CallKiroAPIWithDoerContext(context.Background(), doer, account, &KiroPayload{}, callback)
	if err == nil || doer.calls != 1 {
		t.Fatalf("committed consumer must not be replayed: calls=%d err=%v", doer.calls, err)
	}
}

func TestCallKiroAPI_CanceledContextSkipsEndpointAttempts(t *testing.T) {
	doer := &readFailureThenSuccessDoer{}
	account := &Account{AccessToken: "tok", ProfileArn: "arn:aws:codewhisperer:us-east-1:1:profile/x"}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := CallKiroAPIWithDoerContext(ctx, doer, account, &KiroPayload{}, nil)
	if err != context.Canceled || doer.calls != 0 {
		t.Fatalf("canceled request should stop before dialing: calls=%d err=%v", doer.calls, err)
	}
}

func TestCallKiroAPI_OnResponseBodyBeforeParse(t *testing.T) {
	doer := &terminalBodyDoer{}
	account := &Account{AccessToken: "tok", ProfileArn: "arn:aws:codewhisperer:us-east-1:1:profile/x"}
	var sawBody io.ReadCloser
	callback := &KiroStreamCallback{
		OnResponseBody: func(body io.ReadCloser) { sawBody = body },
	}

	if err := CallKiroAPIWithDoerContext(context.Background(), doer, account, &KiroPayload{}, callback); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sawBody == nil || doer.calls != 1 {
		t.Fatalf("OnResponseBody must fire once before parse: sawBody=%v calls=%d", sawBody != nil, doer.calls)
	}
}

type terminalBodyDoer struct {
	calls int
}

func (d *terminalBodyDoer) Do(req *http.Request) (*http.Response, error) {
	d.calls++
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(bytes.NewReader(terminalEventStreamForTest("END_TURN"))),
		Header:     http.Header{},
	}, nil
}

// A 403 from the runtime.kiro.dev gateway must not fail the request immediately;
// it may fall through to the officially transitional q host. This
// is the regression test for the auth-error short-circuit that, before the fix,
// returned immediately and would have surfaced a runtime-only 403 to the customer.
func TestCallKiroAPI_Runtime429DoesNotFallThroughToLegacy(t *testing.T) {
	doer := &hostStatusDoer{runtimeStatus: http.StatusTooManyRequests, runtimeBody: `{"message":"throttled"}`}
	account := &Account{AccessToken: "tok", ProfileArn: "arn:aws:codewhisperer:us-east-1:1:profile/x"}
	err := CallKiroAPIWithDoer(doer, account, &KiroPayload{}, nil)
	if err == nil || !strings.Contains(err.Error(), "quota exhausted on Kiro Runtime") {
		t.Fatalf("runtime 429 must surface as quota exhausted, got %v", err)
	}
	if len(doer.seen) != 1 || !strings.Contains(doer.seen[0], "kiro.dev") {
		t.Fatalf("legacy host must not be called after runtime 429, saw %v", doer.seen)
	}
}

func TestCallKiroAPI_LegacyVersionMaskDoesNotContinue(t *testing.T) {
	doer := &hostStatusDoer{
		runtimeStatus: http.StatusForbidden,
		runtimeBody:   `{"__type":"AccessDeniedException"}`,
		legacyStatus:  http.StatusBadRequest,
		legacyBody:    `{"message":"This version of Kiro is no longer supported. Please update to the latest version of Kiro to continue."}`,
	}
	account := &Account{AccessToken: "tok", ProfileArn: "arn:aws:codewhisperer:us-east-1:1:profile/x"}
	err := CallKiroAPIWithDoer(doer, account, &KiroPayload{}, nil)
	if err == nil || !strings.Contains(err.Error(), "no longer supported") {
		t.Fatalf("legacy version mask must surface, got %v", err)
	}
	if len(doer.seen) != 2 {
		t.Fatalf("expected runtime + one legacy attempt, saw %v", doer.seen)
	}
}

func TestCallKiroAPI_RuntimeMonthlyQuota402DoesNotFallThrough(t *testing.T) {
	doer := &hostStatusDoer{runtimeStatus: http.StatusPaymentRequired, runtimeBody: `{"message":"You have reached the limit.","reason":"MONTHLY_REQUEST_COUNT"}`}
	account := &Account{AccessToken: "tok", ProfileArn: "arn:aws:codewhisperer:us-east-1:1:profile/x"}
	err := CallKiroAPIWithDoer(doer, account, &KiroPayload{}, nil)
	if err == nil || !strings.Contains(err.Error(), "HTTP 402") || !strings.Contains(err.Error(), "reached the limit") {
		t.Fatalf("monthly quota 402 must surface as-is, got %v", err)
	}
	if len(doer.seen) != 1 || !strings.Contains(doer.seen[0], "kiro.dev") {
		t.Fatalf("legacy host must not be called, saw %v", doer.seen)
	}
}

func TestCallKiroAPI_RuntimeQuota400(t *testing.T) {
	for _, tc := range []struct {
		name    string
		body    string
		monthly bool
	}{
		{"monthly", `{"__type":"com.amazon.kiro.runtimeservice#ServiceQuotaExceededException","reason":"MONTHLY_REQUEST_COUNT","message":"You have reached the limit."}`, true},
		{"other quota", `{"__type":"ServiceQuotaExceededException","reason":"REQUEST_RATE"}`, false},
		{"validation", `{"__type":"ValidationException","reason":"MONTHLY_REQUEST_COUNT"}`, false},
		{"message only", `{"message":"You have reached the limit."}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doer := &hostStatusDoer{runtimeStatus: http.StatusBadRequest, runtimeBody: tc.body}
			account := &Account{AccessToken: "tok", ProfileArn: "arn:aws:codewhisperer:us-east-1:1:profile/x"}
			err := CallKiroAPIWithDoer(doer, account, &KiroPayload{}, nil)
			if tc.monthly {
				if len(doer.seen) != 1 || err == nil || !strings.Contains(err.Error(), tc.body) {
					t.Fatalf("monthly rejection: hosts=%v err=%v", doer.seen, err)
				}
			} else if len(doer.seen) != 2 || err != nil {
				t.Fatalf("expected successful fallback: hosts=%v err=%v", doer.seen, err)
			}
		})
	}
}

func TestCallKiroAPI_RuntimeMonthlyQuotaReasonAloneDoesNotFallThrough(t *testing.T) {
	doer := &hostStatusDoer{runtimeStatus: http.StatusPaymentRequired, runtimeBody: `{"reason":"MONTHLY_REQUEST_COUNT"}`}
	account := &Account{AccessToken: "tok", ProfileArn: "arn:aws:codewhisperer:us-east-1:1:profile/x"}
	err := CallKiroAPIWithDoer(doer, account, &KiroPayload{}, nil)
	if err == nil || len(doer.seen) != 1 {
		t.Fatalf("reason-only monthly quota must not fall through: calls=%v err=%v", doer.seen, err)
	}
}

func TestCallKiroAPI_RuntimeOther402StillFallsThrough(t *testing.T) {
	doer := &hostStatusDoer{runtimeStatus: http.StatusPaymentRequired, runtimeBody: `{"message":"card declined"}`, legacyStatus: http.StatusOK}
	account := &Account{AccessToken: "tok", ProfileArn: "arn:aws:codewhisperer:us-east-1:1:profile/x"}
	if err := CallKiroAPIWithDoer(doer, account, &KiroPayload{}, nil); err != nil {
		t.Fatalf("non-quota runtime 402 should still fall through: %v", err)
	}
	if len(doer.seen) < 2 || !strings.Contains(doer.seen[1], "amazonaws.com") {
		t.Fatalf("expected a legacy attempt, saw %v", doer.seen)
	}
}

func TestCallKiroAPI_Runtime403FallsThroughToLegacy(t *testing.T) {
	doer := &recordingDoer{}
	account := &Account{AccessToken: "tok", ProfileArn: "arn:aws:codewhisperer:us-east-1:1:profile/x"}
	if err := CallKiroAPIWithDoer(doer, account, &KiroPayload{}, nil); err != nil {
		t.Fatalf("runtime 403 should fall through to a legacy 200, got error: %v", err)
	}
	if len(doer.seen) < 2 {
		t.Fatalf("expected fall-through to legacy, doer only saw: %v", doer.seen)
	}
	if !strings.Contains(doer.seen[0], "kiro.dev") {
		t.Fatalf("runtime.kiro.dev must be tried first, saw: %v", doer.seen)
	}
	var hitLegacy bool
	for _, h := range doer.seen[1:] {
		if strings.Contains(h, "amazonaws.com") {
			hitLegacy = true
		}
	}
	if !hitLegacy {
		t.Fatalf("a runtime 403 must fall through to a legacy amazonaws host, saw: %v", doer.seen)
	}
}

// A 403 from a legacy amazonaws host still short-circuits (same token would be
// rejected on the sibling amazonaws hosts) — i.e. the fall-through is scoped to the
// cross-gateway runtime.kiro.dev case, not a blanket retry of auth errors.
func TestCallKiroAPI_LegacyAuthErrorStillShortCircuits(t *testing.T) {
	doer := &legacy403Doer{}
	account := &Account{AccessToken: "tok", ProfileArn: "arn:aws:codewhisperer:us-east-1:1:profile/x"}
	err := CallKiroAPIWithDoer(doer, account, &KiroPayload{}, nil)
	if err == nil {
		t.Fatal("a legacy-host 403 should short-circuit and return an error")
	}
	// runtime (kiro.dev) tried first then exactly one legacy host before returning.
	if len(doer.seen) != 2 {
		t.Fatalf("expected runtime + one legacy host then short-circuit, saw: %v", doer.seen)
	}
}

// hostStatusDoer answers the runtime host with runtimeStatus/runtimeBody and
// every later host with legacyStatus. legacyStatus 0 means 200 plus a terminal
// event stream so a fall-through can succeed.
type hostStatusDoer struct {
	seen          []string
	runtimeStatus int
	runtimeBody   string
	legacyStatus  int
	legacyBody    string
}

func (d *hostStatusDoer) Do(req *http.Request) (*http.Response, error) {
	d.seen = append(d.seen, req.URL.Host)
	if strings.Contains(req.URL.Host, "kiro.dev") {
		return &http.Response{
			StatusCode: d.runtimeStatus,
			Body:       io.NopCloser(strings.NewReader(d.runtimeBody)),
			Header:     http.Header{},
		}, nil
	}
	status := d.legacyStatus
	var body io.Reader = strings.NewReader(`{"ok":true}`)
	if d.legacyBody != "" {
		body = strings.NewReader(d.legacyBody)
	} else if status == 0 || status == http.StatusOK {
		status = http.StatusOK
		body = bytes.NewReader(terminalEventStreamForTest("END_TURN"))
	}
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(body),
		Header:     http.Header{},
	}, nil
}

type legacy403Doer struct{ seen []string }

func (d *legacy403Doer) Do(req *http.Request) (*http.Response, error) {
	d.seen = append(d.seen, req.URL.Host)
	// runtime falls through; the first legacy host 403s and must short-circuit.
	code := 200
	if strings.Contains(req.URL.Host, "kiro.dev") || strings.Contains(req.URL.Host, "amazonaws.com") {
		code = 403
	}
	return &http.Response{
		StatusCode: code,
		Body:       io.NopCloser(strings.NewReader(`{"__type":"AccessDeniedException"}`)),
		Header:     http.Header{},
	}, nil
}
