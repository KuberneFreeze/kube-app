<?php

namespace Database\Seeders;

use App\Models\Counter;
use Illuminate\Database\Seeder;

class CounterSeeder extends Seeder
{
    /**
     * Seed ten increments, as in the original sample app.
     */
    public function run(): void
    {
        Counter::factory()->count(10)->create();
    }
}
