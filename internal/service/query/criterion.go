package query

import (
	"fmt"

	sq "github.com/Masterminds/squirrel"
	"github.com/gofrs/uuid"

	"github.com/stashapp/stash-box/internal/models"
)

// ApplyMultiIDCriterion applies multi-ID criterion (includes/includes_all/excludes)
// Modifies the query pointer in place
// tableName: the main table name (e.g., "scenes")
// joinTable: the join table name (e.g., "scene_performers")
// fkColumn: the foreign key column in the join table referencing the main table (e.g., "scene_id")
// joinField: the field in the join table to filter on (e.g., "performer_id")
func ApplyMultiIDCriterion(query *sq.SelectBuilder, tableName, joinTable, fkColumn, joinField string, criterion *models.MultiIDCriterionInput) error {
	// The join tables are unique on (fk, field), so the Having count below is a
	// count of distinct ids. A repeated id would raise the target without
	// matching another row, and the criterion would match nothing.
	values := make([]uuid.UUID, 0, len(criterion.Value))
	seen := make(map[uuid.UUID]struct{}, len(criterion.Value))
	for _, id := range criterion.Value {
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		values = append(values, id)
	}

	// For a single value, "includes all" is identical to "includes" — collapse
	// here so the Includes branch handles both.
	mod := criterion.Modifier
	if mod == models.CriterionModifierIncludesAll && len(values) == 1 {
		mod = models.CriterionModifierIncludes
	}

	switch mod {
	case models.CriterionModifierIncludes:
		// Semi-join — naturally deduplicating regardless of len, no DISTINCT needed.
		subquery := sq.Select("1").
			From(joinTable).
			Where(sq.Eq{joinField: values}).
			Where(sq.Expr(fmt.Sprintf("%s.%s = %s.id", joinTable, fkColumn, tableName)))
		*query = query.Where(sq.Expr("EXISTS (?)", subquery))
	case models.CriterionModifierIncludesAll:
		// len > 1 only; "match all of these" has no semi-join equivalent.
		subquery := sq.Select(fkColumn).
			From(joinTable).
			Where(sq.Eq{joinField: values}).
			GroupBy(fkColumn).
			Having(sq.Eq{"COUNT(*)": len(values)})
		*query = query.JoinClause(sq.Expr(fmt.Sprintf("INNER JOIN (?) AS %s_filter ON %s.id = %s_filter.%s", joinTable, tableName, joinTable, fkColumn), subquery))
	case models.CriterionModifierExcludes:
		subquery := sq.Select("1").
			From(joinTable).
			Where(sq.Eq{joinField: values}).
			Where(sq.Expr(fmt.Sprintf("%s.%s = %s.id", joinTable, fkColumn, tableName)))
		*query = query.Where(sq.Expr("NOT EXISTS (?)", subquery))
	default:
		return fmt.Errorf("unsupported modifier %s for %s.%s", criterion.Modifier, joinTable, joinField)
	}
	return nil
}

// ApplyIDCriterion applies ID criterion for a direct column (equals, not equals, includes, excludes, is null, not null)
// Returns the modified query
func ApplyIDCriterion(query sq.SelectBuilder, field string, criterion *models.IDCriterionInput) sq.SelectBuilder {
	switch criterion.Modifier {
	case models.CriterionModifierEquals:
		if len(criterion.Value) > 0 {
			return query.Where(sq.Eq{field: criterion.Value[0]})
		}
		return query
	case models.CriterionModifierNotEquals:
		if len(criterion.Value) > 0 {
			return query.Where(sq.NotEq{field: criterion.Value[0]})
		}
		return query
	case models.CriterionModifierIncludes:
		return query.Where(sq.Eq{field: criterion.Value})
	case models.CriterionModifierExcludes:
		return query.Where(sq.Or{sq.Expr(field + " IS NULL"), sq.NotEq{field: criterion.Value}})
	case models.CriterionModifierIsNull:
		return query.Where(field + " IS NULL")
	case models.CriterionModifierNotNull:
		return query.Where(field + " IS NOT NULL")
	default:
		return query
	}
}

// ApplyIntCriterion applies integer criterion (equals, not equals, greater than, less than, is null, not null)
// Returns the modified query
func ApplyIntCriterion(query sq.SelectBuilder, field string, criterion *models.IntCriterionInput) sq.SelectBuilder {
	switch criterion.Modifier {
	case models.CriterionModifierEquals:
		return query.Where(sq.Eq{field: criterion.Value})
	case models.CriterionModifierNotEquals:
		return query.Where(sq.NotEq{field: criterion.Value})
	case models.CriterionModifierGreaterThan:
		return query.Where(sq.Gt{field: criterion.Value})
	case models.CriterionModifierLessThan:
		return query.Where(sq.Lt{field: criterion.Value})
	case models.CriterionModifierIsNull:
		return query.Where(field + " IS NULL")
	case models.CriterionModifierNotNull:
		return query.Where(field + " IS NOT NULL")
	default:
		return query
	}
}

// ApplyStringCriterion applies string criterion (equals, not equals, includes, is null, not null)
// Returns the modified query
func ApplyStringCriterion(query sq.SelectBuilder, field string, criterion *models.StringCriterionInput) sq.SelectBuilder {
	value := criterion.Value
	return ApplyStringValueCriterion(query, field, &value, criterion.Modifier)
}

// ApplyStringValueCriterion applies string criterion using a nullable string value and modifier.
// Returns the modified query.
func ApplyStringValueCriterion(query sq.SelectBuilder, field string, value *string, modifier models.CriterionModifier) sq.SelectBuilder {
	switch modifier {
	case models.CriterionModifierEquals:
		if value != nil {
			return query.Where(sq.Eq{field: *value})
		}
		return query
	case models.CriterionModifierNotEquals:
		if value != nil {
			return query.Where(sq.NotEq{field: *value})
		}
		return query
	case models.CriterionModifierIncludes:
		if value != nil {
			return query.Where(sq.ILike{field: "%" + *value + "%"})
		}
		return query
	case models.CriterionModifierIsNull:
		return query.Where(field + " IS NULL")
	case models.CriterionModifierNotNull:
		return query.Where(field + " IS NOT NULL")
	default:
		return query
	}
}

// ApplyDateCriterion compares dates at their shared precision. A partial date
// represents its entire year or month: overlapping periods match EQUALS, while
// LESS_THAN and GREATER_THAN only match periods that are definitely before or after.
func ApplyDateCriterion(query sq.SelectBuilder, field string, criterion *models.DateCriterionInput) (sq.SelectBuilder, error) {
	if criterion == nil {
		return query, nil
	}

	var operator string
	switch criterion.Modifier {
	case models.CriterionModifierEquals:
		operator = "="
	case models.CriterionModifierNotEquals:
		operator = "<>"
	case models.CriterionModifierGreaterThan:
		operator = ">"
	case models.CriterionModifierLessThan:
		operator = "<"
	case models.CriterionModifierIsNull:
		return query.Where(field + " IS NULL"), nil
	case models.CriterionModifierNotNull:
		return query.Where(field + " IS NOT NULL"), nil
	default:
		return query, nil
	}

	if err := models.ValidateFuzzyString(&criterion.Value); err != nil {
		return query, fmt.Errorf("%s: %w", field, err)
	}

	// Truncate both operands to the shorter date's precision. This preserves
	// chronological ordering without inventing a month or day for partial dates.
	return query.Where(sq.Expr(
		fmt.Sprintf("LEFT(%s, LENGTH(?)) %s LEFT(?, LENGTH(%s))", field, operator, field),
		criterion.Value, criterion.Value,
	)), nil
}
