<?php

namespace Tests\Feature;

use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Lottery;
use PHPUnit\Framework\Attributes\Test;
use Tests\TestCase;

class SimulatedBugTest extends TestCase
{
    use RefreshDatabase;

    protected function tearDown(): void
    {
        Lottery::determineResultNormally();
        parent::tearDown();
    }

    #[Test]
    public function a_normal_release_never_fails(): void
    {
        Lottery::alwaysWin();

        $this->get('/api/counter/count')->assertOk();
    }

    #[Test]
    public function a_buggy_release_answers_500_with_its_version(): void
    {
        config(['app.buggy' => true, 'app.version' => '1.2.3-buggy']);
        Lottery::alwaysWin();

        $this->get('/')->assertInternalServerError()->assertHeader('X-App-Version', '1.2.3-buggy');
        $this->get('/api/counter/count')->assertInternalServerError();
    }

    #[Test]
    public function a_buggy_release_still_serves_the_other_requests(): void
    {
        config(['app.buggy' => true]);
        Lottery::alwaysLose();

        $this->get('/api/counter/count')->assertOk();
    }

    #[Test]
    public function the_probes_of_a_buggy_release_are_healthy(): void
    {
        config(['app.buggy' => true]);
        Lottery::alwaysWin();

        $this->get('/healthz')->assertOk();
        $this->get('/readyz')->assertOk();
    }
}
