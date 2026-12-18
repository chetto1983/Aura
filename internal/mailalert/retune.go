package mailalert

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chetto1983/aura/internal/db/sqlc"
)

// retuneMarks is how many yes and how many no a retune needs: below either, the threshold stays.
const retuneMarks = 5

// Scored is one mail the model gave a probability, with the pool's mark: Yes by "Utile" or the
// avviso tag, no by "Non utile" or by staying quiet unmarked.
type Scored struct {
	Probability float64
	Yes         bool
}

// Retune is plan 1's sweep optimum over the scored points, once they hold at least retuneMarks yes
// and retuneMarks no; ok is false below that. Of equal cuts it takes the highest: when the marks
// tell the model's scores apart no better than alerting them all, every cut up to the lowest mark
// ties, and the lowest would alert mail scored at the grid's floor.
func Retune(points []Scored) (threshold float64, ok bool) {
	tune := make([]Marked, 0, len(points))
	p := make(map[string]float64, len(points))
	yes := 0
	for i, s := range points {
		m := Mail{ID: strconv.Itoa(i)}
		tune = append(tune, Marked{Mail: m, Yes: s.Yes})
		p[m.key()] = s.Probability
		if s.Yes {
			yes++
		}
	}
	if yes < retuneMarks || len(points)-yes < retuneMarks {
		return 0, false
	}
	return sweep(tune, p, true), true
}

// scoredPoint is a ledger row the model gave p as a scored point, when it carries the pool's mark.
func scoredPoint(p float64, verdict Verdict, tagged bool, feedback string) (Scored, bool) {
	yes, marked := rowMark(verdict, tagged, feedback)
	return Scored{Probability: p, Yes: yes}, marked
}

// Scored is the identity's mail received since since that the model gave a probability and that
// carries the pool's mark.
func (s *Store) Scored(ctx context.Context, identityID string, since time.Time) ([]Scored, error) {
	var out []Scored
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		rows, err := q.MailAlertScored(ctx, sqlc.MailAlertScoredParams{IdentityID: id, Since: pgTime(since)})
		if err != nil {
			return err
		}
		for _, r := range rows {
			if point, ok := scoredPoint(r.Probability, Verdict(r.Verdict), r.Tagged, r.Feedback.String); ok {
				out = append(out, point)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// SetThreshold keeps the threshold the person's marks tuned.
func (s *Store) SetThreshold(ctx context.Context, identityID string, threshold float64) error {
	return s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		return q.SetMailAlertThreshold(ctx, sqlc.SetMailAlertThresholdParams{IdentityID: id, Threshold: threshold})
	})
}

// retuneFailed is the summary's retune line when the marks could not be read or the tuned
// threshold kept.
const retuneFailed = "failed"

// retune is the threshold the tick judges with, and its summary line: the one the person's marks
// tune when it moved and was kept, else the stored one. A retune that fails keeps the stored one in
// use and says so: the alerts go on, and the next tick tries again. With no settings store there is
// nowhere to keep it, so nothing is tuned.
func (w *Watch) retune(ctx context.Context, identityID string, stored float64, now time.Time) (float64, string) {
	if w.Settings == nil {
		return stored, ""
	}
	points, err := w.Ledger.Scored(ctx, identityID, now.Add(-ledgerKeep))
	if err != nil {
		return stored, retuneFailed
	}
	tuned, ok := Retune(points)
	if !ok || tuned == stored {
		return stored, ""
	}
	if err := w.Settings.SetThreshold(ctx, identityID, tuned); err != nil {
		return stored, retuneFailed
	}
	return tuned, fmt.Sprintf("%.2f", tuned)
}
