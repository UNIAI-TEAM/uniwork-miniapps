<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>Sign in — Acme Desk</title>
  <style>
    body { font-family: system-ui, sans-serif; max-width: 440px; margin: 48px auto; padding: 0 16px; color: #1f2937; }
    .card { border: 1px solid #e5e7eb; border-radius: 8px; padding: 24px; }
    label { display: block; margin-top: 12px; font-weight: 600; font-size: 14px; }
    input[type=email], input[type=password] { width: 100%; box-sizing: border-box; padding: 8px; margin-top: 4px; border: 1px solid #d1d5db; border-radius: 4px; }
    button { margin-top: 16px; padding: 10px 16px; border: 0; border-radius: 4px; cursor: pointer; font-weight: 600; background: #2666d4; color: #fff; }
    .error { color: #b91c1c; background: #fee2e2; padding: 8px 12px; border-radius: 4px; margin-bottom: 12px; }
  </style>
</head>
<body>
  <div class="card">
    <h1>Acme Desk</h1>
    <p>Sign in with your existing Acme Desk account.</p>
    @if ($error)
      <div class="error">{{ $error }}</div>
    @endif
    <form method="post" action="/login">
      @csrf
      <label for="email">Email</label>
      <input id="email" name="email" type="email" required placeholder="alice@acme.example">
      <label for="password">Password</label>
      <input id="password" name="password" type="password" required>
      <button type="submit">Sign in</button>
    </form>
  </div>
</body>
</html>
