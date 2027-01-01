package user

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/gofrs/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stashapp/stash-box/pkg/logger"

	"github.com/stashapp/stash-box/internal/auth"
	"github.com/stashapp/stash-box/internal/config"
	"github.com/stashapp/stash-box/internal/converter"
	"github.com/stashapp/stash-box/internal/email"
	"github.com/stashapp/stash-box/internal/models"
	"github.com/stashapp/stash-box/internal/queries"
	"github.com/stashapp/stash-box/internal/service/errutil"
	"github.com/stashapp/stash-box/internal/service/loadutil"
	"github.com/stashapp/stash-box/pkg/utils"
)

// User handles user-related operations
type User struct {
	queries     *queries.Queries
	withTxn     queries.WithTxnFunc
	emailMgr    *email.Manager
	mailLimiter *AccountMailLimiter
}

// NewUser creates a new user service
func NewUser(queries *queries.Queries, withTxn queries.WithTxnFunc, emailMgr *email.Manager, mailLimiter *AccountMailLimiter) *User {
	return &User{
		queries:     queries,
		withTxn:     withTxn,
		emailMgr:    emailMgr,
		mailLimiter: mailLimiter,
	}
}

// WithTxn executes a function within a transaction
func (s *User) WithTxn(ctx context.Context, fn func(*queries.Queries) error) error {
	return s.withTxn(ctx, fn)
}

// Queries

func (s *User) FindByID(ctx context.Context, id uuid.UUID) (*models.User, error) {
	user, err := s.queries.FindUser(ctx, id)
	if err != nil {
		return nil, errutil.IgnoreNotFound(err)
	}

	return converter.UserToModelPtr(user), nil
}

// FindWithRoles fetches the user and their roles in a single query.
// Returns (nil, nil, nil) when the user does not exist.
func (s *User) FindWithRoles(ctx context.Context, id uuid.UUID) (*models.User, []models.RoleEnum, error) {
	row, err := s.queries.FindUserWithRoles(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, nil
		}
		return nil, nil, err
	}

	roles := make([]models.RoleEnum, 0, len(row.Roles))
	for _, r := range row.Roles {
		roles = append(roles, models.RoleEnum(r))
	}

	return converter.UserToModelPtr(row.User), roles, nil
}

// Dataloader method — batches multiple FindByID lookups in one query
func (s *User) LoadIds(ctx context.Context, ids []uuid.UUID) ([]*models.User, []error) {
	return loadutil.One(ids,
		func(ids []uuid.UUID) ([]queries.User, error) { return s.queries.GetUsers(ctx, ids) },
		func(user queries.User) uuid.UUID { return user.ID },
		converter.UserToModelPtr,
	)
}

func (s *User) FindByName(ctx context.Context, name string) (*models.User, error) {
	user, err := s.queries.FindUserByName(ctx, strings.ToUpper(name))
	if err != nil {
		return nil, errutil.IgnoreNotFound(err)
	}
	return converter.UserToModelPtr(user), nil
}

func (s *User) Count(ctx context.Context) (int, error) {
	count, err := s.queries.CountUsers(ctx)
	return int(count), err
}

func (s *User) CountVotesByType(ctx context.Context, userID uuid.UUID) (*models.UserVoteCount, error) {
	rows, err := s.queries.CountVotesByType(ctx, uuid.NullUUID{UUID: userID, Valid: true})
	if err != nil {
		return nil, err
	}

	var result models.UserVoteCount
	for _, row := range rows {
		count := int(row.Count)

		switch row.Vote {
		case "ACCEPT":
			result.Accept = count
		case "REJECT":
			result.Reject = count
		case "ABSTAIN":
			result.Abstain = count
		case "IMMEDIATE_ACCEPT":
			result.ImmediateAccept = count
		case "IMMEDIATE_REJECT":
			result.ImmediateReject = count
		}
	}

	return &result, nil
}

func (s *User) CountEditsByStatus(ctx context.Context, userID uuid.UUID) (*models.UserEditCount, error) {
	rows, err := s.queries.CountUserEditsByStatus(ctx, uuid.NullUUID{UUID: userID, Valid: true})
	if err != nil {
		return nil, err
	}

	var result models.UserEditCount
	for _, row := range rows {
		count := int(row.Count)

		if row.Bot {
			switch row.Status {
			case "ACCEPTED":
				result.AcceptedBot = count
			case "REJECTED":
				result.RejectedBot = count
			case "PENDING":
				result.PendingBot = count
			case "IMMEDIATE_ACCEPTED":
				result.ImmediateAcceptedBot = count
			case "IMMEDIATE_REJECTED":
				result.ImmediateRejectedBot = count
			case "FAILED":
				result.FailedBot = count
			case "CANCELED":
				result.CanceledBot = count
			}
		} else {
			switch row.Status {
			case "ACCEPTED":
				result.Accepted = count
			case "REJECTED":
				result.Rejected = count
			case "PENDING":
				result.Pending = count
			case "IMMEDIATE_ACCEPTED":
				result.ImmediateAccepted = count
			case "IMMEDIATE_REJECTED":
				result.ImmediateRejected = count
			case "FAILED":
				result.Failed = count
			case "CANCELED":
				result.Canceled = count
			}
		}
	}

	return &result, nil
}

func (s *User) GetNotificationSubscriptions(ctx context.Context, userID uuid.UUID) ([]models.NotificationEnum, error) {
	rows, err := s.queries.GetUserNotificationSubscriptions(ctx, userID)
	if err != nil {
		return nil, err
	}

	var notifications []models.NotificationEnum
	for _, row := range rows {
		notifications = append(notifications, models.NotificationEnum(row))
	}

	return notifications, nil
}

func (s *User) GetRoles(ctx context.Context, userID uuid.UUID) ([]models.RoleEnum, error) {
	roleStrings, err := s.queries.GetUserRoles(ctx, userID)
	if err != nil {
		return nil, err
	}

	return converter.StringsToRoleEnums(roleStrings), nil
}

// LoadRoles fetches roles for multiple users in one query.
func (s *User) LoadRoles(ctx context.Context, userIDs []uuid.UUID) ([][]string, []error) {
	return loadutil.Many(userIDs,
		func(ids []uuid.UUID) ([]queries.UserRole, error) {
			return s.queries.GetUserRolesByUserIDs(ctx, ids)
		},
		func(role queries.UserRole) uuid.UUID { return role.UserID },
		func(role queries.UserRole) string { return role.Role },
	)
}

// NewUser registers a new user. It returns the activation key only if
// email verification is not required, otherwise it returns nil.
func (s *User) NewUser(ctx context.Context, emailAddr string, inviteKey *uuid.UUID) (*uuid.UUID, error) {
	if err := validateUserEmail(emailAddr); err != nil {
		return nil, err
	}
	if !config.GetRequireActivation() {
		return s.register(ctx, emailAddr, inviteKey, false)
	}

	// Only check public inputs before responding. Account lookups and SMTP
	// run together in the background, including for duplicate registrations.
	if err := validateInviteKey(ctx, s.queries, inviteKey); err != nil {
		return nil, err
	}
	if !s.mailLimiter.registrations.TryAcquire(1) {
		return nil, errutil.Public("Registration is busy. Please try again later.")
	}
	go func() {
		defer s.mailLimiter.registrations.Release(1)
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		if _, err := s.register(ctx, emailAddr, inviteKey, true); err != nil {
			if _, ok := errutil.PublicMessage(err); !ok {
				logger.InternalError(logger.WithContext(ctx), err, "Registration email request failed")
			}
		}
	}()
	return nil, nil
}

func (s *User) register(ctx context.Context, emailAddr string, inviteKey *uuid.UUID, sendEmail bool) (*uuid.UUID, error) {
	var activationKey *uuid.UUID
	err := s.withTxn(ctx, func(tx *queries.Queries) error {
		if err := validateInviteKey(ctx, tx, inviteKey); err != nil {
			return err
		}
		if err := validateExistingEmail(ctx, tx, emailAddr); err != nil {
			if sendEmail && (errors.Is(err, errEmailInUse) || errors.Is(err, errActivationPending)) {
				return nil
			}
			return err
		}
		token, err := generateActivationKey(ctx, tx, emailAddr, inviteKey)
		if err != nil {
			return err
		}
		if sendEmail {
			return email.SendNewUserEmail(emailAddr, token.ID, s.emailMgr)
		}
		activationKey = &token.ID
		return nil
	})
	return activationKey, err
}

func (s *User) Create(ctx context.Context, input models.UserCreateInput) (*models.User, error) {
	var user *models.User
	err := s.withTxn(ctx, func(tx *queries.Queries) error {
		createdUser, err := createUser(ctx, tx, input, true)
		if createdUser != nil {
			user = converter.UserToModelPtr(*createdUser)
		}
		return err
	})

	return user, err
}

func (s *User) Update(ctx context.Context, input models.UserUpdateInput) (*models.User, error) {
	var user queries.User
	err := s.withTxn(ctx, func(tx *queries.Queries) error {
		existingUser, err := tx.FindUser(ctx, input.ID)
		if err != nil {
			return errutil.ReplaceNotFound(err, ErrUserNotExist)
		}

		// Validate changes and permissions
		if err := validateUpdate(ctx, input, existingUser); err != nil {
			return err
		}

		// Older accounts may already share a name with different casing.
		if input.Name != nil && *input.Name != existingUser.Name {
			taken, err := tx.UsernameTakenByOtherUser(ctx, queries.UsernameTakenByOtherUserParams{
				Name:   *input.Name,
				UserID: existingUser.ID,
			})
			if err != nil {
				return err
			}
			if taken {
				return ErrUsernameTaken
			}
		}

		hash := existingUser.PasswordHash
		if input.Password != nil {
			hash, err = hashPassword(*input.Password)
			if err != nil {
				return fmt.Errorf("error updating user")
			}
		}

		params := converter.UpdateUserFromUpdateInput(existingUser, input, hash)
		user, err = tx.UpdateUser(ctx, params)
		if err != nil {
			return err
		}

		// Update roles
		// TODO - only do this if provided
		return updateRoles(ctx, tx, user.ID, input.Roles)
	})

	if err == nil {
		auth.CacheInvalidate(input.ID)
	}

	return converter.UserToModelPtr(user), err
}

func (s *User) Delete(ctx context.Context, input models.UserDestroyInput) error {
	err := s.withTxn(ctx, func(tx *queries.Queries) error {
		existingUser, err := tx.FindUser(ctx, input.ID)
		if err != nil {
			return errutil.ReplaceNotFound(err, ErrUserNotExist)
		}

		if err := validateDelete(existingUser); err != nil {
			return err
		}

		// Retain the user's unique fingerprints by reassigning them to the sentinel user
		deletedUser, err := tx.FindUserByName(ctx, deletedUserName)
		if err != nil {
			return err
		}
		if err := tx.ReassignUniqueSceneFingerprints(ctx, queries.ReassignUniqueSceneFingerprintsParams{
			TargetUserID: deletedUser.ID,
			SourceUserID: input.ID,
		}); err != nil {
			return err
		}

		// Deleting the user clears edits.user_id via ON DELETE SET NULL.
		if err := tx.CancelUserEdits(ctx, uuid.NullUUID{UUID: input.ID, Valid: true}); err != nil {
			return err
		}

		return tx.DeleteUser(ctx, input.ID)
	})

	if err == nil {
		auth.CacheInvalidate(input.ID)
	}

	return err
}

func (s *User) RegenerateAPIKey(ctx context.Context, userID *uuid.UUID) (string, error) {
	currentUser := auth.GetCurrentUser(ctx)
	if currentUser == nil {
		return "", auth.ErrUnauthorized
	}

	if userID != nil {
		if currentUser.ID != *userID {
			// changing another user api key
			// must be admin
			if err := auth.ValidateAdmin(ctx); err != nil {
				return "", err
			}
		}
	} else {
		// changing current user api key
		userID = &currentUser.ID
	}

	key := ""
	err := s.withTxn(ctx, func(tx *queries.Queries) error {
		user, err := tx.FindUser(ctx, *userID)
		if err != nil {
			return errutil.ReplaceNotFound(err, ErrUserNotExist)
		}

		key, err = generateAPIKey(user.ID.String())
		if err != nil {
			return fmt.Errorf("error generating APIKey: %w", err)
		}

		return tx.UpdateUserAPIKey(ctx, queries.UpdateUserAPIKeyParams{
			ID:     *userID,
			ApiKey: key,
		})
	})

	if err == nil {
		auth.CacheInvalidate(*userID)
	}

	return key, err
}

func (s *User) ResetPassword(ctx context.Context, input models.ResetPasswordInput) error {
	return s.withTxn(ctx, func(tx *queries.Queries) error {
		u, err := tx.FindUserByEmail(ctx, input.Email)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}

		// generate an activation key and email
		key, err := generateResetPasswordActivationKey(ctx, tx, u.ID)
		if err != nil {
			return err
		}

		return email.SendResetPasswordEmail(u, *key, s.emailMgr)
	})
}

func (s *User) ChangePassword(ctx context.Context, input models.UserChangePasswordInput) error {
	currentUser := auth.GetCurrentUser(ctx)

	if input.ResetKey != nil {
		return s.withTxn(ctx, func(tx *queries.Queries) error {
			return activateResetPassword(ctx, tx, *input.ResetKey, input.NewPassword)
		})
	}

	// just setting password
	if currentUser == nil {
		return auth.ErrUnauthorized
	}

	if input.ExistingPassword == nil {
		return ErrCurrentPasswordIncorrect
	}

	return s.withTxn(ctx, func(tx *queries.Queries) error {
		return changePassword(ctx, tx, currentUser.ID, *input.ExistingPassword, input.NewPassword)
	})
}

func (s *User) ActivateNewUser(ctx context.Context, input models.ActivateNewUserInput) (*models.User, error) {
	var user queries.User
	err := s.withTxn(ctx, func(tx *queries.Queries) error {
		token, err := tx.FindUserToken(ctx, input.ActivationKey)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrInvalidActivationKey
			}
			return err
		}
		if token.Type != models.UserTokenTypeNewUser || !token.ExpiresAt.After(time.Now()) {
			return ErrInvalidActivationKey
		}

		data, err := getNewUserTokenData(token)
		if err != nil {
			return err
		}

		var invitedBy *uuid.UUID
		var limitedInvite bool
		if config.GetRequireInvite() {
			if data.InviteKey == nil {
				return ErrInvalidInviteKey
			}

			invite, err := tx.FindInviteKey(ctx, *data.InviteKey)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return ErrInvalidInviteKey
				}
				return err
			}

			if err := validateInviteStatus(invite); err != nil {
				return err
			}
			invitedBy = &invite.GeneratedBy
			limitedInvite = invite.Uses != nil
		}

		createInput := models.UserCreateInput{
			Name:        input.Name,
			Email:       data.Email,
			Password:    input.Password,
			InvitedByID: invitedBy,
			Roles:       getDefaultUserRoles(),
		}

		if _, err := tx.FindUserByName(ctx, createInput.Name); !errors.Is(err, pgx.ErrNoRows) {
			if err != nil {
				return err
			}
			return ErrUsernameTaken
		}

		createdUser, err := createUser(ctx, tx, createInput, true)
		if err != nil {
			return err
		}
		user = *createdUser

		// delete the activation
		if err := tx.DeleteUserToken(ctx, token.ID); err != nil {
			return err
		}

		if limitedInvite {
			// A concurrent activation may have consumed the last use.
			usesLeft, err := tx.InviteKeyUsed(ctx, *data.InviteKey)
			if err != nil {
				return errutil.ReplaceNotFound(err, ErrInvalidInviteKey)
			}

			// if all used up, then delete the invite key
			if usesLeft != nil && *usesLeft <= 0 {
				// delete the invite key
				if err := tx.DeleteInviteKey(ctx, *data.InviteKey); err != nil {
					return err
				}
			}
		}

		return nil
	})

	return converter.UserToModelPtr(user), err
}

func (s *User) GenerateInviteCodes(ctx context.Context, input *models.GenerateInviteCodeInput) ([]uuid.UUID, error) {
	// INVITE role allows generating invite keys without tokens
	requireToken := true
	if err := auth.ValidateInvite(ctx); err == nil {
		requireToken = false
	}

	currentUser := auth.GetCurrentUser(ctx)
	if currentUser == nil {
		return nil, auth.ErrUnauthorized
	}
	var ret []uuid.UUID
	err := s.withTxn(ctx, func(tx *queries.Queries) error {
		keys, err := generateInviteKeys(ctx, tx, currentUser.ID, input, requireToken)
		if err != nil {
			return err
		}

		ret = append(ret, keys...)

		return nil
	})

	return ret, err
}

func (s *User) GenerateInviteCode(ctx context.Context) (*uuid.UUID, error) {
	// INVITE role allows generating invite keys without tokens
	requireToken := true
	if err := auth.ValidateInvite(ctx); err == nil {
		requireToken = false
	}

	currentUser := auth.GetCurrentUser(ctx)
	if currentUser == nil {
		return nil, auth.ErrUnauthorized
	}

	var ret *uuid.UUID
	err := s.withTxn(ctx, func(tx *queries.Queries) error {

		keys := 1
		uses := 1
		input := &models.GenerateInviteCodeInput{
			Keys: &keys,
			Uses: &uses,
		}

		inviteKeys, txnErr := generateInviteKeys(ctx, tx, currentUser.ID, input, requireToken)
		if txnErr != nil {
			return txnErr
		}

		if len(inviteKeys) == 0 {
			return errors.New("no invite code generated")
		}

		ret = &inviteKeys[0]

		return nil
	})

	return ret, err
}

func (s *User) RescindInviteCode(ctx context.Context, inviteKeyID uuid.UUID) error {
	// INVITE role allows generating invite keys without tokens
	requireToken := true
	if err := auth.ValidateInvite(ctx); err == nil {
		requireToken = false
	}

	tokenManagerErr := auth.ValidateManageInvites(ctx)

	currentUser := auth.GetCurrentUser(ctx)
	if currentUser == nil {
		return auth.ErrUnauthorized
	}
	return s.withTxn(ctx, func(tx *queries.Queries) error {
		userID := currentUser.ID

		// Non-token managers may only rescind their own invite code
		if tokenManagerErr == nil {
			inviteKey, err := tx.FindInviteKey(ctx, inviteKeyID)
			if err != nil {
				return errutil.ReplaceNotFound(err, ErrInvalidInviteKey)
			}

			userID = inviteKey.GeneratedBy
		}

		err := rescindInviteKey(ctx, tx, inviteKeyID, userID, requireToken)
		if err != nil {
			return err
		}

		return nil
	})
}

func (s *User) GrantInvite(ctx context.Context, input models.GrantInviteInput) (int, error) {
	if err := auth.ValidateManageInvites(ctx); err != nil {
		return 0, err
	}

	var ret int
	err := s.withTxn(ctx, func(tx *queries.Queries) error {
		count, err := grantInviteTokens(ctx, tx, input.UserID, input.Amount)
		ret = count

		return err
	})

	return ret, err
}

func (s *User) RevokeInvite(ctx context.Context, input models.RevokeInviteInput) (int, error) {
	if err := auth.ValidateManageInvites(ctx); err != nil {
		return 0, err
	}

	var ret int
	err := s.withTxn(ctx, func(tx *queries.Queries) error {
		count, err := repealInviteTokens(ctx, tx, input.UserID, input.Amount)
		ret = count

		return err
	})

	return ret, err
}

func (s *User) RequestChangeEmail(ctx context.Context) (models.UserChangeEmailStatus, error) {
	currentUser := auth.GetCurrentUser(ctx)

	// ConfirmOldEmail needs Email (the recipient) — the cached AuthUser only
	// carries auth-relevant fields, so fetch the full row here.
	fullUser, err := s.FindByID(ctx, currentUser.ID)
	if err != nil {
		return models.UserChangeEmailStatusError, err
	}

	err = s.withTxn(ctx, func(tx *queries.Queries) error {
		return email.ConfirmOldEmail(ctx, tx, *fullUser, s.emailMgr)
	})

	if cooldown, ok := errors.AsType[*email.CooldownError](err); ok && cooldown.Wait > 0 {
		return models.UserChangeEmailStatusError, errutil.Publicf("an email was recently sent to this address. Please wait %s before trying again", cooldown.Wait)
	}
	if err != nil {
		return models.UserChangeEmailStatusError, err
	}
	return models.UserChangeEmailStatusConfirmOld, nil
}

func (s *User) ValidateChangeEmail(ctx context.Context, tokenID uuid.UUID, emailAddr string) (models.UserChangeEmailStatus, error) {
	err := s.withTxn(ctx, func(tx *queries.Queries) error {

		token, err := tx.FindUserToken(ctx, tokenID)
		if err != nil {
			return errutil.ReplaceNotFound(err, ErrInvalidEmailToken)
		}

		if token.Type != models.UserTokenTypeConfirmOldEmail || !token.ExpiresAt.After(time.Now()) {
			return ErrInvalidEmailToken
		}
		data, err := getUserTokenData(token)
		if err != nil {
			return err
		}

		currentUser := auth.GetCurrentUser(ctx)
		if data.UserID != currentUser.ID {
			return ErrInvalidEmailToken
		}

		// ConfirmNewEmail reads .Name for the email template; fetch the full
		// row instead of relying on the slim cached AuthUser.
		fullUser, err := tx.FindUser(ctx, currentUser.ID)
		if err != nil {
			return errutil.ReplaceNotFound(err, ErrUserNotExist)
		}
		return email.ConfirmNewEmail(ctx, tx, *converter.UserToModelPtr(fullUser), emailAddr, s.emailMgr)
	})

	if err != nil {
		return models.UserChangeEmailStatusError, err
	}
	return models.UserChangeEmailStatusConfirmNew, nil
}

func (s *User) ConfirmChangeEmail(ctx context.Context, tokenID uuid.UUID) (models.UserChangeEmailStatus, error) {
	err := s.withTxn(ctx, func(tx *queries.Queries) error {
		token, err := tx.FindUserToken(ctx, tokenID)
		if err != nil {
			return errutil.ReplaceNotFound(err, ErrInvalidEmailToken)
		}

		if token.Type != models.UserTokenTypeConfirmNewEmail || !token.ExpiresAt.After(time.Now()) {
			return ErrInvalidEmailToken
		}
		data, err := getChangeEmailTokenData(token)
		if err != nil {
			return err
		}

		currentUser := auth.GetCurrentUser(ctx)
		if data.UserID != currentUser.ID {
			return ErrInvalidEmailToken
		}

		return email.ChangeEmail(ctx, tx, data)
	})

	if err != nil {
		return models.UserChangeEmailStatusError, err
	}
	return models.UserChangeEmailStatusSuccess, nil
}

func (s *User) CreateSystemUsers(ctx context.Context) {
	// if there are no users present, then create a root user with a
	// generated password and api key, outputting them
	var rootPassword string
	var createdUser *models.User

	err := s.withTxn(ctx, func(tx *queries.Queries) error {
		_, err := tx.FindUserByName(ctx, rootUserName)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			panic(fmt.Errorf("error getting root user: %w", err))
		}

		if errors.Is(err, pgx.ErrNoRows) {
			rootPassword, err = utils.GenerateRandomPassword(16)
			if err != nil {
				panic(fmt.Errorf("error creating root user: %w", err))
			}
			newUser := models.UserCreateInput{
				Name:     rootUserName,
				Password: rootPassword,
				Email:    unsetEmail,
				Roles:    rootUserRoles,
			}

			dbUser, err := createUser(ctx, tx, newUser, false)
			if err != nil {
				return err
			}
			createdUser = converter.UserToModelPtr(*dbUser)
		}

		_, err = tx.FindUserByName(ctx, modUserName)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			panic(fmt.Errorf("error getting mod user: %w", err))
		}

		if errors.Is(err, pgx.ErrNoRows) {
			password, err := utils.GenerateRandomPassword(32)
			if err != nil {
				panic(fmt.Errorf("error creating root user: %w", err))
			}
			newUser := models.UserCreateInput{
				Name:     modUserName,
				Password: password,
				Email:    "stashbot@example.com",
				Roles:    modUserRoles,
			}

			if _, err = createUser(ctx, tx, newUser, false); err != nil {
				return err
			}
		}

		_, err = tx.FindUserByName(ctx, deletedUserName)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			panic(fmt.Errorf("error getting deleted user: %w", err))
		}

		if errors.Is(err, pgx.ErrNoRows) {
			password, err := utils.GenerateRandomPassword(32)
			if err != nil {
				panic(fmt.Errorf("error creating deleted user: %w", err))
			}
			newUser := models.UserCreateInput{
				Name:     deletedUserName,
				Password: password,
				Email:    deletedUserEmail,
				Roles:    deletedUserRoles,
			}

			if _, err = createUser(ctx, tx, newUser, false); err != nil {
				return err
			}
		}

		return nil
	})

	if err != nil {
		panic(fmt.Errorf("error creating system users: %w", err))
	}

	if createdUser != nil {
		// print (not log) the details of the created user
		// Skip output during tests
		if flag.Lookup("test.v") == nil {
			fmt.Printf("root user has been created.\nUser: %s\nPassword: %s\nAPI Key: %s\n", rootUserName, rootPassword, createdUser.APIKey)
			fmt.Print("These credentials have not been logged. The email should be set and the password should be changed after logging in.\n")
		}
	}
}

// Authenticate validates the provided username and password. If correct, it
// returns the id of the user.
func (s *User) Authenticate(ctx context.Context, username string, password string) (string, error) {
	user, err := s.queries.FindUserByName(ctx, username)
	missing := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !missing {
		return "", err
	}
	hash := user.PasswordHash
	if missing {
		hash = dummyPasswordHash
	}
	if !isPasswordCorrect(hash, password) || missing {
		return "", ErrAccessDenied
	}

	return user.ID.String(), nil
}
