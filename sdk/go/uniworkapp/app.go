// Package uniworkapp receives the signed calls UniWork makes to the server of a
// miniapp: it verifies the signature, decodes the call, runs the action and
// makes sure that a write that is delivered twice runs once.
package uniworkapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"time"
)

const maxBodyBytes = 2 << 20

// lateWait is how long UniWork waits for the result of a call answered with 202.
const lateWait = 15 * time.Minute

// Options configures New.
type Options struct {
	// Secrets are the signing secrets of the one organization that uses this
	// server: during a rotation, the new one and the old one.
	Secrets []string
	// SecretsFor returns the signing secrets of the organization with the given
	// id, none when you do not know it. When it is set, Secrets is not used.
	//
	// Use it as soon as a second organization installs your app. The admins of
	// an organization see its secret, so with one shared list an admin of one
	// organization could sign a call in the name of another. The id comes from a
	// body that is not verified yet: use it to look up secrets and for nothing
	// else.
	SecretsFor func(ctx context.Context, organizationID string) ([]string, error)
	// Actions are the actions of your manifest, by name.
	Actions map[string]Action
	// Store remembers which writes ran. Default: a new MemoryStore, which is for
	// one process only.
	Store Store
	// OnError is called with every unexpected error or panic of an action, of
	// the store or of SecretsFor, possibly from several goroutines at once.
	// Default: log.Printf, with the tokens of the call and your signing
	// secrets replaced by [redacted]. Your own function gets the error as it was,
	// and the errors of HTTP clients can carry the token: remove it before you log
	// or send them.
	OnError func(error)
}

type app struct {
	Options
	now func() time.Time
}

// New returns the handler that receives UniWork's calls. It reads the raw body
// itself and dispatches on the action in the signed body, never on the URL, so
// mount it on every path below your endpoint.
func New(options Options) http.Handler {
	if options.Store == nil {
		options.Store = NewMemoryStore()
	}
	return &app{Options: options, now: time.Now}
}

func (a *app) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		status := http.StatusBadRequest
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		w.WriteHeader(status)
		return
	}
	// Joined, a repeated header holds two times and is refused.
	header := strings.Join(r.Header.Values("X-UniWork-Signature"), ",")
	status, reply := a.handle(r.Context(), header, raw)
	if len(reply) > 0 {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	_, _ = w.Write(reply)
}

// report passes err to OnError, or logs it without the values in hidden.
func (a *app) report(err error, hidden []string) {
	if a.OnError != nil {
		a.OnError(err)
		return
	}
	log.Printf("UniWork call failed: %s", redact(fmt.Sprint(err), hidden))
}

// jsonLiteral is a string or a number of a JSON text.
var jsonLiteral = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|-?[0-9][0-9.eE+-]*`)

// redactJSON redacts the values of a JSON text and leaves the rest of it as it
// is. In the text itself a value may be escaped, and a number cannot hold a part
// of the mark.
func redactJSON(text []byte, hidden []string) []byte {
	const mark = `"[redacted]"`
	return jsonLiteral.ReplaceAllFunc(text, func(literal []byte) []byte {
		if literal[0] != '"' {
			if slices.Contains(hidden, string(literal)) {
				return []byte(mark)
			}
			return literal
		}
		var value string
		if json.Unmarshal(literal, &value) != nil {
			return []byte(mark) // not a string after all
		}
		shown := redact(value, hidden)
		if shown == value {
			return literal
		}
		encoded, _ := json.Marshal(shown) // never fails
		return encoded
	})
}

func redact(text string, hidden []string) string {
	// The longest first: one of them may be a part of another.
	hidden = slices.Clone(hidden)
	slices.SortFunc(hidden, func(x, y string) int { return len(y) - len(x) })
	for _, value := range hidden {
		if value != "" {
			text = strings.ReplaceAll(text, value, "[redacted]")
		}
	}
	return text
}

// handle turns an error and a panic into a 500 without a detail.
func (a *app) handle(ctx context.Context, header string, raw []byte) (status int, reply []byte) {
	var hidden []string
	defer func() {
		if p := recover(); p != nil {
			status, reply = http.StatusInternalServerError, nil
			a.report(fmt.Errorf("panic: %v\n%s", p, debug.Stack()), hidden)
		}
	}()
	status, reply, err := a.answer(ctx, header, raw, &hidden)
	if err != nil {
		a.report(err, hidden)
		return http.StatusInternalServerError, nil
	}
	return status, reply
}

type invocation struct {
	Type string `json:"type"`
	Request
}

func (i *invocation) complete() bool {
	return i.Type == "action.invoke" && i.InvocationID != "" && i.Action != "" &&
		len(i.Input) > 0 && i.Input[0] == '{' && i.Context.OrganizationID != "" &&
		(i.Connection == nil || i.Connection.AccessToken != "")
}

// answer adds to hidden what must not be logged, before any code that could put
// it in an error.
func (a *app) answer(ctx context.Context, header string, raw []byte, hidden *[]string) (int, []byte, error) {
	// One decode serves both the choice of the secrets and the request: the
	// organization whose secret is checked is the one the action is told.
	var in invocation
	var broken error
	secrets := a.Secrets
	if a.SecretsFor != nil {
		broken = json.Unmarshal(raw, &in)
		if in.Context.OrganizationID == "" {
			return http.StatusUnauthorized, nil, nil
		}
		var err error
		if secrets, err = a.SecretsFor(ctx, in.Context.OrganizationID); err != nil {
			return 0, nil, err
		}
	}
	*hidden = append(*hidden, secrets...)
	if err := Verify(header, raw, a.now(), secrets...); err != nil {
		return http.StatusUnauthorized, nil, nil
	}
	if a.SecretsFor == nil {
		broken = json.Unmarshal(raw, &in)
	}
	if broken != nil || !in.complete() {
		return http.StatusBadRequest, nil, nil
	}
	*hidden = append(*hidden, in.AccessToken())
	if in.Callback != nil {
		*hidden = append(*hidden, in.Callback.token)
		if in.Callback.token == "" {
			in.Callback = nil // The block was not complete.
		}
	}

	action, ok := a.Actions[in.Action]
	if !ok {
		reply, err := json.Marshal(Reply{Error: &Refusal{Code: "unknown_action", Message: "This server does not have this action."}})
		return http.StatusOK, reply, err
	}
	// Anything that is not declared a read is held to the rules of a write.
	if action.Kind != Read {
		return a.write(ctx, action, &in.Request, *hidden)
	}
	return a.answerOrSendLater(ctx, action, &in.Request, *hidden, func(ctx context.Context) ([]byte, error) {
		reply, _, err := execute(ctx, action, &in.Request)
		return reply, err
	})
}

// answerOrSendLater answers with what run gives, or with 202 when the action
// sends it later.
func (a *app) answerOrSendLater(ctx context.Context, action Action, r *Request, hidden []string, run func(context.Context) ([]byte, error)) (int, []byte, error) {
	callback, id := r.Callback, r.InvocationID
	if !action.Later || callback == nil || !r.MayAnswerLate {
		reply, err := run(ctx)
		if err != nil {
			return 0, nil, err
		}
		return http.StatusOK, reply, nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lateWait)
	go func() {
		defer cancel()
		defer func() {
			if p := recover(); p != nil {
				a.report(fmt.Errorf("panic: %v\n%s", p, debug.Stack()), hidden)
			}
		}()
		reply, err := run(ctx)
		if err == nil {
			err = callback.SendResult(ctx, id, reply)
		}
		if err != nil {
			a.report(err, hidden)
		}
	}()
	return http.StatusAccepted, nil, nil
}

func (a *app) write(ctx context.Context, action Action, r *Request, hidden []string) (int, []byte, error) {
	// With the organization, so that no organization can ask for the reply of another.
	key := r.Context.OrganizationID + "/" + r.InvocationID
	claim, err := a.Store.Claim(ctx, key)
	if err != nil {
		return 0, nil, err
	}
	switch claim.State {
	case ClaimNew:
	case ClaimDone:
		return http.StatusOK, claim.Reply, nil
	default:
		return http.StatusConflict, nil, nil
	}

	return a.answerOrSendLater(ctx, action, r, hidden, func(ctx context.Context) ([]byte, error) {
		return a.runWrite(ctx, key, action, r, hidden)
	})
}

func (a *app) runWrite(ctx context.Context, key string, action Action, r *Request, hidden []string) ([]byte, error) {
	// Read now: the action may change its request.
	connected := r.Connection != nil
	// On an error or a panic the claim stays: nobody knows how far the write
	// came, so it must not run again.
	reply, code, err := execute(ctx, action, r)
	if err != nil {
		return nil, err
	}
	// Kept for a later attempt, which has other tokens and may not know this one.
	reply = redactJSON(reply, hidden)
	// What happened is recorded even when UniWork stopped waiting meanwhile.
	ctx = context.WithoutCancel(ctx)
	if code == connectionRejected && connected {
		// UniWork sends the same id once more with a new token. Without a
		// connection there is none to renew, and the refusal is final.
		return reply, a.Store.Release(ctx, key)
	}
	if err := a.Store.Finish(ctx, key, reply); err != nil {
		// The write did happen, so the reply is still the truth. The claim stays.
		a.report(err, hidden)
	}
	return reply, nil
}

// execute runs the action and encodes its reply. code is set when it refused.
func execute(ctx context.Context, action Action, r *Request) (reply []byte, code string, err error) {
	output, err := action.Run(ctx, r)
	if err != nil {
		var refusal *Refusal
		if !errors.As(err, &refusal) {
			return nil, "", fmt.Errorf("action %q: %w", r.Action, err)
		}
		reply, err = json.Marshal(Reply{Error: refusal})
		return reply, refusal.Code, err
	}
	encoded, err := json.Marshal(output)
	if err != nil {
		return nil, "", fmt.Errorf("action %q: %w", r.Action, err)
	}
	if string(encoded) == "null" {
		encoded = []byte("{}")
	}
	if encoded[0] != '{' {
		return nil, "", fmt.Errorf("action %q did not return a JSON object", r.Action)
	}
	reply, err = json.Marshal(Reply{Output: encoded})
	return reply, "", err
}
