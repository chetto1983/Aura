<?php

declare(strict_types=1);

namespace App\Http\Controllers\Aura;

use App\Actions\CustomFields\SetCustomFieldOptions;
use App\Models\CustomField;
use App\Models\CustomFieldOption;
use App\Models\CustomFieldValue;
use App\Models\User;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Relaticle\CustomFields\Models\Scopes\CustomFieldsActivableScope;

/**
 * The pipeline's stages for Aura's "Impostazioni CRM": the deals' `stage` options, each with the
 * live deals on it, and a change to them through Relaticle's own SetCustomFieldOptions, which
 * renames, reorders, adds and removes in one transaction, refuses a stage still in use unless its
 * deals move, refuses a change made on a list someone else has changed since (`was`, `removed`),
 * and lets only an Admin write (FieldsManage).
 */
final readonly class StagesController
{
    public function index(Request $request): JsonResponse
    {
        return $this->answer($this->stageField($request->user()));
    }

    public function update(Request $request, SetCustomFieldOptions $setOptions): JsonResponse
    {
        /** @var User $user */
        $user = $request->user();
        $field = $setOptions->execute($user, $this->stageField($user), $request->only(['options', 'removed', 'replacements']));

        return $this->answer($field);
    }

    private function stageField(User $user): CustomField
    {
        $workspaceId = $user->currentWorkspace?->getKey();
        abort_if($workspaceId === null, 404);

        $field = CustomField::query()
            ->withoutGlobalScope(CustomFieldsActivableScope::class)
            ->where('tenant_id', $workspaceId)
            ->where('entity_type', 'opportunity')
            ->where('code', 'stage')
            ->first();
        abort_unless($field instanceof CustomField, 404);

        return $field;
    }

    private function answer(CustomField $field): JsonResponse
    {
        $stages = $field->options()->get()->map(static fn (CustomFieldOption $option): array => [
            'id' => (string) $option->getKey(),
            'name' => (string) $option->name,
            'color' => $option->settings->color,
            'deals' => CustomFieldValue::query()->holdingOptionOnLiveRecord($field, (string) $option->getKey())->count(),
        ]);

        return response()->json(['data' => ['stages' => $stages->values()]]);
    }
}
