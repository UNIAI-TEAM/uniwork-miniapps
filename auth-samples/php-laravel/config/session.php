<?php

return [
    'driver' => 'file',
    'lifetime' => 120,
    'expire_on_close' => false,
    'encrypt' => false,
    'files' => storage_path('framework/sessions'),
    'cookie' => 'acme_sid',
    'path' => '/',
    'domain' => null,
    'secure' => str_starts_with((string) env('PUBLIC_URL', 'http://127.0.0.1:8080'), 'https://'),
    'http_only' => true,
    'same_site' => 'lax',
];
