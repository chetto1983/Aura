<?php

declare(strict_types=1);

namespace App\Http\Controllers\Aura;

use App\Actions\CustomFields\CreateCustomField;
use App\Actions\CustomFields\UpdateCustomField;
use App\Models\CustomField;
use App\Models\User;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Relaticle\CustomFields\Models\Scopes\CustomFieldsActivableScope;

/**
 * An entity's custom fields for Aura's "Impostazioni CRM": every field, hidden ones included, and
 * a new field, a rename or a hide through Relaticle's own CreateCustomField and UpdateCustomField.
 * Those check FieldsManage (Admin only), validate the definition (types, unique names, the field
 * cap) and keep a system field's name and visibility.
 */
final readonly class FieldsController
{
    public function index(Request $request, string $entity): JsonResponse
    {
        $fields = $this->fields($request->user(), $entity)->orderBy('sort_order')->get();

        return response()->json(['data' => ['fields' => $fields->map($this->field(...))->values()]]);
    }

    public function store(Request $request, string $entity, CreateCustomField $create): JsonResponse
    {
        /** @var User $user */
        $user = $request->user();
        $field = $create->execute($user, [...$request->only(['name', 'type', 'options']), 'entity_type' => $entity]);

        return response()->json(['data' => $this->field($field)], 201);
    }

    public function update(Request $request, string $entity, string $field, UpdateCustomField $update): JsonResponse
    {
        /** @var User $user */
        $user = $request->user();
        $definition = $this->fields($user, $entity)->whereKey($field)->first();
        abort_unless($definition instanceof CustomField, 404);

        return response()->json(['data' => $this->field($update->execute($user, $definition, $request->only(['name', 'active'])))]);
    }

    /** @return \Illuminate\Database\Eloquent\Builder<CustomField> */
    private function fields(User $user, string $entity)
    {
        $workspaceId = $user->currentWorkspace?->getKey();
        abort_if($workspaceId === null, 404);

        return CustomField::query()
            ->withoutGlobalScope(CustomFieldsActivableScope::class)
            ->where('tenant_id', $workspaceId)
            ->where('entity_type', $entity);
    }

    /** @return array<string, mixed> */
    private function field(CustomField $field): array
    {
        return [
            'id' => (string) $field->getKey(),
            'code' => (string) $field->code,
            'name' => (string) $field->name,
            'type' => (string) $field->type,
            'active' => (bool) $field->active,
            'system' => $field->isSystemDefined(),
        ];
    }
}
