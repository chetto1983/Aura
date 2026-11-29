package packs

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/procgroup"
)

// gitHubHTTPS is where a `owner/repo` source resolves. It is the default and not a setting on
// purpose: `source` arrives from the skills catalogue or an operator's request, and letting a
// pack name its own host would turn a catalogue entry into an arbitrary fetch target.
// GitFetcher.BaseURL exists only so a test can point it at a local bare repository.
const gitHubHTTPS = "https://github.com/"

// GitFetcher materializes a repository with git, either at its default branch or at a pinned
// commit.
//
// git is the right tool rather than the GitHub contents API because a pack is a TREE — a
// manifest, a skills directory, a connector file — and walking that over the API is one request
// per node plus paging, against a rate limit, to rebuild what one clone already hands over. The
// aura image ships git 2.39.5 (verified in the running container, 2026-08-23).
//
// --depth 1 and --filter=blob:none keep it to the one commit and only the blobs actually read.
// No submodules: a submodule would be a second repository arriving under the trust the
// operator granted the first one.
type GitFetcher struct {
	BaseURL string
	// Timeout bounds one Fetch or Head, every git call of it together; zero is
	// defaultGitTimeout. A test shortens it.
	Timeout time.Duration
}

// defaultGitTimeout bounds one fetch. A plugin repository's shallow clone takes seconds, and
// every review, install, upgrade check and pack read waits on it: a remote that stops answering
// would otherwise hold the turn, the cockpit request or the upgrade behind it.
const defaultGitTimeout = 2 * time.Minute

// gitWaitDelay bounds the wait for git's output once its process group is killed, in case a
// child left the group and still holds the pipe.
const gitWaitDelay = 2 * time.Second

// errNoAnswer is the cause a fetch's own bound ends it with, so a caller whose context ended
// first is answered with its own error and the remote is not blamed.
var errNoAnswer = errors.New("the remote did not answer")

func (g GitFetcher) timeout() time.Duration {
	if g.Timeout > 0 {
		return g.Timeout
	}
	return defaultGitTimeout
}

// bounded is the one deadline a Fetch or a Head shares across its git calls.
func (g GitFetcher) bounded(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, g.timeout(), errNoAnswer)
}

var commitShape = regexp.MustCompile(`^[0-9a-f]{40}$`)

// gitHubName is the widest shape GitHub gives an owner or a repository. ParseRef only keeps a
// segment from leaving the checkout; a space, a leading '-', '#', '%' or a newline would still
// reach git's argv inside the URL.
var gitHubName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// ValidCommit accepts a full 40-character lowercase commit id and nothing else. A tag or a
// branch can move between the review and the install; a commit cannot.
func ValidCommit(s string) error {
	if !commitShape.MatchString(s) {
		return fmt.Errorf("commit %q: want the full 40-character id", s)
	}
	return nil
}

// Fetch materializes source into dir, which exists and is empty, and returns the commit it
// landed on. An empty commit means the default branch.
func (g GitFetcher) Fetch(ctx context.Context, source, dir, commit string) (string, error) {
	var runs [][]string
	if commit == "" {
		args, err := g.cloneArgs(source, dir)
		if err != nil {
			return "", err
		}
		runs = [][]string{args}
	} else {
		var err error
		if runs, err = g.fetchAtCommitArgs(source, dir, commit); err != nil {
			return "", err
		}
	}
	ctx, cancel := g.bounded(ctx)
	defer cancel()
	for _, args := range runs {
		if _, err := g.run(ctx, args); err != nil {
			return "", fmt.Errorf("fetch %s: %w", source, err)
		}
	}
	head, err := g.run(ctx, []string{"-C", dir, "rev-parse", "HEAD"})
	if err != nil {
		return "", fmt.Errorf("fetch %s: %w", source, err)
	}
	return strings.TrimSpace(head), nil
}

// Head returns the commit at the tip of source's default branch, with one ls-remote and no
// clone: the check Codex's marketplace upgrade runs (git_remote_revision) before fetching.
func (g GitFetcher) Head(ctx context.Context, source string) (string, error) {
	args, err := g.headArgs(source)
	if err != nil {
		return "", err
	}
	ctx, cancel := g.bounded(ctx)
	defer cancel()
	out, err := g.run(ctx, args)
	if err != nil {
		return "", fmt.Errorf("read the head of %s: %w", source, err)
	}
	head, err := parseHead(out)
	if err != nil {
		return "", fmt.Errorf("read the head of %s: %w", source, err)
	}
	return head, nil
}

func (g GitFetcher) headArgs(source string) ([]string, error) {
	url, err := g.url(source)
	if err != nil {
		return nil, err
	}
	return []string{"ls-remote", "--", url, "HEAD"}, nil
}

// parseHead reads the commit from ls-remote's `<commit>\tHEAD` line.
func parseHead(out string) (string, error) {
	commit, _, _ := strings.Cut(strings.TrimSpace(out), "\t")
	if err := ValidCommit(commit); err != nil {
		return "", fmt.Errorf("ls-remote answered %q: %w", strings.TrimSpace(out), err)
	}
	return commit, nil
}

// run runs one git call under ctx, the fetch's bounded context. git runs in its own process
// group, which the cancel kills whole: its remote helper is a child that would otherwise
// outlive it on the stalled socket.
func (g GitFetcher) run(ctx context.Context, args []string) (string, error) {
	// #nosec G204 -- fixed argv built by cloneArgs/fetchAtCommitArgs/headArgs; the only interpolated
	// values are a URL from a validated owner/repo pair, a caller-owned temporary directory and
	// a commit id that passed ValidCommit.
	cmd := exec.CommandContext(ctx, "git", args...)
	procgroup.SetProcessGroup(cmd)
	cmd.Cancel = func() error { return procgroup.KillProcessGroup(cmd) }
	cmd.WaitDelay = gitWaitDelay
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), nil
	}
	switch cause := context.Cause(ctx); {
	case errors.Is(cause, errNoAnswer):
		return "", fmt.Errorf("git %s: %w within %s", args[0], errNoAnswer, g.timeout())
	case cause != nil:
		return "", fmt.Errorf("git %s: %w", args[0], cause)
	}
	return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
}

// cloneArgs builds the default-branch argv. It is separate from the exec so the flags — which
// are the whole substance of this fetcher and where a mistake would actually live — are
// asserted by a test that needs no network and no git.
func (g GitFetcher) cloneArgs(source, dir string) ([]string, error) {
	url, err := g.url(source)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(dir) == "" {
		return nil, fmt.Errorf("clone destination is empty")
	}
	return []string{
		"clone",
		"--depth", "1",
		"--filter=blob:none",
		"--no-tags",
		"--recurse-submodules=no",
		"--config", "advice.detachedHead=false",
		url, dir,
	}, nil
}

// fetchAtCommitArgs builds the pinned-commit argv: an empty repository, a shallow partial fetch
// of exactly that commit, and a detached checkout of it. `git clone` cannot take a commit id.
func (g GitFetcher) fetchAtCommitArgs(source, dir, commit string) ([][]string, error) {
	if err := ValidCommit(commit); err != nil {
		return nil, err
	}
	url, err := g.url(source)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(dir) == "" {
		return nil, fmt.Errorf("clone destination is empty")
	}
	return [][]string{
		{"init", dir},
		{"-C", dir, "fetch", "--depth", "1", "--filter=blob:none", "--no-tags", "--recurse-submodules=no", url, commit},
		{"-C", dir, "-c", "advice.detachedHead=false", "checkout", "--detach", "FETCH_HEAD"},
	}, nil
}

// url turns `owner/repo` into a repository URL, refusing anything that is not exactly that
// shape. A source carrying its own scheme, host, userinfo or query would otherwise reach git
// verbatim.
func (g GitFetcher) url(source string) (string, error) {
	ref, err := ParseRef(source)
	if err != nil {
		return "", err
	}
	if ref.Directory != "" {
		return "", fmt.Errorf("clone source %q: want owner/repo, not a plugin path", source)
	}
	owner, repo, _ := strings.Cut(ref.Source, "/")
	if !gitHubName.MatchString(owner) || !gitHubName.MatchString(repo) {
		return "", fmt.Errorf("clone source %q: owner and repository must be GitHub names", source)
	}
	base := g.BaseURL
	if base == "" {
		base = gitHubHTTPS
	}
	return base + ref.Source + ".git", nil
}
