<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Actions\Jetstream\CreateWorkspace;
use App\Listeners\CreateWorkspaceCustomFields;
use App\Models\CustomField;
use App\Models\User;
use App\Models\Workspace;
use App\Support\CustomFields\CustomFieldSchemaCache;
use Illuminate\Console\Attributes\Description;
use Illuminate\Console\Attributes\Signature;
use Illuminate\Console\Command;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Relaticle\CustomFields\Facades\Entities;
use Relaticle\CustomFields\Services\Visibility\BackendVisibilityService;

/**
 * The team workspace every Aura identity joins, made once through Relaticle's own action, so its
 * fields and stages are seeded as for any workspace. Its owner is a user nobody signs in as: the
 * password is random and kept nowhere. Run at every start, after the migrations
 * (entrypoint.d/60-aura-crm-workspace.sh).
 *
 * A workspace seeded before aura.patch numbered the seeder's fields holds them with no
 * sort_order, which puts a field added later first: their order is set here, once.
 */
#[Signature('aura:ensure-workspace')]
#[Description('Create the Aura team workspace and its owner, once')]
final class AuraEnsureWorkspaceCommand extends Command
{
    public function handle(CreateWorkspace $createWorkspace): int
    {
        $slug = (string) config('aura.workspace.slug');
        $workspace = Workspace::query()->where('slug', $slug)->first();
        if ($workspace !== null) {
            $this->info("The workspace {$slug} exists.");
            $this->orderSeededFields($workspace);

            return self::SUCCESS;
        }

        $owner = User::query()->where('email', config('aura.workspace.owner_email'))->first() ?? $this->newOwner();
        $createWorkspace->create($owner, ['name' => config('aura.workspace.name'), 'slug' => $slug]);
        $this->info("Created the workspace {$slug}.");

        return self::SUCCESS;
    }

    /**
     * Per entity holding a field with no sort_order: the seeder's fields in their enum's order,
     * then the others in their own. A workspace with none is left as it is. Written without
     * model events, as the seeder writes, because nobody edited the fields.
     */
    private function orderSeededFields(Workspace $workspace): void
    {
        foreach (CreateWorkspaceCustomFields::MODEL_ENUM_MAP as $modelClass => $enumClass) {
            $entityType = Entities::getEntity($modelClass)?->getAlias() ?? $modelClass;
            $fields = CustomField::query()->withoutGlobalScopes()
                ->where('tenant_id', $workspace->getKey())
                ->where('entity_type', $entityType)
                ->get(['id', 'code', 'sort_order', 'created_at']);
            if (! $fields->contains(fn (CustomField $field): bool => $field->sort_order === null)) {
                continue;
            }

            $seeded = array_flip(array_column($enumClass::cases(), 'value'));
            $place = fn (CustomField $field): array => $field->sort_order === null
                ? [0, $seeded[$field->code] ?? PHP_INT_MAX, '']
                : [1, $field->sort_order, (string) $field->created_at];
            $ordered = $fields->sort(fn (CustomField $a, CustomField $b): int => $place($a) <=> $place($b))->values();

            DB::transaction(function () use ($ordered): void {
                foreach ($ordered as $index => $field) {
                    CustomField::query()->withoutGlobalScopes()->whereKey($field->getKey())->update(['sort_order' => $index + 1]);
                }
            });
            BackendVisibilityService::clearCache($entityType);
            CustomFieldSchemaCache::forget($workspace->getKey(), $entityType);
            $this->info("Ordered the {$entityType} fields.");
        }
    }

    private function newOwner(): User
    {
        $owner = new User;
        $owner->forceFill([
            'name' => 'Aura',
            'email' => config('aura.workspace.owner_email'),
            'password' => Str::random(64),
            'email_verified_at' => now(),
        ])->save();

        return $owner;
    }
}
