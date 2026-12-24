<?php

namespace App\Providers;

use App\Models\OAuthClient;
use Illuminate\Support\ServiceProvider;
use Laravel\Passport\Passport;

class AppServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        // Passport's own routes let every signed-in person create OAuth clients (/oauth/clients).
        // routes/web.php declares the few that a sign-in for UniWork needs.
        Passport::ignoreRoutes();
        Passport::useClientModel(OAuthClient::class);
    }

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
