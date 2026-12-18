package artifact

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/Mohan99633/TinyDot/internal/pipeline"
)

var ErrPipelineConflict = errors.New("pipeline ID already has a different definition")

func (s *Store) SavePipeline(ctx context.Context, definition pipeline.Definition) error {
	if err := definition.Validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(definition)
	if err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `INSERT INTO pipelines (id, definition) VALUES (?, ?)
		ON CONFLICT(id) DO UPDATE SET definition = excluded.definition WHERE pipelines.definition = excluded.definition`,
		definition.ID, string(raw))
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return ErrPipelineConflict
	}
	return err
}

func (s *Store) ListPipelines(ctx context.Context) ([]pipeline.Definition, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT definition FROM pipelines ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	definitions := []pipeline.Definition{}
	for rows.Next() {
		definition, err := readPipeline(rows)
		if err != nil {
			return nil, err
		}
		definitions = append(definitions, definition)
	}
	return definitions, rows.Err()
}

func (s *Store) Pipeline(ctx context.Context, id string) (pipeline.Definition, error) {
	definition, err := readPipeline(s.db.QueryRowContext(ctx, `SELECT definition FROM pipelines WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return definition, fmt.Errorf("pipeline %q is not saved: %w", id, os.ErrNotExist)
	}
	return definition, err
}

func (s *Store) DeletePipeline(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM pipelines WHERE id = ?`, id)
	return err
}

func readPipeline(row interface{ Scan(...any) error }) (pipeline.Definition, error) {
	var definition pipeline.Definition
	var raw string
	if err := row.Scan(&raw); err != nil {
		return definition, err
	}
	if err := json.Unmarshal([]byte(raw), &definition); err != nil {
		return definition, err
	}
	return definition, definition.Validate()
}

var ErrPipelineChanged = errors.New("pipeline changed or was deleted since it was loaded")

// UpdatePipeline compares the original definition and writes its replacement
// in one SQLite statement, including when another process shares the store.
func (s *Store) UpdatePipeline(ctx context.Context, expected, definition pipeline.Definition) error {
	if expected.ID != definition.ID {
		return errors.New("cannot change pipeline ID")
	}
	if err := expected.Validate(); err != nil {
		return err
	}
	if err := definition.Validate(); err != nil {
		return err
	}
	before, err := json.Marshal(expected)
	if err != nil {
		return err
	}
	after, err := json.Marshal(definition)
	if err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, "UPDATE pipelines SET definition = ? WHERE id = ? AND definition = ?",
		string(after), definition.ID, string(before))
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return ErrPipelineChanged
	}
	return err
}
