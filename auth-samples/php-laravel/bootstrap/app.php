<?php

use App\Http\Middleware\EnforceUniworkOAuth;
use Illuminate\Foundation\Application;
use Illuminate\Foundation\Configuration\Exceptions;
use Illuminate\Foundation\Configuration\Middleware;

return Application::configure(basePath: dirname(__DIR__))
    ->withRouting(
        web: __DIR__.'/../routes/web.php',
        commands: __DIR__.'/../routes/console.php',
    )
    ->withMiddleware(function (Middleware $middleware) {
        if (filter_var(env('TRUST_PROXY', false), FILTER_VALIDATE_BOOLEAN)) {
            $middleware->trustProxies(at: '*');
        }
        $middleware->prepend(EnforceUniworkOAuth::class);
        $middleware->validateCsrfTokens(except: [
            'oauth/token',
            'oauth/revoke',
            'v1/*',
        ]);
        // UNIWORK-HOOK:login-redirect
        // Send unauthenticated /oauth/authorize requests to the existing /login page.
        $middleware->redirectGuestsTo('/login');
    })
    ->withExceptions(function (Exceptions $exceptions) {
        //
    })->create();
