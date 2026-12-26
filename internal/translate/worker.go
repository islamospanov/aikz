package translate

import (
	"context"
	"log/slog"
	"time"

	"aikz/internal/store"
)

// Translator translates profile text into the other site languages.
type Translator interface {
	Translate(ctx context.Context, company string, text store.Text) (*Result, error)
}

// Worker translates published profiles. It finds those in the database that have no
// translation of their current text: new, edited, or missed because of a failure.
type Worker struct {
	store *store.Store
	tr    Translator
	now   func() time.Time
	fails map[int64]failure
}

// failure is a failed translation: retries get rarer so we don't keep paying for it forever.
type failure struct {
	source string
	count  int
	next   time.Time
}

func NewWorker(st *store.Store, tr Translator) *Worker {
	return &Worker{store: st, tr: tr, now: time.Now, fails: map[int64]failure{}}
}

// Run checks the database every interval until ctx is done.
func (w *Worker) Run(ctx context.Context, interval time.Duration) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		if err := w.Pass(ctx); err != nil && ctx.Err() == nil {
			slog.Error("автоперевод", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Pass translates all profiles that are due. An error on one doesn't stop the others.
func (w *Worker) Pass(ctx context.Context) error {
	list, err := w.store.Untranslated(ctx)
	if err != nil {
		return err
	}
	for _, c := range list {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		f := w.fails[c.ID]
		if f.source != c.Source { // the text was edited, start counting again
			f = failure{source: c.Source}
		}
		if w.now().Before(f.next) {
			continue
		}
		res, err := w.tr.Translate(ctx, c.Name, c.Text)
		if err == nil {
			err = w.store.SaveTranslations(ctx, c.ID, c.Source, res.Lang, res.Texts)
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			f.count++
			f.next = w.now().Add(min(time.Minute<<min(2*(f.count-1), 12), 24*time.Hour)) // 1, 4, 16 minutes… a day
			w.fails[c.ID] = f
			slog.Error("карточка не переведена", "company", c.ID, "retry", f.next.Format(time.RFC3339), "err", err)
			continue
		}
		delete(w.fails, c.ID)
		slog.Info("карточка переведена", "company", c.ID, "from", res.Lang)
	}
	return nil
}
