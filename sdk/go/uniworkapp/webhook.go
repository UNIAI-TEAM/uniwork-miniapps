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
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// maxEventBytes is the largest event UniWork takes.
const maxEventBytes = 256 << 10

var (
	// What UniWork takes as an event id.
	eventIDPattern   = regexp.MustCompile(`^[A-Za-z0-9_:.-]{1,100}$`)
	errorCodePattern = regexp.MustCompile(`^[a-z_]{1,64}$`)
)

// WebhookEvent is one event of a webhook trigger of your app.
type WebhookEvent struct {
	// URL is the webhook address UniWork showed when a workspace admin connected
	// the trigger to a channel.
	URL string
	// Secret is the signing secret shown with it, not the secret UniWork signs
	// its calls with. Nothing that prints or encodes the event shows it.
	Secret string `json:"-"`
	// ID is your own id of this event, for example the id of the record that
	// changed: 1 to 100 of the letters A to Z, digits, "-", "_", ":" and ".".
	// Send the same id every time you send this event again: UniWork posts one
	// card for it.
	ID string
	// Data encodes to a JSON object that matches the schema of the trigger.
	Data any
}

// Format implements fmt.Formatter, so that no verb prints the secret.
func (e WebhookEvent) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "WebhookEvent(%s)", e.ID)
}

// WebhookError is an event that UniWork did not take. After "network_error",
// "timeout" or "unexpected_answer" it may have arrived: send it again with the
// same ID.
type WebhookError struct {
	// Code is UniWork's own code ("invalid_signature", "event_id_required",
	// "payload_too_large", "payload_invalid", "rate_limited"), or
	// "missing_secret", "insecure_url", "invalid_event_id", "network_error",
	// "timeout" or "unexpected_answer".
	Code string
	// Status is the HTTP status, 0 when nothing was answered.
	Status int
	// RetryAfter is how long UniWork asks you to wait, 0 when it names nothing.
	RetryAfter time.Duration
	// Inputs says, with "payload_invalid", what is wrong with each field, as
	// codes; never a value.
	Inputs map[string]string
}

// Error implements error.
func (e *WebhookError) Error() string {
	if len(e.Inputs) == 0 {
		return "uniworkapp: UniWork did not take the event: " + e.Code
	}
	fields := make([]string, 0, len(e.Inputs))
	for name, why := range e.Inputs {
		fields = append(fields, name+": "+why)
	}
	slices.Sort(fields)
	return fmt.Sprintf("uniworkapp: UniWork did not take the event: %s (%s)", e.Code, strings.Join(fields, ", "))
}

// SendWebhookEvent signs one event and posts it to the webhook address. While
// UniWork cannot be reached or asks to wait, it tries up to five more times,
// with the same ID and a new signature: 31 seconds of waiting plus the time of
// the requests, and longer when UniWork asks for it. nil says that UniWork has
// the event, not that a card was posted: the workspace admin reads why not in
// the trigger's log. The error is a *WebhookError unless ctx ended or Data does
// not encode.
func SendWebhookEvent(ctx context.Context, e WebhookEvent) error {
	// The HMAC with an empty key is something anyone can compute.
	if e.Secret == "" {
		return &WebhookError{Code: "missing_secret"}
	}
	address, err := url.Parse(e.URL)
	// Plain http is for the developer's own machine.
	if err != nil || address.Host == "" || (address.Scheme != "https" && (address.Scheme != "http" || address.Hostname() != "localhost")) {
		return &WebhookError{Code: "insecure_url"}
	}
	if !eventIDPattern.MatchString(e.ID) {
		return &WebhookError{Code: "invalid_event_id"}
	}
	// Encoded once: every try sends the same bytes.
	body, err := json.Marshal(e.Data)
	if err != nil {
		return fmt.Errorf("uniworkapp: event %q: %w", e.ID, err)
	}
	if len(body) > maxEventBytes {
		return &WebhookError{Code: "payload_too_large"}
	}

	for sent := 0; ; sent++ {
		err := e.post(ctx, body)
		var failed *WebhookError
		if !errors.As(err, &failed) {
			return err
		}
		again := failed.Status == 0 || failed.Status >= 500 || failed.Status == http.StatusTooManyRequests
		if sent == len(resultPauses) || !again {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(max(resultPauses[sent], failed.RetryAfter)):
		}
	}
}

// signWebhook is the signature header of one event sent at the Unix time at. It
// covers the event id, so no one can send the event again under another.
func signWebhook(secret string, at int64, id string, body []byte) string {
	signed := strconv.FormatInt(at, 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(signed + "." + id + "."))
	mac.Write(body)
	return "t=" + signed + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

func (e WebhookEvent) post(ctx context.Context, body []byte) error {
	limited, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(limited, http.MethodPost, e.URL, bytes.NewReader(body))
	if err != nil {
		return &WebhookError{Code: "insecure_url"}
	}
	req.Header.Set("Content-Type", "application/json")
	// Signed at each try: a signature holds for 5 minutes.
	req.Header.Set("X-UniWork-Signature", signWebhook(e.Secret, time.Now().Unix(), e.ID, body))
	req.Header.Set("X-UniWork-Event-Id", e.ID)

	// callbackHTTP follows no redirect: the signed event goes to the address
	// UniWork showed and nowhere else.
	res, err := callbackHTTP.Do(req)
	var raw []byte
	if err == nil {
		defer func() { _ = res.Body.Close() }()
		raw, err = io.ReadAll(io.LimitReader(res.Body, maxEventBytes))
	}
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Its text is not passed on: nothing says that it holds no header.
		if errors.Is(err, context.DeadlineExceeded) {
			return &WebhookError{Code: "timeout"}
		}
		return &WebhookError{Code: "network_error"}
	}
	if res.StatusCode == http.StatusAccepted {
		return nil
	}
	var refusal struct {
		Error struct {
			Code   string
			Fields json.RawMessage
		}
	}
	// Read first: a gateway asks to wait with a body that is not UniWork's.
	seconds, _ := strconv.Atoi(res.Header.Get("Retry-After"))
	wait := time.Duration(max(seconds, 0)) * time.Second
	if res.StatusCode < http.StatusBadRequest || json.Unmarshal(raw, &refusal) != nil || !errorCodePattern.MatchString(refusal.Error.Code) {
		return &WebhookError{Code: "unexpected_answer", Status: res.StatusCode, RetryAfter: wait}
	}
	var fields struct{ Inputs map[string]string }
	if json.Unmarshal(refusal.Error.Fields, &fields) != nil {
		fields.Inputs = nil
	}
	return &WebhookError{Code: refusal.Error.Code, Status: res.StatusCode, RetryAfter: wait, Inputs: fields.Inputs}
}
