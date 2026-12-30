// Unit-safe tests for internal/db — no build tag, no Postgres container required.
// Container-gated suite lives in db_test.go (//go:build db_integration).

package db

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
)

type fakeStepMigrator struct {
	errs  []error
	calls int
}

func (f *fakeStepMigrator) Steps(int) error {
	err := f.errs[f.calls]
	f.calls++
	return err
}

func TestMigrateAllCountingStepsCountsAppliedSteps(t *testing.T) {
	f := &fakeStepMigrator{errs: []error{nil, nil, migrate.ErrNoChange}}
	n, err := migrateAllCountingSteps(f)
	if err != nil {
		t.Fatalf("migrateAllCountingSteps: %v", err)
	}
	if n != 2 {
		t.Fatalf("applied steps = %d, want 2", n)
	}
	if f.calls != 3 {
		t.Fatalf("Steps calls = %d, want 3 including ErrNoChange probe", f.calls)
	}
}

func TestMigrateAllCountingStepsStopsOnNoNextMigration(t *testing.T) {
	f := &fakeStepMigrator{errs: []error{nil, os.ErrNotExist}}
	n, err := migrateAllCountingSteps(f)
	if err != nil {
		t.Fatalf("migrateAllCountingSteps: %v", err)
	}
	if n != 1 {
		t.Fatalf("applied steps = %d, want 1", n)
	}
	if f.calls != 2 {
		t.Fatalf("Steps calls = %d, want 2 including no-next probe", f.calls)
	}
}

func TestEnsureRolesGrantSQLUsesBootstrapDatabase(t *testing.T) {
	dbname, err := databaseNameFromDSN("postgres://aura:pw@127.0.0.1:5432/custom-db?sslmode=disable")
	if err != nil {
		t.Fatalf("databaseNameFromDSN: %v", err)
	}
	if dbname != "custom-db" {
		t.Fatalf("databaseNameFromDSN = %q, want custom-db", dbname)
	}
	if got, want := grantCreateDatabaseSQL(dbname), `GRANT CREATE ON DATABASE "custom-db" TO aura_migrate`; got != want {
		t.Fatalf("grant SQL = %q, want %q", got, want)
	}
}

func TestRedactDSN_StripsPassword(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{
			in:   "postgres://aura:secret@127.0.0.1:5432/aura?sslmode=disable",
			want: "postgres://aura:***@127.0.0.1:5432/aura?sslmode=disable",
		},
		{
			in:   "postgres://aura_migrate:s3cr3tP@ss@127.0.0.1:5432/aura",
			want: "postgres://aura_migrate:***@127.0.0.1:5432/aura",
		},
		{
			in:   "postgres://aura@127.0.0.1:5432/aura", // no password
			want: "postgres://aura@127.0.0.1:5432/aura",
		},
		{
			in:   "postgres://127.0.0.1:5432/aura", // no userinfo at all
			want: "postgres://127.0.0.1:5432/aura",
		},
		{
			in:   "",
			want: "<empty-dsn>",
		},
		{
			in:   "://not-a-url",
			want: "<unparseable-dsn>",
		},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			got := redactDSN(tc.in)
			if got != tc.want {
				t.Errorf("redactDSN(%q) = %q, want %q", tc.in, got, tc.want)
			}
			// Defense-in-depth: assert no plaintext "secret" leaks through.
			if strings.Contains(got, "secret") || strings.Contains(got, "s3cr3tP@ss") {
				t.Errorf("redactDSN leaked plaintext: %q", got)
			}
		})
	}
}

func TestMigrate_MissingURLFailsFast(t *testing.T) {
	// D-07 literal error string. Asserted byte-for-byte to prevent paraphrasing.
	const literal = "AURA_DB_MIGRATE_URL required for DDL operations — see prd.md amendment #17"

	_, err := Migrate(context.Background(), "")
	if err == nil {
		t.Fatal("Migrate(ctx, \"\"): want error, got nil")
	}
	if err.Error() != literal {
		t.Errorf("Migrate error: want exact %q, got %q", literal, err.Error())
	}
}

func TestReset_MissingURLFailsFast(t *testing.T) {
	// Reset uses the same literal — it's a DDL operation requiring the migrate role.
	const literal = "AURA_DB_MIGRATE_URL required for DDL operations — see prd.md amendment #17"

	err := Reset(context.Background(), "")
	if err == nil {
		t.Fatal("Reset(ctx, \"\"): want error, got nil")
	}
	if err.Error() != literal {
		t.Errorf("Reset error: want exact %q, got %q", literal, err.Error())
	}
}

func TestMigrate_UnknownDriverWrapsError(t *testing.T) {
	// An unrecognized URL scheme fails at golang-migrate's driver lookup, BEFORE
	// any sql.OpenDB call — so it exercises Migrate's NewWithSourceInstance error
	// wrap without leaking a connection-opener goroutine (goleak-safe).
	_, err := Migrate(context.Background(), "bogus://nodriver/aura")
	if err == nil {
		t.Fatal("Migrate with unknown driver: want error, got nil")
	}
	if !strings.Contains(err.Error(), "migrator") {
		t.Errorf("Migrate error: want 'migrator' wrap context, got %q", err.Error())
	}
}

func TestReset_UnknownDriverWrapsError(t *testing.T) {
	err := Reset(context.Background(), "bogus://nodriver/aura")
	if err == nil {
		t.Fatal("Reset with unknown driver: want error, got nil")
	}
	if !strings.Contains(err.Error(), "migrator") {
		t.Errorf("Reset error: want 'migrator' wrap context, got %q", err.Error())
	}
}

func TestEnsureRoles_RejectsEmptyInputs(t *testing.T) {
	cases := []struct {
		name           string
		bootstrap, pwd string
		wantSubstr     string
	}{
		{"empty bootstrap URL", "", "p1", "bootstrapURL is empty"},
		{"empty password", "postgres://x:y@localhost/aura", "", "must be non-empty"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := EnsureRoles(context.Background(), tc.bootstrap, tc.pwd)
			if err == nil {
				t.Fatal("want error, got nil")
			}
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Errorf("error %q does not contain %q", err.Error(), tc.wantSubstr)
			}
		})
	}
}

func TestEnsureRoles_NoPlaintextInError(t *testing.T) {
	// Induce a connection-time error against an unreachable host; assert the
	// password we passed in does not appear anywhere in the resulting error.
	const pwd = "uniquePasswordTokenABCxyz"

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// Bootstrap URL pointing at a closed port so pool open errors out cleanly.
	bootstrap := "postgres://aura:" + pwd + "@127.0.0.1:1/aura?sslmode=disable"
	err := EnsureRoles(ctx, bootstrap, pwd)
	if err == nil {
		t.Skip("EnsureRoles unexpectedly succeeded against unreachable port; skipping plaintext check")
	}
	msg := err.Error()
	if strings.Contains(msg, pwd) {
		t.Errorf("error message leaks password: %q", msg)
	}
}

func TestConfig_PoolParams(t *testing.T) {
	// Verify that the package-internal defaults are the ones documented in db.go.
	if defaultMaxConns != 10 {
		t.Errorf("defaultMaxConns: want 10, got %d", defaultMaxConns)
	}
	if defaultMinConns != 1 {
		t.Errorf("defaultMinConns: want 1, got %d", defaultMinConns)
	}
	if defaultMaxConnIdleTime != 30*time.Second {
		t.Errorf("defaultMaxConnIdleTime: want 30s, got %s", defaultMaxConnIdleTime)
	}
}

func TestOpen_EmptyURLFailsFast(t *testing.T) {
	_, err := Open(context.Background(), &Config{URL: ""})
	if err == nil {
		t.Fatal("Open with empty URL: want error, got nil")
	}
	if !strings.Contains(err.Error(), "URL is empty") {
		t.Errorf("Open error: want 'URL is empty' substring, got %q", err.Error())
	}
}

func TestOpen_NilConfigFailsFast(t *testing.T) {
	_, err := Open(context.Background(), nil)
	if err == nil {
		t.Fatal("Open with nil cfg: want error, got nil")
	}
}

func TestPing_NilPool(t *testing.T) {
	_, err := Ping(context.Background(), nil)
	if err == nil {
		t.Fatal("Ping(ctx, nil): want error, got nil")
	}
	if !strings.Contains(err.Error(), "pool is nil") {
		t.Errorf("Ping error: want 'pool is nil' substring, got %q", err.Error())
	}
}

func TestStatus_NilPool(t *testing.T) {
	_, err := Status(context.Background(), nil)
	if err == nil {
		t.Fatal("Status(ctx, nil): want error, got nil")
	}
	if !strings.Contains(err.Error(), "pool is nil") {
		t.Errorf("Status error: want 'pool is nil' substring, got %q", err.Error())
	}
}

func TestOpen_UnparseableURLRedactsAndFails(t *testing.T) {
	// A DSN that pgxpool.ParseConfig rejects exercises the parse-error wrap.
	_, err := Open(context.Background(), &Config{URL: "postgres://%zz"})
	if err == nil {
		t.Fatal("Open with malformed URL: want error, got nil")
	}
	// The wrap must run the DSN through redactDSN, never echo a raw password.
	if strings.Contains(err.Error(), "secret") {
		t.Errorf("Open error leaked plaintext: %q", err.Error())
	}
}

func TestOpen_AppliesExplicitPoolTuning(t *testing.T) {
	// Exercises the non-default branches of Open's pool tuning (MaxConns>0,
	// MinConns>0, MaxConnIdleTime>0). The connect still fails on the closed
	// port, but the tuning branches run before the Ping that fails.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cfg := &Config{
		URL:             "postgres://aura_app:pw@127.0.0.1:1/aura?sslmode=disable",
		MaxConns:        5,
		MinConns:        2,
		MaxConnIdleTime: time.Second,
	}
	if _, err := Open(ctx, cfg); err == nil {
		t.Skip("Open unexpectedly succeeded against a closed port; tuning branches still executed")
	}
}

func TestRedactDSNUsername_ParseErrorReturnsEmpty(t *testing.T) {
	// Internal helper: a DSN that url.Parse rejects must yield "" rather than panic.
	if got := redactDSNUsername("://%zz"); got != "" {
		t.Errorf("redactDSNUsername(malformed) = %q, want empty", got)
	}
	if got := redactDSNUsername("postgres://127.0.0.1/aura"); got != "" {
		t.Errorf("redactDSNUsername(no-userinfo) = %q, want empty", got)
	}
}

func TestOpen_UnreachableHostPingFails(t *testing.T) {
	// Valid DSN, closed port → pool constructs but the connect-time Ping fails,
	// exercising Open's NewWithConfig-success / Ping-failure branch. The wrapped
	// error must redact the password (assert the literal does not leak).
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	const pwd = "uniquePingFailToken123"
	cfg := &Config{URL: "postgres://aura_app:" + pwd + "@127.0.0.1:1/aura?sslmode=disable"}
	_, err := Open(ctx, cfg)
	if err == nil {
		t.Skip("Open unexpectedly succeeded against a closed port; skipping ping-fail assertion")
	}
	if strings.Contains(err.Error(), pwd) {
		t.Errorf("Open error leaked password: %q", err.Error())
	}
}

func TestEnsureRoles_MalformedBootstrapURLFailsFast(t *testing.T) {
	// A non-empty but unparseable bootstrap DSN must fail at pgxpool.New before
	// any network I/O, with the (empty) password never surfacing.
	err := EnsureRoles(context.Background(), "postgres://%zz", "pw")
	if err == nil {
		t.Fatal("EnsureRoles with malformed URL: want error, got nil")
	}
	if strings.Contains(err.Error(), "pw") {
		t.Errorf("EnsureRoles error leaked password: %q", err.Error())
	}
}

func TestRedactErrorPassword_NilErrorPassesThrough(t *testing.T) {
	if err := redactErrorPassword(nil, "p1", "p2"); err != nil {
		t.Errorf("nil error: want nil, got %v", err)
	}
}

func TestRedactErrorPassword_SkipsEmptyPasswordInList(t *testing.T) {
	// An empty entry in the password list must be skipped (not used as a no-op
	// replace target); the non-empty one is still scrubbed.
	orig := errors.New("token=RealPw123 leaked")
	scrubbed := redactErrorPassword(orig, "", "RealPw123")
	if scrubbed == nil {
		t.Fatal("scrubbed: want non-nil")
	}
	if strings.Contains(scrubbed.Error(), "RealPw123") {
		t.Errorf("plaintext still present: %q", scrubbed.Error())
	}
}

func TestRedactErrorPassword_StripsLiteral(t *testing.T) {
	orig := errors.New("postgres returned: bad token=SekretBananas at line 1")
	scrubbed := redactErrorPassword(orig, "SekretBananas")
	if scrubbed == nil {
		t.Fatal("scrubbed: want non-nil")
	}
	if strings.Contains(scrubbed.Error(), "SekretBananas") {
		t.Errorf("plaintext still present: %q", scrubbed.Error())
	}
	if !strings.Contains(scrubbed.Error(), "***") {
		t.Errorf("expected *** substitution: %q", scrubbed.Error())
	}
}

func TestMigrationHeadMatchesEmbeddedCatalog(t *testing.T) {
	head, err := MigrationHead()
	if err != nil {
		t.Fatal(err)
	}
	// The explicit pin forces review of every schema change. Migrations 0121 and
	// 0122 (plan 02-01) retire the capability wildcard (RBAC-01) and add the
	// per-identity encrypted OpenRouter key store (CRED-01). 0123 (plan 02-04)
	// adds the capability-denial ledger (RBAC-09/RBAC-10). 0124 (plan 02-07,
	// T-02-36 checkpoint) widens aura.cache_metrics.cost_usd and
	// aura.conversations.total_cost_usd from numeric(10,4) to numeric(24,12) so a
	// per-call cost as small as the measured 0.000004158 (02-CONTEXT.md M-09)
	// survives instead of rounding to zero. 0125 lets identity_llm_key.limit_usd
	// be NULL, a key with no limit (the admin's own). 0126 records on an agent
	// asset the tool call that delivered it, so a reload puts its card back there.
	// 0127 admits video in the aura.assets modality CHECK, for bounded MP4/WebM
	// assets and generated clips. 0128 adds aura.media_job, the identity-scoped
	// durable video generation jobs resumed after a restart and delivered once.
	// 0129 adds media_job.surface and media_job.kind, so the cockpit Studio's
	// conversationless image and video rows are told apart from chat jobs.
	// 0130 persists non-secret Cloudflare remote-access intent and resumable resource IDs.
	// 0131 adds aura.pim_provider_app, the admin-set OAuth client per managed PIM provider.
	// 0132 settles the assets the document processor left in 'processing' over a job that
	// had succeeded. 0133 makes an ingestion job's events leave with it.
	// 0134 persists owner-scoped message drafts and their one-send disposition.
	// 0135 adds aura.mcp_profile: profiles that exist without members, and the active one.
	// 0136 retires the asset statuses searchable and embedding, and searchable_at.
	// 0137 records on a user turn how its reasoning effort was decided (turn recall: context key,
	// effort, requested effort, source, route, policy, origin).
	// 0138 adds the scheduler task pause: consecutive_failures and paused_reason.
	// 0139 adds scheduler_tasks.transient_retries, the job retries after a transient model error.
	// 0140 adds aura.gateway_tool_policies, the per-identity ask/deny narrowing of the grants.
	// 0141 adds the work board: aura.boards, aura.board_cards and aura.board_views.
	// 0142 admits backup_objects, the nightly copy of the object store, as a scheduler kind.
	// 0143 drops the benchmark journal, asset_events, audit_logs and pipeline_generation.
	// 0144 puts the Telegram links under row security and adds aura.retire_legacy_local_rows.
	// 0145 lets a scheduled task name its Telegram recipients, and a pending push its account.
	// 0146 persists the remote-access reason code and the hostnames its resources belong to.
	// 0147 gives those resources their own account, zone and legacy WARP hostname.
	// 0148 lets the row name a refusal at the tunnel or Access step.
	// 0149 adds the board card's bounded progress ratio.
	// 0150 adds the mail and calendar watch: two scheduler kinds and six owner-isolated tables.
	// 0151 records a refused MCP OAuth grant until a new consent replaces it.
	// 0152 keeps the urgency centroid's shadow beside each mail verdict.
	// 0153 keeps the decision model's answer and a label's description and discard.
	// 0154 adds the operator's default channel for scheduled delivery.
	// 0155 adds the scheduled message: its kind, its draft's time and task, and the parking call.
	// 0156 records the address an email draft leaves from.
	// 0157 drops the skill catalog's always_apply copy and its index (amendment #224).
	// 0158 lets an email draft target the PIM's send_email tool, beside the multiplexed shape.
	// 0159 adds aura.data_upgrades, so the PIM split's Go rewrite runs once.
	// 0160 adds aura.tool_approvals, the parked tool call's record, and its revert guard.
	// 0161 lets aura.cache_metrics.cost_usd hold NULL, a turn's unknown cost.
	// 0162 counts the unpriced turns a conversation's total_cost_usd leaves out.
	// 0163 marks the tool turn of a call held behind a parked one, which never ran.
	// 0164 records why a round ended with no answer, as a code the cockpit translates.
	// 0165 adds a scheduled agent_job's consent and its append-only event log.
	// 0166 pauses every agent_job with no consent and cancels the pending ones.
	// 0167 names a refused consent event's refusal code.
	// 0168 drops the consent's domains and definition pin: it binds destructive calls only.
	// 0169 drops the consent's trial mark: an agent_job is scheduled with no trial.
	// 0170 lets the consent log record the upgrade notice, upgrade_notified.
	// 0171 drops the agent_job approval reminder's throttle stamp, approval_reminded_at.
	// 0172 adds the weekly memory tidy: its kind, and one live task per identity.
	// 0173 removes the email delivery route: its rows move to stdout or are cancelled.
	// 0174 adds aura.object_changes, every write to an identity bucket, for the ingest.
	// 0175 adds the important-mail alerts: their kind, one live task per identity, the ledger and the settings.
	// 0176 remembers the accounts the mail alerts know, so a new one's backlog is settled, not alerted.
	// 0177 stamps when the mail alerts last read the person's avviso tags, at most once a day.
	// 0178 counts the mail alerts' decision calls of the person's day, answered or not.
	// 0179 keeps the person's answer on an alert, a short ref per ledger row, and a notice's buttons.
	// 0180 keeps each person's "Non disturbare" window.
	// 0181 keeps what the mail alerts remember of their failures: when they began, whether the alarm
	// was told, the accounts named as needing re-authorization.
	// 0182 settles a mail the decision route refused by the baseline, and keeps the cause a stretch
	// of the mail alerts' failures began with.
	// 0183 removes the PIM watch: its two scheduler kinds, their tasks and the seven tables.
	// 0184 keeps a fired one-shot's runs after its task, with the task's identity, kind and
	// payload, and prunes them 48 hours after they ended.
	// 0185 removes the calendar recipe: its server rows, OAuth rows, grants and tool policies.
	// 0186 records a parked card's declared title and recipients, a grant's title, and indexes
	// the decided cards for the Activity panel.
	// 0187 removes the scheduled tasks' consents to the retired calendar__ tools.
	// 0188 records whether an approved call's tool returned an error.
	// 0189 keeps a deleted task's id on its runs, with no foreign key, and prunes on NOT EXISTS.
	// 0190 adds the followed mail conversations and the mail_follow task kind.
	// 0191 keeps when a followed account first failed to read.
	// 0192 adds the undelivered state of a followed conversation.
	// 0193 keeps whether a followed account failed with the whole mail.
	// 0194 lets the tool ledger record a stopped call, status canceled.
	// 0195 records which fields of a parked message the person may change, and what they changed.
	// 0196 adds the install's push keys, the devices that turned the notifications on, and the
	// function that moves a browser between people.
	// 0197 adds the queue of what a person's devices are still to be told.
	// 0198 notifies aura_ingestion_jobs from triggers: a job created, a job's status changed, a
	// worker's pause answered.
	// 0199 adds what Aura would start from today for a person, and the proposals task kind.
	// 0200 keeps the name of a push device, how it answers, and a mark on one its person removed.
	// 0201 makes the installation's one row: its id, its licence, the modules turned off.
	// 0202 lets the push queue hold a scheduled run.
	// 0203 gives each person one main chat.
	// 0204 lets the local retirement move a main chat onto a person who has one.
	// 0205 removes the important-mail alerts: their kind, tasks, runs, waiting notices and tables.
	// 0206 keeps the last turn of each chat its person had on screen.
	// 0207 lets a round that ended without an answer say the model account has no credit.
	// 0208 lets the push queue hold an ended background job.
	if head != 208 {
		t.Fatalf("MigrationHead=%d, want embedded head 208", head)
	}
}

func TestCheckMigrationHeadMissingURLFailsFast(t *testing.T) {
	err := CheckMigrationHead(context.Background(), "")
	if err == nil || err.Error() != errMissingMigrateURL {
		t.Fatalf("CheckMigrationHead empty URL error=%v, want %q", err, errMissingMigrateURL)
	}
}
