//go:build integration

package api_test

import (
	"reflect"
	"strings"

	"github.com/99designs/gqlgen/client"
	"github.com/gofrs/uuid"

	"github.com/stashapp/stash-box/internal/models"
)

type idObject struct {
	ID string `json:"id"`
}

type performerAppearance struct {
	Performer *idObject `json:"performer"`
	// Performing as alias
	As *string `json:"as"`
}

type fingerprint struct {
	Hash         string                      `json:"hash"`
	Algorithm    models.FingerprintAlgorithm `json:"algorithm"`
	Duration     int                         `json:"duration"`
	Submissions  int                         `json:"submissions"`
	Reports      int                         `json:"reports"`
	UserReported bool                        `json:"user_reported"`
	Created      string                      `json:"created"`
	Updated      string                      `json:"updated"`
}

// FingerprintHash returns the Hash as a models.FingerprintHash
func (f fingerprint) FingerprintHash() models.FingerprintHash {
	h, _ := models.UnmarshalFingerprintHash(f.Hash)
	return h
}

type siteURL struct {
	Site *idObject `json:"site"`
	URL  string    `json:"url"`
}

type sceneOutput struct {
	ID             string                `json:"id"`
	Title          *string               `json:"title"`
	Details        *string               `json:"details"`
	Date           *string               `json:"release_date"`
	ProductionDate *string               `json:"production_date"`
	Urls           []siteURL             `json:"urls"`
	Studio         *idObject             `json:"studio"`
	Tags           []idObject            `json:"tags"`
	Images         []idObject            `json:"images"`
	Performers     []performerAppearance `json:"performers"`
	Fingerprints   []fingerprint         `json:"fingerprints"`
	Duration       *int                  `json:"duration"`
	Director       *string               `json:"director"`
	Code           *string               `json:"code"`
	Deleted        bool                  `json:"deleted"`
}

func (s sceneOutput) UUID() uuid.UUID {
	return uuid.FromStringOrNil(s.ID)
}

type queryScenesResultType struct {
	Count  int           `json:"count"`
	Scenes []sceneOutput `json:"scenes"`
}

type measurements struct {
	CupSize  *string `json:"cup_size"`
	BandSize *int    `json:"band_size"`
	Waist    *int    `json:"waist"`
	Hip      *int    `json:"hip"`
}

type performerOutput struct {
	ID              string        `json:"id"`
	Name            string        `json:"name"`
	Disambiguation  *string       `json:"disambiguation"`
	Gender          *string       `json:"gender"`
	Birthdate       *string       `json:"birth_date"`
	Deathdate       *string       `json:"death_date"`
	Ethnicity       *string       `json:"ethnicity"`
	Country         *string       `json:"country"`
	EyeColor        *string       `json:"eye_color"`
	HairColor       *string       `json:"hair_color"`
	Height          *int          `json:"height"`
	Measurements    *measurements `json:"measurements"`
	BreastType      *string       `json:"breast_type"`
	CareerStartYear *int          `json:"career_start_year"`
	CareerEndYear   *int          `json:"career_end_year"`
}

func (p performerOutput) UUID() uuid.UUID {
	return uuid.FromStringOrNil(p.ID)
}

type studioOutput struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Urls         []siteURL  `json:"urls"`
	Parent       *idObject  `json:"parent"`
	ChildStudios []idObject `json:"child_studios"`
	Images       []idObject `json:"images"`
	Deleted      bool       `json:"deleted"`
}

func (s studioOutput) UUID() uuid.UUID {
	return uuid.FromStringOrNil(s.ID)
}

type tagOutput struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description *string    `json:"description"`
	Aliases     []string   `json:"aliases"`
	Deleted     bool       `json:"deleted"`
	Edits       []idObject `json:"edits"`
	Category    *idObject  `json:"category"`
}

func (t tagOutput) UUID() uuid.UUID {
	return uuid.FromStringOrNil(t.ID)
}

type imageTypeOutput struct {
	Key       models.ImageTypeEnum `json:"key"`
	SortOrder int                  `json:"sort_order"`
}

type imageTypeGroupOutput struct {
	Key       models.ImageTypeGroupEnum `json:"key"`
	SortOrder int                       `json:"sort_order"`
	Types     []imageTypeOutput         `json:"types"`
}

type siteOutput struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description *string  `json:"description"`
	URL         *string  `json:"url"`
	Regex       *string  `json:"regex"`
	ValidTypes  []string `json:"valid_types"`
}

func (s siteOutput) UUID() uuid.UUID {
	return uuid.FromStringOrNil(s.ID)
}

type querySitesResultType struct {
	Sites []siteOutput `json:"sites"`
}

type queryPerformersResultType struct {
	Count      int               `json:"count"`
	Performers []performerOutput `json:"performers"`
}

type queryStudiosResultType struct {
	Count   int            `json:"count"`
	Studios []studioOutput `json:"studios"`
}

type queryTagsResultType struct {
	Count int         `json:"count"`
	Tags  []tagOutput `json:"tags"`
}

type tagCategoryOutput struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
}

func (tc tagCategoryOutput) UUID() uuid.UUID {
	return uuid.FromStringOrNil(tc.ID)
}

type queryTagCategoriesResultType struct {
	Count         int                 `json:"count"`
	TagCategories []tagCategoryOutput `json:"tag_categories"`
}

type siteCategoryOutput struct {
	ID          int     `json:"id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	SortOrder   int     `json:"sort_order"`
}

type querySiteCategoriesResultType struct {
	Count          int                  `json:"count"`
	SiteCategories []siteCategoryOutput `json:"site_categories"`
}

type userOutput struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (u userOutput) UUID() uuid.UUID {
	return uuid.FromStringOrNil(u.ID)
}

type draftSubmissionStatusOutput struct {
	ID *string `json:"id"`
}

func (d draftSubmissionStatusOutput) UUID() *uuid.UUID {
	if d.ID == nil {
		return nil
	}
	id := uuid.FromStringOrNil(*d.ID)
	return &id
}

type draftEntityOutput struct {
	Name string  `json:"name"`
	ID   *string `json:"id"`
}

type draftFingerprintOutput struct {
	Hash      string `json:"hash"`
	Algorithm string `json:"algorithm"`
	Duration  int    `json:"duration"`
}

type sceneDraftOutput struct {
	ID           *string                  `json:"id"`
	Title        *string                  `json:"title"`
	Code         *string                  `json:"code"`
	Details      *string                  `json:"details"`
	Director     *string                  `json:"director"`
	URLs         []string                 `json:"urls"`
	Date         *string                  `json:"date"`
	Studio       *draftEntityOutput       `json:"studio"`
	Performers   []draftEntityOutput      `json:"performers"`
	Tags         []draftEntityOutput      `json:"tags"`
	Fingerprints []draftFingerprintOutput `json:"fingerprints"`
}

type performerDraftOutput struct {
	ID              *string  `json:"id"`
	Name            string   `json:"name"`
	Disambiguation  *string  `json:"disambiguation"`
	Aliases         *string  `json:"aliases"`
	Gender          *string  `json:"gender"`
	Birthdate       *string  `json:"birthdate"`
	Deathdate       *string  `json:"deathdate"`
	Urls            []string `json:"urls"`
	Ethnicity       *string  `json:"ethnicity"`
	Country         *string  `json:"country"`
	EyeColor        *string  `json:"eye_color"`
	HairColor       *string  `json:"hair_color"`
	Height          *string  `json:"height"`
	Measurements    *string  `json:"measurements"`
	BreastType      *string  `json:"breast_type"`
	Tattoos         *string  `json:"tattoos"`
	Piercings       *string  `json:"piercings"`
	CareerStartYear *int     `json:"career_start_year"`
	CareerEndYear   *int     `json:"career_end_year"`
}

type draftOutput struct {
	ID      string `json:"id"`
	Created string `json:"created"`
	Expires string `json:"expires"`
	Data    any    `json:"data"`
}

func (d draftOutput) UUID() uuid.UUID {
	return uuid.FromStringOrNil(d.ID)
}

type notificationOutput struct {
	Created string `json:"created"`
	Read    bool   `json:"read"`
}

type queryNotificationsResultType struct {
	Count         int                  `json:"count"`
	Notifications []notificationOutput `json:"notifications"`
}

func makeFragment(t reflect.Type) string {
	ret := strings.Builder{}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		v := f.Tag.Get("json")
		if i > 0 {
			v = "\n" + v
		}

		ft := f.Type
		if ft.Kind() == reflect.Slice {
			ft = ft.Elem()
		}
		if ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}

		if ft.Kind() == reflect.Struct {
			v = v + " {\n" + makeFragment(ft) + "\n}"
		}

		ret.WriteString(v)
	}

	return ret.String()
}

type graphqlClient struct {
	*client.Client
}

type entityChange struct {
	ID         string  `json:"id"`
	UpdatedAt  string  `json:"updated_at"`
	Deleted    bool    `json:"deleted"`
	RedirectTo *string `json:"redirect_to"`
}

// changelog queries one of the *Changelog feeds. field is the query name, e.g.
// "sceneChangelog". afterID/limit may be nil to send null.
func (c *graphqlClient) changelog(field, since string, afterID *uuid.UUID, limit *int) ([]entityChange, error) {
	q := `
	query Changelog($since: Time!, $after_id: ID, $limit: Int) {
		` + field + `(since: $since, after_id: $after_id, limit: $limit) {
			id
			updated_at
			deleted
			redirect_to
		}
	}`

	var resp map[string][]entityChange
	if err := c.Post(q, &resp,
		client.Var("since", since),
		client.Var("after_id", afterID),
		client.Var("limit", limit),
	); err != nil {
		return nil, err
	}

	return resp[field], nil
}

func (c *graphqlClient) createScene(input models.SceneCreateInput) (*sceneOutput, error) {
	q := `
	mutation SceneCreate($input: SceneCreateInput!) {
		sceneCreate(input: $input) {
			` + makeFragment(reflect.TypeFor[sceneOutput]()) + `
		}
	}`

	var resp struct {
		SceneCreate *sceneOutput
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return nil, err
	}

	return resp.SceneCreate, nil
}

func (c *graphqlClient) findScene(id uuid.UUID) (*sceneOutput, error) {
	q := `
	query FindScene($id: ID!) {
		findScene(id: $id) {
			` + makeFragment(reflect.TypeFor[sceneOutput]()) + `
		}
	}`

	var resp struct {
		FindScene *sceneOutput
	}
	if err := c.Post(q, &resp, client.Var("id", id)); err != nil {
		return nil, err
	}

	return resp.FindScene, nil
}

func (c *graphqlClient) findScenesBySceneFingerprints(sceneFingerprints [][]models.FingerprintQueryInput) ([][]*sceneOutput, error) {
	q := `
	query FindScenesBySceneFingerprints($input: [[FingerprintQueryInput!]!]!) {
		findScenesBySceneFingerprints(fingerprints: $input) {
			` + makeFragment(reflect.TypeFor[sceneOutput]()) + `
		}
	}`

	var resp struct {
		FindScenesBySceneFingerprints [][]*sceneOutput
	}
	if err := c.Post(q, &resp, client.Var("input", sceneFingerprints)); err != nil {
		return nil, err
	}

	return resp.FindScenesBySceneFingerprints, nil
}

func (c *graphqlClient) queryScenes(input models.SceneQueryInput) (*queryScenesResultType, error) {
	q := `
	query QueryScenes($input: SceneQueryInput!) {
		queryScenes(input: $input) {
			` + makeFragment(reflect.TypeFor[queryScenesResultType]()) + `
		}
	}`

	var resp struct {
		QueryScenes *queryScenesResultType
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return nil, err
	}

	return resp.QueryScenes, nil
}

func (c *graphqlClient) updateScene(updateInput models.SceneUpdateInput) (*sceneOutput, error) {
	q := `
	mutation SceneUpdate($input: SceneUpdateInput!) {
		sceneUpdate(input: $input) {
			` + makeFragment(reflect.TypeFor[sceneOutput]()) + `
		}
	}`

	var resp struct {
		SceneUpdate *sceneOutput
	}
	if err := c.Post(q, &resp, client.Var("input", updateInput)); err != nil {
		return nil, err
	}

	return resp.SceneUpdate, nil
}

func (c *graphqlClient) destroyScene(input models.SceneDestroyInput) (bool, error) {
	q := `
	mutation SceneDestroy($input: SceneDestroyInput!) {
		sceneDestroy(input: $input)
	}`

	var resp struct {
		SceneDestroy bool
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return false, err
	}

	return resp.SceneDestroy, nil
}

func (c *graphqlClient) submitFingerprint(input models.FingerprintSubmission) (bool, error) {
	q := `
	mutation SubmitFingerprint($input: FingerprintSubmission!) {
		submitFingerprint(input: $input)
	}`

	var resp struct {
		SubmitFingerprint bool
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return false, err
	}

	return resp.SubmitFingerprint, nil
}

type fingerprintSubmissionResultOutput struct {
	Hash    string  `json:"hash"`
	SceneID string  `json:"scene_id"`
	Error   *string `json:"error"`
}

func (c *graphqlClient) submitFingerprints(input []models.FingerprintBatchSubmission) ([]models.FingerprintSubmissionResult, error) {
	q := `
	mutation SubmitFingerprints($input: [FingerprintBatchSubmission!]!) {
		submitFingerprints(input: $input) {
			hash
			scene_id
			error
		}
	}`

	var resp struct {
		SubmitFingerprints []fingerprintSubmissionResultOutput
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return nil, err
	}

	// Convert output to models
	results := make([]models.FingerprintSubmissionResult, len(resp.SubmitFingerprints))
	for i, r := range resp.SubmitFingerprints {
		hash, _ := models.UnmarshalFingerprintHash(r.Hash)
		results[i] = models.FingerprintSubmissionResult{
			Hash:    hash,
			SceneID: uuid.FromStringOrNil(r.SceneID),
			Error:   r.Error,
		}
	}

	return results, nil
}

func (c *graphqlClient) sceneMoveFingerprintSubmissions(input models.MoveFingerprintSubmissionsInput) (bool, error) {
	q := `
	mutation SceneMoveFingerprintSubmissions($input: MoveFingerprintSubmissionsInput!) {
		sceneMoveFingerprintSubmissions(input: $input)
	}`

	var resp struct {
		SceneMoveFingerprintSubmissions bool
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return false, err
	}

	return resp.SceneMoveFingerprintSubmissions, nil
}

func (c *graphqlClient) sceneDeleteFingerprintSubmissions(input models.DeleteFingerprintSubmissionsInput) (bool, error) {
	q := `
	mutation SceneDeleteFingerprintSubmissions($input: DeleteFingerprintSubmissionsInput!) {
		sceneDeleteFingerprintSubmissions(input: $input)
	}`

	var resp struct {
		SceneDeleteFingerprintSubmissions bool
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return false, err
	}

	return resp.SceneDeleteFingerprintSubmissions, nil
}

func (c *graphqlClient) createPerformer(input models.PerformerCreateInput) (*performerOutput, error) {
	q := `
	mutation PerformerCreate($input: PerformerCreateInput!) {
		performerCreate(input: $input) {
			` + makeFragment(reflect.TypeFor[performerOutput]()) + `
		}
	}`

	var resp struct {
		PerformerCreate *performerOutput
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return nil, err
	}

	return resp.PerformerCreate, nil
}

func (c *graphqlClient) findPerformer(id uuid.UUID) (*performerOutput, error) {
	q := `
	query FindPerformer($id: ID!) {
		findPerformer(id: $id) {
			` + makeFragment(reflect.TypeFor[performerOutput]()) + `
		}
	}`

	var resp struct {
		FindPerformer *performerOutput
	}
	if err := c.Post(q, &resp, client.Var("id", id)); err != nil {
		return nil, err
	}

	return resp.FindPerformer, nil
}

func (c *graphqlClient) findPerformers(ids []uuid.UUID) ([]*performerOutput, error) {
	q := `
	query FindPerformers($ids: [ID!]!) {
		findPerformers(ids: $ids) {
			` + makeFragment(reflect.TypeFor[performerOutput]()) + `
		}
	}`

	var resp struct {
		FindPerformers []*performerOutput
	}
	if err := c.Post(q, &resp, client.Var("ids", ids)); err != nil {
		return nil, err
	}

	return resp.FindPerformers, nil
}

func (c *graphqlClient) findStudios(ids []uuid.UUID) ([]*studioOutput, error) {
	q := `
	query FindStudios($ids: [ID!]!) {
		findStudios(ids: $ids) {
			` + makeFragment(reflect.TypeFor[studioOutput]()) + `
		}
	}`

	var resp struct {
		FindStudios []*studioOutput
	}
	if err := c.Post(q, &resp, client.Var("ids", ids)); err != nil {
		return nil, err
	}

	return resp.FindStudios, nil
}

func (c *graphqlClient) findTags(ids []uuid.UUID) ([]*tagOutput, error) {
	q := `
	query FindTags($ids: [ID!]!) {
		findTags(ids: $ids) {
			` + makeFragment(reflect.TypeFor[tagOutput]()) + `
		}
	}`

	var resp struct {
		FindTags []*tagOutput
	}
	if err := c.Post(q, &resp, client.Var("ids", ids)); err != nil {
		return nil, err
	}

	return resp.FindTags, nil
}

func (c *graphqlClient) findScenes(ids []uuid.UUID) ([]*sceneOutput, error) {
	q := `
	query FindScenes($ids: [ID!]!) {
		findScenes(ids: $ids) {
			` + makeFragment(reflect.TypeFor[sceneOutput]()) + `
		}
	}`

	var resp struct {
		FindScenes []*sceneOutput
	}
	if err := c.Post(q, &resp, client.Var("ids", ids)); err != nil {
		return nil, err
	}

	return resp.FindScenes, nil
}

func (c *graphqlClient) createStudio(input models.StudioCreateInput) (*studioOutput, error) {
	q := `
	mutation StudioCreate($input: StudioCreateInput!) {
		studioCreate(input: $input) {
			` + makeFragment(reflect.TypeFor[studioOutput]()) + `
		}
	}`

	var resp struct {
		StudioCreate *studioOutput
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return nil, err
	}

	return resp.StudioCreate, nil
}

func (c *graphqlClient) findStudio(id uuid.UUID) (*studioOutput, error) {
	q := `
	query FindStudio($id: ID!) {
		findStudio(id: $id) {
			` + makeFragment(reflect.TypeFor[studioOutput]()) + `
		}
	}`

	var resp struct {
		FindStudio *studioOutput
	}
	if err := c.Post(q, &resp, client.Var("id", id)); err != nil {
		return nil, err
	}

	return resp.FindStudio, nil
}

func (c *graphqlClient) createTag(input models.TagCreateInput) (*tagOutput, error) {
	q := `
	mutation TagCreate($input: TagCreateInput!) {
		tagCreate(input: $input) {
			` + makeFragment(reflect.TypeFor[tagOutput]()) + `
		}
	}`

	var resp struct {
		TagCreate *tagOutput
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return nil, err
	}

	return resp.TagCreate, nil
}

func (c *graphqlClient) findSite(id uuid.UUID) (*siteOutput, error) {
	q := `
	query FindSite($id: ID!) {
		findSite(id: $id) {
			` + makeFragment(reflect.TypeFor[siteOutput]()) + `
		}
	}`

	var resp struct {
		FindSite *siteOutput
	}
	if err := c.Post(q, &resp, client.Var("id", id)); err != nil {
		return nil, err
	}

	return resp.FindSite, nil
}

func (c *graphqlClient) querySites() (*querySitesResultType, error) {
	q := `
	query QuerySites {
		querySites {
			` + makeFragment(reflect.TypeFor[querySitesResultType]()) + `
		}
	}`

	var resp struct {
		QuerySites *querySitesResultType
	}
	if err := c.Post(q, &resp); err != nil {
		return nil, err
	}

	return resp.QuerySites, nil
}

func (c *graphqlClient) updateSite(input models.SiteUpdateInput) (*siteOutput, error) {
	q := `
	mutation SiteUpdate($input: SiteUpdateInput!) {
		siteUpdate(input: $input) {
			` + makeFragment(reflect.TypeFor[siteOutput]()) + `
		}
	}`

	var resp struct {
		SiteUpdate *siteOutput
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return nil, err
	}

	return resp.SiteUpdate, nil
}

func (c *graphqlClient) destroySite(input models.SiteDestroyInput) (bool, error) {
	q := `
	mutation SiteDestroy($input: SiteDestroyInput!) {
		siteDestroy(input: $input)
	}`

	var resp struct {
		SiteDestroy bool
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return false, err
	}

	return resp.SiteDestroy, nil
}

func (c *graphqlClient) queryPerformers(input models.PerformerQueryInput) (*queryPerformersResultType, error) {
	q := `
	query QueryPerformers($input: PerformerQueryInput!) {
		queryPerformers(input: $input) {
			` + makeFragment(reflect.TypeFor[queryPerformersResultType]()) + `
		}
	}`

	var resp struct {
		QueryPerformers *queryPerformersResultType
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return nil, err
	}

	return resp.QueryPerformers, nil
}

func (c *graphqlClient) queryStudios(input models.StudioQueryInput) (*queryStudiosResultType, error) {
	q := `
	query QueryStudios($input: StudioQueryInput!) {
		queryStudios(input: $input) {
			` + makeFragment(reflect.TypeFor[queryStudiosResultType]()) + `
		}
	}`

	var resp struct {
		QueryStudios *queryStudiosResultType
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return nil, err
	}

	return resp.QueryStudios, nil
}

func (c *graphqlClient) queryTags(input models.TagQueryInput) (*queryTagsResultType, error) {
	q := `
	query QueryTags($input: TagQueryInput!) {
		queryTags(input: $input) {
			` + makeFragment(reflect.TypeFor[queryTagsResultType]()) + `
		}
	}`

	var resp struct {
		QueryTags *queryTagsResultType
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return nil, err
	}

	return resp.QueryTags, nil
}

func (c *graphqlClient) queryTagCategories() (*queryTagCategoriesResultType, error) {
	q := `
	query QueryTagCategories {
		queryTagCategories {
			` + makeFragment(reflect.TypeFor[queryTagCategoriesResultType]()) + `
		}
	}`

	var resp struct {
		QueryTagCategories *queryTagCategoriesResultType
	}
	if err := c.Post(q, &resp); err != nil {
		return nil, err
	}

	return resp.QueryTagCategories, nil
}

func (c *graphqlClient) querySiteCategories() (*querySiteCategoriesResultType, error) {
	q := `
	query QuerySiteCategories {
		querySiteCategories {
			` + makeFragment(reflect.TypeFor[querySiteCategoriesResultType]()) + `
		}
	}`

	var resp struct {
		QuerySiteCategories *querySiteCategoriesResultType
	}
	if err := c.Post(q, &resp); err != nil {
		return nil, err
	}

	return resp.QuerySiteCategories, nil
}

func (c *graphqlClient) findTagOrAlias(name string) (*tagOutput, error) {
	q := `
	query FindTagOrAlias($name: String!) {
		findTagOrAlias(name: $name) {
			` + makeFragment(reflect.TypeFor[tagOutput]()) + `
		}
	}`

	var resp struct {
		FindTagOrAlias *tagOutput
	}
	if err := c.Post(q, &resp, client.Var("name", name)); err != nil {
		return nil, err
	}

	return resp.FindTagOrAlias, nil
}

func (c *graphqlClient) me() (*userOutput, error) {
	q := `
	query Me {
		me {
			` + makeFragment(reflect.TypeFor[userOutput]()) + `
		}
	}`

	var resp struct {
		Me *userOutput
	}
	if err := c.Post(q, &resp); err != nil {
		return nil, err
	}

	return resp.Me, nil
}

func (c *graphqlClient) favoritePerformer(id uuid.UUID, favorite bool) (bool, error) {
	q := `
	mutation FavoritePerformer($id: ID!, $favorite: Boolean!) {
		favoritePerformer(id: $id, favorite: $favorite)
	}`

	var resp struct {
		FavoritePerformer bool
	}
	if err := c.Post(q, &resp, client.Var("id", id), client.Var("favorite", favorite)); err != nil {
		return false, err
	}

	return resp.FavoritePerformer, nil
}

func (c *graphqlClient) favoriteStudio(id uuid.UUID, favorite bool) (bool, error) {
	q := `
	mutation FavoriteStudio($id: ID!, $favorite: Boolean!) {
		favoriteStudio(id: $id, favorite: $favorite)
	}`

	var resp struct {
		FavoriteStudio bool
	}
	if err := c.Post(q, &resp, client.Var("id", id), client.Var("favorite", favorite)); err != nil {
		return false, err
	}

	return resp.FavoriteStudio, nil
}

func (c *graphqlClient) submitSceneDraft(input models.SceneDraftInput) (*draftSubmissionStatusOutput, error) {
	q := `
	mutation SubmitSceneDraft($input: SceneDraftInput!) {
		submitSceneDraft(input: $input) {
			id
		}
	}`

	var resp struct {
		SubmitSceneDraft draftSubmissionStatusOutput
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return nil, err
	}

	return &resp.SubmitSceneDraft, nil
}

func (c *graphqlClient) submitPerformerDraft(input models.PerformerDraftInput) (*draftSubmissionStatusOutput, error) {
	q := `
	mutation SubmitPerformerDraft($input: PerformerDraftInput!) {
		submitPerformerDraft(input: $input) {
			id
		}
	}`

	var resp struct {
		SubmitPerformerDraft draftSubmissionStatusOutput
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return nil, err
	}

	return &resp.SubmitPerformerDraft, nil
}

func (c *graphqlClient) findDraft(id uuid.UUID) (*draftOutput, error) {
	q := `
	query FindDraft($id: ID!) {
		findDraft(id: $id) {
			id
			created
			expires
		}
	}`

	var resp struct {
		FindDraft *draftOutput
	}
	if err := c.Post(q, &resp, client.Var("id", id)); err != nil {
		return nil, err
	}

	return resp.FindDraft, nil
}

func (c *graphqlClient) findDraftWithTags(id uuid.UUID) (*draftOutput, error) {
	q := `
	query FindDraft($id: ID!) {
		findDraft(id: $id) {
			id
			created
			expires
			data {
				... on SceneDraft {
					tags {
						__typename
						... on Tag {
							id
							name
						}
						... on DraftEntity {
							name
						}
					}
				}
			}
		}
	}`

	var resp struct {
		FindDraft *draftOutput
	}
	if err := c.Post(q, &resp, client.Var("id", id)); err != nil {
		return nil, err
	}

	return resp.FindDraft, nil
}

func (c *graphqlClient) findDrafts() ([]draftOutput, error) {
	q := `
	query FindDrafts {
		findDrafts {
			id
			created
			expires
		}
	}`

	var resp struct {
		FindDrafts []draftOutput
	}
	if err := c.Post(q, &resp); err != nil {
		return nil, err
	}

	return resp.FindDrafts, nil
}

func (c *graphqlClient) destroyDraft(id uuid.UUID) (bool, error) {
	q := `
	mutation DestroyDraft($id: ID!) {
		destroyDraft(id: $id)
	}`

	var resp struct {
		DestroyDraft bool
	}
	if err := c.Post(q, &resp, client.Var("id", id)); err != nil {
		return false, err
	}

	return resp.DestroyDraft, nil
}

func (c *graphqlClient) queryNotifications(input models.QueryNotificationsInput) (*queryNotificationsResultType, error) {
	q := `
	query QueryNotifications($input: QueryNotificationsInput!) {
		queryNotifications(input: $input) {
			count
			notifications {
				created
				read
			}
		}
	}`

	var resp struct {
		QueryNotifications queryNotificationsResultType
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return nil, err
	}

	return &resp.QueryNotifications, nil
}

func (c *graphqlClient) getUnreadNotificationCount() (models.UnreadNotificationCount, error) {
	q := `
	query GetUnreadNotificationCount {
		getUnreadNotificationCount {
			total
			urgent
		}
	}`

	var resp struct {
		GetUnreadNotificationCount models.UnreadNotificationCount
	}
	if err := c.Post(q, &resp); err != nil {
		return models.UnreadNotificationCount{}, err
	}

	return resp.GetUnreadNotificationCount, nil
}

func (c *graphqlClient) updateNotificationSubscriptions(subscriptions []models.NotificationEnum) (bool, error) {
	q := `
	mutation UpdateNotificationSubscriptions($subscriptions: [NotificationEnum!]!) {
		updateNotificationSubscriptions(subscriptions: $subscriptions)
	}`

	var resp struct {
		UpdateNotificationSubscriptions bool
	}
	if err := c.Post(q, &resp, client.Var("subscriptions", subscriptions)); err != nil {
		return false, err
	}

	return resp.UpdateNotificationSubscriptions, nil
}

func (c *graphqlClient) markNotificationsRead(notification *models.MarkNotificationReadInput) (bool, error) {
	q := `
	mutation MarkNotificationsRead($notification: MarkNotificationReadInput) {
		markNotificationsRead(notification: $notification)
	}`

	var resp struct {
		MarkNotificationsRead bool
	}
	if err := c.Post(q, &resp, client.Var("notification", notification)); err != nil {
		return false, err
	}

	return resp.MarkNotificationsRead, nil
}

func (c *graphqlClient) getNotificationSubscriptions() ([]models.NotificationEnum, error) {
	q := `
	query Me {
		me {
			notification_subscriptions
		}
	}`

	var resp struct {
		Me struct {
			NotificationSubscriptions []models.NotificationEnum `json:"notification_subscriptions"`
		}
	}
	if err := c.Post(q, &resp); err != nil {
		return nil, err
	}

	return resp.Me.NotificationSubscriptions, nil
}

func (c *graphqlClient) deleteEdit(input models.DeleteEditInput) (bool, error) {
	q := `
	mutation DeleteEdit($input: DeleteEditInput!) {
		deleteEdit(input: $input)
	}`

	var resp struct {
		DeleteEdit bool
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return false, err
	}

	return resp.DeleteEdit, nil
}

func (c *graphqlClient) amendEdit(input models.AmendEditInput) (bool, error) {
	q := `
	mutation AmendEdit($input: AmendEditInput!) {
		amendEdit(input: $input) {
			id
		}
	}`

	var resp struct {
		AmendEdit struct {
			ID uuid.UUID
		}
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return false, err
	}

	return resp.AmendEdit.ID != uuid.Nil, nil
}

func (c *graphqlClient) imageTypeOrderUpdate(input models.ImageTypeOrderInput) ([]imageTypeGroupOutput, error) {
	q := `
	mutation ImageTypeOrderUpdate($input: ImageTypeOrderInput!) {
		imageTypeOrderUpdate(input: $input) {
			key
			sort_order
			types {
				key
				sort_order
			}
		}
	}`

	var resp struct {
		ImageTypeOrderUpdate []imageTypeGroupOutput `json:"imageTypeOrderUpdate"`
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return nil, err
	}

	return resp.ImageTypeOrderUpdate, nil
}

func (c *graphqlClient) updateEditComment(input models.UpdateEditCommentInput) (uuid.UUID, error) {
	q := `
	mutation UpdateEditComment($input: UpdateEditCommentInput!) {
		updateEditComment(input: $input) {
			id
		}
	}`

	var resp struct {
		UpdateEditComment struct {
			ID uuid.UUID
		}
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return uuid.Nil, err
	}

	return resp.UpdateEditComment.ID, nil
}

func (c *graphqlClient) hideEditComment(input models.HideEditCommentInput) (uuid.UUID, error) {
	q := `
	mutation HideEditComment($input: HideEditCommentInput!) {
		hideEditComment(input: $input) {
			id
		}
	}`

	var resp struct {
		HideEditComment struct {
			ID uuid.UUID
		}
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return uuid.Nil, err
	}

	return resp.HideEditComment.ID, nil
}

func (c *graphqlClient) imageSetOrganized(input models.ImageSetOrganizedInput) (bool, error) {
	q := `
	mutation ImageSetOrganized($input: ImageSetOrganizedInput!) {
		imageSetOrganized(input: $input) {
			organized
		}
	}`

	var resp struct {
		ImageSetOrganized struct {
			Organized bool
		}
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return false, err
	}

	return resp.ImageSetOrganized.Organized, nil
}

func (c *graphqlClient) imageRevertCategorization(input models.ImageRevertCategorizationInput) error {
	q := `
	mutation ImageRevertCategorization($input: ImageRevertCategorizationInput!) {
		imageRevertCategorization(input: $input) {
			organized
		}
	}`

	var resp struct {
		ImageRevertCategorization struct {
			Organized bool
		}
	}
	return c.Post(q, &resp, client.Var("input", input))
}

func (c *graphqlClient) queryUnorganizedImages(input models.UnorganizedImagesQueryInput) (int, error) {
	q := `
	query UnorganizedImages($input: UnorganizedImagesQueryInput!) {
		queryUnorganizedImages(input: $input) {
			count
		}
	}`

	var resp struct {
		QueryUnorganizedImages struct {
			Count int
		}
	}
	if err := c.Post(q, &resp, client.Var("input", input)); err != nil {
		return 0, err
	}

	return resp.QueryUnorganizedImages.Count, nil
}
