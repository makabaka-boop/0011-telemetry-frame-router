package route

import (
	"errors"

	"github.com/jackc/pgx/v5"

	"telemetry-frame-router/internal/model"
)

// rowScanner abstracts the Scan method shared by pgx.Row and pgx.Rows.
type rowScanner interface {
	Scan(dest ...any) error
}

// scanRoute maps a database row into a RouteConfig value, translating a
// no-rows result into the package-level ErrNotFound sentinel.
func scanRoute(r rowScanner) (*model.RouteConfig, error) {
	var rc model.RouteConfig
	err := r.Scan(&rc.ID, &rc.Name, &rc.Topic, &rc.MatchType, &rc.MatchValue, &rc.Target, &rc.Status, &rc.CreatedAt, &rc.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &rc, nil
}
