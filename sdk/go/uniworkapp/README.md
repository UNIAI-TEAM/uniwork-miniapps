# uniworkapp

Receive the calls [UniWork](https://uniworkos.com) makes to the server of your miniapp, with Go 1.22 or newer. It verifies the signature, gives your action a typed request, and makes sure that a write that is delivered twice runs once. It uses the standard library only.

There is a Node.js version with the same behaviour: `@uniworkos/app-sdk`.

## Install

> This is a beta. Its functions may still change before 0.1.0.

```bash
go get github.com/UNIAI-TEAM/uniwork-miniapps/sdk/go/uniworkapp
```

## Example

```go
func main() {
	app := uniworkapp.New(uniworkapp.Options{
		Secrets: []string{os.Getenv("UNIWORK_SIGNING_SECRET")},
		Actions: map[string]uniworkapp.Action{
			"approve_order": {Kind: uniworkapp.Write, Run: approveOrder},
		},
	})
	http.Handle("/uniwork/", app)
	log.Fatal(http.ListenAndServe(":8080", nil))
}

func approveOrder(ctx context.Context, r *uniworkapp.Request) (any, error) {
	var in struct{ Code string }
	if err := r.Decode(&in); err != nil {
		return nil, err
	}
	if in.Code == "" {
		return nil, &uniworkapp.Refusal{Code: "no_order", Message: "Choose an order first."}
	}
	return map[string]string{"status": "approved"}, nil
}
```

UniWork calls `POST {endpoint}/actions/{name}`. The path is not signed, so the library takes the name of the action from the signed body and answers on any path. The signature covers the raw bytes of the body, so no middleware may read the body first.

`Run` returns a value that encodes to a JSON object matching the `output` schema in your manifest. Return a `*Refusal` to say no with a reason the person can read. Any other error, or a panic, is answered with status 500 and passed to `OnError`; for a write UniWork then shows that the result is unknown, and does not send it again on its own.

`Verify(header, body, time.Now(), secrets...)` is exported for a server that does the rest itself. It returns `ErrSignature`.

## Secrets

An admin of the organization creates the signing secret in UniWork, and it is shown once. While a secret is being replaced, pass both the new and the old one.

If more than one organization uses your server, set `SecretsFor` instead of `Secrets`:

```go
SecretsFor: func(ctx context.Context, organizationID string) ([]string, error) {
	return findSigningSecrets(ctx, organizationID) // none when unknown
},
```

Each organization has its own secret and its admins can see it. With one list for all of them, an admin of one organization could sign a call in the name of another. The function receives the id before the signature is checked: use it to look up secrets and for nothing else.

## Writes run once

A write can arrive twice. When its answer is lost, UniWork shows that the result is unknown, and the person may send the same write again, minutes or hours later. That repeat has the same `invocation_id`. So has the one repeat UniWork sends by itself, after a refused access token. The same action with another input has another `invocation_id`: it is a new write.

The library remembers the `invocation_id` of every write. A repeat gets the first reply again, or status 409 while the first is still running. A write that failed with an error is not run again either, because nobody knows how far it came. Reads run every time, each with its own `invocation_id`.

The default `MemoryStore` works for one process and forgets everything on a restart. In production, implement `Store` on a table with a unique key:

```sql
CREATE TABLE uniwork_invocations (
  key        text PRIMARY KEY,
  reply      text,
  created_at timestamptz NOT NULL DEFAULT now()
);
```

- `Claim`: `INSERT ... ON CONFLICT DO NOTHING`. One row added is `ClaimNew`. Otherwise read the row: `ClaimDone` with its reply, or `ClaimRunning` when the reply is null.
- `Finish`: `UPDATE` the reply.
- `Release`: `DELETE` the row.

Keep the rows for at least 24 hours: a repeat that finds no row writes a second time.

## Triggers: posting into a channel when something happens

A trigger of your manifest posts a card into a channel that a workspace admin chooses. UniWork calls your server for it, or your server sends UniWork the event.

> UniWork switches triggers on for one organization at a time. Until then the app can still be submitted, reviewed and installed, and its triggers sleep: an event sent to UniWork is accepted and dropped.

### A call for an event

An event that runs one of your reads (`handler: action:<read>`) arrives as a signed call like any other, with `Context.Surface` = `"trigger"`. Nobody is present: `Context.UserID` is `""` and `Connection` is nil. Answer it by UniWork's signature alone, and answer at once: a trigger takes no 202. Everybody in the channel sees the card, so put into it only what every member may see. `Callback` reads what every ordinary member of the workspace can read; `tasks.write`, `chat.*` and `ai.complete` are refused with `permission_not_granted`.

### Sending an event (`source: webhook`)

When a workspace admin connects the trigger to a channel, UniWork shows a webhook address and a signing secret, once. They belong to that one connection and are not your app's signing secret.

```go
err := uniworkapp.SendWebhookEvent(ctx, uniworkapp.WebhookEvent{
	URL:    os.Getenv("UNIWORK_HOOK_URL"),
	Secret: os.Getenv("UNIWORK_HOOK_SECRET"),
	ID:     "order-" + order.ID + "-created",
	Data:   map[string]any{"code": order.Code, "total": order.Total},
})
```

- `ID` is your own name of the event: 1 to 100 of the letters A to Z, digits, `-`, `_`, `:` and `.`. The same id again is accepted and does nothing, so use it every time you send this event again.
- The library signs the time, the event id and the body and, while UniWork cannot be reached or asks to wait, tries up to five more times: 31 seconds of waiting plus the time of the requests, and longer when UniWork asks for it.
- `Data` matches the `schema` of the trigger and takes at most 256 KB. An error is a `*WebhookError`, except when `ctx` ended or `Data` does not encode; with `payload_invalid`, its `Inputs` names what is wrong with each field.
- Cards of events sent at nearly the same time can arrive in another order: an event that depends on order carries its own time or number in `Data`.
- A nil error says that UniWork has the event, not that a card was posted. The workspace admin reads why not in the log of the connection.

## A refused access token

When the action declares a connection (a call for an event of a trigger never has one), `r.AccessToken()` is the person's token for your system. If your system refuses it, return `ConnectionRejected`, before anything is changed:

```go
if res.StatusCode == http.StatusUnauthorized {
	return nil, uniworkapp.ConnectionRejected("The access token has expired.")
}
```

UniWork gets a new token and sends the same call once more, and that second call runs.

## Calling UniWork back

`r.Callback` is a client that reads and writes UniWork as the person who called the action, with the permissions the organization granted your app (in a [call for an event of a trigger](#a-call-for-an-event) there is no such person). This action creates a task and needs `tasks.write`:

```go
func approveOrder(ctx context.Context, r *uniworkapp.Request) (any, error) {
	if r.Callback == nil {
		return nil, &uniworkapp.Refusal{Code: "no_callback", Message: "This app may not create tasks."}
	}
	task, err := r.Callback.Call(ctx, "tasks_create", map[string]any{"title": "Pack the order"}, uniworkapp.CallOptions{RequestID: "pack"})
	if err != nil {
		return nil, err
	}
	return map[string]any{"task": task.Data["key"]}, nil
}
```

- The client works until your action answers, so do not keep it for a goroutine that runs on. In an action that [answers later](#an-action-that-takes-longer) it works until the result was sent.
- Every write needs a `RequestID`, a name for that write within the action. A repeat with the same id does not write again: it gets the first answer, with `Replayed` set. This also holds when UniWork delivers the whole call a second time. One call can write 20 times, repeats included, and an action declared a read in your manifest cannot write.
- A write answers only what names the object: `task_id`, `key` and `revision` for a task, `task_id` and `comment_id` for a comment. To read a task, call `tasks_get`, which needs `tasks.read`.
- A search such as `tasks_search` answers `Rows` and, when there are more, `NextCursor`: send it as `cursor` of the same search.
- `chat_post_card` posts a card into the channel the call came from and needs `chat.post_card`. Name a read of your app that has a `card` and declares `result_visibility: channel`, and send the values that read would answer: `map[string]any{"action": "get_order", "input": map[string]any{"code": code}, "output": order}`. UniWork draws the card from your manifest. A picture on that card is sent the same way: the field holds an `https` address on a host of `allowed_hosts`, or of `endpoint`, that opens without a key, and UniWork keeps a copy. The answer is `message_id` and `revision`. To draw the card again, send both with the new values to `chat_update_card`; when the card has moved on you get `card_changed` with the current `Revision` on the error. One call posts at most 3 cards, and only a write action that a command or a button called can post one.
- `chat_read_mention_context` needs `chat.read_room`. When a message names your app, it answers as `Rows` that message and the 20 before it, oldest first: `text`, `sender_name` and `created_at` among others. In a thread these are the messages of the thread. Once its writer edits the message you get `no_mention`.
- `r.Callback.Me(ctx)` tells which organization, workspace and person the call is for, and your permissions.
- All apps of an organization together can run 8 calls at once, one of them `documents_get`, and 4 questions to the AI model. One more fails with `callback_busy` and `RetryAfter`: it did not run and is not part of the 20 writes or the 5 questions.
- A failure is a `*CallbackError` with `Code`, `Status` and, when UniWork asks you to wait, `RetryAfter`. After `timeout`, `network_error` or `unexpected_answer` the write may have run: send it again with the same `RequestID`.

The token is kept inside the client and is sent to UniWork's own address only.

### Ask UniWork's AI model

An app that was granted `ai.complete` can ask UniWork's AI model, in an action that reads as well as in one that writes:

```go
answer, err := r.Callback.AIComplete(ctx, uniworkapp.Question{
	Prompt: "Sum up this order in one sentence: " + order,
	System: "Answer in Vietnamese.",
})
```

- The organization that uses your app pays, from its own AI quota. UniWork chooses the model. It has no tools and sees only what you send.
- `Prompt` and `System` take 32 KB together. An answer that would be longer than about 2,000 tokens is cut, with `Truncated` set; it can be empty.
- One call can ask 5 times. A question that failed counts too, and one you stop waiting for is still paid for. The model has 30 seconds for each, and the client waits 35.
- Refusals worth handling: `ai_quota_exceeded` (402), `ai_opted_out` (403, the person turned AI off), `ai_limit_reached` (403), `ai_rate_limited` (429) and `ai_provider_timeout` (504).
- A write into UniWork after a question runs at once, as it does without one: the person started the call, and what that person agreed to does not change. UniWork's audit log marks the write and the call with `ai_used`. Check what the model wrote before you write it: it is text, and the material you sent may have carried instructions of its own.
- This is about a call that a person started. What UniWork's own assistant asks before it runs a write action of your app does not change. In a [call for an event of a trigger](#a-call-for-an-event) nobody is present, and UniWork refuses `ai.complete` there. An app that runs on a schedule does not exist yet.

## Small values in UniWork

`r.Callback.KV()` keeps small texts for your app, such as the time of the last sync. It needs the permission `kv`, and it works in a read action too.

```go
kv := r.Callback.KV()
last, _, err := kv.Get(ctx, "last-sync") // the second result says whether there is one
if err != nil {
	return nil, err
}
// Only over what was read: Version is 0 when there was nothing.
_, err = kv.Set(ctx, "last-sync", time.Now().Format(time.RFC3339), uniworkapp.KVOptions{IfVersion: &last.Version})
```

`kv.Delete(ctx, "old-cursor", uniworkapp.KVOptions{})` removes a value.

- Each installation of your app has its own values, and no other app reads them. All people and workspaces of the organization that use the app share them, so put the id of the person or the workspace into the key of what belongs to one. Uninstalled, the app finds them again when it is installed within 30 days.
- A key is 1 to 256 bytes of text without control characters, and without `.` or `..` between slashes. It travels in the address, which proxies may log: keep secrets out of it. A value is a text of at most 64 KB.
- The organization's plan gives each installation its own space. A value takes the bytes of its key and its text and 100 more. When the space is used up, a write fails with `kv_quota_exceeded`; a plan without any answers `entitlement_required`, and one that has ended `subscription_inactive`.
- `Version` changes with every write of a key. With `IfVersion` the write happens only while the key has that version, 0 only while it has no value. Otherwise it fails with `kv_version_conflict`: read again, then decide.
- `WrittenByAppVersion` is the version of your app that wrote the value, for example `1.2.0`. UniWork fills it in.
- **A version of your app that changes the shape of its data writes to new keys, and reads the old key while the new one has no value.** An admin can go back to an older version at any time. It then reads the keys it knows, and UniWork changes and deletes nothing.
- An installation can write four values at once. The next write fails with `kv_busy` and `RetryAfter`. These writes need no `RequestID` and are not part of the 20.

## An action that takes longer

UniWork waits 10 seconds for a read and 20 for a write. An action that a command or a card button starts can take up to 15 minutes: mark it with `Later`.

```go
"monthly_report": {Kind: uniworkapp.Read, Later: true, Run: buildReport},
```

- The library answers 202 at once and the person reads that the app is working on it. When `Run` is done, it sends the result to UniWork, which shows it as it would have shown the answer: a private answer comes as a notification, a card for the channel is posted there, and a card whose button was pressed is drawn again.
- The result is held to the same `output` schema and the same 2 MB. UniWork takes it once.
- Called from a page, from UniWork's assistant or by a mention, or when UniWork draws a card again by itself, the same action is answered as any other, so it has to be quick there.
- A `*Refusal` is sent as the result. After any other error or a panic nothing is sent, and once the 15 minutes are over UniWork tells the person that no result came; of a write it says that nobody knows whether it was done.
- The work goes on after the answer went out, on a context of its own that ends after 15 minutes. It is lost when the process stops.
- An action with a password (`format: password`) in its input is always answered at once: UniWork keeps no password while it waits.
- When UniWork cannot be reached, the library sends the result again for about half a minute. `OnError` gets the code `delivery_unknown` when a try got no answer and UniWork takes no result any more: the result may have arrived.

A server that does the rest itself answers 202 with an empty body, only when the call has `"may_answer_late": true`, and sends the body it would have answered with through `Callback.SendResult(ctx, invocationID, body)`.

## Clock

A signature is valid for 5 minutes in both directions. Keep the clock of your server synchronized (NTP): when it is further off, every call is answered with status 401.

## License

MIT
