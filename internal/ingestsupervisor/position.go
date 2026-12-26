package ingestsupervisor

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// positionFile sits beside the identity's CocoIndex state, so the two are kept, moved and
// deleted together.
const positionFile = "position.json"

// position is what a restart needs to send a changes run instead of a full pass: the change
// seq the last good run covered, when the last good full pass started, and the spec it ran
// with. Without it every identity runs a full pass after each restart.
type position struct {
	Covered     int64     `json:"covered"`
	FullPassAt  time.Time `json:"full_pass_at"`
	Fingerprint string    `json:"fingerprint"`
}

func positionPath(spec ProcessSpec) string {
	return filepath.Join(filepath.Dir(spec.StateDB), positionFile)
}

// loadPosition restores an identity's covered position from its state directory. A missing
// file is a first run; one that cannot be read or parsed is logged and treated the same, so
// the identity gets a full pass, never a changes run on a position nobody can vouch for. So
// does a position without the CocoIndex state beside it, and a full pass dated in the future,
// which would hold off every full pass until the clock caught up.
func (s *Supervisor) loadPosition(identityID string, state *identityState) {
	stored, err := readPositionFile(positionPath(state.spec))
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			s.options.Logger.Warn("identity ingest position unreadable; a full pass runs", "identity", identityID, "error", err)
		}
		return
	}
	if _, err := os.Stat(state.spec.StateDB); err != nil {
		s.options.Logger.Warn("identity ingest position has no CocoIndex state beside it; a full pass runs",
			"identity", identityID, "error", err)
		return
	}
	fingerprint, err := hex.DecodeString(stored.Fingerprint)
	if err != nil || len(fingerprint) != len(state.goodFingerprint) || stored.FullPassAt.IsZero() ||
		stored.FullPassAt.After(s.now()) {
		s.options.Logger.Warn("identity ingest position malformed; a full pass runs", "identity", identityID)
		return
	}
	state.covered, state.lastFull = stored.Covered, stored.FullPassAt
	copy(state.goodFingerprint[:], fingerprint)
}

func readPositionFile(path string) (position, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // path is the supervisor's own state directory.
	if err != nil {
		return position{}, err
	}
	var stored position
	if err := json.Unmarshal(raw, &stored); err != nil {
		return position{}, fmt.Errorf("parse %s: %w", positionFile, err)
	}
	return stored, nil
}

// savePosition records a good run's position. A failure is logged and leaves the position in
// memory, so only a restart before the next good run pays for it, with a full pass.
func (s *Supervisor) savePosition(identityID string, state *identityState) {
	stored := position{
		Covered: state.covered, FullPassAt: state.lastFull.UTC(),
		Fingerprint: hex.EncodeToString(state.goodFingerprint[:]),
	}
	if err := writePositionFile(positionPath(state.spec), stored); err != nil {
		s.options.Logger.Warn("identity ingest position not saved", "identity", identityID, "error", err)
	}
}

// writePositionFile replaces the file through a temporary one in the same directory and a
// rename, so a crash leaves the old position or the new one, never half of one.
func writePositionFile(path string, stored position) (err error) {
	raw, err := json.Marshal(stored)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), positionFile+".*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(temp.Name())
		}
	}()
	if _, err = temp.Write(raw); err != nil {
		_ = temp.Close()
		return err
	}
	if err = temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err = temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}
