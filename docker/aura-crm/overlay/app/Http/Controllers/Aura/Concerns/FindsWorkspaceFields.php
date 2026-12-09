<?php

declare(strict_types=1);

namespace App\Http\Controllers\Aura\Concerns;

use App\Models\CustomField;
use App\Models\User;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Http\Request;
use Relaticle\CustomAttributes\Models\Scopes\ActivableScope;
use Relaticle\CustomAttributes\Models\Scopes\TenantScope;

/** The caller's workspace's custom fields of one entity, hidden ones included. The workspace is
 * named explicitly, so the tenant scope goes too, as Relaticle asks of such readers (#1335). */
trait FindsWorkspaceFields
{
    /** Aura's routes seat a workspace member on every call; the guard's type also allows the system administrator. */
    private function user(Request $request): User
    {
        /** @var User $user */
        $user = $request->user();

        return $user;
    }

    /** @return Builder<CustomField> */
    private function fields(User $user, string $entity): Builder
    {
        $workspaceId = $user->currentWorkspace?->getKey();
        abort_if($workspaceId === null, 404);

        return CustomField::query()
            ->withoutGlobalScopes([ActivableScope::class, TenantScope::class])
            ->where('tenant_id', $workspaceId)
            ->where('entity_type', $entity);
    }

    private function definition(User $user, string $entity, string $field): CustomField
    {
        return $this->found($this->fields($user, $entity)->whereKey($field));
    }

    /** @param  Builder<CustomField>  $query */
    private function found(Builder $query): CustomField
    {
        $field = $query->first();
        abort_unless($field instanceof CustomField, 404);

        return $field;
    }
}
