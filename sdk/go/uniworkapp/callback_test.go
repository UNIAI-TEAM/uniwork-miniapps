package uniworkapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	callbackToken   = "test-callback-token"
	callbackExpires = "2026-12-23T08:02:00Z"
)

type seenCall struct{ Method, Path, Authorization, Body string }

// fakeUniWork is a stand-in for UniWork that answers everything with answer.
func fakeUniWork(t *testing.T, answer http.HandlerFunc) (baseURL string, seen *[]seenCall) {
	t.Helper()
	seen = &[]seenCall{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*seen = append(*seen, seenCall{r.Method, r.URL.EscapedPath(), r.Header.Get("Authorization"), string(body)})
		answer(w, r)
	}))
	t.Cleanup(srv.Close)
	return strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/api/v1/apps/v1", seen
}

func respond(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func clientOf(baseURL string) *Callback {
	return NewCallback(baseURL, callbackToken, time.Date(2026, 12, 23, 8, 2, 0, 0, time.UTC))
}

func wantCallbackError(t *testing.T, err error, code string, status int) *CallbackError {
	t.Helper()
	var failed *CallbackError
	if !errors.As(err, &failed) || failed.Code != code || failed.Status != status {
		t.Fatalf("err = %#v, want %s with status %d", err, code, status)
	}
	return failed
}

// transport swaps what the client sends its requests with.
type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func useTransport(t *testing.T, f transport) {
	before := callbackHTTP.Transport
	callbackHTTP.Transport = f
	t.Cleanup(func() { callbackHTTP.Transport = before })
}

func okResponse(r *http.Request) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"data":{}}`)), Request: r}
}

func TestCallbackWritesWithARequestIDAndReadsWithoutOne(t *testing.T) {
	baseURL, seen := fakeUniWork(t, respond(200, `{"data":{"task_id":"task-1","revision":9007199254740993},"replayed":true}`))
	callback := clientOf(baseURL)

	got, err := callback.Call(context.Background(), "tasks_create", map[string]string{"title": "Pack"}, CallOptions{RequestID: "pack"})
	expected := &CallbackAnswer{Data: map[string]any{"task_id": "task-1", "revision": json.Number("9007199254740993")}, Replayed: true}
	if err != nil || !reflect.DeepEqual(got, expected) {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := callback.Call(context.Background(), "tasks_search", nil, CallOptions{}); err != nil {
		t.Fatal(err)
	}
	calls := []seenCall{
		{"POST", "/api/v1/apps/v1/actions/tasks_create", "Bearer " + callbackToken, `{"input":{"title":"Pack"},"request_id":"pack"}`},
		{"POST", "/api/v1/apps/v1/actions/tasks_search", "Bearer " + callbackToken, `{"input":{}}`},
	}
	if !reflect.DeepEqual(*seen, calls) {
		t.Fatalf("sent %+v", *seen)
	}
}

func TestCallbackReadsTheRowsOfASearch(t *testing.T) {
	baseURL, _ := fakeUniWork(t, respond(200, `{"rows":[{"key":"A-1"}],"next_cursor":"more","new_field":1}`))
	got, err := clientOf(baseURL+"/").Call(context.Background(), "tasks_search", map[string]int{"limit": 1}, CallOptions{})
	if err != nil || !reflect.DeepEqual(got, &CallbackAnswer{Rows: []map[string]any{{"key": "A-1"}}, NextCursor: "more"}) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestCallbackMeTellsWhoTheAppWorksFor(t *testing.T) {
	baseURL, seen := fakeUniWork(t, respond(200, `{"organization_id":"org-a","workspace_id":"ws-1","user_id":"user-1","permissions":["tasks.write"],"expires_at":"`+callbackExpires+`"}`))
	got, err := clientOf(baseURL).Me(context.Background())
	expected := &CallbackMe{"org-a", "ws-1", "user-1", []string{"tasks.write"}, time.Date(2026, 12, 23, 8, 2, 0, 0, time.UTC)}
	if err != nil || !reflect.DeepEqual(got, expected) {
		t.Fatalf("got %+v, %v", got, err)
	}
	if want := (seenCall{"GET", "/api/v1/apps/v1/me", "Bearer " + callbackToken, ""}); (*seen)[0] != want {
		t.Fatalf("sent %+v", (*seen)[0])
	}
}

func TestCallbackReturnsUniWorksRefusal(t *testing.T) {
	baseURL, _ := fakeUniWork(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "17")
		respond(429, `{"error":{"code":"rate_limited","message":"Slow down."}}`)(w, r)
	})
	_, err := clientOf(baseURL).Me(context.Background())
	if failed := wantCallbackError(t, err, "rate_limited", 429); failed.RetryAfter != 17*time.Second || failed.Message != "Slow down." {
		t.Fatalf("got %+v", failed)
	}

	baseURL, _ = fakeUniWork(t, respond(403, `{"error":{"code":"read_cannot_write","message":"No."}}`))
	_, err = clientOf(baseURL).Call(context.Background(), "tasks_create", nil, CallOptions{})
	if failed := wantCallbackError(t, err, "read_cannot_write", 403); failed.RetryAfter != 0 {
		t.Fatalf("got %+v", failed)
	}
}

func TestCallbackTellsWhereAChangedCardStands(t *testing.T) {
	for fields, want := range map[string]int{`{"revision":4}`: 4, `{"revision":"` + callbackToken + `"}`: 0, `null`: 0} {
		baseURL, _ := fakeUniWork(t, respond(409, `{"error":{"code":"card_changed","message":"No.","fields":`+fields+`}}`))
		_, err := clientOf(baseURL).Call(context.Background(), "chat_update_card", nil, CallOptions{})
		if failed := wantCallbackError(t, err, "card_changed", 409); failed.Revision != want {
			t.Errorf("%s: revision %d, want %d", fields, failed.Revision, want)
		}
	}
}

func TestCallbackKeepsAnEchoedTokenOutOfTheError(t *testing.T) {
	baseURL, _ := fakeUniWork(t, respond(401, `{"error":{"code":"bad_token","message":"Bearer `+callbackToken+` and `+callbackToken+` are not valid."}}`))
	_, err := clientOf(baseURL).Me(context.Background())
	if failed := wantCallbackError(t, err, "bad_token", 401); failed.Message != "Bearer [redacted] and [redacted] are not valid." {
		t.Fatalf("message = %q", failed.Message)
	}

	baseURL, _ = fakeUniWork(t, respond(401, `{"error":{"code":"bad `+callbackToken+`","message":"No."}}`))
	_, err = clientOf(baseURL).Call(context.Background(), "tasks_get", nil, CallOptions{})
	if failed := wantCallbackError(t, err, "unexpected_answer", 401); strings.Contains(fmt.Sprintf("%+v", *failed), callbackToken) {
		t.Fatalf("got %+v", *failed)
	}
}

func TestCallbackTakesOnlyAWholeAnswerOfAnAction(t *testing.T) {
	for _, body := range []string{
		`{}`,
		`{"replayed":true}`,
		`{"data":{},"rows":[]}`,
		`{"data":null}`,
		`{"data":[]}`,
		`{"data":null,"rows":[]}`,
		`{"rows":{}}`,
		`{"rows":[1]}`,
		`{"rows":[null]}`,
		`{"rows":[],"next_cursor":1}`,
		`{"rows":[],"next_cursor":null}`,
		`{"data":{},"replayed":"yes"}`,
		`{"data":{},"replayed":null}`,
	} {
		t.Run(body, func(t *testing.T) {
			baseURL, _ := fakeUniWork(t, respond(200, body))
			_, err := clientOf(baseURL).Call(context.Background(), "tasks_search", nil, CallOptions{})
			wantCallbackError(t, err, "unexpected_answer", 200)
		})
	}
}

func TestCallbackDoesNotTakeAnythingElseForAnAnswer(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
	}{{502, "<html>"}, {200, "[]"}, {200, "null"}, {200, "{"}, {200, "{} x"}, {200, `{"data":[],"permissions":"all"}`}} {
		baseURL, _ := fakeUniWork(t, respond(c.status, c.body))
		_, err := clientOf(baseURL).Call(context.Background(), "tasks_search", nil, CallOptions{})
		wantCallbackError(t, err, "unexpected_answer", c.status)
		_, err = clientOf(baseURL).Me(context.Background())
		wantCallbackError(t, err, "unexpected_answer", c.status)
	}
}

func TestCallbackMeNeedsAWholeAnswer(t *testing.T) {
	baseURL, _ := fakeUniWork(t, respond(200, `{"organization_id":"org-a"}`))
	_, err := clientOf(baseURL).Me(context.Background())
	wantCallbackError(t, err, "unexpected_answer", 200)

	// The permissions belong to it, and may be none.
	const me = `{"organization_id":"org-a","workspace_id":"ws-1","user_id":"user-1","expires_at":"` + callbackExpires + `"`
	for _, body := range []string{me + `}`, me + `,"permissions":null}`} {
		baseURL, _ = fakeUniWork(t, respond(200, body))
		_, err = clientOf(baseURL).Me(context.Background())
		wantCallbackError(t, err, "unexpected_answer", 200)
	}
	baseURL, _ = fakeUniWork(t, respond(200, me+`,"permissions":[]}`))
	if got, err := clientOf(baseURL).Me(context.Background()); err != nil || len(got.Permissions) != 0 {
		t.Fatalf("got %+v, %v", got, err)
	}

	// Nobody is present in a call of a trigger: the id is "", and still there.
	const nobody = `{"organization_id":"org-a","workspace_id":"ws-1","permissions":[],"expires_at":"` + callbackExpires + `"`
	for _, body := range []string{nobody + `}`, nobody + `,"user_id":null}`} {
		baseURL, _ = fakeUniWork(t, respond(200, body))
		_, err = clientOf(baseURL).Me(context.Background())
		wantCallbackError(t, err, "unexpected_answer", 200)
	}
	baseURL, _ = fakeUniWork(t, respond(200, nobody+`,"user_id":""}`))
	if got, err := clientOf(baseURL).Me(context.Background()); err != nil || got.UserID != "" || got.WorkspaceID != "ws-1" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestCallbackDoesNotFollowARedirectWithTheToken(t *testing.T) {
	other, seen := fakeUniWork(t, respond(200, `{}`))
	baseURL, _ := fakeUniWork(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other, http.StatusTemporaryRedirect)
	})
	_, err := clientOf(baseURL).Call(context.Background(), "tasks_search", nil, CallOptions{})
	wantCallbackError(t, err, "unexpected_answer", 307)
	if len(*seen) != 0 {
		t.Fatalf("the redirect was followed: %+v", *seen)
	}
}

func TestCallbackGoesOverHTTPSOnly(t *testing.T) {
	var sent []string
	useTransport(t, func(r *http.Request) (*http.Response, error) {
		sent = append(sent, r.URL.String())
		return okResponse(r), nil
	})
	for _, baseURL := range []string{"http://uniwork.example/api", "http://localhost.example/api", "ftp://localhost/api", "uniwork.example", "https://", ""} {
		_, err := clientOf(baseURL).Me(context.Background())
		wantCallbackError(t, err, "insecure_base_url", 0)
	}
	if _, err := clientOf("https://uniwork.example/api/v1/apps/v1").Call(context.Background(), "a/../b", nil, CallOptions{}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"https://uniwork.example/api/v1/apps/v1/actions/a%2F..%2Fb"}; !reflect.DeepEqual(sent, want) {
		t.Fatalf("sent to %q", sent)
	}
}

func TestCallbackGivesAReadTenSecondsAndAWriteTwenty(t *testing.T) {
	var waits []time.Duration
	useTransport(t, func(r *http.Request) (*http.Response, error) {
		deadline, _ := r.Context().Deadline()
		waits = append(waits, time.Until(deadline).Round(time.Second))
		return okResponse(r), nil
	})
	for _, id := range []string{"", "one"} {
		if _, err := clientOf("https://uniwork.example").Call(context.Background(), "tasks_create", nil, CallOptions{RequestID: id}); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(waits, []time.Duration{10 * time.Second, 20 * time.Second}) {
		t.Fatalf("waits = %v", waits)
	}
}

func TestCallbackSaysWhyThereIsNoAnswer(t *testing.T) {
	useTransport(t, func(*http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("late: %w", context.DeadlineExceeded)
	})
	_, err := clientOf("https://uniwork.example").Me(context.Background())
	wantCallbackError(t, err, "timeout", 0)

	useTransport(t, func(r *http.Request) (*http.Response, error) {
		return nil, errors.New("refused " + r.Header.Get("Authorization"))
	})
	_, err = clientOf("https://uniwork.example").Me(context.Background())
	wantCallbackError(t, err, "network_error", 0)

	// The caller's own end stays what it is.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := clientOf("https://uniwork.example").Me(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestCallbackNeverShowsItsToken(t *testing.T) {
	useTransport(t, func(r *http.Request) (*http.Response, error) {
		return nil, errors.New("refused " + r.Header.Get("Authorization"))
	})
	callback := clientOf("https://uniwork.example")
	_, err := callback.Me(context.Background())
	request := Request{Callback: callback}
	for _, value := range []any{callback, *callback, err, request, &request, []Callback{*callback}} {
		encoded, marshalErr := json.Marshal(value)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		for _, text := range []string{fmt.Sprintf("%v %+v %#v %s %q %x %d", value, value, value, value, value, value, value), string(encoded)} {
			if strings.Contains(text, callbackToken) || strings.Contains(text, fmt.Sprintf("%x", callbackToken)) {
				t.Fatalf("%T shows the token: %s", value, text)
			}
		}
	}
}

func TestActionGetsAReadyCallback(t *testing.T) {
	baseURL, seen := fakeUniWork(t, respond(200, `{"data":{}}`))
	a := newTestApp(func(ctx context.Context, r *Request) (any, error) {
		_, err := r.Callback.Call(ctx, "tasks_get", map[string]string{"task_id": "task-1"}, CallOptions{})
		return nil, err
	}, nil)
	want(t, a.call(invokeBody(map[string]any{"callback": map[string]any{"base_url": baseURL, "token": callbackToken, "expires_at": callbackExpires}})), 200, `{"output":{}}`)
	if len(*seen) != 1 || (*seen)[0].Authorization != "Bearer "+callbackToken {
		t.Fatalf("sent %+v", *seen)
	}
}

func TestDefaultOnErrorHidesTheCallbackToken(t *testing.T) {
	var out bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&out)
	a := newTestApp(fails(errors.New("GET /?token="+callbackToken+" failed")), func(o *Options) { o.OnError = nil })
	want(t, a.call(invokeBody(map[string]any{"callback": map[string]any{"base_url": "https://uniwork.example", "token": callbackToken, "expires_at": callbackExpires}})), 500, "")
	if got := out.String(); !strings.Contains(got, "GET /?token=[redacted] failed") || strings.Contains(got, callbackToken) {
		t.Fatalf("logged %q", got)
	}
}

func TestAnIncompleteCallbackIsNoClientAndNoRefusal(t *testing.T) {
	const base = "https://uniwork.example"
	for i, callback := range []any{
		nil,
		json.RawMessage("null"),
		"text",
		map[string]any{"base_url": base, "token": "", "expires_at": callbackExpires},
		map[string]any{"base_url": "", "token": callbackToken, "expires_at": callbackExpires},
		map[string]any{"base_url": base, "token": callbackToken},
		map[string]any{"base_url": base, "token": callbackToken, "expires_at": "tomorrow"},
	} {
		var got *Request
		a := newTestApp(func(_ context.Context, r *Request) (any, error) { got = r; return nil, nil }, nil)
		want(t, a.call(invokeBody(map[string]any{"invocation_id": fmt.Sprint("inv-", i), "callback": callback})), 200, `{"output":{}}`)
		if got.Callback != nil {
			t.Fatalf("%v: got a client", callback)
		}
	}
}
