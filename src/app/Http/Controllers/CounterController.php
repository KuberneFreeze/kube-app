<?php

namespace App\Http\Controllers;

use App\Models\Counter;
use Illuminate\Http\JsonResponse;

class CounterController extends Controller
{
    /**
     * Store one increment and return the new total.
     */
    public function add(): JsonResponse
    {
        Counter::create(['count' => 1]);

        return response()->json(['value' => Counter::total()]);
    }

    /**
     * Return the current total.
     */
    public function get(): JsonResponse
    {
        return response()->json(['value' => Counter::total()]);
    }
}
