<?php

namespace App\Console\Commands;

use App\Models\User;
use Illuminate\Console\Command;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Hash;

class SeedDemo extends Command
{
    protected $signature = 'app:seed-demo';
    protected $description = 'Seed Acme Desk demo users and pre-registered UniWork OAuth client';

    public function handle(): int
    {
        User::query()->updateOrCreate(
            ['id' => 'user-alice'],
            [
                'username' => 'alice',
                'name' => 'Alice Nguyen',
                'email' => 'alice@acme.example',
                'password' => Hash::make('demo-pass-123'),
            ]
        );

        User::query()->updateOrCreate(
            ['id' => 'user-bob'],
            [
                'username' => 'bob',
                'name' => 'Bob Tran',
                'email' => 'bob@acme.example',
                'password' => Hash::make('demo-pass-456'),
            ]
        );

        // UNIWORK-HOOK:uniwork-client-config
        // Single pre-registered public client for UniWork (secret = null -> PKCE public client).
        // Dynamic client registration is disabled; redirect_uri is matched literally (RFC 9700 §4.4.2.2).
        $uniworkClientId = env('UNIWORK_CLIENT_ID', 'uniwork-miniapp');
        $uniworkRedirectUri = env(
            'UNIWORK_REDIRECT_URI',
            'https://uniworkos.com/api/v1/integrations/oauth/callback/auth-sample.example'
        );
        $otherClientId = env('OTHER_APP_CLIENT_ID', 'other-app');
        $otherClientSecret = trim((string) env('OTHER_APP_CLIENT_SECRET', ''));

        $now = now();
        DB::table('oauth_clients')->updateOrInsert(
            ['id' => $uniworkClientId],
            [
                'user_id' => null,
                'name' => 'UniWork Miniapp',
                'secret' => null,
                'provider' => null,
                'redirect' => $uniworkRedirectUri,
                'personal_access_client' => false,
                'password_client' => false,
                'revoked' => false,
                'created_at' => $now,
                'updated_at' => $now,
            ]
        );

        if ($otherClientSecret !== '') {
            DB::table('oauth_clients')->updateOrInsert(
                ['id' => $otherClientId],
                [
                    'user_id' => null,
                    'name' => 'Other App (Negative Test)',
                    'secret' => $otherClientSecret,
                    'provider' => null,
                    'redirect' => '',
                    'personal_access_client' => false,
                    'password_client' => false,
                    'revoked' => false,
                    'created_at' => $now,
                    'updated_at' => $now,
                ]
            );
        }

        return self::SUCCESS;
    }
}
