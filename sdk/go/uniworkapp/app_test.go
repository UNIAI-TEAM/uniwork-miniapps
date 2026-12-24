package uniworkapp

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testSecret = "test-signing-secret-current"

func sign(body, secret string) string {
	t := fmt.Sprint(time.Now().Unix())
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(t + "." + body))
	return "t=" + t + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

// invokeBody is an action.invoke body; a field set to nil is left out.
func invokeBody(fields map[string]any) string {
	body := map[string]any{
		"type": "action.invoke", "invocation_id": "inv-1", "action": "approve_order",
		"input":      map[string]any{"code": "PO-1"},
		"context":    contextOf("org-a"),
		"connection": map[string]any{"access_token": "test-access-token"},
	}
	for k, v := range fields {
		if v == nil {
			delete(body, k)
		} else {
			body[k] = v
		}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func contextOf(organizationID string) map[string]any {
	return map[string]any{"organization_id": organizationID, "workspace_id": "ws-1", "user_id": "user-1", "locale": "vi", "surface": "page"}
}

type runFunc = func(context.Context, *Request) (any, error)

// testApp has one read and one write, both answered by run.
type testApp struct {
	http.Handler
	runs   atomic.Int32
	errors []error
}

func newTestApp(run runFunc, change func(*Options)) *testApp {
	a := &testApp{}
	counted := func(ctx context.Context, r *Request) (any, error) {
		a.runs.Add(1)
		return run(ctx, r)
	}
	o := Options{
		Secrets: []string{testSecret},
		Actions: map[string]Action{
			"approve_order": {Kind: Write, Run: counted},
			"list_orders":   {Kind: Read, Run: counted},
		},
		OnError: func(err error) { a.errors = append(a.errors, err) },
	}
	if change != nil {
		change(&o)
	}
	a.Handler = New(o)
	return a
}

func (a *testApp) send(body, header string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/actions/another_name", strings.NewReader(body))
	if header != "" {
		r.Header.Set("X-UniWork-Signature", header)
	}
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	return w
}

func (a *testApp) call(body string) *httptest.ResponseRecorder {
	return a.send(body, sign(body, testSecret))
}

func want(t *testing.T, w *httptest.ResponseRecorder, status int, body string) {
	t.Helper()
	if w.Code != status || w.Body.String() != body {
		t.Fatalf("got %d %q, want %d %q", w.Code, w.Body, status, body)
	}
}

func (a *testApp) wantRuns(t *testing.T, n int32) {
	t.Helper()
	if a.runs.Load() != n {
		t.Fatalf("the action ran %d times, want %d", a.runs.Load(), n)
	}
}

func answers(output any) runFunc {
	return func(context.Context, *Request) (any, error) { return output, nil }
}

func fails(err error) runFunc {
	return func(context.Context, *Request) (any, error) { return nil, err }
}

func TestReadRunsEveryTime(t *testing.T) {
	a := newTestApp(func(_ context.Context, r *Request) (any, error) {
		if r.Connection != nil || r.AccessToken() != "" {
			t.Errorf("a connection nobody sent: %+v", r.Connection)
		}
		return map[string]any{"rows": []string{}}, nil
	}, nil)
	body := invokeBody(map[string]any{"action": "list_orders", "connection": nil})
	want(t, a.call(body), 200, `{"output":{"rows":[]}}`)
	want(t, a.call(body), 200, `{"output":{"rows":[]}}`)
	a.wantRuns(t, 2)
}

func TestInputKeepsLargeNumbersExact(t *testing.T) {
	body := strings.Replace(invokeBody(nil), `{"code":"PO-1"}`, `{"id":9007199254740993}`, 1)
	a := newTestApp(func(_ context.Context, r *Request) (any, error) {
		var loose map[string]any
		var typed struct{ ID int64 }
		if err := errors.Join(r.Decode(&loose), r.Decode(&typed)); err != nil {
			return nil, err
		}
		return map[string]any{"loose": loose["id"], "typed": typed.ID}, nil
	}, nil)
	want(t, a.call(body), 200, `{"output":{"loose":9007199254740993,"typed":9007199254740993}}`)
}

func TestNoOutputIsAnEmptyObject(t *testing.T) {
	want(t, newTestApp(answers(nil), nil).call(invokeBody(nil)), 200, `{"output":{}}`)
	want(t, newTestApp(answers(map[string]any(nil)), nil).call(invokeBody(nil)), 200, `{"output":{}}`)
}

func TestAbsentContextTextIsEmptyAndUnknownFieldsAreIgnored(t *testing.T) {
	a := newTestApp(func(_ context.Context, r *Request) (any, error) {
		if r.Context != (InvokeContext{OrganizationID: "org-a"}) {
			t.Errorf("context %+v", r.Context)
		}
		return nil, nil
	}, nil)
	want(t, a.call(invokeBody(map[string]any{
		"context": map[string]any{"organization_id": "org-a", "new_field": 1}, "callback": map[string]any{},
	})), 200, `{"output":{}}`)
}

func TestRefusalIsPassedOn(t *testing.T) {
	refusal := fmt.Errorf("approve: %w", &Refusal{Code: "out_of_stock", Message: "Hết hàng"})
	for _, action := range []string{"list_orders", "approve_order"} {
		a := newTestApp(fails(refusal), nil)
		want(t, a.call(invokeBody(map[string]any{"action": action})), 200, `{"error":{"code":"out_of_stock","message":"Hết hàng"}}`)
		if len(a.errors) != 0 {
			t.Fatalf("a refusal was reported as an error: %v", a.errors)
		}
	}
}

func TestUnknownAction(t *testing.T) {
	a := newTestApp(answers(nil), nil)
	w := a.call(invokeBody(map[string]any{"action": "delete_everything"}))
	var reply Reply
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil || w.Code != 200 || reply.Error == nil || reply.Error.Code != "unknown_action" {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	a.wantRuns(t, 0)
}

func TestWrongSignatureIsRefused(t *testing.T) {
	body := invokeBody(nil)
	a := newTestApp(answers(nil), nil)
	for name, c := range map[string][2]string{
		"no header":            {body, ""},
		"wrong secret":         {body, sign(body, "test-other-secret")},
		"changed body":         {strings.Replace(body, "PO-1", "PO-2", 1), sign(body, testSecret)},
		"broken and unsigned":  {"{", sign("{", "test-other-secret")},
		"signature of nothing": {body, sign("", testSecret)},
	} {
		t.Run(name, func(t *testing.T) { want(t, a.send(c[0], c[1]), 401, "") })
	}

	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	r.Header.Add("X-UniWork-Signature", sign(body, testSecret))
	r.Header.Add("X-UniWork-Signature", sign(body, "test-other-secret"))
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	want(t, w, 401, "")
	a.wantRuns(t, 0)
}

func TestBrokenSignedBodyIsRefused(t *testing.T) {
	a := newTestApp(answers(nil), nil)
	expiring := func(expiry string) string {
		return invokeBody(map[string]any{"connection": map[string]any{"access_token": "t", "expires_at": expiry}})
	}
	for name, body := range map[string]string{
		"not JSON":                "{",
		"data after the object":   invokeBody(nil) + "{}",
		"not an object":           "null",
		"another type":            invokeBody(map[string]any{"type": "trigger"}),
		"no invocation id":        invokeBody(map[string]any{"invocation_id": nil}),
		"no action":               invokeBody(map[string]any{"action": ""}),
		"input is a list":         invokeBody(map[string]any{"input": []int{1}}),
		"input is null":           strings.Replace(invokeBody(nil), `{"code":"PO-1"}`, "null", 1),
		"no input":                invokeBody(map[string]any{"input": nil}),
		"no context":              invokeBody(map[string]any{"context": nil}),
		"no organization":         invokeBody(map[string]any{"context": contextOf("")}),
		"context of another kind": invokeBody(map[string]any{"context": map[string]any{"organization_id": "org-a", "user_id": 7}}),
		"no token":                invokeBody(map[string]any{"connection": map[string]any{}}),
		"broken expiry":           expiring("soon"),
		"expiry is a date alone":  expiring("2026-12-22"),
		"expiry without a zone":   expiring("2026-12-22T10:00:00"),
		"expiry on no real day":   expiring("2026-02-30T10:00:00Z"),
	} {
		t.Run(name, func(t *testing.T) { want(t, a.call(body), 400, "") })
	}
	a.wantRuns(t, 0)
}

func TestMethodAndSize(t *testing.T) {
	a := newTestApp(answers(nil), nil)
	w := httptest.NewRecorder()
	a.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if want(t, w, 405, ""); w.Header().Get("Allow") != "POST" {
		t.Fatalf("Allow %q", w.Header().Get("Allow"))
	}
	want(t, a.call(invokeBody(map[string]any{"input": map[string]any{"note": strings.Repeat("x", 2<<20)}})), 413, "")
	a.wantRuns(t, 0)
}

func TestSecretsOfSeveralOrganizations(t *testing.T) {
	secrets := map[string][]string{"org-a": {"test-secret-a"}, "org-b": {"test-secret-b"}}
	var asked []string
	a := newTestApp(func(_ context.Context, r *Request) (any, error) {
		return map[string]string{"organization": r.Context.OrganizationID}, nil
	}, func(o *Options) {
		// The list must not open a door beside the function.
		o.Secrets = []string{"test-secret-a"}
		o.SecretsFor = func(_ context.Context, id string) ([]string, error) {
			asked = append(asked, id)
			return secrets[id], nil
		}
	})
	bodyA := invokeBody(nil)
	bodyB := invokeBody(map[string]any{"context": contextOf("org-b")})
	bodyC := invokeBody(map[string]any{"context": contextOf("org-c")})
	want(t, a.send(bodyB, sign(bodyB, "test-secret-a")), 401, "")
	want(t, a.send(bodyC, sign(bodyC, "test-secret-a")), 401, "")
	a.wantRuns(t, 0)
	want(t, a.send(bodyA, sign(bodyA, "test-secret-a")), 200, `{"output":{"organization":"org-a"}}`)
	// The same invocation id, and not the stored reply of the other organization.
	want(t, a.send(bodyB, sign(bodyB, "test-secret-b")), 200, `{"output":{"organization":"org-b"}}`)

	asked = nil
	for _, body := range []string{"{", "null", "[]", invokeBody(map[string]any{"context": nil})} {
		want(t, a.send(body, sign(body, "test-secret-a")), 401, "")
	}
	if asked != nil {
		t.Fatalf("secrets were looked up for %q", asked)
	}
	// A signed body that is broken elsewhere is the sender's mistake, not a wrong signature.
	broken := invokeBody(map[string]any{"action": 7})
	want(t, a.send(broken, sign(broken, "test-secret-a")), 400, "")
}

func TestFailedSecretLookup(t *testing.T) {
	down := errors.New("database is down")
	a := newTestApp(answers(nil), func(o *Options) {
		o.SecretsFor = func(context.Context, string) ([]string, error) { return nil, down }
	})
	want(t, a.call(invokeBody(nil)), 500, "")
	if len(a.errors) != 1 || !errors.Is(a.errors[0], down) {
		t.Fatalf("reported %v", a.errors)
	}
}

func TestRepeatedWriteRunsOnce(t *testing.T) {
	n := 0
	a := newTestApp(func(context.Context, *Request) (any, error) {
		n++
		return map[string]int{"n": n}, nil
	}, nil)
	want(t, a.call(invokeBody(nil)), 200, `{"output":{"n":1}}`)
	want(t, a.call(invokeBody(nil)), 200, `{"output":{"n":1}}`)
	want(t, a.call(invokeBody(map[string]any{"invocation_id": "inv-2"})), 200, `{"output":{"n":2}}`)

	a = newTestApp(fails(&Refusal{Code: "out_of_stock", Message: "none left"}), nil)
	first := a.call(invokeBody(nil)).Body.String()
	want(t, a.call(invokeBody(nil)), 200, first)
	a.wantRuns(t, 1)
}

// A repeat comes with other tokens, so a stored reply would show the old ones.
func TestStoredReplyHoldsNoTokenOfItsCall(t *testing.T) {
	a := newTestApp(func(_ context.Context, r *Request) (any, error) {
		return map[string]string{"sent": "Bearer " + r.AccessToken()}, nil
	}, nil)
	for _, token := range []string{"first-access-value", "second-access-value"} {
		body := invokeBody(map[string]any{"connection": map[string]any{"access_token": token}})
		want(t, a.call(body), 200, `{"output":{"sent":"Bearer [redacted]"}}`)
	}
	a.wantRuns(t, 1)
}

// The token may be escaped in the JSON, or be the digits of a number.
func TestStoredReplyStaysJSON(t *testing.T) {
	for token, c := range map[string]struct {
		output func(token string) any
		want   string
	}{
		"a\\b\"c&<d>\n": {
			func(token string) any { return map[string]any{"sent": "Bearer " + token, token: 1} },
			`{"output":{"[redacted]":1,"sent":"Bearer [redacted]"}}`,
		},
		"4711": {
			func(token string) any {
				return map[string]any{"n": json.Number(token), "more": []float64{147110, 4711.5}, "text": "#4711"}
			},
			`{"output":{"more":[147110,4711.5],"n":"[redacted]","text":"#[redacted]"}}`,
		},
	} {
		a := newTestApp(func(_ context.Context, r *Request) (any, error) { return c.output(r.AccessToken()), nil }, nil)
		for _, sent := range []string{token, "second-access-value"} {
			want(t, a.call(invokeBody(map[string]any{"connection": map[string]any{"access_token": sent}})), 200, c.want)
		}
		a.wantRuns(t, 1)
	}
}

func TestActionWithoutAKindIsHeldToTheRulesOfAWrite(t *testing.T) {
	a := newTestApp(answers(nil), nil)
	h := a.Handler.(*app)
	h.Actions["approve_order"] = Action{Run: h.Actions["approve_order"].Run}
	a.call(invokeBody(nil))
	a.call(invokeBody(nil))
	a.wantRuns(t, 1)
}

func TestConcurrentWriteRunsOnce(t *testing.T) {
	started, finish := make(chan struct{}), make(chan struct{})
	a := newTestApp(func(context.Context, *Request) (any, error) {
		close(started)
		<-finish
		return map[string]bool{"ok": true}, nil
	}, nil)
	replies := make(chan *httptest.ResponseRecorder)
	const callers = 20
	for range callers {
		go func() { replies <- a.call(invokeBody(nil)) }()
	}
	<-started
	for range callers - 1 {
		want(t, <-replies, 409, "")
	}
	close(finish)
	want(t, <-replies, 200, `{"output":{"ok":true}}`)
	want(t, a.call(invokeBody(nil)), 200, `{"output":{"ok":true}}`)
	a.wantRuns(t, 1)
}

func TestConnectionRejectedRunsAgainWithTheNewToken(t *testing.T) {
	a := newTestApp(func(_ context.Context, r *Request) (any, error) {
		if r.AccessToken() == "old" {
			return nil, ConnectionRejected("expired")
		}
		return nil, nil
	}, nil)
	token := func(token string) string {
		return invokeBody(map[string]any{"connection": map[string]any{"access_token": token}})
	}
	want(t, a.call(token("old")), 200, `{"error":{"code":"connection_rejected","message":"expired"}}`)
	want(t, a.call(token("new")), 200, `{"output":{}}`)
	a.wantRuns(t, 2)
}

func TestConnectionRejectedWithoutAConnectionIsFinal(t *testing.T) {
	a := newTestApp(func(_ context.Context, r *Request) (any, error) {
		// What the action does to its request does not count.
		r.Connection = &Connection{AccessToken: "made up"}
		return nil, ConnectionRejected("not connected")
	}, nil)
	body := invokeBody(map[string]any{"connection": nil})
	reply := `{"error":{"code":"connection_rejected","message":"not connected"}}`
	want(t, a.call(body), 200, reply)
	want(t, a.call(body), 200, reply)
	a.wantRuns(t, 1)
}

func TestConnectionRejectedIsReleasedWhenTheActionDroppedTheConnection(t *testing.T) {
	a := newTestApp(func(_ context.Context, r *Request) (any, error) {
		r.Connection = nil
		return nil, ConnectionRejected("expired")
	}, nil)
	a.call(invokeBody(nil))
	a.call(invokeBody(nil))
	a.wantRuns(t, 2)
}

func TestBrokenWriteDoesNotRunAgain(t *testing.T) {
	for name, run := range map[string]runFunc{
		"error":             fails(errors.New("half written")),
		"panic":             func(context.Context, *Request) (any, error) { panic("half written") },
		"not an object":     answers([]int{1}),
		"not even JSON":     answers(func() {}),
		"typed nil refusal": func(context.Context, *Request) (any, error) { var r *Refusal; return nil, r },
	} {
		t.Run(name, func(t *testing.T) {
			a := newTestApp(run, nil)
			want(t, a.call(invokeBody(nil)), 500, "")
			want(t, a.call(invokeBody(nil)), 409, "")
			a.wantRuns(t, 1)
			if len(a.errors) != 1 {
				t.Fatalf("reported %v", a.errors)
			}
		})
	}
}

// brokenStore is a MemoryStore whose claim or finish fails.
type brokenStore struct {
	*MemoryStore
	claim, finish error
}

func (s brokenStore) Claim(ctx context.Context, key string) (Claim, error) {
	if s.claim != nil {
		return Claim{}, s.claim
	}
	return s.MemoryStore.Claim(ctx, key)
}

func (s brokenStore) Finish(ctx context.Context, key string, reply []byte) error {
	if s.finish != nil {
		return s.finish
	}
	return s.MemoryStore.Finish(ctx, key, reply)
}

func TestFailingStore(t *testing.T) {
	down := errors.New("store is down")
	a := newTestApp(answers(nil), func(o *Options) { o.Store = brokenStore{NewMemoryStore(), down, nil} })
	want(t, a.call(invokeBody(nil)), 500, "")
	a.wantRuns(t, 0)

	// The write happened, so the reply says so; the claim stays.
	a = newTestApp(answers(nil), func(o *Options) { o.Store = brokenStore{NewMemoryStore(), nil, down} })
	want(t, a.call(invokeBody(nil)), 200, `{"output":{}}`)
	want(t, a.call(invokeBody(nil)), 409, "")
	a.wantRuns(t, 1)
	if len(a.errors) != 1 || !errors.Is(a.errors[0], down) {
		t.Fatalf("reported %v", a.errors)
	}
}

// ctxStore refuses to work for a caller that is gone, as a database driver does.
type ctxStore struct{ *MemoryStore }

func (s ctxStore) Finish(ctx context.Context, key string, reply []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.MemoryStore.Finish(ctx, key, reply)
}

func TestReplyIsStoredWhenTheCallerIsGone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	a := newTestApp(func(context.Context, *Request) (any, error) {
		cancel()
		return map[string]bool{"ok": true}, nil
	}, func(o *Options) { o.Store = ctxStore{NewMemoryStore()} })
	body := invokeBody(nil)
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)).WithContext(ctx)
	r.Header.Set("X-UniWork-Signature", sign(body, testSecret))
	a.ServeHTTP(httptest.NewRecorder(), r)
	want(t, a.call(body), 200, `{"output":{"ok":true}}`)
	a.wantRuns(t, 1)
}

func TestDefaultOnErrorHidesTheTokenAndTheSecrets(t *testing.T) {
	const message = "GET /?token=test-access-token test-access-token failed, test-secret-longer, test-secret"
	const hidden = "GET /?token=[redacted] [redacted] failed, [redacted], [redacted]\n"
	secrets := []string{"test-secret", "", "test-secret-longer"}
	body := invokeBody(nil)
	header := sign(body, "test-secret")
	for name, run := range map[string]runFunc{
		"error": func(_ context.Context, r *Request) (any, error) {
			r.Connection = nil
			return nil, errors.New(message)
		},
		"panic": func(_ context.Context, r *Request) (any, error) {
			r.Connection.AccessToken = ""
			panic(message)
		},
	} {
		for source, set := range map[string]func(*Options){
			"list": func(o *Options) { o.Secrets = secrets },
			"function": func(o *Options) {
				o.SecretsFor = func(context.Context, string) ([]string, error) { return secrets, nil }
			},
		} {
			t.Run(name+" "+source, func(t *testing.T) {
				var out bytes.Buffer
				defer log.SetOutput(log.Writer())
				log.SetOutput(&out)
				want(t, newTestApp(run, func(o *Options) { set(o); o.OnError = nil }).send(body, header), 500, "")
				if got := out.String(); !strings.Contains(got, hidden) || strings.Contains(got, "test-access-token") || strings.Contains(got, "test-secret") {
					t.Fatalf("logged %q", got)
				}

				// The hook gets the error as it was.
				a := newTestApp(run, set)
				a.send(body, header)
				if len(a.errors) != 1 || !strings.Contains(a.errors[0].Error(), message) {
					t.Fatalf("the hook got %v", a.errors)
				}
			})
		}
	}
}

func TestDefaultOnErrorHidesTheTokenInAnErrorOfTheStore(t *testing.T) {
	var out bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&out)
	a := newTestApp(answers(nil), func(o *Options) {
		o.OnError = nil
		o.Store = brokenStore{NewMemoryStore(), nil, errors.New("bad row test-access-token")}
	})
	want(t, a.call(invokeBody(nil)), 200, `{"output":{}}`)
	if got := out.String(); !strings.Contains(got, "bad row [redacted]") {
		t.Fatalf("logged %q", got)
	}
}

func TestDefaultOnErrorLogsTheErrorOnly(t *testing.T) {
	var out bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&out)
	a := newTestApp(fails(errors.New("ERP answered 500")), func(o *Options) { o.OnError = nil })
	want(t, a.call(invokeBody(nil)), 500, "")
	if got := out.String(); !strings.Contains(got, "ERP answered 500") || strings.Contains(got, "test-access-token") || strings.Contains(got, "PO-1") {
		t.Fatalf("logged %q", got)
	}
}
