package uniworkapp

import (
	"bytes"
	"context"
	"encoding/json"
	"time"
)

// Request is one verified action.invoke call.
type Request struct {
	// InvocationID is the same for every delivery of one write, also when a
	// person sends it again. It is new for every read.
	InvocationID string `json:"invocation_id"`
	Action       string `json:"action"`
	// Input is a JSON object, with its numbers as they were sent. See Decode.
	Input   json.RawMessage `json:"input"`
	Context InvokeContext   `json:"context"`
	// Connection is nil unless the manifest declares a connection for the action,
	// and always for a call of a trigger: nobody's sign-in is used while nobody is
	// present. Answer such a call by UniWork's signature alone.
	Connection *Connection `json:"connection"`
	// Callback reads and writes UniWork as the person. It is nil when UniWork sent
	// no token for it.
	Callback *Callback `json:"callback"`
	// MayAnswerLate says that UniWork takes 202 for this call and its result later.
	// A 202 to any other call is a wrong answer.
	MayAnswerLate bool `json:"may_answer_late"`
}

// Decode writes the input into v, as json.Unmarshal does. A number that lands in
// an interface value becomes a json.Number, so a large id stays exact.
func (r *Request) Decode(v any) error {
	d := json.NewDecoder(bytes.NewReader(r.Input))
	d.UseNumber()
	return d.Decode(v)
}

// AccessToken is the person's access token to your system, "" without a connection.
func (r *Request) AccessToken() string {
	if r.Connection == nil {
		return ""
	}
	return r.Connection.AccessToken
}

// InvokeContext says who calls, and from where in UniWork.
type InvokeContext struct {
	OrganizationID string `json:"organization_id"`
	WorkspaceID    string `json:"workspace_id"`
	// UserID is "" when nobody is present: a call for an event of a trigger.
	UserID string `json:"user_id"`
	// Locale is the person's language, for example "vi".
	Locale string `json:"locale"`
	// Surface is the place in UniWork the call came from, for example "page", or
	// "trigger" for an event.
	Surface string `json:"surface"`
}

// Connection is the person's own sign-in to your system.
type Connection struct {
	AccessToken string `json:"access_token"`
	// ExpiresAt is zero when UniWork does not know it.
	ExpiresAt time.Time `json:"expires_at"`
}

// Kind says whether an action changes something.
type Kind string

const (
	// Read runs every time it is called, so declare it only for an action that
	// changes nothing.
	Read Kind = "read"
	// Write runs at most once for one invocation id. An Action without a Kind is
	// treated as a Write.
	Write Kind = "write"
)

// Action is the code behind one action of your manifest.
type Action struct {
	Kind Kind
	// Later is for an action that can take longer than UniWork waits, 10 seconds for
	// a read and 20 for a write. When UniWork takes the result later, as for a command or a pressed card
	// button, it is answered with 202 at once and its result is sent when Run is
	// done, within 15 minutes. Any other call of it is answered as any other action,
	// also one with a password in its input. The process must live on after it
	// answered.
	Later bool
	// Run returns the output, a value that encodes to a JSON object matching the
	// output schema of the manifest, or nil for an empty output. Return a
	// *Refusal to say no with a reason; any other error, or a panic, is answered
	// with status 500. ctx ends when UniWork stops waiting: at once, or 15 minutes
	// after a call that is answered later.
	Run func(ctx context.Context, r *Request) (any, error)
}

// Reply is the JSON of an answer with status 200. One of its fields is set.
type Reply struct {
	Output json.RawMessage `json:"output,omitempty"`
	Error  *Refusal        `json:"error,omitempty"`
}

// Refusal is the error an action returns to refuse the call: UniWork shows
// Message to the person. Return it only when nothing was changed.
type Refusal struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Error implements error.
func (r *Refusal) Error() string { return r.Code + ": " + r.Message }

const connectionRejected = "connection_rejected"

// ConnectionRejected is the *Refusal to return when your system refused the
// person's access token and nothing was done. UniWork gets a new token and sends
// the same invocation id once more, and that second call runs. For a call
// without a connection it is a final refusal like any other.
func ConnectionRejected(message string) error {
	return &Refusal{Code: connectionRejected, Message: message}
}
