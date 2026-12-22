package api

import (
	"context"

	"github.com/stashapp/stash-box/internal/models"
)

func (r *queryResolver) QueryAPIUsage(ctx context.Context, input models.APIUsageQueryInput) (*models.APIUsageReport, error) {
	return r.usage.queryReport(ctx, input)
}
