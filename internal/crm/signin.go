package crm

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chetto1983/aura/internal/crm/crmdb"
	"github.com/chetto1983/aura/internal/crm/crmdb/sqlc"
)

// nameLength is how many characters users.name holds. A longer name is cut, so that whoever has one
// still gets in.
const nameLength = 255

var (
	// ErrEmailTaken means a new person's email belongs to an account that is not linked to them.
	// Handing it over because the emails match is what the link exists to prevent.
	ErrEmailTaken = errors.New("another account of the CRM already has this email")
	// ErrNoWorkspace means the database holds no team workspace to sign anybody in to.
	ErrNoWorkspace = errors.New("the CRM's team workspace does not exist")
)

// Claims is what a verified token of Aura says about the person it signs in.
type Claims struct{ Issuer, Subject, Name, Email string }

// Role is what a person may do in the CRM.
type Role string

// The two roles a person of Aura has. The workspace's owner is an account nobody signs in to.
const (
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

// ParseRole reads the role Aura sends beside each call. Anything but `admin` is a member.
func ParseRole(header string) Role {
	if header == string(RoleAdmin) {
		return RoleAdmin
	}
	return RoleMember
}

// Caller is the person a call acts as.
type Caller struct {
	UserID, WorkspaceID, Name, Email string
	// Timezone is the person's own, or the installation's.
	Timezone string
	Role     Role
	// Base is the address the call arrived at, for the links that whoever made it follows: the daemon has
	// another name for this service in Compose and outside. Empty is Options.BaseURL.
	Base string
}

// SignIn finds the person the claims name, and makes them the first time. Aura owns the name, the
// email and the role: all three follow it from one call to the next, and a call that changes none
// of them only reads. An email another account holds is left as it was.
func (s *Store) SignIn(ctx context.Context, claims Claims, role Role) (Caller, error) {
	claims.Email = strings.ToLower(strings.TrimSpace(claims.Email))
	if runes := []rune(claims.Name); len(runes) > nameLength {
		claims.Name = string(runes[:nameLength])
	}
	person, err := findPerson(ctx, s.queries, claims)
	if err != nil {
		return Caller{}, err
	}
	if !person.UserID.Valid || person.Name.String != claims.Name || person.Email.String != claims.Email || person.Role.String != string(role) {
		person, err = s.writePerson(ctx, claims, role)
		if emailJustTaken(err) {
			person, err = s.writePerson(ctx, claims, role)
		}
		if err != nil {
			return Caller{}, err
		}
	}
	return Caller{
		UserID: person.UserID.String, WorkspaceID: person.WorkspaceID,
		Name: person.Name.String, Email: person.Email.String,
		Timezone: cmp.Or(person.Timezone.String, s.options.Timezone), Role: role,
	}, nil
}

func findPerson(ctx context.Context, queries *sqlc.Queries, claims Claims) (sqlc.FindPersonRow, error) {
	person, err := queries.FindPerson(ctx, sqlc.FindPersonParams{Issuer: claims.Issuer, Subject: claims.Subject, Slug: crmdb.WorkspaceSlug})
	if errors.Is(err, pgx.ErrNoRows) {
		return person, ErrNoWorkspace
	}
	if err != nil {
		return person, fmt.Errorf("find the person: %w", err)
	}
	return person, nil
}

// emailJustTaken reports that somebody else's first call took the email between the look and the
// write. The lock does not cover it, being one per person; a second look finds the email held.
func emailJustTaken(err error) bool {
	refused, ok := errors.AsType[*pgconn.PgError](err)
	return ok && refused.ConstraintName == "users_email_unique"
}

// writePerson looks again under the person's lock, because eight first calls at once must make one
// person, and writes only what differs.
func (s *Store) writePerson(ctx context.Context, claims Claims, role Role) (sqlc.FindPersonRow, error) {
	var person sqlc.FindPersonRow
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) (err error) {
		queries := s.queries.WithTx(tx)
		if err := queries.LockIdentity(ctx, sqlc.LockIdentityParams{Issuer: claims.Issuer, Subject: claims.Subject}); err != nil {
			return fmt.Errorf("lock the person: %w", err)
		}
		person, err = findPerson(ctx, queries, claims)
		if err != nil {
			return err
		}
		if err := s.writeProfile(ctx, queries, claims, &person); err != nil {
			return err
		}
		if person.Role.String == string(role) {
			return nil
		}
		return queries.SeatMember(ctx, sqlc.SeatMemberParams{
			WorkspaceID: person.WorkspaceID, UserID: person.UserID.String,
			Role: pgtype.Text{String: string(role), Valid: true}, Now: s.now(),
		})
	})
	if err != nil {
		return person, fmt.Errorf("write the person: %w", err)
	}
	return person, nil
}

// writeProfile makes the person's account, or brings its name and email in step, and leaves in
// person what is then in the table.
func (s *Store) writeProfile(ctx context.Context, queries *sqlc.Queries, claims Claims, person *sqlc.FindPersonRow) error {
	held, err := queries.EmailHeldByAnother(ctx, sqlc.EmailHeldByAnotherParams{Email: claims.Email, UserID: person.UserID.String})
	if err != nil {
		return err
	}
	if !person.UserID.Valid {
		if held {
			return ErrEmailTaken
		}
		return s.insertPerson(ctx, queries, claims, person)
	}
	email := claims.Email
	if held {
		s.warnEmailHeld(claims)
		email = person.Email.String
	}
	if person.Name.String == claims.Name && person.Email.String == email {
		return nil
	}
	person.Name.String, person.Email.String = claims.Name, email
	return queries.UpdateProfile(ctx, sqlc.UpdateProfileParams{ID: person.UserID.String, Name: claims.Name, Email: email, Now: s.now()})
}

// warnEmailHeld says once for each email that a person has it and cannot be given it: every one of
// their calls finds it held again.
func (s *Store) warnEmailHeld(claims Claims) {
	person := [2]string{claims.Issuer, claims.Subject}
	if last, said := s.held.Swap(person, claims.Email); !said || last != claims.Email {
		slog.Warn("crm: the person's new email belongs to another account, the old one stays", "subject", claims.Subject)
	}
}

func (s *Store) insertPerson(ctx context.Context, queries *sqlc.Queries, claims Claims, person *sqlc.FindPersonRow) error {
	person.UserID = pgtype.Text{String: crmdb.NewID(), Valid: true}
	person.Name.String, person.Email.String = claims.Name, claims.Email
	if err := queries.InsertUser(ctx, sqlc.InsertUserParams{
		ID: person.UserID.String, Name: claims.Name, Email: claims.Email,
		CurrentWorkspaceID: pgtype.Text{String: person.WorkspaceID, Valid: true}, Now: s.now(),
	}); err != nil {
		return err
	}
	return queries.InsertIdentity(ctx, sqlc.InsertIdentityParams{
		Issuer: claims.Issuer, Subject: claims.Subject, UserID: person.UserID.String, Now: s.now(),
	})
}
