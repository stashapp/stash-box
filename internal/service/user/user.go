package user

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid"
	"github.com/stashapp/stash-box/internal/config"
	"github.com/stashapp/stash-box/internal/converter"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stashapp/stash-box/internal/queries"
	"github.com/stashapp/stash-box/internal/service/errutil"
)

const (
	minPasswordLength = 8
	maxPasswordLength = 64
	minUniqueChars    = 5

	rootUserName = "root"
	modUserName  = "StashBot"
	unsetEmail   = "root@example.com"

	deletedUserName  = "[deleted user]"
	deletedUserEmail = "deleted@example.com"
)

var (
	ErrUserNotExist                    = errutil.Public("user not found")
	ErrEmptyUsername                   = errutil.Public("empty username")
	ErrUsernameHasWhitespace           = errutil.Public("username has leading or trailing whitespace")
	ErrUsernameMatchesEmail            = errutil.Public("username is the same as email")
	ErrUsernameTaken                   = errutil.Public("username already used")
	ErrEmptyEmail                      = errutil.Public("empty email")
	ErrEmailHasWhitespace              = errutil.Public("email has leading or trailing whitespace")
	ErrInvalidEmail                    = errutil.Public("not a valid email address")
	ErrPasswordTooShort                = errutil.Publicf("password length < %d", minPasswordLength)
	ErrPasswordTooLong                 = errutil.Publicf("password > %d", maxPasswordLength)
	ErrPasswordInsufficientUniqueChars = errutil.Publicf("password has < %d unique characters", minUniqueChars)
	ErrBannedPassword                  = errutil.Public("password matches a common password")
	ErrPasswordUsername                = errutil.Public("password matches username")
	ErrPasswordEmail                   = errutil.Public("password matches email")
	ErrDeleteSystemUser                = errutil.Public("system users cannot be deleted")
	ErrChangeModUser                   = errutil.Public("mod user cannot be modified")
	ErrChangeRootName                  = errutil.Public("cannot change root username")
	ErrChangeRootRoles                 = errutil.Public("cannot change root roles")
	ErrAccessDenied                    = errutil.Public("access denied")
	ErrCurrentPasswordIncorrect        = errutil.Public("current password incorrect")
)

var rootUserRoles []models.RoleEnum = []models.RoleEnum{
	models.RoleEnumAdmin,
}
var modUserRoles []models.RoleEnum = []models.RoleEnum{
	models.RoleEnumBot,
}

// The sentinel deleted user only owns retained fingerprints; it has no roles.
var deletedUserRoles []models.RoleEnum = []models.RoleEnum{}

func createUser(ctx context.Context, tx *queries.Queries, input models.UserCreateInput, defaultNotifications bool) (*queries.User, error) {
	if err := validateCreate(input); err != nil {
		return nil, err
	}

	id, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}

	hash, err := hashPassword(input.Password)
	if err != nil {
		return nil, err
	}

	key, err := generateAPIKey(id.String())
	if err != nil {
		return nil, err
	}

	params := converter.UserCreateInputToCreateParams(input, id, hash, key)
	user, err := tx.CreateUser(ctx, params)
	if err != nil {
		return nil, err
	}

	if err := createRoles(ctx, tx, id, input.Roles); err != nil {
		return nil, err
	}

	if defaultNotifications {
		err = createNotificationSubscriptions(ctx, tx, id, models.GetDefaultNotificationSubscriptions())
	}
	return &user, err
}

func changePassword(ctx context.Context, tx *queries.Queries, userID uuid.UUID, currentPassword string, newPassword string) error {
	user, err := tx.FindUser(ctx, userID)
	if err != nil {
		return fmt.Errorf("error finding user: %w", err)
	}

	if !isPasswordCorrect(user.PasswordHash, currentPassword) {
		return ErrCurrentPasswordIncorrect
	}

	err = validatePassword(user.Name, user.Email, newPassword)
	if err != nil {
		return err
	}

	hash, err := hashPassword(newPassword)
	if err != nil {
		return err
	}

	return tx.UpdateUserPassword(ctx, queries.UpdateUserPasswordParams{
		ID:           user.ID,
		PasswordHash: hash,
	})
}

func getDefaultUserRoles() []models.RoleEnum {
	roleStr := config.GetDefaultUserRoles()
	ret := []models.RoleEnum{}
	for _, v := range roleStr {
		e := models.RoleEnum(v)
		if e.IsValid() {
			ret = append(ret, e)
		}
	}

	return ret
}
