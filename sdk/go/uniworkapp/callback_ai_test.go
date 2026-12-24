package uniworkapp

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestAICompleteSendsTheTwoTextsAndReadsTheAnswer(t *testing.T) {
	baseURL, seen := fakeUniWork(t, respond(200, `{"text":"Two items.","truncated":true,"new_field":1}`))
	callback := clientOf(baseURL)
	got, err := callback.AIComplete(context.Background(), Question{Prompt: "Sum up PO-1", System: "One sentence"})
	if err != nil || *got != (Completion{Text: "Two items.", Truncated: true}) {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := callback.AIComplete(context.Background(), Question{Prompt: "Sum up PO-1"}); err != nil {
		t.Fatal(err)
	}
	for i, body := range []string{`{"prompt":"Sum up PO-1","system":"One sentence"}`, `{"prompt":"Sum up PO-1"}`} {
		if want := (seenCall{"POST", "/api/v1/apps/v1/ai/complete", "Bearer " + callbackToken, body}); (*seen)[i] != want {
			t.Errorf("sent %+v, want %+v", (*seen)[i], want)
		}
	}
}

func TestAICompleteWaits35Seconds(t *testing.T) {
	useTransport(t, func(r *http.Request) (*http.Response, error) {
		until, ok := r.Context().Deadline()
		if left := time.Until(until); !ok || left > 35*time.Second || left < 34*time.Second {
			t.Errorf("the call may take %v", left)
		}
		res := okResponse(r)
		res.Body = io.NopCloser(strings.NewReader(`{"text":"","truncated":false}`))
		return res, nil
	})
	if got, err := clientOf("https://uniwork.test").AIComplete(context.Background(), Question{Prompt: "x"}); err != nil || *got != (Completion{}) {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestAICompleteFailures(t *testing.T) {
	for _, body := range []string{`{}`, `{"text":"Two"}`, `{"text":1,"truncated":false}`, `{"text":"Two","truncated":"no"}`, `{"text":null,"truncated":false}`} {
		baseURL, _ := fakeUniWork(t, respond(200, body))
		_, err := clientOf(baseURL).AIComplete(context.Background(), Question{Prompt: "x"})
		wantCallbackError(t, err, "unexpected_answer", 200)
	}
	baseURL, _ := fakeUniWork(t, respond(403, `{"error":{"code":"ai_limit_reached","message":"No more for `+callbackToken+`."}}`))
	_, err := clientOf(baseURL).AIComplete(context.Background(), Question{Prompt: "x"})
	if failed := wantCallbackError(t, err, "ai_limit_reached", 403); failed.Message != "No more for [redacted]." {
		t.Fatalf("message = %q", failed.Message)
	}
}
