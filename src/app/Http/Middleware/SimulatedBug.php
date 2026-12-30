<?php

namespace App\Http\Middleware;

use Closure;
use Illuminate\Http\Request;
use Illuminate\Support\Lottery;
use RuntimeException;
use Symfony\Component\HttpFoundation\Response;

class SimulatedBug
{
    /**
     * Fail one request out of two in the "buggy" demo image.
     *
     * The probes still answer: Kubernetes sees a healthy pod, and only the
     * error rate measured during a canary release reveals the bug.
     */
    public function handle(Request $request, Closure $next): Response
    {
        if (config('app.buggy') && ! $request->is('healthz', 'readyz') && Lottery::odds(1, 2)->choose()) {
            throw new RuntimeException('Simulated bug of the "buggy" demo release');
        }

        return $next($request);
    }
}
