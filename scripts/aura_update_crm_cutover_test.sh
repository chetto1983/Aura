#!/usr/bin/env bash
#
# The night in which the updater moves the CRM from Relaticle to the Go service: what is copied, what
# is asked, what leaves, what stays when a step fails, and what the cockpit is told.

set -euo pipefail

# shellcheck source=scripts/lib/crm_cutover_machine.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/crm_cutover_machine.sh"

(
  machine on
  applies "the CRM on"
  [[ "$(cat c-aura-crm)" == 'running go' ]] || fail "the Go service does not run: $(cat c-aura-crm)"
  relaticle_is_gone "the CRM on"
  expect_copy "healthy and the counts hold" ''
  expect_cockpit "the CRM on" current ''
  idle_tick "after the cutover"
  [[ "$(dumps_taken)" == 0 ]] || fail "a tick after the cutover copied again"
  applies "the next update"
  [[ "$(dumps_taken)" == 0 && "$(cat c-aura-crm)" == 'running go' ]] || fail "the update after the cutover copied again: $(cat calls)"
  expect_cockpit "the next update" current ''
)
echo "ok: the CRM is copied, swapped, checked, and Relaticle and the copy leave in the same tick"

# A copy that fails stops the update before anything starts, however it fails.
for how in disk-full cut-short sql-fails sql-mute files-unreadable; do
  (
    machine "copy-$how"
    touch "$how"
    stops "$how"
    ! grep -q '^docker compose up' calls || fail "$how: something started: $(grep 'compose up' calls)"
    relaticle_is_whole "$how" running
    [[ "$(copy_files)" != *dump* && "$(copy_files)" != *partial* && "$(copy_files)" != *counts* ]] || fail "$how: a half copy stays: $(copy_files)"
    nightly_dumps_stay "$how"
    expect_cockpit "$how" failed "non è riuscita la copia dei suoi dati che si fa prima. Continua a funzionare come prima"
    ! grep -q AURA_CRM_COPIED .env || fail "$how: the Go service was told of a copy that is not there"
    idle_tick "$how, in the day"
    relaticle_is_whole "$how, in the day" running
    expect_cockpit "$how, in the day" pending "non è riuscita la copia"
  )
done
(
  machine docker-mute
  touch docker-mute
  stops "docker does not answer"
  ! grep -q '^docker compose up' calls || fail "with no answer from docker something started"
  relaticle_is_whole "docker does not answer" running
)
(
  machine second-night
  touch disk-full
  stops "the first night"
  rm disk-full
  applies "the second night"
  relaticle_is_gone "the second night"
  expect_copy "the second night" ''
)
echo "ok: a copy that fails stops the update, leaves no half of itself, and the cockpit says why"

# The service would not start on this database: Relaticle goes on, whole, until a night brings an
# image that takes it. That image is fetched by the tick itself, before the question.
(
  machine refused-database
  touch refuses
  stops "a database the service refuses"
  ! grep -q '^docker compose up\|^docker stop\|^docker rm -f\|^docker volume rm' calls || fail "after a refusal the tick ran: $(cat calls)"
  relaticle_is_whole "a database the service refuses" running
  expect_copy "a database the service refuses" "$whole"
  expect_cockpit "a database the service refuses" failed 'il nuovo non può usare i dati di questa installazione'
  [[ "$(cockpit error)" == *'Motivo: the CRM database is not the one this version knows: companies.name is missing. Continua a funzionare come prima, e si riprova la prossima notte.' ]] ||
    fail "the reason the cockpit shows is: $(cockpit error)"
  idle_tick "the day after a refusal"
  relaticle_is_whole "the day after a refusal" running
  expect_copy "the day after a refusal" "$whole"
  expect_cockpit "the day after a refusal" pending 'companies.name is missing'
  stops "the same image, the next night"
  relaticle_is_whole "the same image, the next night" running
  touch mended
  applies "a mended image"
  relaticle_is_gone "a mended image"
  expect_copy "a mended image" ''
  expect_cockpit "a mended image" current ''
)
# The fetch of the night failed, so the tag is on Relaticle's image: the data has nothing to do with it.
(
  machine old-tag
  touch old-tag
  stops "the new image is not here"
  ! grep -q 'aura-crm check' calls || fail "Relaticle's image was asked about the database"
  relaticle_is_whole "the new image is not here" running
  expect_cockpit "the new image is not here" failed 'il nuovo non è ancora scaricato. Continua a funzionare come prima'
)
# An image that takes the word for nothing, or whose answer is cut short, has not said yes.
for answer in '' 'goes favorites 1'; do
  (
    machine "no-answer-${#answer}"
    echo "$answer" >half-answer
    stops "an image that answers '$answer'"
    relaticle_is_whole "an image that answers '$answer'" running
  )
done
echo "ok: a database the service refuses replaces nothing, says why, and the next image is asked again"

(
  machine dies-before-swap
  touch die
  stops "killed between copy and swap"
  expect_copy "killed between copy and swap" "$whole"
  idle_tick "waiting after the kill"
  expect_copy "waiting after the kill" "$whole"
  touch disk-full
  applies "the tick after the kill"
  [[ "$(dumps_taken)" == 0 ]] || fail "a good copy was taken again: $(cat calls)"
  relaticle_is_gone "the tick after the kill"
)
# Relaticle worked all day on last night's copy: what it wrote since is copied too.
(
  machine old-copy
  touch die
  stops "last night"
  touch -d '1 day ago' backups/crm-before-go.*
  echo 13 >db/companies
  touch go-sick
  stops "tonight"
  grep -q '^DUMP of 13 ' backups/crm-before-go.dump && grep -qx 'companies 13' backups/crm-before-go.counts ||
    fail "the day's records are not in the copy: $(cat backups/crm-before-go.*)"
  # From here on only the Go service writes: its rows must never replace Relaticle's copy.
  touch -d '9 days ago' backups/crm-before-go.*
  echo 14 >db/companies
  stops "the Go service still down, nine days on"
  [[ "$(dumps_taken)" == 0 ]] || fail "the copy was taken again after the Go service had served"
  grep -q '^DUMP of 13 ' backups/crm-before-go.dump || fail "the copy from before the change was lost"
)
(
  machine half-copy
  echo 'DUMP of ' >backups/crm-before-go.dump
  printf '%s 0\n' companies people opportunities tasks notes users >backups/crm-before-go.counts
  touch go-sick
  stops "a dump cut short under the good name"
  copy_is_whole || fail "a dump cut short was taken for a good one"
)
echo "ok: a good copy of this night is kept, an older or a broken one is taken again, and never once Go has served"

# There is nothing to copy, and Relaticle leaves all the same, for good and without a word.
for bare in absent empty; do
  (
    machine "database-$bare"
    if [[ "$bare" == absent ]]; then rm -r db; else rm db/*; fi
    applies "database $bare"
    [[ "$(dumps_taken)" == 0 ]] || fail "with the database $bare something was dumped"
    relaticle_is_gone "database $bare"
    expect_copy "database $bare" ''
    # What the Go service has made since is no reason for a copy.
    mkdir -p db && echo 1 >db/users && touch go-served
    applies "the update after, database $bare"
    [[ "$(dumps_taken)" == 0 ]] || fail "the update after dumped the new CRM, database $bare"
    expect_cockpit "the update after, database $bare" current ''
  )
done
(
  machine never-had-it
  rm -r c-aura-crm c-aura-crm-worker c-aura-crm-scheduler volume db
  sed -i /relaticle/d images
  applies "an installation without Relaticle"
  ! grep -q '^pg_dump\|^docker stop\|^docker rm\|^docker volume rm' calls || fail "without Relaticle the tick ran: $(cat calls)"
  expect_cockpit "without Relaticle" current ''
  ! grep -q AURA_CRM_COPIED .env || fail "an installation without Relaticle was told of a copy"
)
# Its volume was removed by hand: the tables are still there, and so is what the first start drops.
(
  machine volume-gone
  rm -r volume files c-aura-crm-worker c-aura-crm-scheduler
  mkdir files
  applies "old tables without the volume"
  [[ "$(dumps_taken)" == 1 && "$(cat c-aura-crm)" == 'running go' ]] || fail "old tables without the volume: $(cat calls out)"
  expect_copy "old tables without the volume" ''
)
# Switched off before Relaticle's first start had made its tables: there are no rows to count.
(
  machine no-tables
  rm db/people db/opportunities db/tasks db/users
  applies "a database without its tables"
  relaticle_is_gone "a database without its tables"
)
(
  machine postgres-down
  echo 'exited other' >c-postgres
  applies "a stack that is down"
  relaticle_is_gone "a stack that is down"
)
echo "ok: with no database, no Relaticle, no tables or Postgres down, the update goes on"

(
  machine off
  module_off
  applies "the module off"
  [[ "$(cat c-aura-crm)" == 'created go' ]] || fail "with the module off its container is: $(cat c-aura-crm)"
  relaticle_is_gone "the module off"
  expect_copy "the module off" "$whole"
  expect_cockpit "the module off" current ''
  applies "a second update with the module off"
  [[ "$(cat c-aura-crm)" == 'created go' && "$(dumps_taken)" == 0 ]] || fail "a second update with the module off: $(cat c-aura-crm calls)"
  idle_tick "still off"
  expect_copy "still off" "$whole"
  echo 'running go' >c-aura-crm && touch go-served
  idle_tick "switched on"
  expect_copy "switched on" ''
)
echo "ok: with the module off nothing starts, Relaticle leaves, and the copy waits until the service has run"

(
  machine fewer-rows
  start_crm() { echo 'running go' >c-aura-crm && touch go-served && echo 29 >db/people; }
  applies "a person fewer"
  expect_copy "a person fewer" "$whole"
  relaticle_is_gone "a person fewer"
  expect_cockpit "a person fewer" current 'contatti: 29, prima 30'
  idle_tick "a person fewer, later"
  expect_copy "a person fewer, later" "$whole"
  expect_cockpit "a person fewer, later" current 'La copia'
  # The same tick finds the next build: its notice is not the one that has just ended.
  echo 31 >db/people && touch pending
  idle_tick "the rows are back"
  expect_copy "the rows are back" ''
  expect_cockpit "the rows are back" pending ''
)
(
  machine rows-that-go
  printf 'goes ai_summaries 2\ngoes favorites 1\n' >goes
  applies "rows in tables that go"
  relaticle_is_gone "rows in tables that go"
  expect_copy "rows in tables that go" "$whole"
  expect_cockpit "rows in tables that go" current 'dei dati che il nuovo non usa (ai_summaries: 2, favorites: 1)'
  rm goes
  idle_tick "rows in tables that go, later"
  expect_copy "rows in tables that go, later" "$whole"
  expect_cockpit "rows in tables that go, later" current 'crm-before-go.dump, nella cartella dei backup'
  rm backups/crm-before-go.dump
  idle_tick "an administrator deleted the copy"
  expect_copy "an administrator deleted the copy" ''
  expect_cockpit "an administrator deleted the copy" current ''
)
# Killed between the copy and the question, and then a boot brought the Go service up.
(
  machine never-asked
  touch refuses
  stops "a refusal"
  echo 'running go' >c-aura-crm && touch go-served
  applies "the update after that boot"
  expect_copy "a copy nobody asked about" "$whole"
  expect_cockpit "a copy nobody asked about" current 'Non si sa se'
)
(
  machine counts-lost
  touch die
  stops "killed after the copy"
  ! grep -q AURA_CRM_COPIED .env || fail "Relaticle writes on, and the Go service may still start on last night's copy"
  sed -i /users/d backups/crm-before-go.counts
  copy_is_whole() { :; }
  applies "a count missing from the list"
  expect_copy "a count missing from the list" "$whole"
  expect_cockpit "a count missing from the list" current 'La copia'
)
(
  machine rows-unreadable
  touch die
  stops "killed after the copy"
  echo 'running go' >c-aura-crm && touch go-served sql-fails
  idle_tick "Postgres refuses the counting"
  expect_copy "Postgres refuses the counting" "$whole"
)
(
  machine never-healthy
  echo sha256:before >update/applied-image
  touch go-sick
  stops "the Go service never answers"
  expect_copy "the Go service never answers" "$whole"
  [[ -e volume && "$(state aura-crm-worker)" == exited ]] || fail "Relaticle's containers went although the Go service never answered"
  expect_cockpit "the Go service never answers" failed 'non risponde'
  idle_tick "still sick"
  expect_copy "still sick" "$whole"
  expect_cockpit "still sick" pending 'non risponde'
  rm go-sick
  idle_tick "it answers"
  expect_copy "it answers" ''
  expect_cockpit "it answers" pending ''
  [[ ! -e volume && ! -e c-aura-crm-worker ]] || fail "Relaticle stays although the Go service answers"
)
echo "ok: rows that went missing or a service that never answers keep the copy, and the cockpit says why"

(
  machine refused
  touch volume-in-use
  applies "docker refuses the volume"
  grep -q 'crm: volume lab_aura-crm-storage kept: ' out || fail "the refusal was not logged: $(cat out)"
  expect_cockpit "docker refuses the volume" current ''
  expect_copy "docker refuses the volume" "$whole"
  rm volume-in-use
  idle_tick "docker lets the volume go"
  relaticle_is_gone "docker lets the volume go"
  expect_copy "docker lets the volume go" ''
)
echo "ok: a refused removal is tried again at the next tick"
