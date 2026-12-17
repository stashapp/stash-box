package query

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDateBounds(t *testing.T) {
	for _, tc := range []struct {
		value    string
		end      string
		prefixes []string
	}{
		{"1990", "1990-12-31", nil},
		{"1900-02", "1900-02-28", []string{"1900"}},
		{"2000-02", "2000-02-29", []string{"2000"}},
		{"2000-02-29", "2000-02-29", []string{"2000", "2000-02"}},
		{"2024-04", "2024-04-30", []string{"2024"}},
		{"9999-12", "9999-12-31", []string{"9999"}},
	} {
		t.Run(tc.value, func(t *testing.T) {
			end, prefixes, err := dateBounds(tc.value)
			require.NoError(t, err)
			require.Equal(t, tc.end, end)
			require.Equal(t, tc.prefixes, prefixes)
		})
	}
}
