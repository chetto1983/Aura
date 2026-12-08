<?php

declare(strict_types=1);

namespace App\Http\Controllers\Aura;

use App\Actions\CustomFields\CreateCustomField;
use App\Actions\CustomFields\DeleteCustomField;
use App\Actions\CustomFields\UpdateCustomField;
use App\Http\Controllers\Aura\Concerns\FindsWorkspaceFields;
use App\Models\CustomField;
use App\Models\User;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Http\Response;
use Relaticle\CustomFields\Support\CurrencyProvider;

/**
 * An entity's custom fields for Aura's "Impostazioni CRM": every field, hidden ones included, with
 * the currencies a currency field may take, and a new field, a rename, a hide, a currency or a
 * delete through Relaticle's own CreateCustomField, UpdateCustomField and DeleteCustomField.
 * Those check FieldsManage (Admin only), validate the definition (types, unique names, the field
 * cap, a currency Relaticle offers), keep a system field's name and visibility, and delete only a
 * field that is hidden or holds no value.
 */
final readonly class FieldsController
{
    use FindsWorkspaceFields;

    public function index(Request $request, string $entity): JsonResponse
    {
        $fields = $this->fields($request->user(), $entity)->orderBy('sort_order')->get();

        $currencies = collect(CurrencyProvider::getOptions())
            ->map(fn (string $name, string $code): array => ['code' => $code, 'name' => $name])
            ->values();

        return response()->json(['data' => ['fields' => $fields->map($this->field(...))->values(), 'currencies' => $currencies]]);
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

        $change = $request->only(['name', 'active']);
        if ($request->has('currency')) {
            // Relaticle's own currency setting: validated against CurrencyProvider's list, and only
            // on a currency field (CustomFieldSettingsSchema::typeRules).
            $change['settings'] = ['currency_code' => $request->input('currency')];
        }

        return response()->json(['data' => $this->field($update->execute($user, $definition, $change))]);
    }

    public function destroy(Request $request, string $entity, string $field, DeleteCustomField $delete): Response
    {
        /** @var User $user */
        $user = $request->user();
        $delete->execute($user, $this->definition($user, $entity, $field));

        return response()->noContent();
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
            // The field's own currency, else custom-fields.currency.default_code: Relaticle's reading.
            'currency' => $field->type === 'currency' ? $field->getCurrencySettings()->currencyCode : null,
        ];
    }
}
