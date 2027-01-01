package api

import (
	"context"

	"github.com/stashapp/stash-box/internal/models"
	"github.com/stashapp/stash-box/internal/usage"
)

func (r *queryResolver) QueryAPIUsage(ctx context.Context, input models.APIUsageQueryInput) (*models.APIUsageReport, error) {
	query := usage.Query{
		Window: input.Window, User: input.User, UserAgent: input.UserAgent,
		Page: input.Page, PerPage: input.PerPage,
	}
	switch input.Group {
	case models.APIUsageGroupUserAndUserAgent:
		query.Group = usage.GroupUserAndUserAgent
	case models.APIUsageGroupUser:
		query.Group = usage.GroupUser
	case models.APIUsageGroupUserAgent:
		query.Group = usage.GroupUserAgent
	}
	report, err := r.usage.Report(ctx, query)
	if err != nil {
		return nil, err
	}
	rows := make([]models.APIUsageRow, len(report.Rows))
	for i, row := range report.Rows {
		rows[i] = models.APIUsageRow{
			UserID: row.UserID, Username: row.Username, UserAgent: row.UserAgent,
			Requests: row.Requests, ProcessingTimeSeconds: row.ProcessingTime.Seconds(),
		}
	}
	return &models.APIUsageReport{
		Enabled: report.Enabled, Windows: report.Windows, Window: report.Window,
		Page: report.Page, Count: report.Count, Requests: report.Requests,
		ProcessingTimeSeconds: report.ProcessingTime.Seconds(), Rows: rows,
	}, nil
}
