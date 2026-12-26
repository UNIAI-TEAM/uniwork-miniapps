package uniworkapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

const hookSecret = "uwhook_test_only_value"

type hookCall struct {
	header http.Header
	body   string
}

// hookServer answers each try in turn, the last answer again after that.
func hookServer(t *testing.T, answers ...http.HandlerFunc) (WebhookEvent, *[]hookCall) {
	t.Helper()
	before := resultPauses
	resultPauses = []time.Duration{0, 0, 0, 0, 0}
	t.Cleanup(func() { resultPauses = before })
	calls := &[]hookCall{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*calls = append(*calls, hookCall{header: r.Header.Clone(), body: string(body)})
		answers[min(len(*calls), len(answers))-1](w, r)
	}))
	t.Cleanup(server.Close)
	// The test server listens on 127.0.0.1; plain http is taken for localhost.
	address := strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	return WebhookEvent{URL: address + "/hooks/s/s1", Secret: hookSecret, ID: "order-PO-1-created", Data: map[string]any{"code": "PO-1"}}, calls
}

func reply(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func refusal(status int, code string) http.HandlerFunc {
	return reply(status, fmt.Sprintf(`{"error":{"code":%q,"message":"echo %s"}}`, code, hookSecret))
}

var accepted = reply(http.StatusAccepted, `{"status":"accepted"}`)

// The same vector as the TypeScript SDK and the server: the signature covers the event id.
func TestSignWebhookCoversTheEventID(t *testing.T) {
	got := signWebhook("test", 1700000000, "evt_1", []byte(`{"a":1}`))
	if got != "t=1700000000,v1=789f03d11abd56086d87faf8c72090ca7d3b1795d5085f63fc99a7175490fd5f" {
		t.Fatal(got)
	}
}

func TestSendWebhookEventSignsAsUniWorkChecks(t *testing.T) {
	event, calls := hookServer(t, accepted)
	if err := SendWebhookEvent(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	sent := (*calls)[0]
	signature := sent.header.Get("X-UniWork-Signature")
	signed, _, _ := strings.Cut(strings.TrimPrefix(signature, "t="), ",")
	at, err := strconv.ParseInt(signed, 10, 64)
	if err != nil || signature != signWebhook(hookSecret, at, "order-PO-1-created", []byte(sent.body)) || time.Since(time.Unix(at, 0)) > time.Minute {
		t.Fatalf("signed %q: %v", signature, err)
	}
	if sent.header.Get("X-UniWork-Event-Id") != "order-PO-1-created" || sent.header.Get("Content-Type") != "application/json" || sent.body != `{"code":"PO-1"}` {
		t.Fatalf("sent %v %q", sent.header, sent.body)
	}
}

func TestSendWebhookEventTriesAgainWithTheSameID(t *testing.T) {
	event, calls := hookServer(t, refusal(503, "internal"), refusal(429, "rate_limited"), accepted)
	if err := SendWebhookEvent(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 3 {
		t.Fatalf("%d tries", len(*calls))
	}
	for _, c := range *calls {
		if c.header.Get("X-UniWork-Event-Id") != event.ID || c.body != (*calls)[0].body {
			t.Fatalf("another event: %v %q", c.header, c.body)
		}
	}
}

func TestSendWebhookEventRefusals(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer http.HandlerFunc
		code   string
		status int
		tries  int
	}{
		{"signature", refusal(401, "invalid_signature"), "invalid_signature", 401, 1},
		{"schema", reply(422, `{"error":{"code":"payload_invalid","fields":{"inputs":{"total":"type_mismatch"}}}}`), "payload_invalid", 422, 1},
		{"redirect", reply(302, ""), "unexpected_answer", 302, 1},
		{"not UniWork's", reply(404, "<html>"), "unexpected_answer", 404, 1},
		{"a code that holds the secret", refusal(400, "x "+hookSecret), "unexpected_answer", 400, 1},
		{"always busy", refusal(503, "internal"), "internal", 503, 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event, calls := hookServer(t, tc.answer)
			err := SendWebhookEvent(context.Background(), event)
			var failed *WebhookError
			if !errors.As(err, &failed) || failed.Code != tc.code || failed.Status != tc.status || len(*calls) != tc.tries {
				t.Fatalf("got %v after %d tries", err, len(*calls))
			}
			if strings.Contains(err.Error(), hookSecret) {
				t.Fatal("the error shows the secret")
			}
			if tc.code == "payload_invalid" && err.Error() != "uniworkapp: UniWork did not take the event: payload_invalid (total: type_mismatch)" {
				t.Fatal(err)
			}
		})
	}
}

func TestSendWebhookEventSendsNothing(t *testing.T) {
	for _, tc := range []struct {
		code   string
		change func(*WebhookEvent)
	}{
		{"missing_secret", func(e *WebhookEvent) { e.Secret = "" }},
		{"insecure_url", func(e *WebhookEvent) { e.URL = "http://erp.example.com/hook" }},
		{"insecure_url", func(e *WebhookEvent) { e.URL = "not an address" }},
		{"invalid_event_id", func(e *WebhookEvent) { e.ID = "" }},
		{"invalid_event_id", func(e *WebhookEvent) { e.ID = strings.Repeat("x", 101) }},
		{"invalid_event_id", func(e *WebhookEvent) { e.ID = "đơn-1" }},
		{"invalid_event_id", func(e *WebhookEvent) { e.ID = "ends with a space " }},
		{"invalid_event_id", func(e *WebhookEvent) { e.ID = "a b" }},
		{"invalid_event_id", func(e *WebhookEvent) { e.ID = "order/1" }},
		{"invalid_event_id", func(e *WebhookEvent) { e.ID = "order{1}" }},
		{"invalid_event_id", func(e *WebhookEvent) { e.ID = "a\n" }},
		{"payload_too_large", func(e *WebhookEvent) { e.Data = map[string]string{"note": strings.Repeat("x", 256<<10)} }},
	} {
		event, calls := hookServer(t, accepted)
		tc.change(&event)
		var failed *WebhookError
		if err := SendWebhookEvent(context.Background(), event); !errors.As(err, &failed) || failed.Code != tc.code || len(*calls) != 0 {
			t.Fatalf("%s: got %v after %d tries", tc.code, err, len(*calls))
		}
	}
	event, calls := hookServer(t, accepted)
	event.ID = "A.z-0_9:" + strings.Repeat("b", 92)
	if err := SendWebhookEvent(context.Background(), event); err != nil || len(*calls) != 1 {
		t.Fatalf("an id of 100 characters: %v", err)
	}
}

func TestSendWebhookEventStopsWithItsContext(t *testing.T) {
	event, _ := hookServer(t, refusal(503, "internal"))
	resultPauses = []time.Duration{time.Hour}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := SendWebhookEvent(ctx, event); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
}

func TestSendWebhookEventWaitsAsLongAsAGatewayAsks(t *testing.T) {
	gateway := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, "<html>")
	}
	event, calls := hookServer(t, gateway, accepted)
	started := time.Now()
	if err := SendWebhookEvent(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if waited := time.Since(started); waited < time.Second || len(*calls) != 2 {
		t.Fatalf("waited %v, %d tries", waited, len(*calls))
	}
}

func TestAPrintedOrEncodedWebhookEventShowsNoSecret(t *testing.T) {
	event := WebhookEvent{URL: "https://x", Secret: hookSecret, ID: "e1"}
	encoded, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	for _, shown := range []string{fmt.Sprint(event), fmt.Sprintf("%+v %#v %s", &event, event, event), string(encoded)} {
		if strings.Contains(shown, hookSecret) {
			t.Fatal(shown)
		}
	}
}

func TestACallOfATriggerHasNoPersonAndNoConnection(t *testing.T) {
	var seen *Request
	a := newTestApp(func(_ context.Context, r *Request) (any, error) {
		seen = r
		return nil, nil
	}, nil)
	body := `{"type":"action.invoke","invocation_id":"inv-1","action":"list_orders","input":{},` +
		`"context":{"organization_id":"o1","workspace_id":"w1","user_id":"","locale":"vi","surface":"trigger"}}`
	want(t, a.call(body), 200, `{"output":{}}`)
	if seen.Context.UserID != "" || seen.Context.Surface != "trigger" || seen.Connection != nil || seen.AccessToken() != "" {
		t.Fatalf("%+v", seen.Context)
	}
}
