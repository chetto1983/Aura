<?php

declare(strict_types=1);

namespace App\Auth;

use App\Actions\Jetstream\AddWorkspaceMember;
use App\Actions\Jetstream\UpdateWorkspaceMemberRole;
use App\Enums\WorkspaceRole;
use App\Models\AuraIdentity;
use App\Models\Membership;
use App\Models\PersonalAccessToken;
use App\Models\User;
use App\Models\Workspace;
use App\Support\EmailAddress;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Log;
use Illuminate\Support\Str;

/**
 * The Relaticle user an Aura identity acts as, made the first time a token names it: the user,
 * its link (issuer, subject), its seat in the team workspace, and the stored token that carries
 * its abilities. The user is never found by email (spec §2).
 */
final readonly class AuraUserResolver
{
    public function __construct(
        private AddWorkspaceMember $addMember,
        private UpdateWorkspaceMemberRole $updateRole,
    ) {}

    /**
     * $role is what Aura says of the identity on this request (X-Aura-Identity-Role): `admin` seats
     * Admin, anything else Member. It is read on every call, not from the token, which lives 12
     * hours: a role withdrawn in Aura holds from the next call (prd.md §13, 2026-12-06).
     */
    public function resolve(AuraClaims $claims, ?string $role): ?User
    {
        $workspace = Workspace::query()->where('slug', config('aura.workspace.slug'))->first();
        if (! $workspace instanceof Workspace) {
            Log::error('aura: the team workspace is missing; run php artisan aura:ensure-workspace');

            return null;
        }

        $user = $this->linkedUser($claims);
        $token = $user instanceof User ? $this->token($user, $workspace) : null;
        if (! $token instanceof PersonalAccessToken) {
            [$user, $token] = DB::transaction(fn (): array => $this->firstSight($claims, $workspace));
        }
        if (! $user instanceof User || ! $token instanceof PersonalAccessToken) {
            return null;
        }

        $this->keepProfileInStep($user, $claims);
        $this->seat($user, $workspace, $role === WorkspaceRole::Admin->value ? WorkspaceRole::Admin : WorkspaceRole::Member);

        return $user->withAccessToken($token);
    }

    /**
     * Through Relaticle's own action, acting as the workspace's owner, so its gates and its event
     * run as for a change made in its UI. Written only when the role differs.
     */
    private function seat(User $user, Workspace $workspace, WorkspaceRole $role): void
    {
        $current = Membership::query()
            ->where('workspace_id', $workspace->getKey())
            ->where('user_id', $user->getKey())
            ->value('role');
        if ($current === $role->value) {
            return;
        }

        $this->updateRole->update($workspace->owner, $workspace, (string) $user->getKey(), $role->value);
        $user->unsetRelation('workspaces');
        Log::info('aura: the workspace role follows Aura', ['user' => $user->getKey(), 'from' => $current, 'to' => $role->value]);
    }

    /**
     * Serialised per identity with a transaction-scoped advisory lock: a row that does not exist
     * yet cannot be locked, and eight first calls at once must make one user. Every step looks
     * before it creates, so a half-made identity (a token deleted by hand) is completed.
     *
     * @return array{0: ?User, 1: ?PersonalAccessToken}
     */
    private function firstSight(AuraClaims $claims, Workspace $workspace): array
    {
        DB::select('select pg_advisory_xact_lock(hashtextextended(?, 0))', ["aura-identity {$claims->issuer} {$claims->subject}"]);

        $user = $this->linkedUser($claims) ?? $this->newUser($claims);
        if (! $user instanceof User) {
            return [null, null];
        }

        if (! $user->belongsToWorkspace($workspace)) {
            $this->addMember->add($workspace->owner, $workspace, $user->email, WorkspaceRole::Member->value);
            $user->unsetRelation('workspaces');
            $user->forceFill(['current_workspace_id' => $workspace->getKey()])->save();
        }

        return [$user, $this->token($user, $workspace) ?? $this->newToken($user, $workspace)];
    }

    private function linkedUser(AuraClaims $claims): ?User
    {
        return AuraIdentity::query()
            ->where('issuer', $claims->issuer)
            ->where('subject', $claims->subject)
            ->first()
            ?->user;
    }

    /**
     * A Relaticle account that already holds the email is someone's own, made outside Aura:
     * taking it over on an email match is what the link exists to prevent, so it fails closed.
     */
    private function newUser(AuraClaims $claims): ?User
    {
        if (User::query()->where('email', EmailAddress::canonicalize($claims->email))->exists()) {
            Log::warning('aura: an unlinked Relaticle user holds this email; refusing', ['subject' => $claims->subject]);

            return null;
        }

        $user = new User;
        $user->forceFill([
            'name' => $claims->name,
            'email' => $claims->email,
            'password' => Str::random(64),
            'email_verified_at' => now(),
        ])->save();

        AuraIdentity::query()->create([
            'issuer' => $claims->issuer,
            'subject' => $claims->subject,
            'user_id' => $user->getKey(),
        ]);

        return $user;
    }

    private function token(User $user, Workspace $workspace): ?PersonalAccessToken
    {
        return PersonalAccessToken::query()
            ->whereMorphedTo('tokenable', $user)
            ->where('name', config('aura.token.name'))
            ->where('workspace_id', $workspace->getKey())
            ->first();
    }

    /** The plaintext is never kept: only this resolver selects the token, never a request. */
    private function newToken(User $user, Workspace $workspace): PersonalAccessToken
    {
        return $user->tokens()->forceCreate([
            'name' => config('aura.token.name'),
            'token' => hash('sha256', Str::random(64)),
            'abilities' => config('aura.token.abilities'),
            'workspace_id' => $workspace->getKey(),
        ]);
    }

    /** Aura owns the name and the email; an email another account holds is left as it was. */
    private function keepProfileInStep(User $user, AuraClaims $claims): void
    {
        $email = EmailAddress::canonicalize($claims->email);
        $changes = [];
        if ($user->name !== $claims->name) {
            $changes['name'] = $claims->name;
        }
        if ($user->email !== $email) {
            if (User::query()->where('email', $email)->whereKeyNot($user->getKey())->exists()) {
                Log::warning('aura: the new email belongs to another account; kept the old one', ['subject' => $claims->subject]);
            } else {
                $changes['email'] = $email;
            }
        }
        if ($changes !== []) {
            $user->forceFill($changes)->save();
        }
    }
}
