package performer

import (
	"context"
	"fmt"
	"strings"

	sq "github.com/Masterminds/squirrel"
	"github.com/gofrs/uuid"

	"github.com/stashapp/stash-box/internal/auth"
	"github.com/stashapp/stash-box/internal/models"
	queryhelper "github.com/stashapp/stash-box/internal/service/query"
)

func (s *Performer) Query(ctx context.Context, input models.PerformerQueryInput) ([]models.Performer, error) {
	user := auth.GetCurrentUser(ctx)

	psql := sq.StatementBuilder.PlaceholderFormat(sq.Dollar)
	query, err := s.buildPerformerQuery(psql, input, user.ID, false)
	if err != nil {
		return nil, err
	}

	// Apply sort
	query = s.applyPerformerSort(query, input)

	// Apply pagination
	query = queryhelper.ApplyPagination(query, input.Page, input.PerPage)

	ids, err := queryhelper.ExecuteIDQuery(ctx, query, s.queries.DB(), "QueryPerformers")
	if err != nil {
		return nil, err
	}

	performerPtrs, loadErrs := s.LoadIds(ctx, ids)
	for _, loadErr := range loadErrs {
		if loadErr != nil {
			return nil, loadErr
		}
	}
	performers := make([]models.Performer, 0, len(performerPtrs))
	for _, performer := range performerPtrs {
		if performer != nil {
			performers = append(performers, *performer)
		}
	}

	return performers, nil
}

func (s *Performer) QueryCount(ctx context.Context, input models.PerformerQueryInput) (int, error) {
	user := auth.GetCurrentUser(ctx)

	psql := sq.StatementBuilder.PlaceholderFormat(sq.Dollar)
	query, err := s.buildPerformerQuery(psql, input, user.ID, true)
	if err != nil {
		return 0, err
	}

	return queryhelper.ExecuteCountCustomPlan(ctx, query, s.queries.DB(), "QueryPerformersCount")
}

func (s *Performer) buildPerformerQuery(psql sq.StatementBuilderType, input models.PerformerQueryInput, userID uuid.UUID, forCount bool) (sq.SelectBuilder, error) {
	var query sq.SelectBuilder
	needsStudioJoin := input.StudioID != nil

	// Build base query with studio join if needed
	if forCount {
		if needsStudioJoin {
			query = psql.Select("COUNT(DISTINCT performers.id)").From("performers").
				Join(`(
					SELECT performer_id, MIN(date) as debut, MAX(date) AS last_scene, COUNT(*) as scene_count
					FROM scene_performers
					JOIN scenes ON scene_id = id AND studio_id = ?
					GROUP BY performer_id
				) D ON performers.id = D.performer_id`, input.StudioID)
		} else {
			query = psql.Select("COUNT(*)").From("performers")
		}
	} else {
		if needsStudioJoin {
			query = psql.Select("performers.id").From("performers").
				Join(`(
					SELECT performer_id, MIN(date) as debut, MAX(date) AS last_scene, COUNT(*) as scene_count
					FROM scene_performers
					JOIN scenes ON scene_id = id AND studio_id = ?
					GROUP BY performer_id
				) D ON performers.id = D.performer_id`, input.StudioID)
		} else {
			query = psql.Select("performers.id").From("performers")
		}
	}

	// Filter by URL
	if input.URL != nil && *input.URL != "" {
		query = query.Where(sq.Expr(`EXISTS (
			SELECT 1 FROM performer_urls
			WHERE performer_urls.performer_id = performers.id
			AND LOWER(performer_urls.url) = LOWER(?)
		)`, *input.URL))
	}

	// Filter by name only
	if input.Name != nil && *input.Name != "" {
		searchTerm := "%" + *input.Name + "%"
		query = query.Where(sq.ILike{"performers.name": searchTerm})
	}

	// Filter by names (searches name and disambiguation)
	if input.Names != nil && *input.Names != "" {
		searchTerm := "%" + *input.Names + "%"
		query = query.Where(sq.Or{
			sq.ILike{"performers.name": searchTerm},
			sq.ILike{"performers.disambiguation": searchTerm},
		})
	}

	// Filter by birth year
	if input.BirthYear != nil {
		query = queryhelper.ApplyIntCriterion(query, "EXTRACT(YEAR FROM to_date(performers.birthdate, 'YYYY-MM-DD'))::int", input.BirthYear)
	}

	query, err := queryhelper.ApplyDateCriterion(query, "performers.birthdate", input.Birthdate)
	if err != nil {
		return query, err
	}
	query, err = queryhelper.ApplyDateCriterion(query, "performers.deathdate", input.Deathdate)
	if err != nil {
		return query, err
	}

	// Filter by age
	if input.Age != nil {
		ageExpr := "EXTRACT(YEAR FROM AGE(COALESCE(to_date(performers.deathdate, 'YYYY-MM-DD'), CURRENT_DATE), to_date(performers.birthdate, 'YYYY-MM-DD')))::int"
		query = queryhelper.ApplyIntCriterion(query, ageExpr, input.Age)
	}

	// Filter by height
	if input.Height != nil {
		query = queryhelper.ApplyIntCriterion(query, "performers.height", input.Height)
	}

	// Filter by band size
	if input.BandSize != nil {
		query = queryhelper.ApplyIntCriterion(query, "performers.band_size", input.BandSize)
	}

	// Filter by waist size
	if input.WaistSize != nil {
		query = queryhelper.ApplyIntCriterion(query, "performers.waist_size", input.WaistSize)
	}

	// Filter by hip size
	if input.HipSize != nil {
		query = queryhelper.ApplyIntCriterion(query, "performers.hip_size", input.HipSize)
	}

	// Filter by career start year
	if input.CareerStartYear != nil {
		query = queryhelper.ApplyIntCriterion(query, "performers.career_start_year", input.CareerStartYear)
	}

	// Filter by career end year
	if input.CareerEndYear != nil {
		query = queryhelper.ApplyIntCriterion(query, "performers.career_end_year", input.CareerEndYear)
	}

	// Filter by gender
	if input.Gender != nil && *input.Gender != "" {
		if *input.Gender == models.GenderFilterEnumUnknown {
			query = query.Where("performers.gender IS NULL")
		} else {
			query = query.Where(sq.Eq{"performers.gender": input.Gender.String()})
		}
	}

	// Filter by ethnicity
	if input.Ethnicity != nil && *input.Ethnicity != "" {
		if *input.Ethnicity == models.EthnicityFilterEnumUnknown {
			query = query.Where("performers.ethnicity IS NULL")
		} else {
			query = query.Where(sq.Eq{"performers.ethnicity": input.Ethnicity.String()})
		}
	}

	// Filter by favorite status
	if input.IsFavorite != nil {
		if *input.IsFavorite {
			query = query.
				Join("performer_favorites F ON performers.id = F.performer_id").
				Where(sq.Eq{"F.user_id": userID})
		} else {
			query = query.
				LeftJoin("performer_favorites F ON performers.id = F.performer_id AND F.user_id = ?", userID).
				Where("F.performer_id IS NULL")
		}
	}

	// Filter by performed with
	if input.PerformedWith != nil {
		subquery := `
			performers.id IN (
				SELECT SP.performer_id FROM scene_performers SP
				JOIN scene_performers SPP ON SP.scene_id = SPP.scene_id
				WHERE SPP.performer_id = ? AND SP.performer_id != ?
				GROUP BY SP.performer_id
			)`
		query = query.Where(sq.Expr(subquery, input.PerformedWith, input.PerformedWith))
	}

	// String criteria
	if input.Disambiguation != nil {
		query = queryhelper.ApplyStringCriterion(query, "disambiguation", input.Disambiguation)
	}
	if input.Country != nil {
		query = queryhelper.ApplyStringCriterion(query, "country", input.Country)
	}

	// Filter by cup size
	if input.CupSize != nil {
		query = applyCupSizeCriterion(query, "performers.cup_size", input.CupSize)
	}

	// Filter by eye color
	if input.EyeColor != nil {
		var value *string
		if input.EyeColor.Value != nil {
			value = enumCriterionStringValue(input.EyeColor.Value)
		}
		query = queryhelper.ApplyStringValueCriterion(query, "performers.eye_color", value, input.EyeColor.Modifier)
	}

	// Filter by hair color
	if input.HairColor != nil {
		var value *string
		if input.HairColor.Value != nil {
			value = enumCriterionStringValue(input.HairColor.Value)
		}
		query = queryhelper.ApplyStringValueCriterion(query, "performers.hair_color", value, input.HairColor.Modifier)
	}

	// Filter by breast type
	if input.BreastType != nil {
		var value *string
		if input.BreastType.Value != nil {
			value = enumCriterionStringValue(input.BreastType.Value)
		}
		query = queryhelper.ApplyStringValueCriterion(query, "performers.breast_type", value, input.BreastType.Modifier)
	}

	// Only non-deleted performers. Inlined to ensure correct index is used.
	query = query.Where("deleted = false")

	return query, nil
}

func enumCriterionStringValue(value interface{ String() string }) *string {
	str := value.String()
	return &str
}

func applyCupSizeCriterion(query sq.SelectBuilder, field string, criterion *models.StringCriterionInput) sq.SelectBuilder {
	normalizedField := normalizedCupSizeExpression(field)
	normalizedValue := normalizeCupSizeValue(criterion.Value)

	switch criterion.Modifier {
	case models.CriterionModifierEquals:
		return query.Where(sq.Expr(normalizedField+" = ?", normalizedValue))
	case models.CriterionModifierNotEquals:
		return query.Where(sq.Expr(normalizedField+" <> ?", normalizedValue))
	case models.CriterionModifierGreaterThan:
		return query.Where(sq.Expr(cupSizeOrderExpression(field)+" > ?", swapCupSizeASeries(normalizedValue)))
	case models.CriterionModifierLessThan:
		return query.Where(sq.Expr(cupSizeOrderExpression(field)+" < ?", swapCupSizeASeries(normalizedValue)))
	case models.CriterionModifierIsNull:
		return query.Where(field + " IS NULL")
	case models.CriterionModifierNotNull:
		return query.Where(field + " IS NOT NULL")
	default:
		return query
	}
}

func normalizeCupSizeValue(value string) string {
	return strings.ToUpper(strings.TrimSpace(value))
}

func normalizedCupSizeExpression(field string) string {
	return fmt.Sprintf("UPPER(TRIM(%s))", field)
}

// Cup sizes order alphabetically except the A-series, where repetition means
// smaller (AAA < AA < A). Swapping A and AAA corrects the order.
func swapCupSizeASeries(value string) string {
	switch value {
	case "A":
		return "AAA"
	case "AAA":
		return "A"
	default:
		return value
	}
}

func cupSizeOrderExpression(field string) string {
	normalizedField := normalizedCupSizeExpression(field)
	return fmt.Sprintf(`(CASE %s WHEN 'AAA' THEN 'A' WHEN 'A' THEN 'AAA' ELSE %s END) COLLATE "C"`, normalizedField, normalizedField)
}

func (s *Performer) applyPerformerSort(query sq.SelectBuilder, input models.PerformerQueryInput) sq.SelectBuilder {
	sortField := "name"
	sortDir := "ASC"
	if input.Direction != "" {
		sortDir = strings.ToUpper(input.Direction.String())
	}

	needsStudioJoin := input.StudioID != nil

	switch input.Sort {
	case models.PerformerSortEnumDebut:
		if !needsStudioJoin {
			query = query.LeftJoin(`(
				SELECT performer_id, MIN(date) as debut
				FROM scene_performers
				JOIN scenes ON scene_id = id
				GROUP BY performer_id
			) D ON performers.id = D.performer_id`)
		}
		query = query.OrderBy(fmt.Sprintf("debut %s NULLS LAST, name %s", sortDir, sortDir))
	case models.PerformerSortEnumLastScene:
		if !needsStudioJoin {
			query = query.LeftJoin(`(
				SELECT performer_id, MAX(date) as last_scene
				FROM scene_performers
				JOIN scenes ON scene_id = id
				GROUP BY performer_id
			) D ON performers.id = D.performer_id`)
		}
		query = query.OrderBy(fmt.Sprintf("last_scene %s NULLS LAST, name %s", sortDir, sortDir))
	case models.PerformerSortEnumSharedSceneCount:
		if input.PerformedWith != nil {
			query = query.LeftJoin(`(
				SELECT SP.performer_id, COUNT(*) as shared_scene_count
				FROM scene_performers SP
				JOIN scene_performers SPP ON SPP.scene_id = SP.scene_id AND SPP.performer_id = ?
				JOIN scenes ON scenes.id = SP.scene_id AND scenes.deleted = false
				GROUP BY SP.performer_id
			) SS ON performers.id = SS.performer_id`, input.PerformedWith)
			query = query.OrderBy(fmt.Sprintf("COALESCE(shared_scene_count, 0) %s, name %s", sortDir, sortDir))
			break
		}
		fallthrough
	case models.PerformerSortEnumSceneCount:
		if !needsStudioJoin {
			query = query.LeftJoin(`(
				SELECT performer_id, COUNT(*) as scene_count
				FROM scene_performers
				GROUP BY performer_id
			) D ON performers.id = D.performer_id`)
		}
		query = query.OrderBy(fmt.Sprintf("COALESCE(scene_count, 0) %s, name %s", sortDir, sortDir))
	case models.PerformerSortEnumPopularity:
		query = query.LeftJoin("performer_popularity_all_time ON performers.id = performer_popularity_all_time.performer_id")
		query = query.OrderBy(fmt.Sprintf("COALESCE(performer_popularity_all_time.user_count, 0) %s, name %s", sortDir, sortDir))
	case models.PerformerSortEnumBirthdate, models.PerformerSortEnumDeathdate, models.PerformerSortEnumCareerStartYear:
		query = query.OrderBy(fmt.Sprintf("performers.%s %s NULLS LAST", strings.ToLower(input.Sort.String()), sortDir))
	default:
		if input.Sort != "" {
			sortField = strings.ToLower(input.Sort.String())
		}
		query = query.OrderBy(fmt.Sprintf("%s %s", sortField, sortDir))
	}

	// A unique final key keeps tied rows in the same order across pages.
	return query.OrderBy("performers.id " + sortDir)
}
