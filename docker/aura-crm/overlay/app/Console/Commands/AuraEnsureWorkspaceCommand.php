<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Actions\Jetstream\CreateWorkspace;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Console\Attributes\Description;
use Illuminate\Console\Attributes\Signature;
use Illuminate\Console\Command;
use Illuminate\Support\Str;

/**
 * The team workspace every Aura identity joins, made once through Relaticle's own action, so its
 * fields and stages are seeded as for any workspace. Its owner is a user nobody signs in as: the
 * password is random and kept nowhere. Run at every start, after the migrations
 * (entrypoint.d/60-aura-crm-workspace.sh).
 */
#[Signature('aura:ensure-workspace')]
#[Description('Create the Aura team workspace and its owner, once')]
final class AuraEnsureWorkspaceCommand extends Command
{
    public function handle(CreateWorkspace $createWorkspace): int
    {
        $slug = (string) config('aura.workspace.slug');
        if (Workspace::query()->where('slug', $slug)->exists()) {
            $this->info("The workspace {$slug} exists.");

            return self::SUCCESS;
        }

        $owner = User::query()->where('email', config('aura.workspace.owner_email'))->first() ?? $this->newOwner();
        $createWorkspace->create($owner, ['name' => config('aura.workspace.name'), 'slug' => $slug]);
        $this->info("Created the workspace {$slug}.");

        return self::SUCCESS;
    }

    private function newOwner(): User
    {
        $owner = new User;
        $owner->forceFill([
            'name' => 'Aura',
            'email' => config('aura.workspace.owner_email'),
            'password' => Str::random(64),
            'email_verified_at' => now(),
        ])->save();

        return $owner;
    }
}
