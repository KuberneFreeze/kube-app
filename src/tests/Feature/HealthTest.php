<?php

namespace Tests\Feature;

use Illuminate\Support\Facades\DB;
use PHPUnit\Framework\Attributes\Test;
use Tests\TestCase;

// No RefreshDatabase: the probes need no schema, and one test breaks the
// connection on purpose, which a wrapping transaction would not survive.
class HealthTest extends TestCase
{
    #[Test]
    public function liveness_is_ok(): void
    {
        $this->get('/healthz')->assertOk()->assertExactJson(['status' => 'ok']);
    }

    #[Test]
    public function readiness_is_ok_when_the_database_answers(): void
    {
        $this->get('/readyz')->assertOk();
    }

    #[Test]
    public function readiness_fails_when_the_database_is_down(): void
    {
        config(['database.connections.sqlite.database' => '/nonexistent/db.sqlite']);
        DB::purge('sqlite');

        $this->get('/readyz')->assertServiceUnavailable();
    }

    #[Test]
    public function readiness_fails_on_a_faulty_release(): void
    {
        config(['app.faulty' => true]);

        $this->get('/readyz')->assertServiceUnavailable();
    }

    #[Test]
    public function responses_carry_the_app_version(): void
    {
        config(['app.version' => '1.2.3']);

        $this->get('/healthz')->assertHeader('X-App-Version', '1.2.3');
    }

    #[Test]
    public function probes_set_no_cookie(): void
    {
        $this->get('/healthz')->assertCookieMissing('laravel-session');
    }
}
