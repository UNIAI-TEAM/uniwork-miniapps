<?php

use Defuse\Crypto\Crypto;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Hash;
use Illuminate\Support\Facades\Route;
use Laravel\Passport\Http\Controllers\AccessTokenController;
use Laravel\Passport\Http\Controllers\ApproveAuthorizationController;
use Laravel\Passport\Http\Controllers\AuthorizationController;
use Laravel\Passport\Http\Controllers\DenyAuthorizationController;
use Laravel\Passport\Passport;
use Lcobucci\JWT\Encoding\JoseEncoder;
use Lcobucci\JWT\Signer\Key\InMemory;
use Lcobucci\JWT\Signer\Rsa\Sha256;
use Lcobucci\JWT\Token\Parser;
use Lcobucci\JWT\Validation\Constraint\SignedWith;
use Lcobucci\JWT\Validation\Validator;

const DEMO_ITEMS = [
    ['id' => 'TK-101', 'title' => 'Renew SSL certificate', 'status' => 'open', 'owner_id' => 'user-alice'],
    ['id' => 'TK-102', 'title' => 'Review Q4 onboarding checklist', 'status' => 'done', 'owner_id' => 'user-alice'],
    ['id' => 'TK-201', 'title' => 'Audit billing webhooks', 'status' => 'open', 'owner_id' => 'user-bob'],
];

Route::get('/health', function () {
    return response()->json(['status' => 'ok', 'service' => 'auth-sample-php-laravel']);
});

Route::get('/.well-known/oauth-authorization-server', function () {
    $issuer = config('uniwork.issuer');

    return response()->json([
        'issuer' => $issuer,
        'authorization_endpoint' => $issuer . '/oauth/authorize',
        'token_endpoint' => $issuer . '/oauth/token',
        'userinfo_endpoint' => $issuer . '/oauth/userinfo',
        'revocation_endpoint' => $issuer . '/oauth/revoke',
        'response_types_supported' => ['code'],
        'grant_types_supported' => ['authorization_code', 'refresh_token'],
        'code_challenge_methods_supported' => ['S256'],
        'token_endpoint_auth_methods_supported' => ['none'],
        'authorization_response_iss_parameter_supported' => true,
    ]);
});

// --- Existing fake product ("Acme Desk") routes ---

Route::get('/', function () {
    if (!Auth::check()) {
        return redirect('/login');
    }

    return view('home', ['user' => Auth::user()]);
});

Route::get('/login', function () {
    return view('login', ['error' => null]);
})->name('login');

Route::post('/login', function (Request $request) {
    $credentials = $request->only('email', 'password');
    if (!Auth::attempt($credentials)) {
        return response()->view('login', ['error' => 'Invalid email or password.'], 401);
    }
    $request->session()->regenerate();

    return redirect()->intended('/');
});

Route::post('/logout', function (Request $request) {
    Auth::logout();
    $request->session()->invalidate();
    $request->session()->regenerateToken();

    return redirect('/login');
});

// --- OAuth / OIDC endpoints: the ones of Laravel Passport that UniWork needs, and what it lacks ---

Route::post('/oauth/token', [AccessTokenController::class, 'issueToken'])->middleware('throttle');
Route::get('/oauth/authorize', [AuthorizationController::class, 'authorize']);
Route::middleware('auth')->group(function () {
    Route::post('/oauth/authorize', [ApproveAuthorizationController::class, 'approve']);
    Route::delete('/oauth/authorize', [DenyAuthorizationController::class, 'deny']);
});

// Revoking either token ends the whole sign-in: UniWork sends the refresh token only.
Route::post('/oauth/revoke', function (Request $request) {
    $clientId = trim((string) ($request->getUser() ?: $request->input('client_id', '')));
    $clientSecret = (string) ($request->getPassword() ?: $request->input('client_secret', ''));
    if ($clientId === '') {
        return response()->json(['error' => 'invalid_client'], 401);
    }

    $client = DB::table('oauth_clients')
        ->where('id', $clientId)
        ->where('revoked', false)
        ->first();
    if (!$client) {
        return response()->json(['error' => 'invalid_client'], 401);
    }
    if ($client->secret !== null && $client->secret !== '') {
        if (!Hash::check($clientSecret, $client->secret)) {
            return response()->json(['error' => 'invalid_client'], 401);
        }
    }

    $revokeSignIn = function (string $accessTokenId): void {
        Passport::token()->newQuery()->whereKey($accessTokenId)->update(['revoked' => true]);
        Passport::refreshToken()->newQuery()->where('access_token_id', $accessTokenId)->update(['revoked' => true]);
    };

    $raw = trim((string) $request->input('token', ''));
    if ($raw === '') {
        return response()->json(['revoked' => true], 200);
    }

    if (substr_count($raw, '.') === 2) {
        try {
            $parser = new Parser(new JoseEncoder());
            $jwt = $parser->parse($raw);
            $validator = new Validator();
            $signedWith = new SignedWith(
                new Sha256(),
                InMemory::file(Passport::keyPath('oauth-public.key'))
            );
            if ($validator->validate($jwt, $signedWith)) {
                $jti = $jwt->claims()->get('jti');
                if (is_string($jti) && $jti !== '') {
                    $record = Passport::token()->newQuery()->find($jti);
                    if ($record && (string) $record->client_id === (string) $client->id) {
                        $revokeSignIn($jti);
                    }
                }
            }
        } catch (\Throwable) {
            // RFC 7009 §2.2: invalid tokens still return 200 without revoking anything.
        }

        return response()->json(['revoked' => true], 200);
    }

    try {
        $decrypted = Crypto::decryptWithPassword($raw, Passport::tokenEncryptionKey(app('encrypter')));
        $payload = json_decode($decrypted, true);
        if (is_array($payload) && (string) ($payload['client_id'] ?? '') === (string) $client->id) {
            $accessId = $payload['access_token_id'] ?? null;
            if (is_string($accessId) && $accessId !== '') {
                $revokeSignIn($accessId);
            }
        }
    } catch (\Throwable) {
        // RFC 7009 §2.2: invalid tokens still return 200 without revoking anything.
    }

    return response()->json(['revoked' => true], 200);
});

Route::get('/oauth/userinfo', function () {
    $user = Auth::guard('api')->user();
    if (!$user) {
        return response()->json(['error' => 'invalid_token'], 401);
    }

    // UNIWORK-HOOK:userinfo-claims
    // Map your existing User model to standard OIDC userinfo claims.
    return response()->json([
        'sub' => $user->id,
        'preferred_username' => $user->username,
        'email' => $user->email,
        'name' => $user->name,
    ]);
});

// --- Protected API endpoint ---

Route::get('/v1/items', function () {
    // UNIWORK-HOOK:api-token-auth
    // Validate Bearer token via Laravel Passport (checks JWT signature + live revoked status),
    // then enforce client_id == UNIWORK_CLIENT_ID and items.read scope.
    $user = Auth::guard('api')->user();
    if (!$user) {
        return response()->json(['error' => 'invalid_token'], 401);
    }

    $token = $user->token();
    if ($token?->oauth_client_id !== config('uniwork.client_id') || !$user->tokenCan('items.read')) {
        return response()->json(['error' => 'insufficient_scope'], 403);
    }

    $items = array_values(array_map(
        fn ($i) => ['id' => $i['id'], 'title' => $i['title'], 'status' => $i['status']],
        array_filter(DEMO_ITEMS, fn ($i) => $i['owner_id'] === $user->id)
    ));

    return response()->json(['data' => $items, 'total' => count($items)]);
});
