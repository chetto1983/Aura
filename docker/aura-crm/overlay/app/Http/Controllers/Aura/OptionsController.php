<?php

declare(strict_types=1);

namespace App\Http\Controllers\Aura;

use App\Actions\CustomFields\SetCustomFieldOptions;
use App\Http\Controllers\Aura\Concerns\FindsWorkspaceFields;
use App\Models\CustomField;
use App\Models\CustomFieldOption;
use App\Models\CustomFieldValue;
use App\Models\User;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;

/**
 * A choice field's options for Aura's "Impostazioni CRM", each with the live records on it, and a
 * change to them through Relaticle's own SetCustomFieldOptions, which renames, reorders, adds and
 * removes in one transaction, refuses an option still in use unless its records move, refuses a
 * change made on a list someone else has changed since (`was`, `removed`), refuses a field with no
 * options, and lets only an Admin write (FieldsManage). `colors` says whether the field shows
 * its options' colours; a colour sent turns them on. Each option answers its description, or null.
 * The pipeline's stages are the deals' `stage` field, also reached by its code.
 */
final readonly class OptionsController
{
    use FindsWorkspaceFields;

    public function stages(Request $request): JsonResponse
    {
        return $this->answer($this->stageField($request->user()));
    }

    public function updateStages(Request $request, SetCustomFieldOptions $setOptions): JsonResponse
    {
        return $this->apply($request, $setOptions, $this->stageField($request->user()));
    }

    public function index(Request $request, string $entity, string $field): JsonResponse
    {
        return $this->answer($this->definition($request->user(), $entity, $field));
    }

    public function update(Request $request, string $entity, string $field, SetCustomFieldOptions $setOptions): JsonResponse
    {
        return $this->apply($request, $setOptions, $this->definition($request->user(), $entity, $field));
    }

    private function apply(Request $request, SetCustomFieldOptions $setOptions, CustomField $field): JsonResponse
    {
        /** @var User $user */
        $user = $request->user();

        return $this->answer($setOptions->execute($user, $field, $request->only(['options', 'removed', 'replacements'])));
    }

    private function stageField(User $user): CustomField
    {
        return $this->found($this->fields($user, 'opportunity')->where('code', 'stage'));
    }

    private function answer(CustomField $field): JsonResponse
    {
        $options = $field->options()->get()->map(static fn (CustomFieldOption $option): array => [
            'id' => (string) $option->getKey(),
            'name' => (string) $option->name,
            'color' => $option->settings->color,
            'description' => $option->describes(),
            'records' => CustomFieldValue::query()->holdingOptionOnLiveRecord($field, (string) $option->getKey())->count(),
        ]);

        return response()->json(['data' => [
            'colors' => (bool) ($field->settings->enable_option_colors ?? false),
            'options' => $options->values(),
        ]]);
    }
}
