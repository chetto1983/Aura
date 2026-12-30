#!/usr/bin/env bash
#
# A machine that restarts at any moment of the CRM's move from Relaticle to the Go service, and one on
# which an old dump is restored: aura.service then starts the Go service with no updater at work.

set -euo pipefail

# shellcheck source=scripts/lib/crm_cutover_machine.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/crm_cutover_machine.sh"

# A host that restarted between the install and the copy: aura.service brought the Go service up.
(
  machine booted-onto-go
  echo 'running go' >c-aura-crm && touch go-served pending
  idle_tick "no copy yet"
  [[ -e volume && -e c-aura-crm-worker ]] || fail "Relaticle went with no copy of its data: $(cat out)"
  applies "the update after that boot"
  [[ "$(dumps_taken)" == 1 ]] || fail "the CRM was not copied before Relaticle went"
  relaticle_is_gone "the update after that boot"
  # By then the service has dropped the tables it does not use: nobody can say what was in them.
  expect_copy "the update after that boot" "$whole"
  expect_cockpit "the update after that boot" current 'Non si sa se'
)
echo "ok: a machine that came up on the Go service is copied before Relaticle leaves"

# Nothing has failed, and the machine restarts while the update is at work: aura.service starts the Go
# service before the copy.
(
  machine restarts-before-the-copy
  touch restart-now
  cat >>deploy/aura-crm-cutover.sh <<'SEEN'
eval "real_$(declare -f move_crm_to_go)"
move_crm_to_go() {
  [[ "$(cat c-aura-crm)" == 'restarting go' && ! -e go-served ]] || fail "before the copy the Go service was: $(cat c-aura-crm)"
  touch seen-waiting
  real_move_crm_to_go "$@"
}
SEEN
  applies "a restart between the payload and the copy"
  [[ -e seen-waiting && "$(dumps_taken)" == 1 ]] || fail "the CRM was not copied after the restart: $(cat calls)"
  [[ "$(cat c-aura-crm)" == 'running go' ]] || fail "after the update the Go service is: $(cat c-aura-crm)"
  relaticle_is_gone "a restart between the payload and the copy"
  expect_copy "a restart between the payload and the copy" ''
  expect_cockpit "a restart between the payload and the copy" current ''
)
# After a refusal or a failed copy it cannot go on as before: Relaticle's container is no longer there.
for why in refuses disk-full; do
  (
    machine "restarts-after-$why"
    touch "$why"
    stops "$why"
    expect_cockpit "$why" failed 'Continua a funzionare come prima'
    # That restart also put aura on the image of the update that stopped: not tried again before the night.
    restart_machine && echo sha256:before >update/applied-image
    idle_tick "$why, then restarted"
    expect_cockpit "$why, then restarted" pending 'Il CRM è fermo. I suoi dati non sono stati toccati'
    [[ "$(cockpit error)" != *'come prima'* && ! -e go-served && -e volume && -e c-aura-crm-worker ]] ||
      fail "$why, then restarted: $(cockpit error); $(ls)"
    stops "$why again, with the CRM stopped"
    expect_cockpit "$why again, with the CRM stopped" failed "serve l'assistenza di Aura"
    [[ "$(cockpit error)" == 'Il CRM non è stato aggiornato: '* && "$(cockpit error)" != *'come prima'* ]] || fail "$why again: $(cockpit error)"
    rm -f "$why"
    applies "mended after $why and a restart"
    relaticle_is_gone "mended after $why and a restart"
    expect_copy "mended after $why and a restart" ''
    expect_cockpit "mended after $why and a restart" current ''
  )
done
# The drop itself failed: the service has made its list of migrations and serves nothing.
(
  machine drop-failed
  go_starts() { echo 'restarting go' >c-aura-crm && touch drop-failed; }
  stops "the drop fails"
  expect_copy "the drop fails" "$whole"
  expect_cockpit "the drop fails" failed 'Il nuovo CRM non risponde'
  # Relaticle has not written since, so its copy is not taken again, however old.
  touch -d '1 day ago' backups/crm-before-go.*
  echo 14 >db/companies
  touch refuses
  stops "the night after a drop that failed"
  [[ "$(dumps_taken)" == 0 ]] && grep -q '^DUMP of 12 ' backups/crm-before-go.dump || fail "the copy was taken again after the Go service had the key"
  expect_cockpit "the night after a drop that failed" failed 'Motivo: the CRM database is not the one'
)
# An old dump restored on a new installation: nothing of the change is around it but the tables.
(
  machine restored-dump
  rm -r volume files c-aura-crm-worker c-aura-crm-scheduler
  mkdir files
  sed -i /relaticle/d images
  go_starts
  [[ "$(cat c-aura-crm)" == 'restarting go' ]] || fail "on the restored tables the Go service is: $(cat c-aura-crm)"
  idle_tick "old tables restored"
  expect_cockpit "old tables restored" current 'Il CRM è fermo'
  applies "the update after the restore"
  [[ "$(dumps_taken)" == 1 && "$(cat c-aura-crm)" == 'running go' ]] || fail "the update after the restore: $(cat calls)"
  expect_copy "the update after the restore" ''
  expect_cockpit "the update after the restore" current ''
  # A new installation whose service is down for another reason has nothing old to speak of.
  echo 'restarting go' >c-aura-crm && sed -i /COPIED/d .env
  idle_tick "a service down for another reason"
  expect_cockpit "a service down for another reason" current ''
)
(
  machine env-full
  echo AURA_CRM_COPIED=1 >>.env
  touch env-full
  idle_tick "a disk with no room for .env"
  grep -q 'crm: AURA_CRM_COPIED stays in .env for now' out || fail "nothing was logged: $(cat out)"
  rm env-full
  idle_tick "a disk with room again"
  ! grep -q AURA_CRM_COPIED .env || fail "the key was not taken back once there was room"
)
echo "ok: a machine that restarts at any moment drops nothing before the copy, and the cockpit says when the CRM is stopped"
