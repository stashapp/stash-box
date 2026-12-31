//go:build integration

package api_test

import (
	"github.com/gofrs/uuid"
)

type fieldComparator struct {
	r *testRunner
}

func (c *fieldComparator) strPtrStrPtr(expected *string, actual *string, field string) {
	c.r.t.Helper()
	if expected == actual {
		return
	}

	if expected == nil || actual == nil || *expected != *actual {
		c.r.fieldMismatch(expected, actual, field)
	}
}

func (c *fieldComparator) intPtrIntPtr(expected *int, actual *int, field string) {
	c.r.t.Helper()
	if expected == actual {
		return
	}

	if expected == nil || actual == nil || *expected != *actual {
		c.r.fieldMismatch(expected, actual, field)
	}
}

func (c *fieldComparator) uuidPtrUUIDPtr(expected *uuid.UUID, actual *uuid.UUID, field string) {
	c.r.t.Helper()
	if expected == actual {
		return
	}

	if expected == nil || actual == nil || *expected != *actual {
		c.r.fieldMismatch(expected, actual, field)
	}
}

func (c *fieldComparator) uuidPtrNullUUID(expected *uuid.UUID, actual uuid.NullUUID, field string) {
	c.r.t.Helper()
	if expected == nil && !actual.Valid {
		return
	}

	if expected == nil || !actual.Valid || *expected != actual.UUID {
		c.r.fieldMismatch(expected, actual.UUID, field)
	}
}
