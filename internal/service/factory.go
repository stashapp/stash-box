// Package service provides a centralized service factory for database operations.
//
// Usage:
//
//	// Initialize the factory with a database pool
//	pool, err := pgxpool.New(context.Background(), databaseURL)
//	if err != nil {
//		log.Fatal(err)
//	}
//	factory := service.NewFactory(pool)
//
//	// Each service call creates a fresh querier instance
//	tagService := factory.Tag()
//	tag, err := tagService.FindByID(ctx, tagID)
//
//	userService := factory.User()
//	user, err := userService.FindByID(ctx, userID)
package service

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/stashapp/stash-box/internal/config"
	"github.com/stashapp/stash-box/internal/email"
	"github.com/stashapp/stash-box/internal/mihamming"
	"github.com/stashapp/stash-box/internal/queries"
	"github.com/stashapp/stash-box/internal/search"
	"github.com/stashapp/stash-box/internal/service/draft"
	"github.com/stashapp/stash-box/internal/service/edit"
	"github.com/stashapp/stash-box/internal/service/fingerprint"
	"github.com/stashapp/stash-box/internal/service/image"
	"github.com/stashapp/stash-box/internal/service/imagetype"
	"github.com/stashapp/stash-box/internal/service/invite"
	"github.com/stashapp/stash-box/internal/service/mod_audit"
	"github.com/stashapp/stash-box/internal/service/notification"
	"github.com/stashapp/stash-box/internal/service/performer"
	"github.com/stashapp/stash-box/internal/service/scene"
	"github.com/stashapp/stash-box/internal/service/site"
	"github.com/stashapp/stash-box/internal/service/studio"
	"github.com/stashapp/stash-box/internal/service/tag"
	"github.com/stashapp/stash-box/internal/service/user"
	"github.com/stashapp/stash-box/internal/service/usertoken"
)

// Factory provides access to all services with centralized database connection management
type Factory struct {
	phash        *mihamming.Store
	search       *search.Store
	db           *pgxpool.Pool
	searchTxn    queries.WithTxnFunc
	withTxn      queries.WithTxnFunc
	resetLimiter *user.PasswordResetLimiter
	emailMgr     *email.Manager
}

// NewFactory creates a new service factory with the given database pool and email manager
func NewFactory(pool *pgxpool.Pool, emailMgr *email.Manager) *Factory {
	index := search.New(pool)

	return &Factory{
		search:       index,
		db:           pool,
		withTxn:      createWithTxnFunc(pool, nil),
		searchTxn:    createWithTxnFunc(pool, index.Committed),
		emailMgr:     emailMgr,
		resetLimiter: user.NewPasswordResetLimiter(),
		phash:        mihamming.NewStore(pool, config.GetPHashDistance()),
	}
}

// Tag returns a TagService instance
func (f *Factory) Tag() *tag.Tag {
	return tag.NewTag(queries.New(f.db), f.searchTxn, f.search)
}

// Performer returns a PerformerService instance
func (f *Factory) Performer() *performer.Performer {
	return performer.NewPerformer(queries.New(f.db), f.searchTxn, f.search)
}

// Scene returns a SceneService instance
func (f *Factory) Scene() *scene.Scene {
	return scene.NewScene(queries.New(f.db), f.searchTxn, f.search, f.phash)
}

// Studio returns a StudioService instance
func (f *Factory) Studio() *studio.Studio {
	return studio.NewStudio(queries.New(f.db), f.searchTxn, f.search)
}

// User returns a UserService instance
func (f *Factory) User() *user.User {
	return user.NewUser(queries.New(f.db), f.withTxn, f.emailMgr, f.resetLimiter)
}

// UserToken returns a UserTokenService instance
func (f *Factory) UserToken() *usertoken.UserToken {
	return usertoken.NewUserToken(queries.New(f.db), f.withTxn)
}

// Site returns a SiteService instance
func (f *Factory) Site() *site.Site {
	return site.NewSite(queries.New(f.db), f.withTxn)
}

// Edit returns an EditService instance
func (f *Factory) Edit() *edit.Edit {
	return edit.NewEdit(queries.New(f.db), f.searchTxn)
}

// Image returns an ImageService instance
func (f *Factory) Image() *image.Image {
	return image.NewImage(queries.New(f.db), f.withTxn)
}

// ImageType returns an ImageTypeService instance
func (f *Factory) ImageType() *imagetype.ImageType {
	return imagetype.NewImageType(queries.New(f.db), f.withTxn)
}

// Draft returns a DraftService instance
func (f *Factory) Draft() *draft.Draft {
	return draft.NewDraft(queries.New(f.db), f.withTxn)
}

// Notification returns a NotificationService instance
func (f *Factory) Notification() *notification.Notification {
	return notification.NewNotification(queries.New(f.db), f.withTxn)
}

func (f *Factory) Invite() *invite.Invite {
	return invite.NewInvite(queries.New(f.db), f.withTxn)
}

// ModAudit returns a ModAuditService instance
func (f *Factory) ModAudit() *mod_audit.ModAuditService {
	return mod_audit.NewModAuditService(queries.New(f.db))
}

// Fingerprint returns a Fingerprint clustering service instance
func (f *Factory) Fingerprint() *fingerprint.Fingerprint {
	return fingerprint.New(queries.New(f.db), f.phash)
}

func (f *Factory) InitializeFingerprintIndex(ctx context.Context) error {
	return f.phash.Listen(ctx)
}

func (f *Factory) InitializeSearch(ctx context.Context) error {
	return f.search.Initialize(ctx)
}
func (f *Factory) CloseSearch() { f.search.Close() }
