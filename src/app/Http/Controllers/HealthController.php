<?php

namespace App\Http\Controllers;

use Illuminate\Http\JsonResponse;
use Illuminate\Support\Facades\DB;
use Throwable;

class HealthController extends Controller
{
    /**
     * Liveness: the PHP process answers. Never depends on the database.
     */
    public function live(): JsonResponse
    {
        return response()->json(['status' => 'ok']);
    }

    /**
     * Readiness: the pod may receive traffic only if the database answers.
     *
     * APP_FAULTY is baked into the "faulty" demo image: readiness then always
     * fails, so a rolling update to that image never completes.
     */
    public function ready(): JsonResponse
    {
        if (config('app.faulty')) {
            return response()->json(['status' => 'faulty release'], 503);
        }

        try {
            DB::connection()->getPdo();
            DB::select('SELECT 1');
        } catch (Throwable) {
            return response()->json(['status' => 'database unavailable'], 503);
        }

        return response()->json(['status' => 'ok']);
    }
}
