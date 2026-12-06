<?php

declare(strict_types=1);

use App\Http\Controllers\Aura\StagesController;
use Illuminate\Support\Facades\Route;

// Aura's own routes, required inside routes/api.php's v1 group (aura.patch), so they pass the same
// guard and middleware as Relaticle's REST.
Route::get('aura/stages', [StagesController::class, 'index'])->name('aura.stages.index');
Route::put('aura/stages', [StagesController::class, 'update'])->name('aura.stages.update');
