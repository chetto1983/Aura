<?php

declare(strict_types=1);

namespace App\Http\Controllers\Aura\Concerns;

use App\Models\CustomField;
use App\Models\User;
use Illuminate\Database\Eloquent\Builder;
use Relaticle\CustomFields\Models\Scopes\CustomFieldsActivableScope;

/** The caller's workspace's custom fields of one entity, hidden ones included. */
trait FindsWorkspaceFields
{
    /** @return Builder<CustomField> */
    private function fields(User $user, string $entity): Builder
    {
        $workspaceId = $user->currentWorkspace?->getKey();
        abort_if($workspaceId === null, 404);

        return CustomField::query()
            ->withoutGlobalScope(CustomFieldsActivableScope::class)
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
