package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Text — переводимая часть карточки.
type Text struct {
	Tagline     string `json:"tagline"`
	Description string `json:"description"`
}

// textSource — отпечаток текста карточки c. По нему видно, что перевод устарел.
const textSource = `md5(c.tagline || E'\n' || c.description)`

// Untranslated — опубликованная карточка, у которой нет перевода с нынешнего текста.
type Untranslated struct {
	ID     int64
	Name   string
	Source string
	Text   Text
}

func (s *Store) Untranslated(ctx context.Context) ([]Untranslated, error) {
	rows, err := s.db.Query(ctx, `SELECT c.id, c.name, `+textSource+`, c.tagline, c.description FROM companies c
		WHERE c.status = 'published' AND c.translated_source <> `+textSource+` ORDER BY c.updated_at`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (u Untranslated, err error) {
		err = row.Scan(&u.ID, &u.Name, &u.Source, &u.Text.Tagline, &u.Text.Description)
		return u, err
	})
}

// SaveTranslations заменяет переводы карточки. lang — язык оригинала. Если текст успели
// поправить или карточку удалили, ничего не сохраняет: перевод уже не к нему.
func (s *Store) SaveTranslations(ctx context.Context, id int64, source, lang string, texts map[string]Text) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE companies c SET translated_source = $2, text_lang = $3
			WHERE c.id = $1 AND `+textSource+` = $2`, id, source, lang)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM company_translations WHERE company_id = $1`, id); err != nil {
			return err
		}
		for l, t := range texts {
			if _, err := tx.Exec(ctx, `INSERT INTO company_translations (company_id, lang, source, tagline, description)
				VALUES ($1, $2, $3, $4, $5)`, id, l, source, t.Tagline, t.Description); err != nil {
				return err
			}
		}
		return nil
	})
}
