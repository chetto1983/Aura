<?php

declare(strict_types=1);

namespace App\Providers;

use App\Auth\AuraTokenVerifier;
use App\Auth\AuraUserResolver;
use App\Models\User;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\ServiceProvider;

/**
 * The `aura` guard, first on the MCP route (routes/ai.php, patched by aura.patch): Aura's token
 * signs its identity in, and a bearer that is not Aura's falls through to sanctum.
 */
final class AuraServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        // Set here, not by patching config/auth.php: config:cache bakes it in like any other key.
        config(['auth.guards.aura' => ['driver' => 'aura', 'provider' => 'users']]);
    }

    public function boot(): void
    {
        Auth::viaRequest('aura', function (Request $request): ?User {
            $bearer = $request->bearerToken();
            if ($bearer === null || $bearer === '') {
                return null;
            }
            $claims = $this->app->make(AuraTokenVerifier::class)->verify($bearer);

            return $claims === null ? null : $this->app->make(AuraUserResolver::class)->resolve($claims);
        });
    }
}
