<?php

use App\Http\Controllers\HealthController;
use App\Models\Counter;
use Illuminate\Support\Facades\Route;

Route::get('/', function () {
    return view('welcome', ['value' => Counter::total()]);
});

// Probes, outside the "web" group: no session or cookie needed.
Route::withoutMiddleware(['web'])->group(function () {
    Route::get('/healthz', [HealthController::class, 'live']);
    Route::get('/readyz', [HealthController::class, 'ready']);
});
