//go:build integration

package api_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stashapp/stash-box/internal/config"
	"github.com/stashapp/stash-box/internal/models"

	"github.com/99designs/gqlgen/client"
	"github.com/gofrs/uuid"
	"github.com/stashapp/stash-box/internal/api"
	dbtest "github.com/stashapp/stash-box/internal/database/testutil"
	"github.com/stretchr/testify/require"
)

func TestMissingMutationRecords(t *testing.T) {
	s := asAdmin(t)
	id := uuid.Must(uuid.NewV4()).String()
	for _, tc := range []struct{ field, want string }{
		{`newUser(input:{email:"notfound@example.com",invite_key:$id})`, "invalid invite key"},
		{`changePassword(input:{reset_key:$id,new_password:"TestPassword#2024"})`, "invalid or expired password reset key"},
		{`validateChangeEmail(token:$id,email:"notfound@example.com")`, "invalid or expired email change token"},
		{`confirmChangeEmail(token:$id)`, "invalid or expired email change token"},
		{`rescindInviteCode(code:$id)`, "invalid invite key"},
		{`grantInvite(input:{user_id:$id,amount:1})`, "user not found"},
		{`editComment(input:{id:$id,comment:"test"}){id}`, "edit not found"},
		{`cancelEdit(input:{id:$id}){id}`, "edit not found"},
		{`updateEditComment(input:{id:$id,comment:"test"}){id}`, "comment not found"},
		{`destroyDraft(id:$id)`, "draft not found"},
		{`studioUpdate(input:{id:$id}){id}`, "studio not found"},
		{`sceneUpdate(input:{id:$id}){id}`, "scene not found"},
		{`siteUpdate(input:{id:$id,name:"test",valid_types:[],highlighted:false}){id}`, "site not found"},
		{`tagUpdate(input:{id:$id}){id}`, "tag not found"},
		{`performerUpdate(input:{id:$id,name:"test"}){id}`, "performer not found"},
	} {
		name, _, _ := strings.Cut(tc.field, "(")
		t.Run(name, func(t *testing.T) {
			var result map[string]any
			err := s.client.Post("mutation($id:ID!){"+tc.field+"}", &result, client.Var("id", id))
			require.ErrorContains(t, err, tc.want)
			require.NotContains(t, err.Error(), "no rows")
		})
	}
}

func TestMissingTagMergeSource(t *testing.T) {
	s := asAdmin(t)
	target, err := s.createTestTag(nil)
	require.NoError(t, err)
	source := uuid.Must(uuid.NewV4()).String()
	var result map[string]any
	err = s.client.Post(`mutation($id: ID!, $source: ID!) {
        tagEdit(input: {edit: {id: $id, operation: MERGE, merge_source_ids: [$source]}, details: {}}) { id }
    }`, &result, client.Var("id", target.UUID().String()), client.Var("source", source))
	require.ErrorContains(t, err, "entity not found: source tag "+source)
}

func TestLoginInvalidCredentials(t *testing.T) {
	api.InitializeSession()
	login := api.LoginHandler(*dbtest.Factory())
	for _, name := range []string{userDB.admin.Name, "nonexistent-login"} {
		body := url.Values{"username": {name}, "password": {"wrong"}}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/login", strings.NewReader(body.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		login(w, req)
		require.Equal(t, http.StatusUnauthorized, w.Code)
		require.Equal(t, "access denied\n", w.Body.String())
	}
}

func TestPrivateRecordsLookMissing(t *testing.T) {
	owner, other := asAdmin(t), asEdit(t)
	draft, err := owner.client.submitPerformerDraft(models.PerformerDraftInput{Name: "Private draft"})
	require.NoError(t, err)
	require.NotNil(t, draft.UUID())
	missing := uuid.Must(uuid.NewV4())
	for _, id := range []uuid.UUID{*draft.UUID(), missing} {
		_, err := other.client.destroyDraft(id)
		require.ErrorContains(t, err, "draft not found")
	}
	deleted, err := owner.client.destroyDraft(*draft.UUID())
	require.NoError(t, err)
	require.True(t, deleted)

	code, err := owner.resolver.Mutation().GenerateInviteCode(owner.ctx)
	require.NoError(t, err)
	for _, id := range []uuid.UUID{*code, missing} {
		var resp struct{ RescindInviteCode bool }
		err := other.client.Post(`mutation($id:ID!){rescindInviteCode(code:$id)}`, &resp, client.Var("id", id.String()))
		require.ErrorContains(t, err, "invalid invite key")
	}
	_, err = owner.resolver.Mutation().RescindInviteCode(owner.ctx, *code)
	require.NoError(t, err)
}

func TestVerifiedSignupPrivacy(t *testing.T) {
	var sent atomic.Int32
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	startMailServer(t, func() {
		select {
		case <-release:
		case <-time.After(5 * time.Second):
			t.Error("signup waited for SMTP")
		}
		sent.Add(1)
	})
	config.C.HostURL = "https://example.com"
	config.C.RequireActivation = true
	config.C.RequireInvite = true
	wait := dbtest.Factory().User().WaitForRegistrations
	t.Cleanup(wait)
	t.Cleanup(unblock)
	admin := asAdmin(t)
	signup := func(email string, id uuid.UUID) error {
		t.Helper()
		var resp struct{ NewUser *string }
		err := admin.client.Post(`mutation($email:String!,$id:ID!){newUser(input:{email:$email,invite_key:$id})}`, &resp, client.Var("email", email), client.Var("id", id.String()))
		require.Nil(t, resp.NewUser)
		return err
	}
	newCode := func() uuid.UUID {
		t.Helper()
		key, err := admin.resolver.Mutation().GenerateInviteCode(admin.ctx)
		require.NoError(t, err)
		return *key
	}
	address := "verified-signup@example.com"
	expired, err := admin.resolver.Mutation().GenerateInviteCodes(admin.ctx, &models.GenerateInviteCodeInput{TTL: new(-60)})
	require.NoError(t, err)
	require.Len(t, expired, 1)
	unknown := uuid.Must(uuid.NewV4())
	for _, email := range []string{userDB.admin.Email, address} {
		require.ErrorContains(t, signup(email, unknown), "invalid invite key")
		require.ErrorContains(t, signup(email, expired[0]), "invite key expired")
	}
	active, err := admin.resolver.Mutation().GenerateInviteCodes(admin.ctx, &models.GenerateInviteCodeInput{TTL: new(300), Uses: new(1)})
	require.NoError(t, err)
	require.Len(t, active, 1)
	key := active[0]
	listed, err := dbtest.Factory().UserToken().FindActiveInviteKeysForUser(admin.ctx, userDB.admin.ID)
	require.NoError(t, err)
	var ids []uuid.UUID
	for _, invite := range listed {
		ids = append(ids, invite.ID)
	}
	require.Contains(t, ids, key)
	require.NotContains(t, ids, expired[0])
	require.NoError(t, signup(address, key))
	unblock()
	wait()
	require.EqualValues(t, 1, sent.Load())
	for _, email := range []string{userDB.admin.Email, address} {
		require.ErrorContains(t, signup(email, key), "invite key already used")
		require.NoError(t, signup(email, newCode()))
		wait()
	}
	require.EqualValues(t, 1, sent.Load())
}
