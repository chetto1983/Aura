<?php

declare(strict_types=1);

use App\Http\Controllers\Aura\FieldsController;
use App\Http\Controllers\Aura\OptionsController;
use Illuminate\Support\Facades\Route;

// Aura's own routes, required inside routes/api.php's v1 group (aura.patch), so they pass the same
// guard and middleware as Relaticle's REST.
Route::get('aura/stages', [OptionsController::class, 'stages'])->name('aura.stages.index');
Route::put('aura/stages', [OptionsController::class, 'updateStages'])->name('aura.stages.update');

// The entities whose fields Aura's settings edit: people, companies, deals. A group, not a constant:
// the route cache loads this file more than once.
Route::prefix('aura/fields/{entity}')
    ->where(['entity' => 'people|company|opportunity'])
    ->group(function (): void {
        Route::get('', [FieldsController::class, 'index'])->name('aura.fields.index');
        Route::post('', [FieldsController::class, 'store'])->name('aura.fields.store');
        Route::patch('{field}', [FieldsController::class, 'update'])->name('aura.fields.update');
        Route::delete('{field}', [FieldsController::class, 'destroy'])->name('aura.fields.destroy');
        Route::get('{field}/options', [OptionsController::class, 'index'])->name('aura.fields.options.index');
        Route::put('{field}/options', [OptionsController::class, 'update'])->name('aura.fields.options.update');
    });
