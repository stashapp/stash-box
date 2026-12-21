//go:build integration

package api_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid"
	"github.com/stretchr/testify/require"

	"github.com/stashapp/stash-box/internal/config"
	dbtest "github.com/stashapp/stash-box/internal/database/testutil"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stashapp/stash-box/internal/queries"
	"github.com/stashapp/stash-box/internal/storage"
)

func retentionSettings(t *testing.T, orphans, originals int) {
	t.Helper()
	oldOrphans, oldOriginals := config.C.ImageRetentionOrphans, config.C.ImageRetentionOriginals
	t.Cleanup(func() {
		config.C.ImageRetentionOrphans, config.C.ImageRetentionOriginals = oldOrphans, oldOriginals
	})
	config.C.ImageRetentionOrphans, config.C.ImageRetentionOriginals = orphans, originals
}

func marked(t *testing.T, id uuid.UUID) bool {
	t.Helper()
	var found bool
	require.NoError(t, dbtest.Pool().QueryRow(t.Context(), "SELECT EXISTS (SELECT 1 FROM image_orphans WHERE image_id = $1)", id).Scan(&found))
	return found
}

func ageOrphan(t *testing.T, id uuid.UUID) {
	t.Helper()
	cmd, err := dbtest.Pool().Exec(t.Context(), "UPDATE image_orphans SET orphaned_at = now() - interval '31 days' WHERE image_id = $1", id)
	require.NoError(t, err)
	require.EqualValues(t, 1, cmd.RowsAffected())
}

func TestImageRetentionDefaults(t *testing.T) {
	s := asAdmin(t)
	images := dbtest.Factory().Image()
	require.Equal(t, -1, config.GetImageRetentionHistorical())
	require.Equal(t, 30, config.GetImageRetentionOrphans())
	require.Equal(t, 30, config.GetImageRetentionOriginals())
	crop, err := s.uploadCropped(313, 201, leftHalf)
	require.NoError(t, err)
	root := crop.OriginalImageID.UUID

	require.NoError(t, images.CleanExpiredImages(s.ctx))
	// Neither image was ever published. Both use the orphan policy.
	var orphans int
	require.NoError(t, dbtest.Pool().QueryRow(s.ctx, `SELECT count(*) FROM image_orphans
		WHERE image_id IN ($1, $2) AND retention_class = 'orphan'`, crop.ID, root).Scan(&orphans))
	require.Equal(t, 2, orphans)
	ageOrphan(t, root)
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	row, err := images.Find(s.ctx, root)
	require.NoError(t, err)
	require.Nil(t, row)
	require.NoFileExists(t, storage.GetImagePath(config.C.ImageLocation, root.String()))
	row, err = images.Find(s.ctx, crop.ID)
	require.NoError(t, err)
	require.NotNil(t, row)
	require.False(t, row.OriginalImageID.Valid)
	require.FileExists(t, storage.GetImagePath(config.C.ImageLocation, crop.ID.String()))
}

func TestImageRetentionPendingAndShared(t *testing.T) {
	s := asAdmin(t)
	images := dbtest.Factory().Image()
	pool := dbtest.Pool()
	source, err := s.createTestImage(361, 389)
	require.NoError(t, err)
	recrop := func(frame *models.ImageCropInput) *models.Image {
		t.Helper()
		img, err := images.Recrop(s.ctx, models.ImageRecropInput{ImageID: source.ID, Crop: frame})
		require.NoError(t, err)
		return img
	}
	first := recrop(leftHalf)
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	ageOrphan(t, source.ID)
	second := recrop(testCrop)
	require.False(t, marked(t, source.ID))
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	ageOrphan(t, source.ID)
	require.Equal(t, second.ID, recrop(testCrop).ID)
	require.False(t, marked(t, source.ID))

	retentionSettings(t, 30, 30)
	var edit, draft uuid.UUID
	require.NoError(t, pool.QueryRow(s.ctx, `INSERT INTO edits (id, operation, target_type, data, status, created_at)
		VALUES (gen_random_uuid(), 'MODIFY', 'PERFORMER',
			jsonb_build_object('new_data',jsonb_build_object('added_images',jsonb_build_array($1::uuid),
				'removed_images',jsonb_build_array($2::uuid))), 'PENDING', now()) RETURNING id`, first.ID, second.ID).Scan(&edit))
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	for _, id := range []uuid.UUID{first.ID, second.ID, source.ID} {
		require.False(t, marked(t, id))
	}
	_, err = pool.Exec(s.ctx, "UPDATE edits SET status='REJECTED' WHERE id=$1", edit)
	require.NoError(t, err)
	require.NoError(t, pool.QueryRow(s.ctx, `INSERT INTO drafts (id,user_id,type,data,created_at)
		VALUES (gen_random_uuid(),$1,'PERFORMER',jsonb_build_object('image',$2::uuid),now()) RETURNING id`, userDB.admin.ID, second.ID).Scan(&draft))
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	require.True(t, marked(t, first.ID))
	require.False(t, marked(t, second.ID))
	require.False(t, marked(t, source.ID))
	_, err = pool.Exec(s.ctx, "DELETE FROM drafts WHERE id=$1", draft)
	require.NoError(t, err)
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	require.True(t, marked(t, source.ID))
	require.True(t, marked(t, second.ID))
}

func TestImageRetentionReattachmentAndClassChange(t *testing.T) {
	retentionSettings(t, 0, 30)
	s := asAdmin(t)
	images := dbtest.Factory().Image()
	crop, err := s.uploadCropped(327, 207, leftHalf)
	require.NoError(t, err)
	root := crop.OriginalImageID.UUID
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	ageOrphan(t, root)
	ageOrphan(t, crop.ID)
	performer, err := s.createTestPerformer(nil)
	require.NoError(t, err)
	_, err = dbtest.Pool().Exec(s.ctx, "INSERT INTO performer_images(performer_id,image_id) VALUES ($1,$2)", performer.ID, root)
	require.NoError(t, err)
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	require.False(t, marked(t, root))
	require.NoFileExists(t, storage.GetImagePath(config.C.ImageLocation, crop.ID.String()))
	require.FileExists(t, storage.GetImagePath(config.C.ImageLocation, root.String()))

	_, err = dbtest.Pool().Exec(s.ctx, "DELETE FROM performer_images WHERE image_id=$1", root)
	require.NoError(t, err)
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	require.True(t, marked(t, root))
	ageOrphan(t, root)
	replacement, err := images.Recrop(s.ctx, models.ImageRecropInput{ImageID: root, Crop: testCrop})
	require.NoError(t, err)
	_, err = dbtest.Pool().Exec(s.ctx, "INSERT INTO performer_images(performer_id,image_id) VALUES ($1,$2)", performer.ID, replacement.ID)
	require.NoError(t, err)
	_, err = images.SetOrganized(s.ctx, models.ImageSetOrganizedInput{ID: replacement.ID, Organized: true})
	require.NoError(t, err)
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	ageOrphan(t, root)
	config.C.ImageRetentionOriginals = -1
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	require.False(t, marked(t, root))
	require.FileExists(t, storage.GetImagePath(config.C.ImageLocation, root.String()))
}

func TestImageRetentionSkipOriginalUpload(t *testing.T) {
	retentionSettings(t, -1, 0)
	s := asAdmin(t)
	before := imageStoreFiles(t)
	img, err := s.uploadCropped(319, 213, testCrop)
	require.NoError(t, err)
	require.False(t, img.OriginalImageID.Valid)
	require.Equal(t, before+1, imageStoreFiles(t))
}

func TestImageRetentionRetryFileRemoval(t *testing.T) {
	retentionSettings(t, 1, -1)
	s := asAdmin(t)
	images := dbtest.Factory().Image()
	upload, err := s.createTestImage(324, 211)
	require.NoError(t, err)
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	ageOrphan(t, upload.ID)

	location := config.C.ImageLocation
	t.Cleanup(func() { config.C.ImageLocation = location })
	path := storage.GetImagePath(location, upload.ID.String())
	config.C.ImageLocation = ""
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	row, err := images.Find(s.ctx, upload.ID)
	require.NoError(t, err)
	require.Nil(t, row)
	require.FileExists(t, path)

	config.C.ImageLocation = location
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	require.NoFileExists(t, path)
}

func TestImageRetentionBatches(t *testing.T) {
	retentionSettings(t, 1, -1)
	pool := dbtest.Pool()
	ctx := t.Context()
	var ids []uuid.UUID
	err := pool.QueryRow(ctx, `WITH batch AS (
		INSERT INTO images (id, width, height, checksum)
		SELECT gen_random_uuid(), 1, 1, md5(gen_random_uuid()::text) FROM generate_series(1, 251)
		RETURNING id
	),
	marked AS (
		INSERT INTO image_orphans (image_id, retention_class, orphaned_at)
		SELECT id, 'orphan', now() - interval '2 days' FROM batch
		RETURNING image_id
	)
	SELECT array_agg(image_id) FROM marked`).Scan(&ids)
	require.NoError(t, err)
	require.NoError(t, dbtest.Factory().Image().CleanExpiredImages(ctx))
	var remaining int
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM images WHERE id = ANY($1::uuid[])", ids).Scan(&remaining))
	require.Zero(t, remaining)
	require.NoError(t, pool.QueryRow(ctx, "SELECT count(*) FROM image_file_deletions").Scan(&remaining))
	require.Zero(t, remaining)
}

func TestImageRetentionAppliedHistoryTakesPrecedence(t *testing.T) {
	s := asAdmin(t)
	images := dbtest.Factory().Image()
	crop, err := s.uploadCropped(317, 223, leftHalf)
	require.NoError(t, err)
	root := crop.OriginalImageID.UUID
	previous, err := s.createTestImage(319, 291)
	require.NoError(t, err)
	abandoned, err := s.createTestImage(379, 261)
	require.NoError(t, err)
	performer, err := s.createTestPerformer(nil)
	require.NoError(t, err)
	_, err = dbtest.Pool().Exec(s.ctx, "INSERT INTO performer_images(performer_id,image_id) VALUES ($1,$2)", performer.ID, crop.ID)
	require.NoError(t, err)
	_, err = images.SetOrganized(s.ctx, models.ImageSetOrganizedInput{ID: crop.ID, Organized: true})
	require.NoError(t, err)

	// The source already qualifies for original retention when history changes.
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	for _, id := range []uuid.UUID{root, previous.ID, abandoned.ID} {
		ageOrphan(t, id)
	}
	_, err = dbtest.Pool().Exec(s.ctx, `INSERT INTO edits (id, operation, target_type, data, status, applied, created_at)
		VALUES (gen_random_uuid(), 'MODIFY', 'PERFORMER',
			jsonb_build_object('new_data',jsonb_build_object('added_images',jsonb_build_array($1::uuid),
				'removed_images',jsonb_build_array($2::uuid))), 'ACCEPTED', true, now()),
			(gen_random_uuid(), 'MODIFY', 'PERFORMER',
			jsonb_build_object('new_data',jsonb_build_object('added_images',jsonb_build_array($3::uuid))),
			'REJECTED', false, now())`, previous.ID, root, abandoned.ID)
	require.NoError(t, err)

	// Recheck the stale batch before the daily scan can update its classes.
	deleted, err := queries.New(dbtest.Pool()).DeleteExpiredImages(s.ctx, []uuid.UUID{root, previous.ID, abandoned.ID})
	require.NoError(t, err)
	require.EqualValues(t, 1, deleted, "only the rejected edit leaves its image eligible")
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	for _, id := range []uuid.UUID{root, previous.ID} {
		require.False(t, marked(t, id))
		require.FileExists(t, storage.GetImagePath(config.C.ImageLocation, id.String()))
	}
	require.NoFileExists(t, storage.GetImagePath(config.C.ImageLocation, abandoned.ID.String()))

	old := config.C.ImageRetentionHistorical
	t.Cleanup(func() { config.C.ImageRetentionHistorical = old })
	config.C.ImageRetentionHistorical = 7
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	_, err = dbtest.Pool().Exec(s.ctx, "UPDATE image_orphans SET orphaned_at = now() - interval '8 days' WHERE image_id = $1", root)
	require.NoError(t, err)
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	require.NoFileExists(t, storage.GetImagePath(config.C.ImageLocation, root.String()))
	require.FileExists(t, storage.GetImagePath(config.C.ImageLocation, previous.ID.String()))
}

func TestImageRetentionWaitsForLastPublishedCropLock(t *testing.T) {
	retentionSettings(t, -1, 30)
	s := asAdmin(t)
	images := dbtest.Factory().Image()
	first, err := s.uploadCropped(413, 307, leftHalf)
	require.NoError(t, err)
	root := first.OriginalImageID.UUID
	second, err := images.Recrop(s.ctx, models.ImageRecropInput{ImageID: first.ID, Crop: testCrop})
	require.NoError(t, err)
	require.Equal(t, root, second.OriginalImageID.UUID)
	// A third, unpublished crop should neither start nor prevent the countdown.
	_, err = images.Recrop(s.ctx, models.ImageRecropInput{ImageID: first.ID, Crop: &models.ImageCropInput{Width: 1, Height: .5}})
	require.NoError(t, err)
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	require.False(t, marked(t, root))

	performer, err := s.createTestPerformer(nil)
	require.NoError(t, err)
	_, err = dbtest.Pool().Exec(s.ctx, "INSERT INTO performer_images(performer_id,image_id) VALUES ($1,$2),($1,$3)", performer.ID, first.ID, second.ID)
	require.NoError(t, err)
	lock := func(id uuid.UUID, organized bool) {
		t.Helper()
		_, err := images.SetOrganized(s.ctx, models.ImageSetOrganizedInput{ID: id, Organized: organized})
		require.NoError(t, err)
	}
	lock(first.ID, true)
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	require.False(t, marked(t, root))
	lock(second.ID, true)
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	ageOrphan(t, root)
	lock(first.ID, false)
	require.False(t, marked(t, root))
	lock(first.ID, true)
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	require.FileExists(t, storage.GetImagePath(config.C.ImageLocation, root.String()))
	ageOrphan(t, root)
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	require.NoFileExists(t, storage.GetImagePath(config.C.ImageLocation, root.String()))
	for _, id := range []uuid.UUID{first.ID, second.ID} {
		row, err := images.Find(s.ctx, id)
		require.NoError(t, err)
		require.NotNil(t, row)
		require.True(t, row.Organized)
		require.False(t, row.OriginalImageID.Valid)
	}
}

func TestImageRetentionConcurrentReuse(t *testing.T) {
	s := asAdmin(t)
	pool := dbtest.Pool()
	images := dbtest.Factory().Image()
	data := gradientPNG(t, 313, 267)
	source, err := s.uploadCrop(data, nil)
	require.NoError(t, err)
	require.NoError(t, images.CleanExpiredImages(s.ctx))
	ageOrphan(t, source.ID)

	// Pause cleanup after it has locked the image but before it deletes it.
	tx, err := pool.Begin(s.ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(s.ctx) }()
	q := queries.New(tx)
	ids, err := q.LockExpiredImages(s.ctx, queries.LockExpiredImagesParams{HistoricalDays: -1, OriginalDays: 30, OrphanDays: 30})
	require.NoError(t, err)
	require.Contains(t, ids, source.ID)

	runner := asAdmin(t)
	type result struct {
		img *models.Image
		err error
	}
	done := make(chan result, 1)
	go func() {
		img, err := runner.uploadCrop(data, nil)
		done <- result{img, err}
	}()
	require.Eventually(t, func() bool {
		var waiting bool
		err := pool.QueryRow(s.ctx, "SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid)))", int32(tx.Conn().PgConn().PID())).Scan(&waiting)
		return err == nil && waiting
	}, 10*time.Second, 10*time.Millisecond)

	_, err = q.DeleteExpiredImages(s.ctx, []uuid.UUID{source.ID})
	require.NoError(t, err)
	require.NoError(t, tx.Commit(s.ctx))
	upload := <-done
	require.NoError(t, upload.err)
	require.NotEqual(t, source.ID, upload.img.ID)
	row, err := images.Find(s.ctx, upload.img.ID)
	require.NoError(t, err)
	require.NotNil(t, row)
	require.Equal(t, source.Checksum, row.Checksum)
	require.FileExists(t, storage.GetImagePath(config.C.ImageLocation, row.ID.String()))
}

func TestImageRetentionReuseLocksCropAndOriginal(t *testing.T) {
	s := asAdmin(t)
	pool := dbtest.Pool()
	crop, err := s.uploadCropped(343, 217, leftHalf)
	require.NoError(t, err)
	root := crop.OriginalImageID.UUID
	require.NoError(t, dbtest.Factory().Image().CleanExpiredImages(s.ctx))
	ageOrphan(t, crop.ID)
	ageOrphan(t, root)

	tx, err := pool.Begin(s.ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback(s.ctx) }()
	_, err = queries.New(tx).ReuseImageByChecksum(s.ctx, crop.Checksum)
	require.NoError(t, err)
	ids, err := queries.New(pool).LockExpiredImages(s.ctx, queries.LockExpiredImagesParams{HistoricalDays: -1, OriginalDays: 30, OrphanDays: 30})
	require.NoError(t, err)
	require.NotContains(t, ids, crop.ID)
	require.NotContains(t, ids, root)
	require.NoError(t, tx.Commit(s.ctx))
	require.False(t, marked(t, crop.ID))
	require.False(t, marked(t, root))
}
