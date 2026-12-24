<?php

namespace App\Models;

use Laravel\Passport\Client;

/**
 * Passport expects a UUID as the id of a client. UniWork's client_id is a name you choose
 * (UNIWORK_CLIENT_ID) and the same one goes into your manifest, so any text is allowed here.
 */
class OAuthClient extends Client
{
    public $incrementing = false;
    protected $keyType = 'string';

    public function uniqueIds(): array
    {
        return [];
    }
}
