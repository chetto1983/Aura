<?php

declare(strict_types=1);

namespace App\Http\Controllers\Aura;

use App\Actions\CustomFields\CreateCustomField;
use App\Actions\CustomFields\DeleteCustomField;
use App\Actions\CustomFields\UpdateCustomField;
use App\Models\CustomField;
use App\Models\User;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Http\Response;
use Relaticle\CustomFields\Models\Scopes\CustomFieldsActivableScope;

/**
 * An entity's custom fields for Aura's "Impostazioni CRM": every field, hidden ones included, and
 * a new field, a rename, a hide or a delete through Relaticle's own CreateCustomField,
 * UpdateCustomField and DeleteCustomField. Those check FieldsManage (Admin only), validate the
 * definition (types, unique names, the field cap), keep a system field's name and visibility, and
 * delete only a field that is hidden or holds no value.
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
        $definition = $this->definition($user, $entity, $field);

        return response()->json(['data' => $this->field($update->execute($user, $definition, $request->only(['name', 'active'])))]);
    }

    public function destroy(Request $request, string $entity, string $field, DeleteCustomField $delete): Response
    {
        /** @var User $user */
        $user = $request->user();
        $delete->execute($user, $this->definition($user, $entity, $field));

        return response()->noContent();
    }

    private function definition(User $user, string $entity, string $field): CustomField
    {
        $definition = $this->fields($user, $entity)->whereKey($field)->first();
        abort_unless($definition instanceof CustomField, 404);

        return $definition;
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
