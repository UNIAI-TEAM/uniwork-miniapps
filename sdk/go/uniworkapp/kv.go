package uniworkapp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// KV is the small texts your app keeps in UniWork, for its installation in one
// organization. It needs the permission "kv", and works in a read action too.
// The error of every method is a *CallbackError unless ctx ended.
type KV struct{ callback *Callback }

// KV returns the client of the texts your app keeps in UniWork.
func (c *Callback) KV() KV { return KV{c} }

// KVEntry is a value your app keeps in UniWork.
type KVEntry struct {
	Value string
	// Version changes with every write of the key. Send it as IfVersion to write
	// only over what you read.
	Version int64
	// WrittenByAppVersion is the version of your app, as its manifest says it,
	// that wrote the value: "1.2.0". It is "" when UniWork does not know.
	WrittenByAppVersion string
	UpdatedAt           time.Time
}

// KVOptions are the options of KV.Set and KV.Delete.
type KVOptions struct {
	// IfVersion does it only while the key has this Version, 0 only while there
	// is no value. nil does it whatever is there.
	IfVersion *int64
}

// Get returns the value under key; found is false when there is none.
func (kv KV) Get(ctx context.Context, key string) (entry KVEntry, found bool, err error) {
	path, err := kvPath(key)
	if err != nil {
		return KVEntry{}, false, err
	}
	var answer struct {
		Value      *string   `json:"value"`
		Version    *int64    `json:"version"`
		AppVersion *string   `json:"app_version"`
		UpdatedAt  time.Time `json:"updated_at"`
	}
	err = kv.callback.send(ctx, readTimeout, http.MethodGet, path, nil, &answer)
	var refused *CallbackError
	if errors.As(err, &refused) && refused.Code == "not_found" {
		return KVEntry{}, false, nil
	}
	if err != nil {
		return KVEntry{}, false, err
	}
	if answer.Value == nil || answer.Version == nil || answer.AppVersion == nil || answer.UpdatedAt.IsZero() {
		return KVEntry{}, false, unexpectedAnswer(http.StatusOK)
	}
	return KVEntry{*answer.Value, *answer.Version, *answer.AppVersion, answer.UpdatedAt}, true, nil
}

// Set writes value, valid UTF-8 of at most 64 KB, under key and returns its new
// Version. For bytes that are no text, write them as base64.
func (kv KV) Set(ctx context.Context, key, value string, options KVOptions) (version int64, err error) {
	path, err := kvPath(key)
	if err != nil {
		return 0, err
	}
	// json.Marshal would write U+FFFD for what is no text and say nothing.
	if !utf8.ValidString(value) {
		return 0, &CallbackError{Code: "invalid_request", Message: "The value is not valid UTF-8."}
	}
	body, err := json.Marshal(struct {
		Value     string `json:"value"`
		IfVersion *int64 `json:"if_version,omitempty"`
	}{value, options.IfVersion})
	if err != nil {
		return 0, err
	}
	var answer struct {
		Version *int64 `json:"version"`
	}
	if err := kv.callback.send(ctx, writeTimeout, http.MethodPut, path, body, &answer); err != nil {
		return 0, err
	}
	if answer.Version == nil {
		return 0, unexpectedAnswer(http.StatusOK)
	}
	return *answer.Version, nil
}

// Delete removes the value under key. It is no error when there is none, unless
// IfVersion names one.
func (kv KV) Delete(ctx context.Context, key string, options KVOptions) error {
	path, err := kvPath(key)
	if err != nil {
		return err
	}
	if options.IfVersion != nil {
		path += "?if_version=" + strconv.FormatInt(*options.IfVersion, 10)
	}
	return kv.callback.send(ctx, writeTimeout, http.MethodDelete, path, nil, nil)
}

// kvPath is the key as one segment of the path. UniWork refuses "." and ".."
// between slashes too: in a path they mean another one, however they are written,
// and a proxy would send the token there.
func kvPath(key string) (string, error) {
	folders := strings.Split(key, "/")
	if key == "" || slices.Contains(folders, ".") || slices.Contains(folders, "..") || !utf8.ValidString(key) {
		return "", &CallbackError{Code: "kv_key_invalid", Message: `A key is 1 to 256 bytes of text, without "." or ".." between slashes.`}
	}
	return "/kv/" + url.PathEscape(key), nil
}
