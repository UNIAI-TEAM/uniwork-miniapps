<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>Home — Acme Desk</title>
  <style>
    body { font-family: system-ui, sans-serif; max-width: 440px; margin: 48px auto; padding: 0 16px; color: #1f2937; }
    .card { border: 1px solid #e5e7eb; border-radius: 8px; padding: 24px; }
    button { margin-top: 16px; padding: 10px 16px; border: 0; border-radius: 4px; cursor: pointer; font-weight: 600; background: #e5e7eb; color: #111827; }
  </style>
</head>
<body>
  <div class="card">
    <h1>Acme Desk</h1>
    <p>Signed in as <strong>{{ $user->name }}</strong> ({{ $user->email }}).</p>
    <form method="post" action="/logout">
      @csrf
      <button type="submit">Sign out</button>
    </form>
  </div>
</body>
</html>
