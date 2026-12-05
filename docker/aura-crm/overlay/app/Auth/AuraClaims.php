<?php

declare(strict_types=1);

namespace App\Auth;

/** What a verified Aura token says about the person it signs in. */
final readonly class AuraClaims
{
    public function __construct(
        public string $issuer,
        public string $subject,
        public string $email,
        public string $name,
    ) {}
}
