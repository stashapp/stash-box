package api

import (
	"context"
	"time"

	"github.com/gofrs/uuid"
	"github.com/stashapp/stash-box/internal/service/errutil"

	"github.com/stashapp/stash-box/internal/models"
)

const (
	defaultChangelogLimit = 5000
	maxChangelogLimit     = 10000
)

func changelogArgs(afterID *uuid.UUID, limit *int) (uuid.UUID, int32, error) {
	// Start before all IDs at the cursor timestamp when after_id is omitted.
	after := uuid.Nil
	if afterID != nil {
		after = *afterID
	}
	l := defaultChangelogLimit
	if limit != nil {
		if *limit < 1 || *limit > maxChangelogLimit {
			return uuid.Nil, 0, errutil.Publicf("limit must be between 1 and %d", maxChangelogLimit)
		}
		l = *limit
	}
	return after, int32(l), nil
}

func (r *queryResolver) SceneChangelog(ctx context.Context, since time.Time, afterID *uuid.UUID, limit *int) ([]models.EntityChange, error) {
	after, l, err := changelogArgs(afterID, limit)
	if err != nil {
		return nil, err
	}
	return r.services.Scene().Changelog(ctx, since, after, l)
}

func (r *queryResolver) PerformerChangelog(ctx context.Context, since time.Time, afterID *uuid.UUID, limit *int) ([]models.EntityChange, error) {
	after, l, err := changelogArgs(afterID, limit)
	if err != nil {
		return nil, err
	}
	return r.services.Performer().Changelog(ctx, since, after, l)
}

func (r *queryResolver) StudioChangelog(ctx context.Context, since time.Time, afterID *uuid.UUID, limit *int) ([]models.EntityChange, error) {
	after, l, err := changelogArgs(afterID, limit)
	if err != nil {
		return nil, err
	}
	return r.services.Studio().Changelog(ctx, since, after, l)
}

func (r *queryResolver) TagChangelog(ctx context.Context, since time.Time, afterID *uuid.UUID, limit *int) ([]models.EntityChange, error) {
	after, l, err := changelogArgs(afterID, limit)
	if err != nil {
		return nil, err
	}
	return r.services.Tag().Changelog(ctx, since, after, l)
}
