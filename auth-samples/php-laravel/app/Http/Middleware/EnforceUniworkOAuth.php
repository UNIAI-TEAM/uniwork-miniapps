<?php

namespace App\Http\Middleware;

use Closure;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

/**
 * Enforces exact redirect_uri matching (RFC 9700 §4.4.2.2), mandatory PKCE S256 on /oauth/authorize,
 * appends RFC 9207 `iss` to authorization callback redirects, and sets clickjacking headers on HTML pages.
 */
class EnforceUniworkOAuth
{
    public function handle(Request $request, Closure $next): Response
    {
        $uniworkClientId = env('UNIWORK_CLIENT_ID', 'uniwork-miniapp');
        $uniworkRedirectUri = env(
            'UNIWORK_REDIRECT_URI',
            'https://uniworkos.com/api/v1/integrations/oauth/callback/auth-sample.example'
        );
        $issuer = rtrim(env('PUBLIC_URL', 'http://127.0.0.1:8080'), '/');

        if ($request->path() === 'oauth/authorize') {
            $realMethod = $request->getRealMethod();
            $effectiveMethod = $request->getMethod();
            if (
                !in_array($realMethod, ['GET', 'POST'], true)
                || ($realMethod === 'POST' && !in_array($effectiveMethod, ['POST', 'DELETE'], true))
            ) {
                return response()->json(
                    ['error' => 'method_not_allowed'],
                    405,
                    ['Allow' => 'GET, POST']
                );
            }

            if ($effectiveMethod === 'GET') {
                $clientId = $request->query('client_id');
                $redirectUri = $request->query('redirect_uri');
                $challenge = $request->query('code_challenge');
                $challengeMethod = $request->query('code_challenge_method');
                foreach ([$clientId, $redirectUri, $challenge, $challengeMethod] as $param) {
                    if ($param !== null && !is_string($param)) {
                        return response()->json([
                            'error' => 'invalid_request',
                            'error_description' => 'authorization parameters must be scalar strings',
                        ], 400);
                    }
                }
                if ($clientId === $uniworkClientId) {
                    if ($redirectUri !== $uniworkRedirectUri) {
                        return response()->json([
                            'error' => 'invalid_request',
                            'error_description' => 'redirect_uri does not match the registered URI',
                        ], 400);
                    }
                    if (!is_string($challenge) || $challenge === '' || $challengeMethod !== 'S256') {
                        return response()->json([
                            'error' => 'invalid_request',
                            'error_description' => 'PKCE S256 code_challenge is required',
                        ], 400);
                    }
                }
            }
        }

        $response = $next($request);

        // RFC 9207: include `iss` in the authorization callback redirect.
        if ($request->path() === 'oauth/authorize' && $response->isRedirection()) {
            $location = (string) $response->headers->get('Location', '');
            if ($location !== '' && str_starts_with($location, $uniworkRedirectUri)) {
                $sep = str_contains($location, '?') ? '&' : '?';
                $response->headers->set('Location', $location . $sep . 'iss=' . rawurlencode($issuer));
            }
        }

        $contentType = (string) $response->headers->get('Content-Type', '');
        if (
            str_contains($contentType, 'text/html')
            || in_array($request->path(), ['/', 'login', 'oauth/authorize'], true)
        ) {
            $response->headers->set('X-Frame-Options', 'DENY');
            $response->headers->set('Content-Security-Policy', "frame-ancestors 'none'");
            $response->headers->set('Cache-Control', 'no-store');
        }

        return $response;
    }
}
