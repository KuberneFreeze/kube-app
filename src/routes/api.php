<?php

use App\Http\Controllers\CounterController;
use Illuminate\Support\Facades\Route;

// Writing changes state: POST only, rate limited.
Route::post('counter/add', [CounterController::class, 'add'])->middleware('throttle:counter-write');
Route::get('counter/count', [CounterController::class, 'get']);
