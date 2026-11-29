<?php

namespace App\Providers;

use Illuminate\Cache\RateLimiting\Limit;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\RateLimiter;
use Illuminate\Support\ServiceProvider;

class AppServiceProvider extends ServiceProvider
{
    /**
     * Register any application services.
     */
    public function register(): void
    {
        //
    }

    /**
     * Bootstrap any application services.
     */
    public function boot(): void
    {
        // Writes are limited per client IP. The limiter uses the default
        // cache store (database), so the limit is shared by every replica.
        RateLimiter::for('counter-write', function (Request $request) {
            return Limit::perMinute((int) config('app.counter_write_per_minute'))->by($request->ip());
        });
    }
}
