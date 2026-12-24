<?php

// UNIWORK-HOOK:uniwork-client-config
// Read these with config('uniwork.…') and not with env(): after `php artisan config:cache`
// Laravel no longer reads your .env file.
return [
    // The public address of this server, without a slash at the end.
    'issuer' => rtrim(env('PUBLIC_URL', 'http://127.0.0.1:8080'), '/'),

    'client_id' => env('UNIWORK_CLIENT_ID', 'uniwork-miniapp'),
    'redirect_uri' => env(
        'UNIWORK_REDIRECT_URI',
        'https://uniworkos.com/api/v1/integrations/oauth/callback/auth-sample.example'
    ),

    // A second client for scripts/check-auth-samples.mjs. It exists only when it has a secret.
    'other_app' => [
        'client_id' => env('OTHER_APP_CLIENT_ID', 'other-app'),
        'client_secret' => trim((string) env('OTHER_APP_CLIENT_SECRET', '')),
    ],
];
