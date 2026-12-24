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
        // DEMO ONLY: these accounts and passwords are public. Remove them before you go live.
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
        $this->seedClient(
            config('uniwork.client_id'),
            'UniWork Miniapp',
            null,
            [config('uniwork.redirect_uri')],
            ['authorization_code', 'refresh_token']
        );

        $other = config('uniwork.other_app');
        if ($other['client_secret'] !== '') {
            $this->seedClient(
                $other['client_id'],
                'Other App (Negative Test)',
                Hash::make($other['client_secret']),
                [],
                ['client_credentials']
            );
        }

        return self::SUCCESS;
    }

    private function seedClient(string $id, string $name, ?string $secret, array $redirectUris, array $grantTypes): void
    {
        DB::table('oauth_clients')->updateOrInsert(['id' => $id], [
            'name' => $name,
            'secret' => $secret,
            'redirect_uris' => json_encode($redirectUris),
            'grant_types' => json_encode($grantTypes),
            'revoked' => false,
            'created_at' => now(),
            'updated_at' => now(),
        ]);
    }
}
