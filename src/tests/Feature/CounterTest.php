<?php

namespace Tests\Feature;

use App\Models\Counter;
use Illuminate\Foundation\Testing\RefreshDatabase;
use PHPUnit\Framework\Attributes\Test;
use Tests\TestCase;

class CounterTest extends TestCase
{
    use RefreshDatabase;

    #[Test]
    public function count_returns_the_total(): void
    {
        Counter::factory()->count(3)->create();

        $this->getJson('/api/counter/count')
            ->assertOk()
            ->assertExactJson(['value' => 3]);
    }

    #[Test]
    public function add_stores_one_increment(): void
    {
        $this->postJson('/api/counter/add')
            ->assertOk()
            ->assertExactJson(['value' => 1]);

        $this->assertDatabaseCount('counters', 1);
    }

    #[Test]
    public function add_refuses_get(): void
    {
        $this->get('/api/counter/add')->assertMethodNotAllowed();
        $this->assertDatabaseCount('counters', 0);
    }

    #[Test]
    public function add_is_rate_limited(): void
    {
        config(['app.counter_write_per_minute' => 2]);

        $this->postJson('/api/counter/add')->assertOk();
        $this->postJson('/api/counter/add')->assertOk();
        $this->postJson('/api/counter/add')->assertTooManyRequests();
    }

    #[Test]
    public function home_shows_the_counter_with_security_headers(): void
    {
        Counter::factory()->count(2)->create();

        $this->get('/')
            ->assertOk()
            ->assertSee('<span id="value">2</span>', false)
            ->assertHeader('X-Frame-Options', 'DENY')
            ->assertHeader('X-Content-Type-Options', 'nosniff');
    }
}
