package uniworkapp

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

type kvCall struct{ Method, Path, Body string }

// fakeKV answers everything with status and body, and lists what was sent.
func fakeKV(t *testing.T, status int, body string) (KV, *[]kvCall) {
	t.Helper()
	seen := &[]kvCall{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent, _ := io.ReadAll(r.Body)
		*seen = append(*seen, kvCall{r.Method, r.RequestURI, string(sent)})
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return clientOf(strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)).KV(), seen
}

func wantCalls(t *testing.T, seen *[]kvCall, calls ...kvCall) {
	t.Helper()
	if !reflect.DeepEqual(*seen, calls) {
		t.Fatalf("sent %+v, want %+v", *seen, calls)
	}
}

func TestKVGet(t *testing.T) {
	kv, seen := fakeKV(t, 200, `{"value":"42","version":9007199254740991,"app_version":"1.2.0","updated_at":"2026-12-23T08:00:00Z","more":1}`)
	got, found, err := kv.Get(context.Background(), "cursor")
	want := KVEntry{Value: "42", Version: 9007199254740991, WrittenByAppVersion: "1.2.0", UpdatedAt: time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)}
	if err != nil || !found || got != want {
		t.Fatalf("got %+v, %v, %v", got, found, err)
	}
	wantCalls(t, seen, kvCall{"GET", "/kv/cursor", ""})

	kv, _ = fakeKV(t, 404, `{"error":{"code":"not_found","message":"No."}}`)
	if got, found, err := kv.Get(context.Background(), "cursor"); err != nil || found || got != (KVEntry{}) {
		t.Fatalf("nothing there: %+v, %v, %v", got, found, err)
	}
	kv, _ = fakeKV(t, 404, `{"error":{"code":"feature_disabled","message":"No."}}`)
	_, _, err = kv.Get(context.Background(), "cursor")
	wantCallbackError(t, err, "feature_disabled", 404)

	for _, body := range []string{
		`{}`,
		`{"value":1,"version":1,"app_version":"1.0.0","updated_at":"2026-12-23T08:00:00Z"}`,
		`{"value":"1","version":1.5,"app_version":"1.0.0","updated_at":"2026-12-23T08:00:00Z"}`,
		`{"value":"1","version":1,"updated_at":"2026-12-23T08:00:00Z"}`,
		`{"value":"1","version":1,"app_version":"1.0.0"}`,
	} {
		kv, _ := fakeKV(t, 200, body)
		_, _, err := kv.Get(context.Background(), "cursor")
		wantCallbackError(t, err, "unexpected_answer", 200)
	}
}

func TestKVSet(t *testing.T) {
	kv, seen := fakeKV(t, 200, `{"version":8}`)
	version, err := kv.Set(context.Background(), "cursor", "43", KVOptions{})
	if err != nil || version != 8 {
		t.Fatalf("got %d, %v", version, err)
	}
	if _, err := kv.Set(context.Background(), "cursor", "", KVOptions{IfVersion: new(int64)}); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, seen, kvCall{"PUT", "/kv/cursor", `{"value":"43"}`}, kvCall{"PUT", "/kv/cursor", `{"value":"","if_version":0}`})

	kv, _ = fakeKV(t, 200, `{}`)
	_, err = kv.Set(context.Background(), "cursor", "1", KVOptions{})
	wantCallbackError(t, err, "unexpected_answer", 200)
	kv, _ = fakeKV(t, 204, "")
	_, err = kv.Set(context.Background(), "cursor", "1", KVOptions{})
	wantCallbackError(t, err, "unexpected_answer", 204)
	kv, _ = fakeKV(t, 409, `{"error":{"code":"kv_version_conflict","message":"No `+callbackToken+`."}}`)
	_, err = kv.Set(context.Background(), "cursor", "1", KVOptions{})
	if failed := wantCallbackError(t, err, "kv_version_conflict", 409); strings.Contains(failed.Message, callbackToken) {
		t.Fatal("the refusal holds the token")
	}
}

// json.Marshal and the address would both change such a text without a word.
func TestKVRefusesWhatIsNoText(t *testing.T) {
	kv, seen := fakeKV(t, 200, `{"version":1}`)
	for _, bad := range []string{"\xff", "đơn\xc4", "\xed\xa0\x80"} {
		_, err := kv.Set(context.Background(), "cursor", bad, KVOptions{})
		wantCallbackError(t, err, "invalid_request", 0)
		_, err = kv.Set(context.Background(), bad, "1", KVOptions{})
		wantCallbackError(t, err, "kv_key_invalid", 0)
		_, _, err = kv.Get(context.Background(), bad)
		wantCallbackError(t, err, "kv_key_invalid", 0)
		wantCallbackError(t, kv.Delete(context.Background(), bad, KVOptions{}), "kv_key_invalid", 0)
	}
	if len(*seen) != 0 {
		t.Fatalf("sent %+v", *seen)
	}
	if _, err := kv.Set(context.Background(), "cursor", "🙂\uFFFD", KVOptions{}); err != nil {
		t.Fatalf("a text that holds U+FFFD itself: %v", err)
	}
	wantCalls(t, seen, kvCall{"PUT", "/kv/cursor", "{\"value\":\"🙂\uFFFD\"}"})
}

func TestKVDelete(t *testing.T) {
	kv, seen := fakeKV(t, 204, "")
	version := int64(8)
	for _, options := range []KVOptions{{}, {IfVersion: &version}} {
		if err := kv.Delete(context.Background(), "cursor", options); err != nil {
			t.Fatal(err)
		}
	}
	wantCalls(t, seen, kvCall{"DELETE", "/kv/cursor", ""}, kvCall{"DELETE", "/kv/cursor?if_version=8", ""})
	for status, body := range map[int]string{200: `{"error":{"code":"kv_busy","message":"No."}}`, 202: ""} {
		kv, _ := fakeKV(t, status, body)
		wantCallbackError(t, kv.Delete(context.Background(), "cursor", KVOptions{}), "unexpected_answer", status)
	}
	kv, _ = fakeKV(t, 429, `{"error":{"code":"kv_busy","message":"No."}}`)
	wantCallbackError(t, kv.Delete(context.Background(), "cursor", KVOptions{}), "kv_busy", 429)
}

func TestKVKeyIsOneSegmentOfThePath(t *testing.T) {
	kv, seen := fakeKV(t, 204, "")
	for key, path := range map[string]string{
		"đơn hàng/42": "/kv/%C4%91%C6%A1n%20h%C3%A0ng%2F42",
		"a%2Fb":       "/kv/a%252Fb",
		"100%":        "/kv/100%25",
		"a/..b/c.?d":  "/kv/a%2F..b%2Fc.%3Fd",
		".env":        "/kv/.env",
		"...":         "/kv/...",
	} {
		*seen = nil
		if err := kv.Delete(context.Background(), key, KVOptions{}); err != nil {
			t.Fatal(err)
		}
		wantCalls(t, seen, kvCall{"DELETE", path, ""})
	}
	*seen = nil
	for _, key := range []string{"", ".", "..", "../../me", "a/../b", "a/."} {
		_, _, err := kv.Get(context.Background(), key)
		wantCallbackError(t, err, "kv_key_invalid", 0)
		_, err = kv.Set(context.Background(), key, "1", KVOptions{})
		wantCallbackError(t, err, "kv_key_invalid", 0)
		wantCallbackError(t, kv.Delete(context.Background(), key, KVOptions{}), "kv_key_invalid", 0)
	}
	if len(*seen) != 0 {
		t.Fatalf("sent %+v", *seen)
	}
}
