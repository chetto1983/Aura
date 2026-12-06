<?php

declare(strict_types=1);

namespace App\Providers;

use App\Auth\AuraActor;
use App\Auth\AuraTokenVerifier;
use App\Auth\AuraUserResolver;
use App\Models\User;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Auth;
use Illuminate\Support\ServiceProvider;

/**
 * The `aura` guard, first on the MCP route (routes/ai.php, patched by aura.patch): Aura's token
 * signs its identity in, and a bearer that is not Aura's falls through to sanctum. The role and the
 * agent's run Aura sends beside it are trusted only with a verified token, which only Aura holds.
 */
final class AuraServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        // Set here, not by patching config/ files: config:cache bakes them in like any other key.
        config(['auth.guards.aura' => ['driver' => 'aura', 'provider' => 'users']]);
        // Italian (lang/it) joins the offered locales. Beyond the profile's picker, TaskField::doneNames
        // reads them: without `it`, a task set to "Completata" would never count as done.
        config(['app.available_locales' => array_values(array_unique([...config('app.available_locales'), 'it']))]);
    }

    public function boot(): void
    {
        Auth::viaRequest('aura', function (Request $request): ?User {
            $bearer = $request->bearerToken();
            if ($bearer === null || $bearer === '') {
                return null;
            }
            $claims = $this->app->make(AuraTokenVerifier::class)->verify($bearer);
            if ($claims === null) {
                return null;
            }
            AuraActor::bind($request);

            return $this->app->make(AuraUserResolver::class)->resolve($claims, $request->header('X-Aura-Identity-Role'));
        });
    }
}
