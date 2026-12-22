<?php

namespace App\Providers;

use Illuminate\Support\ServiceProvider;
use Laravel\Passport\Passport;

class AppServiceProvider extends ServiceProvider
{
    public function boot(): void
    {
        Passport::tokensCan([
            'openid' => 'OpenID Connect sign-in',
            'profile' => 'Read profile name and username',
            'email' => 'Read email address',
            'offline_access' => 'Maintain access via refresh tokens',
            'items.read' => 'Read Acme Desk items',
            'other.read' => 'Other app scope',
        ]);

        Passport::authorizationView('oauth.authorize');
        Passport::tokensExpireIn(now()->addHour());
        Passport::refreshTokensExpireIn(now()->addDays(30));
    }
}
