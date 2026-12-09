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
use Illuminate\Support\Collection;
use Relaticle\CustomAttributes\Support\CurrencyProvider;

/**
 * An entity's custom fields for Aura's "Impostazioni CRM": every field, hidden ones included, with
 * the currencies still in use that a currency field may take, and a new field, a rename, a hide, a currency or a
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
        $fields = $this->fields($request->user(), $entity)->orderBy('sort_order')->get()->map($this->field(...))->values();

        return response()->json(['data' => ['fields' => $fields, 'currencies' => $this->currencies($fields)]]);
    }

    public function store(Request $request, string $entity, CreateCustomField $create): JsonResponse
    {
        /** @var User $user */
        $user = $request->user();
        $definition = [...$request->only(['name', 'type', 'options']), 'entity_type' => $entity];
        if ($request->input('type') === 'currency') {
            // CreateCustomField pins a new field's type settings from CurrencyFieldSettingsData, whose
            // own default is USD: only a read of a field with no code falls back to the configured
            // default (CustomField::getCurrencySettings). Measured on 3.14.2, 2026-12-09.
            $definition['settings'] = ['currency_code' => config('custom-fields.currency.default_code')];
        }
        $field = $create->execute($user, $definition);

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
    /**
     * The currencies Relaticle accepts that some territory still pays in, plus any a field already
     * uses. Relaticle offers 213 codes, 61 of them retired (the Soviet rouble, the Yugoslav dinars)
     * or funds that are no legal tender (CLF, USN); measured 2026-12-09. ICU's CurrencyMap names
     * each territory's currencies with the date one stopped and whether it is tender; without that
     * data the whole list stays, as Relaticle offers it.
     *
     * @param  Collection<int, array<string, mixed>>  $fields
     * @return list<array{code: string, name: string}>
     */
    private function currencies(Collection $fields): array
    {
        $offered = CurrencyProvider::getOptions();
        $inUse = $this->currenciesInUse();
        $kept = $fields->pluck('currency')->filter()->all();

        return collect($offered)
            ->filter(fn (string $name, string $code): bool => $inUse === null || isset($inUse[$code]) || in_array($code, $kept, true))
            ->map(fn (string $name, string $code): array => ['code' => $code, 'name' => $name])
            ->values()
            ->all();
    }

    /** @return array<string, true>|null */
    private function currenciesInUse(): ?array
    {
        $map = \ResourceBundle::create('supplementalData', 'ICUDATA-curr', false)?->get('CurrencyMap');
        if (! $map instanceof \ResourceBundle) {
            return null;
        }
        $inUse = [];
        foreach ($map as $territory) {
            foreach ($territory as $currency) {
                if ($currency['to'] === null && $currency['tender'] !== 'false') {
                    $inUse[$currency['id']] = true;
                }
            }
        }

        return $inUse;
    }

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
