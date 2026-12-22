<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>Authorize — Acme Desk</title>
  <style>
    body { font-family: system-ui, sans-serif; max-width: 440px; margin: 48px auto; padding: 0 16px; color: #1f2937; }
    .card { border: 1px solid #e5e7eb; border-radius: 8px; padding: 24px; }
    button { margin-top: 16px; padding: 10px 16px; border: 0; border-radius: 4px; cursor: pointer; font-weight: 600; }
    .primary { background: #2666d4; color: #fff; }
    .secondary { background: #e5e7eb; color: #111827; }
  </style>
</head>
<body>
  <div class="card">
    <h1>Authorize {{ $client->name }}</h1>
    <p>Signed in as <strong>{{ $user->email }}</strong>.</p>
    <p>This application requests the following permissions:</p>
    <ul>
      @foreach ($scopes as $scope)
        <li><code>{{ $scope->id }}</code> — {{ $scope->description }}</li>
      @endforeach
    </ul>
    <form method="post" action="/oauth/authorize">
      @csrf
      <input type="hidden" name="state" value="{{ $request->state }}">
      <input type="hidden" name="client_id" value="{{ $client->id }}">
      <input type="hidden" name="auth_token" value="{{ $authToken }}">
      <button type="submit" name="decision" value="approve" class="primary">Allow</button>
    </form>
    <form method="post" action="/oauth/authorize" style="margin-top:8px">
      @csrf
      @method('DELETE')
      <input type="hidden" name="state" value="{{ $request->state }}">
      <input type="hidden" name="client_id" value="{{ $client->id }}">
      <input type="hidden" name="auth_token" value="{{ $authToken }}">
      <button type="submit" name="decision" value="deny" class="secondary">Deny</button>
    </form>
  </div>
</body>
</html>
