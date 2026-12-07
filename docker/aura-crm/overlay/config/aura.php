<?php

declare(strict_types=1);

// Aura's MCP access token signs a person in (docs/superpowers/specs/2026-12-05-crm-cockpit-view-design.md §2).
// An empty issuer or audience list turns the guard off: no Aura token is accepted.
return [
    'issuer' => (string) env('AURA_CRM_ISSUER', ''),
    'jwks_url' => (string) env('AURA_CRM_JWKS_URL', ''),
    'audiences' => array_values(array_filter(array_map(
        static fn (string $audience): string => rtrim(trim($audience), '/'),
        explode(',', (string) env('AURA_CRM_AUDIENCES', '')),
    ))),
    'scope' => 'mcp:tools',
    'jwks_ttl_seconds' => 300,
    'jwks_refetch_seconds' => 30,

    // The team workspace every identity joins, as Admin or Member as Aura says on each call, owned by a
    // user nobody signs in as.
    'workspace' => [
        'name' => (string) env('AURA_CRM_WORKSPACE_NAME', 'Aura'),
        'slug' => 'aura',
        'owner_email' => 'owner@aura-crm.invalid',
    ],

    // The token every Aura user acts through: Relaticle's record abilities, no email grant.
    'token' => [
        'name' => 'aura',
        'abilities' => ['read', 'create', 'update', 'delete'],
    ],
];
