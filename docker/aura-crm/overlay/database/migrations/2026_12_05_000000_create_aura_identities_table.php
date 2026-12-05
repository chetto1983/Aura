<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

// An Aura identity is its token's (issuer, subject), as Gofer's auth_identities: never its email.
return new class extends Migration
{
    public function up(): void
    {
        Schema::create('aura_identities', function (Blueprint $table): void {
            $table->id();
            $table->string('issuer');
            $table->string('subject');
            $table->foreignUlid('user_id')->unique()->constrained()->cascadeOnDelete();
            $table->timestamps();
            $table->unique(['issuer', 'subject']);
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('aura_identities');
    }
};
