package performer

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const moscowItem = `{
 "labels":{"en":{"value":"Moscow"}},
 "lastrevid":2400000000,
 "claims":{
  "P17":[
   {"rank":"normal","mainsnak":{"datavalue":{"value":{"id":"Q15180"}}},"qualifiers":{
    "P580":[{"datavalue":{"value":{"time":"+1922-12-30T00:00:00Z","precision":11,"calendarmodel":"http://www.wikidata.org/entity/Q1985727"}}}],
    "P582":[{"datavalue":{"value":{"time":"+1991-12-26T00:00:00Z","precision":11,"calendarmodel":"http://www.wikidata.org/entity/Q1985727"}}}],
    "P1480":[{"datavalue":{"value":{"id":"Q5727902"}}}]
   }},
   {"rank":"preferred","mainsnak":{"datavalue":{"value":{"id":"Q159"}}},"qualifiers":{
    "P580":[{"datavalue":{"value":{"time":"+1991-12-26T00:00:00Z","precision":11,"calendarmodel":"http://www.wikidata.org/entity/Q1985727"}}}]
   }},
   {"rank":"deprecated","mainsnak":{"datavalue":{"value":{"id":"Q30"}}}}
  ],
  "P856":[{"rank":"normal","mainsnak":{"datavalue":{"value":"https://www.mos.ru/"}}}]
 }
}`

func TestWikidataHistoricalCountryClaims(t *testing.T) {
	var moscow wikidataItem
	require.NoError(t, json.Unmarshal([]byte(moscowItem), &moscow))
	parents := moscow.parents()
	require.Len(t, parents, 2)
	require.Equal(t, "Q15180", parents[0].qid)
	require.True(t, parents[0].isCountry)
	require.Equal(t, "1922-12-30", *parents[0].from)
	require.Equal(t, "1991-12-26", *parents[0].until)
	require.Equal(t, "Q159", parents[1].qid)
	require.Nil(t, parents[1].until)
}

func TestWikidataCoarseDateBounds(t *testing.T) {
	year := wikidataDate{Time: "+1991-00-00T00:00:00Z", Precision: 9, CalendarModel: "http://www.wikidata.org/entity/Q1985727"}
	start, ok := year.dateBound(true)
	require.True(t, ok)
	require.Equal(t, "1992-01-01", start)
	end, ok := year.dateBound(false)
	require.True(t, ok)
	require.Equal(t, "1991-01-01", end)
}

func TestWikidataRetryAfter(t *testing.T) {
	require.Equal(t, 120*time.Second, retryAfter("120"))
	require.Zero(t, retryAfter("invalid"))
	require.Greater(t, retryAfter(time.Now().UTC().Add(2*time.Minute).Format(http.TimeFormat)), time.Minute)
}
