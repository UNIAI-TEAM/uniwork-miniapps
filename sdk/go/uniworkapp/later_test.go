package uniworkapp

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// lateApp has one write and one read that answer later, and stops waiting
// between the tries. The channels get each error and each call to UniWork.
type lateApp struct {
	*testApp
	baseURL string
	failed  chan error
	sent    chan seenCall
}

func newLateApp(t *testing.T, run runFunc, answer http.HandlerFunc) *lateApp {
	t.Helper()
	before := resultPauses
	resultPauses = []time.Duration{0, 0, 0, 0, 0}
	t.Cleanup(func() { resultPauses = before })
	a := &lateApp{failed: make(chan error, 10), sent: make(chan seenCall, 10)}
	var seen *[]seenCall
	a.baseURL, seen = fakeUniWork(t, func(w http.ResponseWriter, r *http.Request) {
		a.sent <- (*seen)[len(*seen)-1]
		answer(w, r)
	})
	a.testApp = newTestApp(run, func(o *Options) {
		for name, action := range o.Actions {
			action.Later = true
			o.Actions[name] = action
		}
		o.OnError = func(err error) { a.failed <- err }
	})
	return a
}

func (a *lateApp) from(surface string, fields map[string]any) string {
	in := contextOf("org-a")
	in["surface"] = surface
	body := map[string]any{"context": in, "callback": map[string]any{"base_url": a.baseURL, "token": callbackToken, "expires_at": callbackExpires}, "may_answer_late": true}
	for k, v := range fields {
		body[k] = v
	}
	return invokeBody(body)
}

func next[T any](t *testing.T, from <-chan T) T {
	t.Helper()
	select {
	case v := <-from:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("nothing came")
		panic("unreachable")
	}
}

func TestLaterAnswers202AndSendsTheResult(t *testing.T) {
	release := make(chan struct{})
	a := newLateApp(t, func(ctx context.Context, _ *Request) (any, error) {
		<-release
		// The answer has gone out, and with it the context of the HTTP request.
		return map[string]bool{"ok": true}, ctx.Err()
	}, respond(204, ""))
	for _, surface := range []string{"slash", "card"} {
		for _, action := range []string{"approve_order", "list_orders"} {
			want(t, a.call(a.from(surface, map[string]any{"action": action, "invocation_id": surface + "/" + action})), 202, "")
			release <- struct{}{}
			got := next(t, a.sent)
			if want := (seenCall{"POST", "/api/v1/apps/v1/invocations/" + surface + "%2F" + action + "/result", "Bearer " + callbackToken, `{"output":{"ok":true}}`}); got != want {
				t.Errorf("sent %+v, want %+v", got, want)
			}
		}
	}
}

func TestLaterAnswersAtOnceElsewhere(t *testing.T) {
	a := newLateApp(t, answers(map[string]bool{"ok": true}), respond(204, ""))
	for _, body := range []string{
		a.from("page", map[string]any{"may_answer_late": nil}), a.from("slash", map[string]any{"invocation_id": "inv-2", "may_answer_late": false}),
		// A card UniWork draws again comes from a card too, and nobody waits for a late one.
		a.from("card", map[string]any{"action": "list_orders", "may_answer_late": nil}), a.from("slash", map[string]any{"invocation_id": "inv-3", "callback": nil}),
	} {
		want(t, a.call(body), 200, `{"output":{"ok":true}}`)
	}
	if len(a.sent) != 0 {
		t.Error("a result was sent for a call answered at once")
	}
}

func TestLaterRunsAWriteOnce(t *testing.T) {
	release := make(chan struct{})
	a := newLateApp(t, func(context.Context, *Request) (any, error) {
		<-release
		return nil, &Refusal{Code: "locked", Message: "The order is locked."}
	}, respond(204, ""))
	body, reply := a.from("slash", nil), `{"error":{"code":"locked","message":"The order is locked."}}`
	want(t, a.call(body), 202, "")
	want(t, a.call(body), 409, "")
	close(release)
	if got := next(t, a.sent); got.Body != reply {
		t.Errorf("sent %s", got.Body)
	}
	want(t, a.call(body), 200, reply)
	if n := a.runs.Load(); n != 1 {
		t.Errorf("ran %d times", n)
	}
}

func TestLaterReportsWhatWentWrongAndSendsNothing(t *testing.T) {
	down := errors.New("ERP is down")
	a := newLateApp(t, fails(down), respond(204, ""))
	want(t, a.call(a.from("slash", nil)), 202, "")
	if err := next(t, a.failed); !errors.Is(err, down) {
		t.Errorf("reported %v", err)
	}
	a = newLateApp(t, func(context.Context, *Request) (any, error) { panic("no order") }, respond(204, ""))
	want(t, a.call(a.from("slash", nil)), 202, "")
	if err := next(t, a.failed); !strings.Contains(err.Error(), "no order") {
		t.Errorf("reported %v", err)
	}
	if len(a.sent) != 0 {
		t.Error("a result was sent")
	}
}

func TestLateResultIsSentAgainWhileUniWorkCannotTakeIt(t *testing.T) {
	refused := func(code string) string { return `{"error":{"code":"` + code + `","message":"x"}}` }
	broken := respond(500, refused("internal"))
	always := []http.HandlerFunc{broken, broken, broken}
	for _, tc := range []struct {
		name    string
		answers []http.HandlerFunc
		code    string // "" for no error
	}{
		{"taken in the end", []http.HandlerFunc{respond(409, refused("call_not_accepted")), respond(429, refused("rate_limited")), respond(503, "bad"), respond(204, "")}, ""},
		{"unknown after an answer that cannot be read", []http.HandlerFunc{respond(500, ""), respond(401, refused("app_token_invalid"))}, "delivery_unknown"},
		{"unknown after an error of the server", []http.HandlerFunc{broken, respond(429, refused("rate_limited")), respond(401, refused("app_token_invalid"))}, "delivery_unknown"},
		{"not taken after a clear refusal", []http.HandlerFunc{respond(429, refused("rate_limited")), respond(401, refused("app_token_invalid"))}, "app_token_invalid"},
		{"too late", []http.HandlerFunc{respond(401, refused("app_token_invalid"))}, "app_token_invalid"},
		{"not what the manifest says", []http.HandlerFunc{respond(422, refused("result_invalid"))}, "result_invalid"},
		{"never taken", append(slices.Clone(always), always...), "internal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := resultPauses
			resultPauses = []time.Duration{0, 0, 0, 0, 0}
			defer func() { resultPauses = before }()
			n := 0
			baseURL, seen := fakeUniWork(t, func(w http.ResponseWriter, r *http.Request) {
				tc.answers[min(n, len(tc.answers)-1)](w, r)
				n++
			})
			err := clientOf(baseURL).SendResult(context.Background(), "inv-1", []byte(`{"output":{}}`))
			if len(*seen) != len(tc.answers) {
				t.Errorf("sent %d times, want %d", len(*seen), len(tc.answers))
			}
			var failed *CallbackError
			if tc.code == "" && err != nil || tc.code != "" && (!errors.As(err, &failed) || failed.Code != tc.code) {
				t.Errorf("err = %v, want %q", err, tc.code)
			}
		})
	}
}

func TestSendResultStopsWithItsContext(t *testing.T) {
	baseURL, _ := fakeUniWork(t, respond(500, ""))
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := clientOf(baseURL).SendResult(ctx, "inv-1", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}
