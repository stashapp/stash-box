package studio

import (
	"context"

	"github.com/gofrs/uuid"
	"github.com/stashapp/stash-box/internal/queries"
	"github.com/stashapp/stash-box/internal/service/errutil"
)

var ErrInvalidParent = errutil.Public("invalid studio parent")

// ValidateParent enforces a single level of studios below a network.
func ValidateParent(ctx context.Context, q *queries.Queries, studioID uuid.UUID, parentID *uuid.UUID) error {
	if parentID == nil {
		return nil
	}
	if studioID == *parentID {
		return errutil.Publicf("%w: a studio cannot be its own parent", ErrInvalidParent)
	}

	parent, err := q.FindStudio(ctx, *parentID)
	if err != nil {
		return errutil.ReplaceNotFound(err, ErrInvalidParent)
	}
	if parent.ParentStudioID.Valid {
		return errutil.Publicf("%w: parent must be a top-level network", ErrInvalidParent)
	}
	if studioID != uuid.Nil {
		children, err := q.GetChildStudios(ctx, uuid.NullUUID{UUID: studioID, Valid: true})
		if err != nil {
			return err
		}
		if len(children) > 0 {
			return errutil.Publicf("%w: a network with child studios cannot have a parent", ErrInvalidParent)
		}
	}
	return nil
}
