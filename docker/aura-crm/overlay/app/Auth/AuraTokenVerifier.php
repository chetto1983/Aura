<?php

declare(strict_types=1);

namespace App\Auth;

use Firebase\JWT\JWK;
use Firebase\JWT\JWT;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Log;
use Illuminate\Support\Str;
use Symfony\Component\HttpKernel\Exception\HttpException;
use Throwable;

/**
 * Verifies Aura's MCP access token: EdDSA over the issuer's JWKS, then the claims php-jwt
 * leaves to its caller. JWT::decode checks the signature, the algorithm and exp/nbf/iat when
 * present; it never checks iss or aud, and accepts a token with no exp at all.
 */
final class AuraTokenVerifier
{
    private const string JWKS_CACHE_KEY = 'aura:jwks';

    private const string REFETCH_GATE_KEY = 'aura:jwks:refetch';

    /**
     * Null when the bearer is not Aura's (another guard may take it) or when Aura's token fails
     * a check. A JWKS that cannot be fetched is the server's fault, not the token's: 503, so the
     * client does not re-mint forever (the lesson cmd/arcadedb-mcp/auth.go records).
     */
    public function verify(string $bearer): ?AuraClaims
    {
        $issuer = (string) config('aura.issuer');
        $audiences = (array) config('aura.audiences');
        if ($issuer === '' || $audiences === [] || $this->unverifiedIssuer($bearer) !== $issuer) {
            return null;
        }

        try {
            $payload = JWT::decode($bearer, $this->keySet($this->keyId($bearer)));
            $claims = $this->claims((array) $payload, $issuer, $audiences);
        } catch (HttpException $unavailable) {
            throw $unavailable;
        } catch (Throwable $refused) {
            Log::info('aura: token refused', ['reason' => $refused->getMessage()]);

            return null;
        }

        return $claims;
    }

    /**
     * @param  array<string, mixed>  $payload
     * @param  list<string>  $audiences
     */
    private function claims(array $payload, string $issuer, array $audiences): AuraClaims
    {
        $this->require(is_numeric($payload['exp'] ?? null), 'no exp');
        $this->require(($payload['iss'] ?? null) === $issuer, 'issuer');

        $tokenAudiences = array_map(
            static fn (mixed $audience): string => rtrim((string) $audience, '/'),
            (array) ($payload['aud'] ?? []),
        );
        $this->require(array_intersect($tokenAudiences, $audiences) !== [], 'audience');

        $subject = (string) ($payload['sub'] ?? '');
        $this->require(Str::isUuid($subject), 'subject is not a UUID');

        $scopes = explode(' ', (string) ($payload['scope'] ?? ''));
        $this->require(in_array(config('aura.scope'), $scopes, true), 'scope');

        $email = (string) ($payload['email'] ?? '');
        $this->require(filter_var($email, FILTER_VALIDATE_EMAIL) !== false, 'no email');

        $name = trim((string) ($payload['name'] ?? ''));

        return new AuraClaims($issuer, $subject, $email, $name === '' ? $email : $name);
    }

    private function require(bool $holds, string $what): void
    {
        if (! $holds) {
            throw new \UnexpectedValueException($what);
        }
    }

    private function unverifiedIssuer(string $bearer): ?string
    {
        $parts = explode('.', $bearer);
        if (count($parts) !== 3) {
            return null;
        }

        try {
            $payload = JWT::jsonDecode(JWT::urlsafeB64Decode($parts[1]));
        } catch (Throwable) {
            return null;
        }

        return is_object($payload) && is_string($payload->iss ?? null) ? $payload->iss : null;
    }

    private function keyId(string $bearer): string
    {
        $header = JWT::jsonDecode(JWT::urlsafeB64Decode(explode('.', $bearer)[0]));

        return is_object($header) && is_string($header->kid ?? null) ? $header->kid : '';
    }

    /**
     * The cached key set, fetched again for a key id it lacks (Aura rotated), at most once per
     * jwks_refetch_seconds so a stream of forged key ids cannot hammer Aura's JWKS.
     *
     * @return array<string, \Firebase\JWT\Key>
     */
    private function keySet(string $kid): array
    {
        $keys = JWK::parseKeySet(Cache::get(self::JWKS_CACHE_KEY) ?? $this->fetch(), 'EdDSA');
        if (! isset($keys[$kid]) && Cache::add(self::REFETCH_GATE_KEY, true, (int) config('aura.jwks_refetch_seconds'))) {
            $keys = JWK::parseKeySet($this->fetch(), 'EdDSA');
        }

        return $keys;
    }

    /**
     * Only a key set php-jwt can parse is cached, so a parse failure later is never Aura's.
     *
     * @return array<string, mixed>
     */
    private function fetch(): array
    {
        try {
            $jwks = Http::timeout(5)->acceptJson()->get((string) config('aura.jwks_url'))->throw()->json();
        } catch (Throwable $unreachable) {
            Log::error('aura: JWKS unreachable', ['url' => config('aura.jwks_url'), 'error' => $unreachable->getMessage()]);

            throw new HttpException(503, 'Aura key set unavailable.');
        }
        try {
            JWK::parseKeySet(is_array($jwks) ? $jwks : [], 'EdDSA');
        } catch (Throwable $malformed) {
            Log::error('aura: JWKS malformed', ['url' => config('aura.jwks_url'), 'error' => $malformed->getMessage()]);

            throw new HttpException(503, 'Aura key set unavailable.');
        }
        Cache::put(self::JWKS_CACHE_KEY, $jwks, (int) config('aura.jwks_ttl_seconds'));

        return $jwks;
    }
}
