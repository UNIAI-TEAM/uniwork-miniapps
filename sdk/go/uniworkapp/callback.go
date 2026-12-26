package uniworkapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The longest wait for a read and for a write. UniWork itself gives up on them
// after 10 and 15 seconds.
const (
	readTimeout  = 10 * time.Second
	writeTimeout = 20 * time.Second
)

// resultPauses are the waits between the tries to send a late result.
var resultPauses = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}

// callbackHTTP follows no redirect: the token goes to the address UniWork signed
// and nowhere else.
var callbackHTTP = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Callback reads and writes UniWork as the person who called the action, with
// the permissions the organization granted your app. It works until the action
// answers, or until its late result was sent. The token cannot be read back, and nothing that prints the client
// shows it.
type Callback struct {
	BaseURL   string    `json:"base_url"`
	ExpiresAt time.Time `json:"expires_at"`
	token     string
}

// NewCallback returns the client of a callback block, for a server that reads
// the call itself.
func NewCallback(baseURL, token string, expiresAt time.Time) *Callback {
	return &Callback{BaseURL: baseURL, ExpiresAt: expiresAt, token: token}
}

// UnmarshalJSON reads the callback block of a call. One that is not complete
// stays empty and is no error: the action may not need it.
func (c *Callback) UnmarshalJSON(raw []byte) error {
	var block struct {
		BaseURL   string    `json:"base_url"`
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	*c = Callback{}
	if json.Unmarshal(raw, &block) == nil && block.BaseURL != "" && block.Token != "" && !block.ExpiresAt.IsZero() {
		*c = *NewCallback(block.BaseURL, block.Token, block.ExpiresAt)
	}
	return nil
}

// Format implements fmt.Formatter, so that no verb prints the token.
func (c Callback) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "Callback(%s)", c.BaseURL)
}

// CallOptions are the options of Callback.Call.
type CallOptions struct {
	// RequestID names a write within the action that runs, 1 to 100 printable
	// ASCII characters. Every write needs one and a read needs none. The same id
	// gives the answer of the first write again, also when UniWork delivers the
	// call twice.
	RequestID string
}

// CallbackAnswer is what an action of UniWork answers: Data of one object, or
// the Rows of a search. A number in them is a json.Number.
type CallbackAnswer struct {
	Data map[string]any   `json:"data"`
	Rows []map[string]any `json:"rows"`
	// NextCursor is the "cursor" of the same search for the next page, "" on the
	// last one.
	NextCursor string `json:"next_cursor"`
	// Replayed says that this write ran before and the answer is that of its
	// first run.
	Replayed bool `json:"replayed"`
}

// CallbackMe says whom the app works for, and what it may do.
type CallbackMe struct {
	OrganizationID string    `json:"organization_id"`
	WorkspaceID    string    `json:"workspace_id"`
	UserID         string    `json:"user_id"`
	Permissions    []string  `json:"permissions"`
	ExpiresAt      time.Time `json:"expires_at"`
}

// CallbackError is a call to UniWork that did not succeed. After "timeout",
// "network_error" or "unexpected_answer" a write may have run: send it again
// with the same request id. "delivery_unknown" is for a late result that may have
// arrived, and cannot be sent again.
type CallbackError struct {
	// Code is UniWork's own code, or "insecure_base_url", "network_error",
	// "timeout", "unexpected_answer" or "delivery_unknown".
	Code string
	// Status is the HTTP status, 0 when there was no answer.
	Status  int
	Message string
	// RetryAfter is the wait before the next try, 0 when UniWork names none.
	RetryAfter time.Duration
	// Revision is where the card stands now with "card_changed", 0 otherwise.
	Revision int
}

// Error implements error.
func (e *CallbackError) Error() string { return "uniwork: " + e.Code + ": " + e.Message }

// Call runs one action of UniWork, for example "tasks_create". input is a value
// that encodes to a JSON object, nil for an empty one. The error is a
// *CallbackError unless ctx ended or input cannot be encoded.
func (c *Callback) Call(ctx context.Context, action string, input any, options CallOptions) (*CallbackAnswer, error) {
	if input == nil {
		input = struct{}{}
	}
	body, err := json.Marshal(struct {
		Input     any    `json:"input"`
		RequestID string `json:"request_id,omitempty"`
	}{input, options.RequestID})
	if err != nil {
		return nil, err
	}
	timeout := readTimeout
	if options.RequestID != "" {
		timeout = writeTimeout
	}
	var fields map[string]any
	if err := c.send(ctx, timeout, http.MethodPost, "/actions/"+url.PathEscape(action), body, &fields); err != nil {
		return nil, err
	}
	answer, ok := answerOf(fields)
	if !ok {
		return nil, unexpectedAnswer(http.StatusOK)
	}
	return answer, nil
}

// answerOf reads an answer with either data or rows, and nothing of a wrong type.
func answerOf(fields map[string]any) (*CallbackAnswer, bool) {
	answer := &CallbackAnswer{}
	data, hasData := fields["data"]
	list, hasRows := fields["rows"]
	if hasData == hasRows {
		return nil, false
	}
	ok := true
	if hasData {
		answer.Data, ok = data.(map[string]any)
	} else {
		var rows []any
		rows, ok = list.([]any)
		answer.Rows = make([]map[string]any, len(rows))
		for i := range rows {
			row, isObject := rows[i].(map[string]any)
			answer.Rows[i], ok = row, ok && isObject
		}
	}
	if v, sent := fields["next_cursor"]; sent && ok {
		answer.NextCursor, ok = v.(string)
	}
	if v, sent := fields["replayed"]; sent && ok {
		answer.Replayed, ok = v.(bool)
	}
	return answer, ok
}

// Me tells whom the app works for. The error is a *CallbackError unless ctx
// ended.
func (c *Callback) Me(ctx context.Context) (*CallbackMe, error) {
	var me struct {
		CallbackMe
		// Takes the place of the embedded field: an id that is missing is drift,
		// "" is a call of a trigger, where nobody is present.
		UserID *string `json:"user_id"`
	}
	if err := c.send(ctx, readTimeout, http.MethodGet, "/me", nil, &me); err != nil {
		return nil, err
	}
	if me.OrganizationID == "" || me.WorkspaceID == "" || me.UserID == nil || me.Permissions == nil || me.ExpiresAt.IsZero() {
		return nil, unexpectedAnswer(http.StatusOK)
	}
	me.CallbackMe.UserID = *me.UserID
	return &me.CallbackMe, nil
}

// SendResult sends the result of a call that was answered with 202, once and
// within 15 minutes. body is the JSON you would have answered with. An action
// with Later does this by itself. It tries again while UniWork cannot be
// reached. The error is a *CallbackError unless ctx ended, with the code
// "delivery_unknown" when a try got no answer and UniWork takes no result any
// more.
func (c *Callback) SendResult(ctx context.Context, invocationID string, body []byte) error {
	unanswered := false
	for sent := 0; ; sent++ {
		err := c.send(ctx, writeTimeout, http.MethodPost, "/invocations/"+url.PathEscape(invocationID)+"/result", body, nil)
		var failed *CallbackError
		if !errors.As(err, &failed) {
			return err
		}
		// The token ended because UniWork took an earlier try, or for another
		// reason, such as the app being stopped: nothing tells which.
		if unanswered && failed.Code == "app_token_invalid" {
			return &CallbackError{Code: "delivery_unknown", Status: failed.Status, Message: "UniWork takes no result any more, and an earlier try may have arrived."}
		}
		unanswered = unanswered || failed.Status == 0 || failed.Status >= 500 || failed.Code == "unexpected_answer"
		again := failed.Status == 0 || failed.Status >= 500 || failed.Status == http.StatusTooManyRequests || failed.Code == "call_not_accepted"
		if sent == len(resultPauses) || !again || failed.Code == "insecure_base_url" {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(max(resultPauses[sent], failed.RetryAfter)):
		}
	}
}

func unexpectedAnswer(status int) error {
	return &CallbackError{Code: "unexpected_answer", Status: status, Message: fmt.Sprintf("UniWork gave an answer that cannot be read (status %d).", status)}
}

func (c *Callback) send(ctx context.Context, timeout time.Duration, method, path string, body []byte, into any) error {
	base, err := url.Parse(c.BaseURL)
	// Plain http is for the developer's own machine.
	if err != nil || base.Host == "" || (base.Scheme != "https" && (base.Scheme != "http" || base.Hostname() != "localhost")) {
		return &CallbackError{Code: "insecure_base_url", Message: "UniWork is called over https only."}
	}
	limited, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	status, header, raw, err := c.exchange(limited, method, strings.TrimRight(c.BaseURL, "/")+path, body)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Its text is not passed on: nothing says that it holds no header.
		if errors.Is(err, context.DeadlineExceeded) {
			return &CallbackError{Code: "timeout", Message: "UniWork did not answer in time."}
		}
		return &CallbackError{Code: "network_error", Message: "UniWork could not be reached."}
	}

	if status == http.StatusNoContent && into == nil {
		return nil
	}
	if status == http.StatusOK && into != nil {
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		if !json.Valid(raw) || bytes.TrimSpace(raw)[0] != '{' || d.Decode(into) != nil {
			return unexpectedAnswer(status)
		}
		return nil
	}
	var refusal struct {
		Error struct {
			Code, Message string
			Fields        json.RawMessage
		}
	}
	// Whoever answered may have echoed the token.
	if status < http.StatusBadRequest || json.Unmarshal(raw, &refusal) != nil || refusal.Error.Code == "" || strings.Contains(refusal.Error.Code, c.token) {
		return unexpectedAnswer(status)
	}
	seconds, _ := strconv.Atoi(header.Get("Retry-After"))
	var card struct{ Revision int }
	if json.Unmarshal(refusal.Error.Fields, &card) != nil {
		card.Revision = 0
	}
	return &CallbackError{Code: refusal.Error.Code, Status: status, Message: strings.ReplaceAll(refusal.Error.Message, c.token, "[redacted]"),
		RetryAfter: time.Duration(max(seconds, 0)) * time.Second, Revision: card.Revision}
}

func (c *Callback) exchange(ctx context.Context, method, address string, body []byte) (int, http.Header, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := callbackHTTP.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, raw, err
}
