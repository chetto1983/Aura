<?php

declare(strict_types=1);

namespace App\Auth;

use Illuminate\Http\Request;
use Illuminate\Support\Facades\Context;

/**
 * The agent's run behind a call, for the activity log's "via Aura". Aura's bridge sends
 * X-Aura-Actor-Run-Id and X-Aura-Actor-Role on its agent's calls and on nothing else
 * (internal/agent/mcptools/bridge_actor.go); the cockpit's own calls carry neither. They are read
 * only once Aura's token is verified, and StampsActivity (patched by aura.patch) writes them into
 * every activity row of the request, the rows a custom field's change inserts included.
 */
final class AuraActor
{
    public const string KEY = 'aura_actor';

    private const array ROLES = ['parent', 'worker'];

    public static function bind(Request $request): void
    {
        $run = $request->header('X-Aura-Actor-Run-Id');
        $role = $request->header('X-Aura-Actor-Role');
        if (! is_string($run) || preg_match('/^[0-9A-Za-z._:-]{1,128}$/', $run) !== 1 || ! in_array($role, self::ROLES, true)) {
            return;
        }
        Context::addHidden(self::KEY, ['run' => $run, 'actor' => $role]);
    }
}
